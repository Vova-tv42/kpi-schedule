package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"kpi-schedule-bot/server/internal/campus"
	"kpi-schedule-bot/server/internal/model"
	"kpi-schedule-bot/server/internal/storage"
)

func setupTestServerWithOpts(t *testing.T, opts RouterOpts) (http.Handler, *storage.DB, string) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	if err := storage.Migrate(dbPath); err != nil {
		t.Fatalf("migrating db: %v", err)
	}

	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("opening db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	ctx := context.Background()
	if err := db.CacheSet(ctx, "time:current", campus.CurrentAcademicTime{CurrentWeek: 1}); err != nil {
		t.Fatalf("seeding time:current cache: %v", err)
	}
	if err := db.CacheSet(ctx, "slots:all", map[string]string{"1": "08:30:00"}); err != nil {
		t.Fatalf("seeding slots:all cache: %v", err)
	}
	if err := db.CacheSet(ctx, "groups:all", []campus.Group{{ID: 4402, Name: "ІП-21", Faculty: "ФІОТ"}}); err != nil {
		t.Fatalf("seeding groups:all cache: %v", err)
	}
	if err := db.CacheSet(ctx, "schedule:4402", campus.GroupScheduleResponse{}); err != nil {
		t.Fatalf("seeding schedule:4402 cache: %v", err)
	}

	campusClient := campus.NewClient(db)
	svc := NewService(db, campusClient)
	token := "test-internal-token"
	router := NewRouterWithOpts(svc, token, opts)
	return router, db, token
}

func TestTrustedIPHeaderResolution(t *testing.T) {
	// 1. With TrustedIPHeader: "Fly-Client-IP", same RemoteAddr with different
	// Fly-Client-IP headers receive independent public IP buckets.
	router, _, _ := setupTestServerWithOpts(t, RouterOpts{TrustedIPHeader: "Fly-Client-IP"})

	for i := 0; i < publicRequestsPerMinutePerIP; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", strings.NewReader(`{}`))
		req.RemoteAddr = "172.16.0.1:443" // Fly Proxy
		req.Header.Set("Fly-Client-IP", "203.0.113.10")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("client 1 unexpectedly rate limited on request %d", i+1)
		}
	}

	// Next request from client 1 hits 429.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", strings.NewReader(`{}`))
	req.RemoteAddr = "172.16.0.1:443"
	req.Header.Set("Fly-Client-IP", "203.0.113.10")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 for client 1 after %d requests, got %d", publicRequestsPerMinutePerIP, w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header on 429 response")
	}

	// Client 2 behind the same Fly Proxy RemoteAddr is unaffected.
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", strings.NewReader(`{}`))
	req2.RemoteAddr = "172.16.0.1:443"
	req2.Header.Set("Fly-Client-IP", "203.0.113.20")
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)
	if w2.Code == http.StatusTooManyRequests {
		t.Fatal("client 2 behind same proxy RemoteAddr should not share rate limit bucket")
	}

	// 2. Without TrustedIPHeader, spoofed Fly-Client-IP / X-Forwarded-For are ignored.
	routerLocal, _, _ := setupTestServerWithOpts(t, RouterOpts{})
	for i := 0; i < publicRequestsPerMinutePerIP; i++ {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", strings.NewReader(`{}`))
		r.RemoteAddr = "198.51.100.5:5555"
		r.Header.Set("Fly-Client-IP", "10.0.0.1")
		r.Header.Set("X-Forwarded-For", "10.0.0.2")
		rec := httptest.NewRecorder()
		routerLocal.ServeHTTP(rec, r)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("local request %d unexpectedly rate limited", i+1)
		}
	}

	// Changing spoofed headers still hits 429 because RemoteAddr is the same.
	rSpoof := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", strings.NewReader(`{}`))
	rSpoof.RemoteAddr = "198.51.100.5:5555"
	rSpoof.Header.Set("Fly-Client-IP", "10.9.9.9")
	rSpoof.Header.Set("X-Forwarded-For", "10.8.8.8")
	recSpoof := httptest.NewRecorder()
	routerLocal.ServeHTTP(recSpoof, rSpoof)
	if recSpoof.Code != http.StatusTooManyRequests {
		t.Fatalf("expected spoofed headers to be ignored and hit 429, got %d", recSpoof.Code)
	}
}

