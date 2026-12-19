package telemetry

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// IngestPayload models the anonymous action event sent to the admin dashboard.
type IngestPayload struct {
	ActionType string         `json:"action_type"`
	ActionName string         `json:"action_name"`
	StatusCode int            `json:"status_code"`
	DurationMs int64          `json:"duration_ms"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	ActorHash  string         `json:"actor_hash,omitempty"`
}

// Client delivers anonymous action events to the admin dashboard ingestion endpoint.
type Client struct {
	ingestURL  string
	ingestKey  string
	httpClient *http.Client
	queue      chan IngestPayload
}

// NewClient constructs a new telemetry Client. If ingestURL is empty, reporting is disabled.
func NewClient(ingestURL, ingestKey string) *Client {
	if ingestURL == "" {
		return &Client{}
	}

	c := &Client{
		ingestURL: ingestURL,
		ingestKey: ingestKey,
		httpClient: &http.Client{
			Timeout: 2 * time.Second,
		},
		queue: make(chan IngestPayload, 100),
	}

	go c.worker()

	return c
}

func (c *Client) worker() {
	for payload := range c.queue {
		c.send(payload)
	}
}

func (c *Client) send(payload IngestPayload) {
	defer func() {
		if r := recover(); r != nil {
			slog.Debug("telemetry panic recovered", "panic", r)
		}
	}()

	data, err := json.Marshal(payload)
	if err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ingestURL, bytes.NewReader(data))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if c.ingestKey != "" {
		req.Header.Set("X-Ingest-Key", c.ingestKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		slog.Debug("telemetry ingest request failed", "error", err)
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	_ = resp.Body.Close()
}

// HashActor returns a non-reversible, keyed pseudonymous tag (16 lowercase hex
// chars) for distinguishing unique Telegram users in aggregate metrics without
// transmitting or storing raw Telegram IDs. Returns "" when disabled or when
// ingestKey is unset so hashes are never computed without a secret key.
func (c *Client) HashActor(telegramUserID int64) string {
	if c == nil || c.ingestURL == "" || c.ingestKey == "" || telegramUserID == 0 {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(c.ingestKey))
	mac.Write([]byte("tg_user:"))
	mac.Write([]byte(strconv.FormatInt(telegramUserID, 10)))
	sum := mac.Sum(nil)
	return hex.EncodeToString(sum[:8])
}

// ReportAction enqueues an action metric to the background worker.
// It never blocks the caller and drops the event if the queue is full.
func (c *Client) ReportAction(actionType, actionName string, statusCode int, durationMs int64, metadata map[string]any) {
	c.ReportActionWithActor(actionType, actionName, statusCode, durationMs, metadata, "")
}

// ReportActionWithActor enqueues an action metric tagged with an optional
// pseudonymous actor hash (produced by HashActor) for distinct-user counting.
// It never blocks the caller and drops the event if the queue is full.
func (c *Client) ReportActionWithActor(actionType, actionName string, statusCode int, durationMs int64, metadata map[string]any, actorHash string) {
	if c == nil || c.ingestURL == "" || c.queue == nil {
		return
	}

	payload := IngestPayload{
		ActionType: actionType,
		ActionName: actionName,
		StatusCode: statusCode,
		DurationMs: durationMs,
		Metadata:   metadata,
		ActorHash:  actorHash,
	}

	select {
	case c.queue <- payload:
	default:
		slog.Debug("telemetry queue full, dropping event", "action", actionName)
	}
}
