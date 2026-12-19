package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/google/uuid"

	"kpi-schedule-bot/server/internal/alerts"
	"kpi-schedule-bot/server/internal/api"
	"kpi-schedule-bot/server/internal/model"
	"kpi-schedule-bot/server/internal/storage"
	"kpi-schedule-bot/server/internal/telemetry"
)

func TestCronHandler(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test_cron.db")
	if err := storage.Migrate(dbPath); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	d := alerts.NewDispatcher(db, nil, nil)
	cronSecret := "test-secret-123"
	handler := api.NewCronHandler(d, cronSecret)

	router := api.NewRouterWithOpts(nil, "internal-tok", api.RouterOpts{
		CronHandler: handler,
	})

	// 1. Unauthorized request (no token)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cron/lesson-alerts", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}

	// 2. Unauthorized request (wrong token)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cron/lesson-alerts", nil)
	req.Header.Set("Authorization", "Bearer wrong-secret")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}

	// 3. Authorized request via Authorization header
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cron/lesson-alerts", nil)
	req.Header.Set("Authorization", "Bearer test-secret-123")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d (body: %s)", rec.Code, rec.Body.String())
	}

	// 4. Authorized request via GET with ?secret= query param
	req = httptest.NewRequest(http.MethodGet, "/api/v1/cron/lesson-alerts?secret=test-secret-123", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK, got %d (body: %s)", rec.Code, rec.Body.String())
	}
}

type stubAlertSender struct{}

func (stubAlertSender) SendMessage(chatID int64, text string, opts *gotgbot.SendMessageOpts) (*gotgbot.Message, error) {
	return &gotgbot.Message{MessageId: 42}, nil
}

func (stubAlertSender) DeleteMessage(chatID int64, messageID int64, opts *gotgbot.DeleteMessageOpts) (bool, error) {
	return true, nil
}

func TestCronHandlerAlertActorTelemetry(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test_cron_telemetry.db")
	if err := storage.Migrate(dbPath); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	const userTelegramID int64 = 777888999
	user, err := db.UpsertUser(ctx, userTelegramID, nil, nil)
	if err != nil {
		t.Fatalf("upsert user: %v", err)
	}

	loc, _ := time.LoadLocation("Europe/Kyiv")
	if loc == nil {
		loc = time.FixedZone("EEST", 3*3600)
	}
	nowKyiv := time.Now().In(loc)
	lessonStart := nowKyiv.Add(10 * time.Minute)
	lessonDate := time.Date(nowKyiv.Year(), nowKyiv.Month(), nowKyiv.Day(), 0, 0, 0, 0, time.UTC)

	isoDay := int(nowKyiv.Weekday())
	if isoDay == 0 {
		isoDay = 7
	}
	if err := db.ReplaceLessons(ctx, user.ID, []model.Lesson{
		{
			ID:          uuid.New(),
			UserID:      user.ID,
			Date:        lessonDate,
			Week:        1,
			Day:         isoDay,
			StartTime:   lessonStart.Format("15:04:00"),
			EndTime:     lessonStart.Add(95 * time.Minute).Format("15:04:00"),
			Subject:     "Алгоритми",
			SubjectNorm: "алгоритми",
			Tag:         "lec",
			IsRecurring: true,
		},
	}, model.EnrichmentFull, nil); err != nil {
		t.Fatalf("replace lessons: %v", err)
	}

	var mu sync.Mutex
	var events []telemetry.IngestPayload
	done := make(chan struct{}, 2)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p telemetry.IngestPayload
		_ = json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		events = append(events, p)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		done <- struct{}{}
	}))
	defer ts.Close()

	tc := telemetry.NewClient(ts.URL, "ingest-secret")
	expectedHash := tc.HashActor(userTelegramID)

	d := alerts.NewDispatcher(db, nil, stubAlertSender{})
	handler := api.NewCronHandler(d, "cron-secret")
	handler.SetTelemetry(tc)

	router := api.NewRouterWithOpts(nil, "internal-tok", api.RouterOpts{
		CronHandler: handler,
	})

	// Skip the test if running near midnight where +10m wraps to the next day.
	if lessonStart.Day() != nowKyiv.Day() {
		t.Skip("too close to midnight in Europe/Kyiv")
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/cron/lesson-alerts", nil)
	req.Header.Set("Authorization", "Bearer cron-secret")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for event %d", i+1)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 {
		t.Fatalf("expected 2 telemetry events, got %d", len(events))
	}
	if events[0].ActionName != "lesson_alerts" {
		t.Errorf("expected summary event first, got %+v", events[0])
	}
	if events[1].ActionType != "cron_alert" || events[1].ActionName != "lesson_alert_delivery" {
		t.Errorf("unexpected delivery event: %+v", events[1])
	}
	if events[1].ActorHash != expectedHash {
		t.Errorf("expected actor_hash %q, got %q", expectedHash, events[1].ActorHash)
	}
}