func TestPairCodeBruteForceLimit(t *testing.T) {
	router, _, internalToken := setupTestServerWithOpts(t, RouterOpts{TrustedIPHeader: "Fly-Client-IP"})

	// Generate a valid pair code first for NAT-friendliness check.
	genBody, _ := json.Marshal(map[string]any{"telegram_id": 777001})
	genReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/pair/generate", bytes.NewReader(genBody))
	genReq.Header.Set("X-Internal-Token", internalToken)
	genW := httptest.NewRecorder()
	router.ServeHTTP(genW, genReq)
	if genW.Code != http.StatusOK {
		t.Fatalf("generate pair code failed: %d", genW.Code)
	}
	var genResp struct {
		PairCode string `json:"pair_code"`
	}
	_ = json.NewDecoder(genW.Body).Decode(&genResp)

	// Valid pairing does not count toward failures.
	validBody, _ := json.Marshal(map[string]any{"pair_code": genResp.PairCode})
	vReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/pair/verify", bytes.NewReader(validBody))
	vReq.Header.Set("Fly-Client-IP", "192.0.2.50")
	vW := httptest.NewRecorder()
	router.ServeHTTP(vW, vReq)
	if vW.Code != http.StatusOK {
		t.Fatalf("valid verify failed: %d", vW.Code)
	}

	// 5 invalid attempts spread across /auth/pair/verify, /schedule/sync, and /schedule/raw-sync -> 401.
	endpoints := []struct {
		path string
		body string
	}{
		{"/api/v1/auth/pair/verify", `{"pair_code":"000001"}`},
		{"/api/v1/auth/pair/verify", `{"pair_code":"000002"}`},
		{"/api/v1/schedule/sync", `{"pair_code":"000003","lessons":[]}`},
		{"/api/v1/schedule/raw-sync", `{"pair_code":"000004","events":[]}`},
		{"/api/v1/auth/pair/verify", `{"pair_code":"000005"}`},
	}
	for i, ep := range endpoints {
		req := httptest.NewRequest(http.MethodPost, ep.path, strings.NewReader(ep.body))
		req.Header.Set("Fly-Client-IP", "192.0.2.50")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("invalid attempt %d (%s): expected 401, got %d (%s)", i+1, ep.path, w.Code, w.Body.String())
		}
	}

	// 6th attempt from same IP hits 429 with ERR_RATE_LIMITED and Retry-After.
	blockedReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/pair/verify", strings.NewReader(`{"pair_code":"000006"}`))
	blockedReq.Header.Set("Fly-Client-IP", "192.0.2.50")
	blockedW := httptest.NewRecorder()
	router.ServeHTTP(blockedW, blockedReq)
	if blockedW.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 6th attempt, got %d (%s)", blockedW.Code, blockedW.Body.String())
	}
	if blockedW.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header on 429")
	}
	var apiErr model.APIError
	if err := json.NewDecoder(blockedW.Body).Decode(&apiErr); err != nil {
		t.Fatalf("decoding error envelope: %v", err)
	}
	if apiErr.ErrorCode != model.ErrRateLimited {
		t.Errorf("expected error_code %q, got %q", model.ErrRateLimited, apiErr.ErrorCode)
	}

	// Different IP is still allowed to attempt verification.
	otherReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/pair/verify", strings.NewReader(`{"pair_code":"000007"}`))
	otherReq.Header.Set("Fly-Client-IP", "192.0.2.99")
	otherW := httptest.NewRecorder()
	router.ServeHTTP(otherW, otherReq)
	if otherW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for different IP, got %d", otherW.Code)
	}
}

func TestPerUserSyncRateLimit(t *testing.T) {
	router, db, _ := setupTestServerWithOpts(t, RouterOpts{TrustedIPHeader: "Fly-Client-IP"})

	ctx := context.Background()
	u1, err := db.UpsertUser(ctx, 100001, nil, nil)
	if err != nil {
		t.Fatalf("upsert u1: %v", err)
	}
	if err := db.CreateUserToken(ctx, u1.ID, "tok-user-1"); err != nil {
		t.Fatalf("create token u1: %v", err)
	}

	u2, err := db.UpsertUser(ctx, 100002, nil, nil)
	if err != nil {
		t.Fatalf("upsert u2: %v", err)
	}
	if err := db.CreateUserToken(ctx, u2.ID, "tok-user-2"); err != nil {
		t.Fatalf("create token u2: %v", err)
	}

	makePayload := func(tok string) []byte {
		b, _ := json.Marshal(map[string]any{
			"auth_token": tok,
			"group_name": "ІП-21",
			"lessons": []map[string]any{
				{
					"date":       "2026-09-01",
					"start_time": "08:30:00",
					"end_time":   "10:05:00",
					"subject":    "Алгоритми",
					"tag":        "lec",
				},
			},
		})
		return b
	}

	// 10 syncs for user 1 succeed.
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", bytes.NewReader(makePayload("tok-user-1")))
		req.Header.Set("Fly-Client-IP", "203.0.113.55")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("user1 sync %d failed: %d (%s)", i+1, w.Code, w.Body.String())
		}
	}

	// 11th sync for user 1 returns 429 ERR_RATE_LIMITED.
	req11 := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", bytes.NewReader(makePayload("tok-user-1")))
	req11.Header.Set("Fly-Client-IP", "203.0.113.55")
	w11 := httptest.NewRecorder()
	router.ServeHTTP(w11, req11)
	if w11.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 11th sync for user1, got %d (%s)", w11.Code, w11.Body.String())
	}
	if w11.Header().Get("Retry-After") == "" {
		t.Error("expected Retry-After header on 429")
	}
	var apiErr model.APIError
	_ = json.NewDecoder(w11.Body).Decode(&apiErr)
	if apiErr.ErrorCode != model.ErrRateLimited {
		t.Errorf("expected error_code %q, got %q", model.ErrRateLimited, apiErr.ErrorCode)
	}

	// User 2 on the exact same IP still succeeds.
	reqU2 := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", bytes.NewReader(makePayload("tok-user-2")))
	reqU2.Header.Set("Fly-Client-IP", "203.0.113.55")
	wU2 := httptest.NewRecorder()
	router.ServeHTTP(wU2, reqU2)
	if wU2.Code != http.StatusOK {
		t.Fatalf("expected user2 on same IP to succeed, got %d (%s)", wU2.Code, wU2.Body.String())
	}
}

func TestSyncBodySizeLimit(t *testing.T) {
	router, _, _ := setupTestServerWithOpts(t, RouterOpts{})

	oversized := `{"pad":"` + strings.Repeat("a", int(maxSyncBodyBytes)+1024) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/schedule/sync", strings.NewReader(oversized))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized sync body, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestInternalRoutesExemptFromIPRateLimit(t *testing.T) {
	router, _, internalToken := setupTestServerWithOpts(t, RouterOpts{})

	for i := 0; i < publicRequestsPerMinutePerIP+15; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/groups", nil)
		req.RemoteAddr = "192.0.2.77:12345"
		req.Header.Set("X-Internal-Token", internalToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("internal route request %d failed with %d (%s)", i+1, w.Code, w.Body.String())
		}
	}
}
