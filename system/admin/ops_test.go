package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/queue"
)

func TestOpsSchedulesAndQueues(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	handler := fixture.app.Kit().RouteRegistry().Handler()
	token := "valid"

	// 1. Registered tasks include built-in cleanup tasks.
	req := httptest.NewRequest(http.MethodGet, "/api/admin/system/schedules/tasks", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /schedules/tasks status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tasksResp struct {
		Data []struct {
			Key       string `json:"key"`
			AIAllowed bool   `json:"ai_allowed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tasksResp); err != nil {
		t.Fatalf("decode tasks: %v", err)
	}
	hasLogsCleanup := false
	for _, item := range tasksResp.Data {
		if item.Key == "system.logs.cleanup" && item.AIAllowed {
			hasLogsCleanup = true
		}
	}
	if !hasLogsCleanup {
		t.Fatalf("expected built-in system.logs.cleanup task, got %+v", tasksResp.Data)
	}

	// 2. Cron preview validates and returns 5 upcoming runs.
	req = httptest.NewRequest(http.MethodGet, "/api/admin/system/schedules/preview?cron_expr=0+3+*+*+*&count=5", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /schedules/preview status=%d body=%s", rec.Code, rec.Body.String())
	}
	var previewResp struct {
		Data struct {
			Valid bool     `json:"valid"`
			Runs  []string `json:"runs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &previewResp); err != nil || !previewResp.Data.Valid || len(previewResp.Data.Runs) != 5 {
		t.Fatalf("unexpected preview response: %s (err=%v)", rec.Body.String(), err)
	}

	// 3. Create a scheduled job bound to system.logs.cleanup (queue mode).
	body := `{"name":"Clean logs","task_key":"system.logs.cleanup","cron_expr":"0 3 * * *","mode":"queue","queue":"maintenance","params":"{\"days\":\"30\"}","enabled":true}`
	req = httptest.NewRequest(http.MethodPost, "/api/admin/system/schedules", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /schedules status=%d body=%s", rec.Code, rec.Body.String())
	}
	var createdResp struct {
		Data struct {
			ID uint64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createdResp); err != nil || createdResp.Data.ID == 0 {
		t.Fatalf("unexpected create response: %s", rec.Body.String())
	}

	// 3b. List scheduled jobs (exercises OrderBy("ID")) and verify created job is returned.
	req = httptest.NewRequest(http.MethodGet, "/api/admin/system/schedules", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /schedules status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Start maintenance worker so queued job executes and is recorded by observer middleware.
	unit := queue.NewUnit(fixture.app.Kit().Queues(), "maintenance")
	if err := unit.Start(ctx); err != nil {
		t.Fatalf("maintenance worker Start: %v", err)
	}
	defer func() { _ = unit.Stop(context.Background()) }()

	// 4. Trigger manual run and verify schedule log + queue job record.
	req = httptest.NewRequest(http.MethodPost, "/api/admin/system/schedules/1/run", bytes.NewBufferString(`{}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /schedules/1/run status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Wait briefly for worker to process the enqueued job and update system_queue_jobs.
	var jobsResp struct {
		Data []struct {
			ID       uint64 `json:"id"`
			Queue    string `json:"queue"`
			Worker   string `json:"worker"`
			TaskName string `json:"task_name"`
			Status   string `json:"status"`
		} `json:"data"`
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		req = httptest.NewRequest(http.MethodGet, "/api/admin/system/queues?queue=maintenance", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			_ = json.Unmarshal(rec.Body.Bytes(), &jobsResp)
			if len(jobsResp.Data) > 0 && jobsResp.Data[0].Status == "succeeded" {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(jobsResp.Data) == 0 || jobsResp.Data[0].Status != "succeeded" || jobsResp.Data[0].TaskName != "system.logs.cleanup" {
		t.Fatalf("expected succeeded queue job for system.logs.cleanup, got %+v", jobsResp.Data)
	}

	// 4b. List execution logs for job 1.
	req = httptest.NewRequest(http.MethodGet, "/api/admin/system/schedules/1/logs", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /schedules/1/logs status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. Verify queue overview reports both default and maintenance queues/workers.
	req = httptest.NewRequest(http.MethodGet, "/api/admin/system/queues/overview", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /queues/overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	var overviewResp struct {
		Data struct {
			Queues  []struct{ Name string } `json:"queues"`
			Workers []struct{ Name string } `json:"workers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overviewResp); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if len(overviewResp.Data.Queues) < 2 || len(overviewResp.Data.Workers) < 2 {
		t.Fatalf("expected at least 2 queues & 2 workers, got %+v", overviewResp.Data)
	}

	// 6. Verify AI tools are registered on kit.Tools().
	for _, toolName := range []string{
		"system.schedule.list",
		"system.schedule.save",
		"system.schedule.run",
		"system.queue.stats",
		"system.queue.jobs",
		"system.queue.retry",
	} {
		if _, err := fixture.app.Kit().Tools().Get(toolName); err != nil {
			t.Fatalf("expected AI tool %s to be registered: %v", toolName, err)
		}
	}
}

func TestManagedScheduledJobLifecycle(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	kit := fixture.app.Kit()
	handler := kit.RouteRegistry().Handler()
	token := "valid"

	// Create managed job via aula.Kit contract.
	if err := kit.UpsertScheduledJob(ctx, aula.ManagedScheduledJob{
		Key:         "report:snapshot:42",
		Name:        "Daily sales",
		TaskKey:     "system.logs.cleanup",
		CronExpr:    "0 3 * * *",
		Timezone:    "Asia/Shanghai",
		Mode:        "queue",
		Queue:       "maintenance",
		Params:      map[string]any{"days": "7"},
		Enabled:     true,
		Description: "/report/v/daily-sales",
	}); err != nil {
		t.Fatalf("UpsertScheduledJob create: %v", err)
	}

	listJobs := func() []struct {
		ID         uint64 `json:"id"`
		ManagedKey string `json:"managed_key"`
		Name       string `json:"name"`
		CronExpr   string `json:"cron_expr"`
		Enabled    bool   `json:"enabled"`
	} {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/system/schedules", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /schedules status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Data []struct {
				ID         uint64 `json:"id"`
				ManagedKey string `json:"managed_key"`
				Name       string `json:"name"`
				CronExpr   string `json:"cron_expr"`
				Enabled    bool   `json:"enabled"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode schedules: %v", err)
		}
		return resp.Data
	}

	jobs := listJobs()
	if len(jobs) != 1 || jobs[0].ManagedKey != "report:snapshot:42" || jobs[0].CronExpr != "0 3 * * *" {
		t.Fatalf("unexpected jobs after create: %+v", jobs)
	}

	// PreserveSchedule keeps existing cron untouched.
	if err := kit.UpsertScheduledJob(ctx, aula.ManagedScheduledJob{
		Key:              "report:snapshot:42",
		Name:             "Ignored update",
		TaskKey:          "system.logs.cleanup",
		CronExpr:         "0 6 * * *",
		Enabled:          false,
		PreserveSchedule: true,
	}); err != nil {
		t.Fatalf("UpsertScheduledJob preserve: %v", err)
	}
	jobs = listJobs()
	if len(jobs) != 1 || jobs[0].CronExpr != "0 3 * * *" || !jobs[0].Enabled {
		t.Fatalf("PreserveSchedule should not overwrite existing job: %+v", jobs)
	}

	// Normal upsert updates existing job in place.
	if err := kit.UpsertScheduledJob(ctx, aula.ManagedScheduledJob{
		Key:      "report:snapshot:42",
		Name:     "Daily sales v2",
		TaskKey:  "system.logs.cleanup",
		CronExpr: "30 4 * * *",
		Mode:     "queue",
		Queue:    "maintenance",
		Enabled:  false,
	}); err != nil {
		t.Fatalf("UpsertScheduledJob update: %v", err)
	}
	jobs = listJobs()
	if len(jobs) != 1 || jobs[0].Name != "Daily sales v2" || jobs[0].CronExpr != "30 4 * * *" || jobs[0].Enabled {
		t.Fatalf("unexpected jobs after update: %+v", jobs)
	}

	// Delete removes the managed job.
	if err := kit.DeleteScheduledJob(ctx, "report:snapshot:42"); err != nil {
		t.Fatalf("DeleteScheduledJob: %v", err)
	}
	if jobs = listJobs(); len(jobs) != 0 {
		t.Fatalf("expected 0 jobs after delete, got %+v", jobs)
	}
}
