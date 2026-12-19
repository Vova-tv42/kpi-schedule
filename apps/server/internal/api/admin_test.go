package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"kpi-schedule-bot/server/internal/campus"
	"kpi-schedule-bot/server/internal/storage"
	"kpi-schedule-bot/server/internal/telemetry"
)

func setupTestRouter(t *testing.T, adminSecret string) (http.Handler, *storage.DB) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "admin_api_test.db")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("opening db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	_, err = db.SQL.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			telegram_id INTEGER NOT NULL,
			group_name TEXT,
			created_at TIMESTAMP NOT NULL
		);
		INSERT INTO users (id, telegram_id, group_name, created_at) VALUES 
		('u1', 111, 'IA-01', datetime('now'));
	`)
	if err != nil {
		t.Fatalf("seeding db: %v", err)
	}

	campusClient := campus.NewClient(db)
	svc := NewService(db, campusClient)
	router := NewRouterWithOpts(svc, "internal-token", RouterOpts{
		AdminSecret: adminSecret,
	})

	return router, db
}

func TestAdminAuth(t *testing.T) {
	router, _ := setupTestRouter(t, "super-secret")

	// 1. Missing secret
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tables", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for missing header, got %d", rec.Code)
	}

	// 2. Wrong secret
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/tables", nil)
	req.Header.Set("X-Admin-Secret", "wrong-secret")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for wrong header, got %d", rec.Code)
	}

	// 3. Valid secret
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/tables", nil)
	req.Header.Set("X-Admin-Secret", "super-secret")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 with valid secret, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAdminGetTablesAndRows(t *testing.T) {
	router, _ := setupTestRouter(t, "super-secret")

	// 1. Get tables
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/tables", nil)
	req.Header.Set("X-Admin-Secret", "super-secret")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var tablesResp struct {
		Tables []storage.TableInfo `json:"tables"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tablesResp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if len(tablesResp.Tables) != 1 || tablesResp.Tables[0].Name != "users" {
		t.Errorf("unexpected tables: %+v", tablesResp)
	}

	// 2. Get rows
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/tables/users", nil)
	req.Header.Set("X-Admin-Secret", "super-secret")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for table rows, got %d: %s", rec.Code, rec.Body.String())
	}

	var rowsResp storage.TableData
	if err := json.Unmarshal(rec.Body.Bytes(), &rowsResp); err != nil {
		t.Fatalf("decoding rows response: %v", err)
	}
	if rowsResp.Total != 1 || len(rowsResp.Rows) != 1 {
		t.Errorf("unexpected rows data: %+v", rowsResp)
	}
}

func TestAdminRolePermissions(t *testing.T) {
	router, _ := setupTestRouter(t, "super-secret")

	// 1. Read-only user attempts to update row -> 403 Forbidden
	updatePayload := []byte(`{"primary_key_column":"id","primary_key_value":"u1","updates":{"group_name":"IA-02"}}`)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/tables/users/row", bytes.NewReader(updatePayload))
	req.Header.Set("X-Admin-Secret", "super-secret")
	req.Header.Set("X-Admin-Role", "read-only")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 for read-only row update, got %d", rec.Code)
	}

	// 2. Read-only user attempts custom query -> 403 Forbidden
	queryPayload := []byte(`{"query":"SELECT * FROM users"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/query", bytes.NewReader(queryPayload))
	req.Header.Set("X-Admin-Secret", "super-secret")
	req.Header.Set("X-Admin-Role", "read-only")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 for read-only custom query, got %d", rec.Code)
	}

	// 3. Read-write user updates row -> 200 OK
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/tables/users/row", bytes.NewReader(updatePayload))
	req.Header.Set("X-Admin-Secret", "super-secret")
	req.Header.Set("X-Admin-Role", "read-write")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for read-write row update, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Read-write user executes query -> 200 OK
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/query", bytes.NewReader(queryPayload))
	req.Header.Set("X-Admin-Secret", "super-secret")
	req.Header.Set("X-Admin-Role", "read-write")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for read-write query, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAdminTelemetry(t *testing.T) {
	var mu sync.Mutex
	var reportedActions []telemetry.IngestPayload
	received := make(chan struct{}, 10)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var p telemetry.IngestPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		reportedActions = append(reportedActions, p)
		w.WriteHeader(http.StatusOK)
		received <- struct{}{}
	}))
	defer ts.Close()

	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "admin_telemetry_test.db")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("opening db: %v", err)
	}
	defer db.Close()

	_, err = db.SQL.Exec(`
		CREATE TABLE items (id TEXT PRIMARY KEY, val TEXT);
		INSERT INTO items (id, val) VALUES ('1', 'old');
	`)
	if err != nil {
		t.Fatalf("seeding db: %v", err)
	}

	campusClient := campus.NewClient(db)
	svc := NewService(db, campusClient)
	telemetryClient := telemetry.NewClient(ts.URL, "test-key")
	router := NewRouterWithOpts(svc, "token", RouterOpts{
		AdminSecret: "admin-sec",
		Telemetry:   telemetryClient,
	})

	// 1. Trigger putAdminTableRow
	updatePayload := []byte(`{"primary_key_column":"id","primary_key_value":"1","updates":{"val":"new"}}`)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/tables/items/row", bytes.NewReader(updatePayload))
	req.Header.Set("X-Admin-Secret", "admin-sec")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for row update telemetry")
	}

	// 2. Trigger postAdminQuery
	queryPayload := []byte(`{"query":"SELECT * FROM items"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/query", bytes.NewReader(queryPayload))
	req.Header.Set("X-Admin-Secret", "admin-sec")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for query telemetry")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(reportedActions) != 2 {
		t.Fatalf("expected 2 telemetry reports, got %d", len(reportedActions))
	}
	if reportedActions[0].ActionType != "admin_action" || reportedActions[0].ActionName != "update_row:items" {
		t.Errorf("unexpected action 0: %+v", reportedActions[0])
	}
	if reportedActions[1].ActionType != "admin_action" || reportedActions[1].ActionName != "custom_query" {
		t.Errorf("unexpected action 1: %+v", reportedActions[1])
	}
}

