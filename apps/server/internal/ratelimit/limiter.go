package ratelimit

import (
	"sort"
	"sync"
	"time"
)

const (
	defaultMaxKeys    = 4096
	defaultStaleAfter = 15 * time.Minute
)

type bucketEntry struct {
	tokens     float64
	lastRefill time.Time
	lastSeen   time.Time
}

// TokenBucket implements a bounded in-memory per-key token bucket rate limiter.
// Safe for concurrent use.
type TokenBucket struct {
	mu         sync.Mutex
	rate       float64
	burst      float64
	maxKeys    int
	staleAfter time.Duration
	now        func() time.Time
	entries    map[string]*bucketEntry
}

// NewTokenBucket creates a TokenBucket that refills at ratePerSec tokens per
// second up to a maximum capacity of burst tokens.
func NewTokenBucket(ratePerSec float64, burst int) *TokenBucket {
	return &TokenBucket{
		rate:       ratePerSec,
		burst:      float64(burst),
		maxKeys:    defaultMaxKeys,
		staleAfter: defaultStaleAfter,
		now:        time.Now,
		entries:    make(map[string]*bucketEntry),
	}
}

// WithNow overrides the clock function (intended for deterministic tests).
func (tb *TokenBucket) WithNow(fn func() time.Time) *TokenBucket {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.now = fn
	return tb
}

// Allow consumes one token for key if available and returns true.
// Returns false if key is currently out of tokens.
func (tb *TokenBucket) Allow(key string) bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := tb.now()
	entry, ok := tb.entries[key]
	if !ok {
		if len(tb.entries) >= tb.maxKeys {
			tb.evictLocked(now)
		}
		entry = &bucketEntry{
			tokens:     tb.burst,
			lastRefill: now,
			lastSeen:   now,
		}
		tb.entries[key] = entry
	} else {
		elapsed := now.Sub(entry.lastRefill).Seconds()
		if elapsed > 0 {
			entry.tokens += elapsed * tb.rate
			if entry.tokens > tb.burst {
				entry.tokens = tb.burst
			}
			entry.lastRefill = now
		}
		entry.lastSeen = now
	}

	if entry.tokens >= 1 {
		entry.tokens--
		return true
	}
	return false
}

func (tb *TokenBucket) evictLocked(now time.Time) {
	for k, e := range tb.entries {
		if now.Sub(e.lastSeen) > tb.staleAfter {
			delete(tb.entries, k)
		}
	}
	if len(tb.entries) < tb.maxKeys {
		return
	}

	// Still at capacity: drop the oldest 10% (at least 1) by lastSeen.
	type keyTime struct {
		key      string
		lastSeen time.Time
	}
	items := make([]keyTime, 0, len(tb.entries))
	for k, e := range tb.entries {
		items = append(items, keyTime{key: k, lastSeen: e.lastSeen})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].lastSeen.Before(items[j].lastSeen)
	})

	toDrop := max(1, tb.maxKeys/10)
	if toDrop > len(items) {
		toDrop = len(items)
	}
	for i := 0; i < toDrop; i++ {
		delete(tb.entries, items[i].key)
	}
}

type windowEntry struct {
	timestamps []time.Time
	lastSeen   time.Time
}

// WindowLimiter implements a bounded in-memory sliding-window event limiter
// with Retry-After reporting. Safe for concurrent use.
type WindowLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	maxKeys int
	now     func() time.Time
	entries map[string]*windowEntry
}

// NewWindowLimiter creates a WindowLimiter allowing up to limit events per key
// within any rolling window duration.
func NewWindowLimiter(limit int, window time.Duration) *WindowLimiter {
	return &WindowLimiter{
		limit:   limit,
		window:  window,
		maxKeys: defaultMaxKeys,
		now:     time.Now,
		entries: make(map[string]*windowEntry),
	}
}

// WithNow overrides the clock function (intended for deterministic tests).
func (wl *WindowLimiter) WithNow(fn func() time.Time) *WindowLimiter {
	wl.mu.Lock()
	defer wl.mu.Unlock()
	wl.now = fn
	return wl
}

func (wl *WindowLimiter) prune(entry *windowEntry, now time.Time) {
	cutoff := now.Add(-wl.window)
	idx := 0
	for idx < len(entry.timestamps) && !entry.timestamps[idx].After(cutoff) {
		idx++
	}
	if idx > 0 {
		copy(entry.timestamps, entry.timestamps[idx:])
		entry.timestamps = entry.timestamps[:len(entry.timestamps)-idx]
	}
}

// Allow checks whether key is within limit and records the event if allowed.
// When denied, retryAfter indicates how long until the oldest event expires.
func (wl *WindowLimiter) Allow(key string) (allowed bool, retryAfter time.Duration) {
	wl.mu.Lock()
	defer wl.mu.Unlock()

	now := wl.now()
	entry, ok := wl.entries[key]
	if !ok {
		if len(wl.entries) >= wl.maxKeys {
			wl.evictLocked(now)
		}
		entry = &windowEntry{lastSeen: now}
		wl.entries[key] = entry
	} else {
		wl.prune(entry, now)
		entry.lastSeen = now
	}

	if len(entry.timestamps) >= wl.limit {
		wait := entry.timestamps[0].Add(wl.window).Sub(now)
		if wait < 0 {
			wait = 0
		}
		return false, wait
	}

	entry.timestamps = append(entry.timestamps, now)
	return true, 0
}

// Check reports whether key is currently below limit without recording an event.
func (wl *WindowLimiter) Check(key string) (allowed bool, retryAfter time.Duration) {
	wl.mu.Lock()
	defer wl.mu.Unlock()

	now := wl.now()
	entry, ok := wl.entries[key]
	if !ok {
		return true, 0
	}

	wl.prune(entry, now)
	if len(entry.timestamps) == 0 {
		delete(wl.entries, key)
		return true, 0
	}

	if len(entry.timestamps) >= wl.limit {
		wait := entry.timestamps[0].Add(wl.window).Sub(now)
		if wait < 0 {
			wait = 0
		}
		return false, wait
	}
	return true, 0
}

// Record appends an event timestamp for key unconditionally.
func (wl *WindowLimiter) Record(key string) {
	wl.mu.Lock()
	defer wl.mu.Unlock()

	now := wl.now()
	entry, ok := wl.entries[key]
	if !ok {
		if len(wl.entries) >= wl.maxKeys {
			wl.evictLocked(now)
		}
		entry = &windowEntry{lastSeen: now}
		wl.entries[key] = entry
	} else {
		wl.prune(entry, now)
		entry.lastSeen = now
	}
	entry.timestamps = append(entry.timestamps, now)
}

func (wl *WindowLimiter) evictLocked(now time.Time) {
	for k, e := range wl.entries {
		wl.prune(e, now)
		if len(e.timestamps) == 0 || now.Sub(e.lastSeen) > wl.window {
			delete(wl.entries, k)
		}
	}
	if len(wl.entries) < wl.maxKeys {
		return
	}

	type keyTime struct {
		key      string
		lastSeen time.Time
	}
	items := make([]keyTime, 0, len(wl.entries))
	for k, e := range wl.entries {
		items = append(items, keyTime{key: k, lastSeen: e.lastSeen})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].lastSeen.Before(items[j].lastSeen)
	})

	toDrop := max(1, wl.maxKeys/10)
	if toDrop > len(items) {
		toDrop = len(items)
	}
	for i := 0; i < toDrop; i++ {
		delete(wl.entries, items[i].key)
	}
}
