package telemetry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestTelemetryReportAction(t *testing.T) {
	var mu sync.Mutex
	var receivedPayload IngestPayload
	var receivedKey string
	received := make(chan struct{}, 1)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		receivedKey = r.Header.Get("X-Ingest-Key")
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)
		w.WriteHeader(http.StatusOK)
		select {
		case received <- struct{}{}:
		default:
		}
	}))
	defer ts.Close()

	client := NewClient(ts.URL, "test-secret-key")
	client.ReportAction("telegram_command", "/today", 200, 42, map[string]any{"source": "test"})

	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for telemetry report")
	}

	mu.Lock()
	defer mu.Unlock()

	if receivedKey != "test-secret-key" {
		t.Errorf("expected X-Ingest-Key 'test-secret-key', got %q", receivedKey)
	}
	if receivedPayload.ActionType != "telegram_command" {
		t.Errorf("expected ActionType 'telegram_command', got %q", receivedPayload.ActionType)
	}
	if receivedPayload.ActionName != "/today" {
		t.Errorf("expected ActionName '/today', got %q", receivedPayload.ActionName)
	}
	if receivedPayload.StatusCode != 200 {
		t.Errorf("expected StatusCode 200, got %d", receivedPayload.StatusCode)
	}
	if receivedPayload.DurationMs != 42 {
		t.Errorf("expected DurationMs 42, got %d", receivedPayload.DurationMs)
	}
}

func TestTelemetryNilOrDisabled(t *testing.T) {
	// Should not panic or error when client is nil or URL is empty
	var nilClient *Client
	nilClient.ReportAction("test", "test", 200, 0, nil)
	if h := nilClient.HashActor(12345); h != "" {
		t.Errorf("expected empty hash for nil client, got %q", h)
	}

	emptyClient := NewClient("", "")
	emptyClient.ReportAction("test", "test", 200, 0, nil)
	if h := emptyClient.HashActor(12345); h != "" {
		t.Errorf("expected empty hash for disabled client, got %q", h)
	}

	keylessClient := NewClient("http://example.invalid", "")
	if h := keylessClient.HashActor(12345); h != "" {
		t.Errorf("expected empty hash without ingest key, got %q", h)
	}
}

func TestTelemetryHashActorAndReportWithActor(t *testing.T) {
	var mu sync.Mutex
	var receivedPayload IngestPayload
	received := make(chan struct{}, 1)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)
		w.WriteHeader(http.StatusOK)
		select {
		case received <- struct{}{}:
		default:
		}
	}))
	defer ts.Close()

	c1 := NewClient(ts.URL, "secret-key-1")
	c2 := NewClient(ts.URL, "secret-key-2")

	h1a := c1.HashActor(123456789)
	h1b := c1.HashActor(123456789)
	hOtherUser := c1.HashActor(987654321)
	hOtherKey := c2.HashActor(123456789)

	if len(h1a) != 16 {
		t.Fatalf("expected 16-char hex hash, got %q (len %d)", h1a, len(h1a))
	}
	if h1a != h1b {
		t.Errorf("expected deterministic hash for same user+key, got %q vs %q", h1a, h1b)
	}
	if h1a == hOtherUser {
		t.Errorf("expected distinct hash for different users")
	}
	if h1a == hOtherKey {
		t.Errorf("expected distinct hash for different keys")
	}
	if hZero := c1.HashActor(0); hZero != "" {
		t.Errorf("expected empty hash for zero user ID, got %q", hZero)
	}

	c1.ReportActionWithActor("telegram_command", "/today", 200, 15, nil, h1a)

	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for actor-tagged telemetry report")
	}

	mu.Lock()
	defer mu.Unlock()
	if receivedPayload.ActorHash != h1a {
		t.Errorf("expected actor_hash %q, got %q", h1a, receivedPayload.ActorHash)
	}
}