func TestAdminStatsEndpoint(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "admin_stats_test.db")

	if err := storage.Migrate(dbPath); err != nil {
		t.Fatalf("migrating db: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("opening db: %v", err)
	}
	defer db.Close()

	u1, err := db.UpsertUser(ctx, 1001, nil, nil)
	if err != nil {
		t.Fatalf("upsert u1: %v", err)
	}
	u2, err := db.UpsertUser(ctx, 1002, nil, nil)
	if err != nil {
		t.Fatalf("upsert u2: %v", err)
	}

	_, err = db.SQL.ExecContext(ctx, `
		INSERT INTO user_schedule_state (user_id, refreshed_at, lesson_count, enrichment_status)
		VALUES (?, datetime('now'), 5, 'full'), (?, datetime('now'), 0, 'none')
	`, u1.ID, u2.ID)
	if err != nil {
		t.Fatalf("seeding schedule state: %v", err)
	}

	chat1 := int64(-100111222)
	chat2 := int64(-100333444)
	chat3 := int64(-100555666)
	if _, err := db.CreateBotGroup(ctx, 9991, 1, "ІП-21", "ФІОТ", &chat1, "Secret Chat Alpha"); err != nil {
		t.Fatalf("create group 1: %v", err)
	}
	if _, err := db.CreateBotGroup(ctx, 9992, 1, "ІП-21", "ФІОТ", &chat2, "Secret Chat Beta"); err != nil {
		t.Fatalf("create group 2: %v", err)
	}
	if _, err := db.CreateBotGroup(ctx, 9993, 2, "КВ-32", "ФПМ", &chat3, "Secret Chat Gamma"); err != nil {
		t.Fatalf("create group 3: %v", err)
	}
	// Unbound group config (should count toward configured_groups, not connected_tg_groups)
	if _, err := db.CreateBotGroup(ctx, 9994, 3, "ІА-01", "ФІОТ", nil, ""); err != nil {
		t.Fatalf("create unbound group: %v", err)
	}

	campusClient := campus.NewClient(db)
	svc := NewService(db, campusClient)
	router := NewRouterWithOpts(svc, "token", RouterOpts{
		AdminSecret: "admin-sec",
	})

	// Unauthorized
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/stats", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without secret, got %d", rec.Code)
	}

	// Read-only admin should be allowed
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/stats", nil)
	req.Header.Set("X-Admin-Secret", "admin-sec")
	req.Header.Set("X-Admin-Role", "read-only")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rawBody := rec.Body.String()
	for _, forbidden := range []string{"Secret Chat", "-100111222", "9991", "1001"} {
		if strings.Contains(rawBody, forbidden) {
			t.Errorf("stats response leaked private value %q: %s", forbidden, rawBody)
		}
	}

	var stats storage.BotStats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decoding stats: %v", err)
	}
	if stats.RegisteredUsers != 2 {
		t.Errorf("expected registered_users=2, got %d", stats.RegisteredUsers)
	}
	if stats.SyncedUsers != 1 {
		t.Errorf("expected synced_users=1, got %d", stats.SyncedUsers)
	}
	if stats.ConnectedGroups != 3 {
		t.Errorf("expected connected_tg_groups=3, got %d", stats.ConnectedGroups)
	}
	if stats.ConfiguredGroups != 4 {
		t.Errorf("expected configured_groups=4, got %d", stats.ConfiguredGroups)
	}
	if len(stats.AcademicGroups) != 2 {
		t.Fatalf("expected 2 aggregated academic groups, got %+v", stats.AcademicGroups)
	}
	if stats.AcademicGroups[0].AcademicGroupName != "ІП-21" || stats.AcademicGroups[0].ChatCount != 2 {
		t.Errorf("unexpected first academic group: %+v", stats.AcademicGroups[0])
	}
	if stats.AcademicGroups[1].AcademicGroupName != "КВ-32" || stats.AcademicGroups[1].ChatCount != 1 {
		t.Errorf("unexpected second academic group: %+v", stats.AcademicGroups[1])
	}
}
