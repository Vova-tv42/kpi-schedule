package ratelimit

import (
	"fmt"
	"testing"
	"time"
)

func TestTokenBucketBurstRefillAndIsolation(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	tb := NewTokenBucket(2.0, 5).WithNow(func() time.Time { return now })

	// Full burst of 5 allowed immediately for user A.
	for i := 0; i < 5; i++ {
		if !tb.Allow("userA") {
			t.Fatalf("expected burst token %d to be allowed", i+1)
		}
	}
	// 6th rejected.
	if tb.Allow("userA") {
		t.Fatal("expected 6th request to be rejected when bucket is empty")
	}

	// Distinct key is unaffected.
	if !tb.Allow("userB") {
		t.Fatal("expected userB to have an independent bucket")
	}

	// Advance 400ms (0.8 tokens at 2/s) -> still rejected.
	now = now.Add(400 * time.Millisecond)
	if tb.Allow("userA") {
		t.Fatal("expected request to be rejected with only 0.8 tokens")
	}

	// Advance 100ms more (1.0 token total) -> 1 allowed, next rejected.
	now = now.Add(100 * time.Millisecond)
	if !tb.Allow("userA") {
		t.Fatal("expected 1 token to be available after 500ms")
	}
	if tb.Allow("userA") {
		t.Fatal("expected bucket to be empty again after consuming refilled token")
	}

	// Advancing a long time caps at burst (5).
	now = now.Add(1 * time.Hour)
	for i := 0; i < 5; i++ {
		if !tb.Allow("userA") {
			t.Fatalf("expected refilled burst token %d to be allowed", i+1)
		}
	}
	if tb.Allow("userA") {
		t.Fatal("expected tokens to cap at burst size")
	}
}

func TestTokenBucketEviction(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	tb := NewTokenBucket(1.0, 2).WithNow(func() time.Time { return now })
	tb.maxKeys = 4
	tb.staleAfter = 5 * time.Minute

	for i := 0; i < 4; i++ {
		tb.Allow(fmt.Sprintf("stale-%d", i))
	}
	// Move past staleAfter and insert a new key -> stale entries are evicted.
	now = now.Add(6 * time.Minute)
	tb.Allow("fresh")

	tb.mu.Lock()
	gotLen := len(tb.entries)
	_, hasFresh := tb.entries["fresh"]
	tb.mu.Unlock()

	if gotLen != 1 || !hasFresh {
		t.Fatalf("expected only fresh entry after stale eviction, got len=%d hasFresh=%v", gotLen, hasFresh)
	}

	// Fill again without expiring and confirm oldest eviction bounds size.
	for i := 0; i < 5; i++ {
		now = now.Add(1 * time.Second)
		tb.Allow(fmt.Sprintf("active-%d", i))
	}

	tb.mu.Lock()
	gotLen = len(tb.entries)
	tb.mu.Unlock()

	if gotLen > tb.maxKeys {
		t.Fatalf("expected entries len <= %d, got %d", tb.maxKeys, gotLen)
	}
}

func TestWindowLimiterAllowAndRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	wl := NewWindowLimiter(3, 1*time.Minute).WithNow(func() time.Time { return now })

	for i := 0; i < 3; i++ {
		ok, retry := wl.Allow("k1")
		if !ok || retry != 0 {
			t.Fatalf("event %d: got ok=%v retry=%v, want true/0", i+1, ok, retry)
		}
		now = now.Add(10 * time.Second)
	}

	// Now at t=+30s, oldest event was at t=0s -> retryAfter should be 30s.
	ok, retry := wl.Allow("k1")
	if ok {
		t.Fatal("expected 4th event to be denied")
	}
	if retry != 30*time.Second {
		t.Fatalf("got retryAfter=%v, want 30s", retry)
	}

	// Different key is isolated.
	if ok, _ := wl.Allow("k2"); !ok {
		t.Fatal("expected k2 to be allowed independently")
	}

	// Advance 30s (t=+60s): first event at t=0s expired.
	now = now.Add(30 * time.Second)
	ok, retry = wl.Allow("k1")
	if !ok || retry != 0 {
		t.Fatalf("expected event after oldest expiration to succeed, got ok=%v retry=%v", ok, retry)
	}
}

func TestWindowLimiterCheckAndRecord(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	wl := NewWindowLimiter(2, 5*time.Minute).WithNow(func() time.Time { return now })

	// Repeated Check calls do not consume quota.
	for i := 0; i < 10; i++ {
		if ok, _ := wl.Check("ip1"); !ok {
			t.Fatalf("check %d unexpectedly failed", i+1)
		}
	}

	wl.Record("ip1")
	if ok, _ := wl.Check("ip1"); !ok {
		t.Fatal("expected ip1 to remain allowed after 1 failure")
	}

	now = now.Add(1 * time.Minute)
	wl.Record("ip1")
	ok, retry := wl.Check("ip1")
	if ok {
		t.Fatal("expected ip1 to be blocked after 2 failures")
	}
	if retry != 4*time.Minute {
		t.Fatalf("got retryAfter=%v, want 4m", retry)
	}

	// After window passes, Check clears expired entry and allows again.
	now = now.Add(4 * time.Minute)
	if ok, _ := wl.Check("ip1"); !ok {
		t.Fatal("expected ip1 to be allowed after window expired")
	}
}

func TestWindowLimiterEviction(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	wl := NewWindowLimiter(2, 1*time.Minute).WithNow(func() time.Time { return now })
	wl.maxKeys = 4

	for i := 0; i < 4; i++ {
		wl.Record(fmt.Sprintf("stale-%d", i))
	}
	now = now.Add(2 * time.Minute)
	wl.Record("fresh")

	wl.mu.Lock()
	gotLen := len(wl.entries)
	_, hasFresh := wl.entries["fresh"]
	wl.mu.Unlock()

	if gotLen != 1 || !hasFresh {
		t.Fatalf("expected only fresh entry after eviction, got len=%d hasFresh=%v", gotLen, hasFresh)
	}

	for i := 0; i < 5; i++ {
		now = now.Add(1 * time.Second)
		wl.Record(fmt.Sprintf("active-%d", i))
	}

	wl.mu.Lock()
	gotLen = len(wl.entries)
	wl.mu.Unlock()

	if gotLen > wl.maxKeys {
		t.Fatalf("expected entries len <= %d, got %d", wl.maxKeys, gotLen)
	}
}
