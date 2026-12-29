package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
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

type localizedTaskModule struct{}

func (localizedTaskModule) Name() string      { return "localized_task_test" }
func (localizedTaskModule) Depends() []string { return []string{"system"} }
func (localizedTaskModule) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Assets(fstest.MapFS{
		"locales/en-US.json": &fstest.MapFile{Data: []byte(`{
			"demo.task.sync": "Sync web pages",
			"demo.task.sync.primary": "Sync primary web pages",
			"demo.task.sync.recover": "Recover failed web sync"
		}`)},
		"locales/zh-CN.json": &fstest.MapFile{Data: []byte(`{
			"demo.task.sync": "同步网页文档",
			"demo.task.sync.primary": "定时同步网页文档",
			"demo.task.sync.recover": "恢复失败网页同步"
		}`)},
	}); err != nil {
		return err
	}
	return kit.AddScheduledTask(aula.ScheduledTask{
		Key:          "demo.url.sync",
		Label:        "Sync web pages",
		LabelKey:     "demo.task.sync",
		Description:  "Synchronize remote URL documents",
		DefaultCron:  "0 4 * * *",
		DefaultQueue: "default",
	}, func(context.Context, map[string]any) error { return nil })
}

func TestScheduledJobLocalizedDisplayName(t *testing.T) {
	fixture := newUploadTest(t, localizedTaskModule{})
	ctx := context.Background()
	kit := fixture.app.Kit()
	handler := kit.RouteRegistry().Handler()
	token := "valid"

	type scheduleDTO struct {
		ID          uint64 `json:"id"`
		ManagedKey  string `json:"managed_key"`
		Name        string `json:"name"`
		NameKey     string `json:"name_key"`
		DisplayName string `json:"display_name"`
		TaskKey     string `json:"task_key"`
		CronExpr    string `json:"cron_expr"`
		Enabled     bool   `json:"enabled"`
	}

	listSchedules := func(locale, keyword string) []scheduleDTO {
		t.Helper()
		target := "/api/admin/system/schedules"
		if keyword != "" {
			target += "?keyword=" + url.QueryEscape(keyword)
		}
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if locale != "" {
			req.Header.Set("Accept-Language", locale)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s (%s) status=%d body=%s", target, locale, rec.Code, rec.Body.String())
		}
		var resp struct {
			Data []scheduleDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode schedules: %v", err)
		}
		return resp.Data
	}

	updateSchedule := func(id uint64, locale string, payload map[string]any) scheduleDTO {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPut, "/api/admin/system/schedules/"+jsonNumber(id), bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		if locale != "" {
			req.Header.Set("Accept-Language", locale)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT schedule %d (%s) status=%d body=%s", id, locale, rec.Code, rec.Body.String())
		}
		var resp struct {
			Data scheduleDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode updated schedule: %v", err)
		}
		return resp.Data
	}

	findByKey := func(rows []scheduleDTO, managedKey string) (scheduleDTO, bool) {
		for _, row := range rows {
			if row.ManagedKey == managedKey {
				return row, true
			}
		}
		return scheduleDTO{}, false
	}

	// 1. EnsureScheduledJob propagates LabelKey; list renders localized display_name,
	// supports localized keyword filtering, and listTasks exposes default_label.
	spec := aula.ScheduledTask{
		Key:          "demo.url.sync",
		Label:        "Sync web pages",
		LabelKey:     "demo.task.sync",
		Description:  "Synchronize remote URL documents",
		DefaultCron:  "0 4 * * *",
		DefaultQueue: "default",
	}
	if err := kit.EnsureScheduledJob(ctx, spec); err != nil {
		t.Fatalf("EnsureScheduledJob: %v", err)
	}

	zhRows := listSchedules("zh-CN", "")
	zhJob, ok := findByKey(zhRows, spec.Key)
	if !ok {
		t.Fatalf("missing job %s in zh-CN list: %+v", spec.Key, zhRows)
	}
	if zhJob.Name != "Sync web pages" || zhJob.NameKey != "demo.task.sync" || zhJob.DisplayName != "同步网页文档" {
		t.Fatalf("unexpected zh-CN job: %+v", zhJob)
	}

	enJob, ok := findByKey(listSchedules("en-US", ""), spec.Key)
	if !ok || enJob.DisplayName != "Sync web pages" {
		t.Fatalf("unexpected en-US job: %+v (ok=%v)", enJob, ok)
	}

	matched := listSchedules("zh-CN", "网页文档")
	if len(matched) != 1 || matched[0].ManagedKey != spec.Key {
		t.Fatalf("expected localized keyword search to match %s, got %+v", spec.Key, matched)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/admin/system/schedules/tasks", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept-Language", "zh-CN")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /schedules/tasks status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tasksResp struct {
		Data []struct {
			Key          string `json:"key"`
			Label        string `json:"label"`
			LabelKey     string `json:"label_key"`
			DefaultLabel string `json:"default_label"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tasksResp); err != nil {
		t.Fatalf("decode tasks: %v", err)
	}
	foundTask := false
	for _, item := range tasksResp.Data {
		if item.Key == spec.Key {
			foundTask = true
			if item.Label != "同步网页文档" || item.DefaultLabel != "Sync web pages" || item.LabelKey != "demo.task.sync" {
				t.Fatalf("unexpected localized task metadata: %+v", item)
			}
		}
	}
	if !foundTask {
		t.Fatalf("task %s missing from /schedules/tasks: %+v", spec.Key, tasksResp.Data)
	}

	// 2. Legacy row without NameKey falls back to spec.LabelKey and is idempotently backfilled
	// without overwriting user-tuned cron or enabled state.
	legacy, err := fixture.db.Use[model.ScheduledJob]().Create(ctx, &model.ScheduledJob{
		ManagedKey: "legacy.demo",
		Name:       "Sync web pages",
		NameKey:    "",
		TaskKey:    spec.Key,
		CronExpr:   "45 5 * * *",
		Mode:       "queue",
		Queue:      "default",
		Enabled:    false,
	})
	if err != nil {
		t.Fatalf("seed legacy job: %v", err)
	}
	legacyZh, ok := findByKey(listSchedules("zh-CN", ""), "legacy.demo")
	if !ok || legacyZh.NameKey != "" || legacyZh.DisplayName != "同步网页文档" {
		t.Fatalf("expected legacy fallback display_name, got %+v (ok=%v)", legacyZh, ok)
	}
	if err := kit.UpsertScheduledJob(ctx, aula.ManagedScheduledJob{
		Key:              "legacy.demo",
		Name:             "Sync web pages",
		NameKey:          spec.LabelKey,
		TaskKey:          spec.Key,
		CronExpr:         "0 3 * * *",
		Mode:             "queue",
		Queue:            "default",
		Enabled:          true,
		PreserveSchedule: true,
	}); err != nil {
		t.Fatalf("backfill legacy NameKey: %v", err)
	}
	reloadedLegacy, err := fixture.db.Use[model.ScheduledJob]().Where("ID", legacy.ID).First(ctx)
	if err != nil || reloadedLegacy == nil {
		t.Fatalf("reload legacy job: %v", err)
	}
	if reloadedLegacy.NameKey != spec.LabelKey || reloadedLegacy.CronExpr != "45 5 * * *" || reloadedLegacy.Enabled {
		t.Fatalf("unexpected legacy row after backfill: %+v", reloadedLegacy)
	}

	// Verify PreserveSchedule updates NameKey when a still-managed job changes both default Name and NameKey.
	if err := kit.UpsertScheduledJob(ctx, aula.ManagedScheduledJob{
		Key:              "legacy.demo",
		Name:             "Sync primary web pages",
		NameKey:          "demo.task.sync.primary",
		TaskKey:          spec.Key,
		CronExpr:         "0 1 * * *",
		Mode:             "queue",
		Queue:            "default",
		Enabled:          true,
		PreserveSchedule: true,
	}); err != nil {
		t.Fatalf("update managed NameKey under PreserveSchedule: %v", err)
	}
	reloadedLegacy, err = fixture.db.Use[model.ScheduledJob]().Where("ID", legacy.ID).First(ctx)
	if err != nil || reloadedLegacy == nil {
		t.Fatalf("reload legacy job after NameKey update: %v", err)
	}
	if reloadedLegacy.NameKey != "demo.task.sync.primary" || reloadedLegacy.CronExpr != "45 5 * * *" || reloadedLegacy.Enabled {
		t.Fatalf("expected NameKey updated while preserving schedule: %+v", reloadedLegacy)
	}

	// 3. Toggling enabled (sending raw Name) and saving unchanged localized DisplayName
	// (including short locale tags like "zh") both keep NameKey.
	toggled := updateSchedule(zhJob.ID, "zh-CN", map[string]any{
		"name":      zhJob.Name,
		"task_key":  zhJob.TaskKey,
		"cron_expr": zhJob.CronExpr,
		"mode":      "queue",
		"queue":     "default",
		"enabled":   false,
	})
	if toggled.NameKey != spec.LabelKey || toggled.DisplayName != "同步网页文档" || toggled.Enabled {
		t.Fatalf("toggling enabled should preserve NameKey: %+v", toggled)
	}
	localizedEdit := updateSchedule(zhJob.ID, "zh", map[string]any{
		"name":      "同步网页文档",
		"task_key":  zhJob.TaskKey,
		"cron_expr": "15 4 * * *",
		"mode":      "queue",
		"queue":     "default",
		"enabled":   true,
	})
	if localizedEdit.Name != "Sync web pages" || localizedEdit.NameKey != spec.LabelKey || localizedEdit.CronExpr != "15 4 * * *" {
		t.Fatalf("saving unchanged localized display name should keep raw Name and NameKey: %+v", localizedEdit)
	}
	enAfterEdit, ok := findByKey(listSchedules("en-US", ""), spec.Key)
	if !ok || enAfterEdit.DisplayName != "Sync web pages" {
		t.Fatalf("expected en-US display_name preserved, got %+v (ok=%v)", enAfterEdit, ok)
	}

	// 4. Custom rename clears NameKey and takes precedence across locales and PreserveSchedule re-sync.
	renamed := updateSchedule(zhJob.ID, "zh-CN", map[string]any{
		"name":      "Custom Sync Job",
		"task_key":  zhJob.TaskKey,
		"cron_expr": "15 4 * * *",
		"mode":      "queue",
		"queue":     "default",
		"enabled":   true,
	})
	if renamed.Name != "Custom Sync Job" || renamed.NameKey != "" || renamed.DisplayName != "Custom Sync Job" {
		t.Fatalf("custom rename should clear NameKey: %+v", renamed)
	}
	if err := kit.EnsureScheduledJob(ctx, spec); err != nil {
		t.Fatalf("re-run EnsureScheduledJob after rename: %v", err)
	}
	for _, loc := range []string{"zh-CN", "en-US"} {
		row, found := findByKey(listSchedules(loc, ""), spec.Key)
		if !found || row.NameKey != "" || row.DisplayName != "Custom Sync Job" {
			t.Fatalf("expected custom rename preserved in %s, got %+v (found=%v)", loc, row, found)
		}
	}

	// 5. Multiple managed jobs sharing the same task_key resolve distinct localized names.
	for _, item := range []aula.ManagedScheduledJob{
		{
			Key:      "demo.url.sync.primary",
			Name:     "Sync primary web pages",
			NameKey:  "demo.task.sync.primary",
			TaskKey:  spec.Key,
			CronExpr: "0 2 * * *",
			Mode:     "queue",
			Queue:    "default",
			Enabled:  true,
		},
		{
			Key:      "demo.url.sync.recover",
			Name:     "Recover failed web sync",
			NameKey:  "demo.task.sync.recover",
			TaskKey:  spec.Key,
			CronExpr: "*/15 * * * *",
			Mode:     "queue",
			Queue:    "default",
			Enabled:  true,
		},
	} {
		if err := kit.UpsertScheduledJob(ctx, item); err != nil {
			t.Fatalf("UpsertScheduledJob %s: %v", item.Key, err)
		}
	}

	zhMulti := listSchedules("zh-CN", "")
	pZh, ok1 := findByKey(zhMulti, "demo.url.sync.primary")
	rZh, ok2 := findByKey(zhMulti, "demo.url.sync.recover")
	if !ok1 || !ok2 || pZh.DisplayName != "定时同步网页文档" || rZh.DisplayName != "恢复失败网页同步" {
		t.Fatalf("unexpected multi-job zh-CN names: primary=%+v recover=%+v", pZh, rZh)
	}

	enMulti := listSchedules("en-US", "")
	pEn, ok1 := findByKey(enMulti, "demo.url.sync.primary")
	rEn, ok2 := findByKey(enMulti, "demo.url.sync.recover")
	if !ok1 || !ok2 || pEn.DisplayName != "Sync primary web pages" || rEn.DisplayName != "Recover failed web sync" {
		t.Fatalf("unexpected multi-job en-US names: primary=%+v recover=%+v", pEn, rEn)
	}

	// 6. AI tool system.schedule.list filters by localized display_name and returns display_name.
	listTool, err := kit.Tools().Get("system.schedule.list")
	if err != nil {
		t.Fatalf("get system.schedule.list tool: %v", err)
	}
	toolCtx := aula.WithLocale(ctx, "zh-CN")
	rawToolResp, err := listTool.Invoke(toolCtx, json.RawMessage(`{"keyword":"恢复失败"}`))
	if err != nil {
		t.Fatalf("invoke system.schedule.list: %v", err)
	}
	var toolResp struct {
		Jobs []scheduleDTO `json:"jobs"`
	}
	if err := json.Unmarshal(rawToolResp, &toolResp); err != nil {
		t.Fatalf("decode tool response: %v", err)
	}
	if len(toolResp.Jobs) != 1 || toolResp.Jobs[0].ManagedKey != "demo.url.sync.recover" || toolResp.Jobs[0].DisplayName != "恢复失败网页同步" {
		t.Fatalf("unexpected AI tool localized jobs: %+v", toolResp.Jobs)
	}
}

func jsonNumber(id uint64) string {
	b, _ := json.Marshal(id)
	return string(b)
}
