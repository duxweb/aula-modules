package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/schedule"
)

// ScheduledJobInput carries fields for creating or updating a scheduled job.
type ScheduledJobInput struct {
	viaAI           bool
	managed         bool
	nameKey         string
	Name            string `json:"name"`
	TaskKey         string `json:"task_key"`
	CronExpr        string `json:"cron_expr"`
	Timezone        string `json:"timezone"`
	Mode            string `json:"mode"`
	Queue           string `json:"queue"`
	Params          string `json:"params"`
	AllowConcurrent bool   `json:"allow_concurrent"`
	Enabled         bool   `json:"enabled"`
	Description     string `json:"description"`
}

// ValidateAndPreviewCron parses a 5-field cron expression or descriptor and returns the next count run times.
func ValidateAndPreviewCron(expr, timezone string, count int) ([]time.Time, error) {
	spec := strings.TrimSpace(expr)
	if spec == "" {
		return nil, errors.New("cron expression is required")
	}
	if interval, err := time.ParseDuration(strings.TrimPrefix(spec, "@every ")); err == nil && interval <= 0 {
		return nil, errors.New("schedule interval must be positive")
	}
	if count <= 0 {
		count = 5
	}
	if count > 20 {
		count = 20
	}
	loc := core.Location()
	if tz := strings.TrimSpace(timezone); tz != "" {
		loaded, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
		}
		loc = loaded
	}
	info := schedule.Info{Spec: spec, Timezone: strings.TrimSpace(timezone), Enabled: true}
	runs := make([]time.Time, 0, count)
	cursor := core.Now().In(loc)
	for range count {
		next := info.NextRunAt(cursor)
		if next.IsZero() {
			if len(runs) == 0 {
				return nil, errors.New("invalid cron expression or no upcoming occurrence")
			}
			break
		}
		runs = append(runs, next)
		cursor = next
	}
	return runs, nil
}

// SyncSchedules loads enabled scheduled jobs from the database into Runa's shared schedule registry.
func (s *OpsService) SyncSchedules(ctx context.Context) error {
	if s.kit == nil || s.kit.DB() == nil || s.kit.Schedules() == nil {
		return nil
	}
	// Load only registration fields. The oldest row owns a managed key,
	// including a disabled schedule from an earlier installation.
	jobs, err := s.kit.DB().Use[model.ScheduledJob]().UsePrimary().
		Select("ID", "ManagedKey", "Enabled", "TaskKey", "CronExpr", "Timezone", "Mode", "Queue").
		Where(oro.Or(oro.Field("Enabled").Eq(true), oro.Field("ManagedKey").NotEq(""))).
		OrderBy("ID").Get(ctx)
	if err != nil {
		return err
	}
	entries := make([]schedule.DynamicEntry, 0, len(jobs))
	managed := make(map[string]uint64)
	for _, job := range jobs {
		if job == nil {
			continue
		}
		if key := strings.TrimSpace(job.ManagedKey); key != "" {
			if owner, ok := managed[key]; ok {
				s.kit.Logger().WarnContext(ctx, "duplicate managed schedule ignored", "job_id", job.ID, "owner_id", owner)
				continue
			}
			managed[key] = job.ID
		}
		if !job.Enabled {
			continue
		}
		jobID := job.ID
		registered := schedule.Info{Spec: strings.TrimSpace(job.CronExpr), Timezone: strings.TrimSpace(job.Timezone), Enabled: true}
		entries = append(entries, schedule.DynamicEntry{
			Name:     fmt.Sprintf("system:job:%d", jobID),
			Spec:     registered.Spec,
			Task:     strings.TrimSpace(job.TaskKey),
			Timezone: registered.Timezone,
			Mode:     strings.TrimSpace(job.Mode),
			Queue:    strings.TrimSpace(job.Queue),
			Enabled:  true,
			Handler: func(runCtx context.Context) {
				if _, err := s.runJob(runCtx, jobID, "cron", &registered); err != nil && runCtx.Err() == nil {
					s.kit.Logger().ErrorContext(runCtx, "scheduled execution failed", "job_id", jobID, "error", err)
				}
			},
		})
	}
	s.kit.Schedules().ReplaceByPrefix("system:job:", entries...)
	return nil
}

// StartScheduler loads enabled scheduled jobs from the database and starts a Runa schedule.Unit.
func (s *OpsService) StartScheduler(ctx context.Context) error {
	if s.kit == nil || s.kit.Schedules() == nil {
		return nil
	}
	if err := s.SyncSchedules(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	unit := s.unit
	if unit == nil {
		unit = schedule.NewUnit(s.kit.Schedules(), s.kit.Tasks())
		s.unit = unit
	}
	s.mu.Unlock()
	return unit.Start(ctx)
}

// StopScheduler stops the scheduler unit started by StartScheduler.
func (s *OpsService) StopScheduler(ctx context.Context) error {
	s.mu.Lock()
	unit := s.unit
	s.unit = nil
	s.mu.Unlock()
	if unit == nil {
		return nil
	}
	return unit.Stop(ctx)
}

// ReloadScheduler syncs enabled scheduled jobs from the database and hot-reloads Runa's schedule unit.
func (s *OpsService) ReloadScheduler(ctx context.Context) error {
	if s.kit == nil || s.kit.Schedules() == nil {
		return nil
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if err := s.SyncSchedules(ctx); err != nil {
		return err
	}
	return s.kit.Schedules().Reload(ctx)
}

// Retry only the reload after a committed change, never the database write.
func (s *OpsService) reloadAfterChange(ctx context.Context) error {
	if tx := oro.TxFromContext(ctx, s.kit.DB()); tx != nil {
		return tx.OnCommitContext(ctx, func(committed context.Context) {
			if err := s.reloadAfterChange(committed); err != nil {
				s.kit.Logger().ErrorContext(committed, "schedule reload failed after commit", "error", err)
			}
		})
	}
	reloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.ReloadScheduler(reloadCtx); err != nil {
		if retryErr := s.ReloadScheduler(reloadCtx); retryErr != nil {
			return fmt.Errorf("schedule saved but reload failed: %w", retryErr)
		}
	}
	return nil
}

// ListTasks returns all event-registered and runa/task-registered schedulable tasks.
func (s *OpsService) ListTasks(ctx context.Context) ([]aula.ScheduledTask, error) {
	return s.kit.CollectScheduledTasks(ctx)
}

// ResolveScheduledJobDisplayName resolves the localized display name for a scheduled job.
// Priority: record-level NameKey, legacy task LabelKey when Name still matches the default label, then raw Name.
func ResolveScheduledJobDisplayName(row model.ScheduledJob, tasksByKey map[string]aula.ScheduledTask, translate aula.Translate) string {
	if key := strings.TrimSpace(row.NameKey); key != "" {
		fallback := row.Name
		if fallback == "" {
			fallback = tasksByKey[row.TaskKey].Label
		}
		if fallback == "" {
			fallback = key
		}
		if translate != nil {
			return translate(key, fallback)
		}
		return fallback
	}
	if spec, ok := tasksByKey[row.TaskKey]; ok {
		if labelKey := strings.TrimSpace(spec.LabelKey); labelKey != "" && (strings.TrimSpace(row.Name) == "" || row.Name == spec.Label) {
			fallback := row.Name
			if fallback == "" {
				fallback = spec.Label
			}
			if translate != nil {
				return translate(labelKey, fallback)
			}
			return fallback
		}
	}
	return row.Name
}

// ScheduledJobView extends ScheduledJob with its resolved localized display name.
type ScheduledJobView struct {
	model.ScheduledJob
	DisplayName string `json:"display_name"`
}

// FilterAndDecorateJobs resolves localized display names and optionally filters by keyword
// across DisplayName, Name, TaskKey, and Description.
func FilterAndDecorateJobs(rows []model.ScheduledJob, tasksByKey map[string]aula.ScheduledTask, translate aula.Translate, keyword string) []ScheduledJobView {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	items := make([]ScheduledJobView, 0, len(rows))
	for _, row := range rows {
		view := ScheduledJobView{
			ScheduledJob: row,
			DisplayName:  ResolveScheduledJobDisplayName(row, tasksByKey, translate),
		}
		if kw != "" &&
			!strings.Contains(strings.ToLower(view.DisplayName), kw) &&
			!strings.Contains(strings.ToLower(view.Name), kw) &&
			!strings.Contains(strings.ToLower(view.TaskKey), kw) &&
			!strings.Contains(strings.ToLower(view.Description), kw) {
			continue
		}
		items = append(items, view)
	}
	return items
}

// ListJobs lists configured scheduled jobs with optional keyword and enabled filters.
func (s *OpsService) ListJobs(ctx context.Context, keyword, status string) ([]model.ScheduledJob, error) {
	q := s.kit.DB().Use[model.ScheduledJob]().UsePrimary().OrderBy("ID")
	if status == "enabled" {
		q = q.Where(oro.Field("Enabled").Eq(true))
	} else if status == "disabled" {
		q = q.Where(oro.Field("Enabled").Eq(false))
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		pattern := "%" + kw + "%"
		q = q.Where(oro.Or(
			oro.Field("Name").Like(pattern),
			oro.Field("TaskKey").Like(pattern),
			oro.Field("Description").Like(pattern),
		))
	}
	rows, err := q.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.ScheduledJob, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		item := *row
		previewNext(&item)
		out = append(out, item)
	}
	return out, nil
}

// GetJob loads one scheduled job by ID.
func (s *OpsService) GetJob(ctx context.Context, id uint64) (*model.ScheduledJob, error) {
	row, err := s.kit.DB().Use[model.ScheduledJob]().UsePrimary().Where(oro.Field("ID").Eq(id)).First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errors.New("scheduled job not found")
	}
	previewNext(row)
	return row, nil
}

func previewNext(row *model.ScheduledJob) {
	if !row.Enabled {
		row.NextRunAt = nil
		return
	}
	if runs, err := ValidateAndPreviewCron(row.CronExpr, row.Timezone, 1); err == nil {
		row.NextRunAt = &runs[0]
	}
}

// CreateJob validates and creates a scheduled job, then reloads the cron scheduler.
func (s *OpsService) CreateJob(ctx context.Context, input ScheduledJobInput) (*model.ScheduledJob, error) {
	row, err := s.prepareJob(ctx, model.ScheduledJob{}, input, 0)
	if err != nil {
		return nil, err
	}
	created, err := s.kit.DB().Use[model.ScheduledJob]().Create(ctx, &row)
	if err != nil {
		return nil, err
	}
	return created, s.reloadAfterChange(ctx)
}

// UpdateJob validates and updates an existing scheduled job, then reloads the cron scheduler.
func (s *OpsService) UpdateJob(ctx context.Context, id uint64, input ScheduledJobInput) (*model.ScheduledJob, error) {
	existing, err := s.kit.DB().Use[model.ScheduledJob]().UsePrimary().Where(oro.Field("ID").Eq(id)).First(ctx)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("scheduled job not found")
	}
	row, err := s.prepareJob(ctx, *existing, input, 0)
	if err != nil {
		return nil, err
	}
	saved, changed, err := s.updateSchedule(ctx, existing, &row)
	if err != nil || !changed {
		return saved, err
	}
	return saved, s.reloadAfterChange(ctx)
}

// Only edits to timing or availability reset the due time. A second instance
// reconciling the same report must neither skip a due run nor reload all jobs.
func (s *OpsService) updateSchedule(ctx context.Context, previous, row *model.ScheduledJob) (*model.ScheduledJob, bool, error) {
	fields := func(job *model.ScheduledJob) oro.Map {
		return oro.Map{
			"Name": job.Name, "NameKey": job.NameKey, "TaskKey": job.TaskKey, "OwnerID": job.OwnerID,
			"CronExpr": job.CronExpr, "Timezone": job.Timezone, "Mode": job.Mode,
			"Queue": job.Queue, "Params": job.Params, "AllowConcurrent": job.AllowConcurrent,
			"Enabled": job.Enabled, "Description": job.Description,
		}
	}
	updates := fields(row)
	if maps.Equal(fields(previous), updates) {
		return previous, false, nil
	}
	if previous.CronExpr != row.CronExpr || previous.Timezone != row.Timezone || previous.Enabled != row.Enabled {
		updates["NextRunAt"] = row.NextRunAt
	} else {
		row.NextRunAt = previous.NextRunAt
	}
	if _, err := s.kit.DB().Use[model.ScheduledJob]().Where("ID", row.ID).Update(ctx, updates); err != nil {
		return nil, false, err
	}
	return row, true, nil
}

// DeleteJob removes a scheduled job and its run logs, then reloads the cron scheduler.
func (s *OpsService) DeleteJob(ctx context.Context, id uint64) error {
	return s.deleteJobs(ctx, oro.Field("ID").Eq(id))
}

func (s *OpsService) deleteJobs(ctx context.Context, match oro.Condition) error {
	db := s.kit.DB()
	var removed int64
	err := db.TransactionContext(ctx, func(ctx context.Context) error {
		removed = 0
		rows, err := db.Use[model.ScheduledJob]().Select("ID").Where(match).Get(ctx)
		if err != nil || len(rows) == 0 {
			return err
		}
		ids := make([]any, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		if _, err := db.Use[model.ScheduleRunLog]().Where(oro.Field("JobID").In(ids...)).Delete(ctx); err != nil {
			return err
		}
		removed, err = db.Use[model.ScheduledJob]().Where(oro.Field("ID").In(ids...)).Delete(ctx)
		return err
	})
	if err != nil || removed == 0 {
		return err
	}
	return s.reloadAfterChange(ctx)
}

// UpsertManagedJob creates or updates a module-managed scheduled job identified by ManagedKey.
func (s *OpsService) UpsertManagedJob(ctx context.Context, input aula.ManagedScheduledJob) (*model.ScheduledJob, error) {
	key := strings.TrimSpace(input.Key)
	if key == "" {
		return nil, errors.New("managed job key is required")
	}
	if s.kit.DB() == nil {
		return nil, nil
	}
	// Manual schedules can share the empty key. Serialize the lookup and
	// creation of a managed key across processes without a global unique index.
	var saved *model.ScheduledJob
	var changed bool
	err := s.kit.DB().TransactionContext(ctx, func(txCtx context.Context) error {
		var err error
		saved, changed, err = s.saveManagedJob(txCtx, key, input)
		return err
	}, oro.TxIsolation(oro.LevelSerializable), oro.TxAttempts(5))
	if err != nil {
		return nil, err
	}
	if !changed {
		return saved, nil
	}
	return saved, s.reloadAfterChange(ctx)
}

func (s *OpsService) saveManagedJob(ctx context.Context, key string, input aula.ManagedScheduledJob) (*model.ScheduledJob, bool, error) {
	existing, err := s.kit.DB().Use[model.ScheduledJob]().UsePrimary().Where(oro.Field("ManagedKey").Eq(key)).OrderBy("ID").First(ctx)
	if err != nil {
		return nil, false, err
	}
	if existing != nil && input.PreserveSchedule {
		targetTaskKey := strings.TrimSpace(input.TaskKey)
		targetMode := strings.TrimSpace(input.Mode)
		if targetMode == "" {
			targetMode = existing.Mode
		}
		targetQueue := strings.TrimSpace(input.Queue)
		if targetMode == "queue" && targetQueue == "" {
			targetQueue = existing.Queue
		}
		inputNameKey := strings.TrimSpace(input.NameKey)
		inputName := strings.TrimSpace(input.Name)
		targetNameKey := existing.NameKey
		if inputNameKey != "" && existing.NameKey != inputNameKey && (strings.TrimSpace(existing.Name) == "" || existing.Name == inputName || strings.TrimSpace(existing.NameKey) != "") {
			targetNameKey = inputNameKey
		}
		scheduleChanged := existing.TaskKey != targetTaskKey || existing.Mode != targetMode || existing.Queue != targetQueue
		nameKeyChanged := existing.NameKey != targetNameKey
		if !scheduleChanged && !nameKeyChanged {
			return existing, false, nil
		}
		updates := oro.Map{}
		if scheduleChanged {
			updates["TaskKey"] = targetTaskKey
			updates["Mode"] = targetMode
			updates["Queue"] = targetQueue
			if existing.LastStatus == "failed" && existing.TaskKey != targetTaskKey {
				updates["LastStatus"] = ""
				updates["LastError"] = ""
			}
		}
		if nameKeyChanged {
			updates["NameKey"] = targetNameKey
		}
		if _, err := s.kit.DB().Use[model.ScheduledJob]().Where(oro.Field("ID").Eq(existing.ID)).Update(ctx, updates); err != nil {
			return nil, false, err
		}
		if scheduleChanged {
			existing.TaskKey = targetTaskKey
			existing.Mode = targetMode
			existing.Queue = targetQueue
			if _, cleared := updates["LastStatus"]; cleared {
				existing.LastStatus = ""
				existing.LastError = ""
			}
		}
		if nameKeyChanged {
			existing.NameKey = targetNameKey
		}
		return existing, scheduleChanged, nil
	}
	paramsJSON := ""
	if len(input.Params) > 0 {
		raw, err := json.Marshal(input.Params)
		if err != nil {
			return nil, false, err
		}
		paramsJSON = string(raw)
	}
	jobInput := ScheduledJobInput{
		managed:         true,
		nameKey:         strings.TrimSpace(input.NameKey),
		Name:            input.Name,
		TaskKey:         input.TaskKey,
		CronExpr:        input.CronExpr,
		Timezone:        input.Timezone,
		Mode:            input.Mode,
		Queue:           input.Queue,
		Params:          paramsJSON,
		AllowConcurrent: input.AllowConcurrent,
		Enabled:         input.Enabled,
		Description:     input.Description,
	}
	if existing == nil {
		row, err := s.prepareJob(ctx, model.ScheduledJob{ManagedKey: key}, jobInput, input.OwnerID)
		if err != nil {
			return nil, false, err
		}
		row.ManagedKey = key
		created, err := s.kit.DB().Use[model.ScheduledJob]().Create(ctx, &row)
		if err != nil {
			return nil, false, err
		}
		return created, true, nil
	}
	row, err := s.prepareJob(ctx, *existing, jobInput, input.OwnerID)
	if err != nil {
		return nil, false, err
	}
	return s.updateSchedule(ctx, existing, &row)
}

// DeleteManagedJob removes all scheduled jobs matching ManagedKey and their run logs.
func (s *OpsService) DeleteManagedJob(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" || s.kit.DB() == nil {
		return nil
	}
	return s.deleteJobs(ctx, oro.Field("ManagedKey").Eq(key))
}

func scheduledTask(tasks []aula.ScheduledTask, key string, viaAI bool) (aula.ScheduledTask, error) {
	for _, spec := range tasks {
		if spec.Key != key {
			continue
		}
		if viaAI && !spec.AIAllowed {
			return aula.ScheduledTask{}, fmt.Errorf("task %q does not allow AI scheduling", key)
		}
		return spec, nil
	}
	return aula.ScheduledTask{}, fmt.Errorf("task %q is not registered", key)
}

func (s *OpsService) prepareJob(ctx context.Context, base model.ScheduledJob, input ScheduledJobInput, managedOwnerID uint64) (model.ScheduledJob, error) {
	name := strings.TrimSpace(input.Name)
	taskKey := strings.TrimSpace(input.TaskKey)
	cronExpr := strings.TrimSpace(input.CronExpr)
	if name == "" {
		return base, errors.New("job name is required")
	}
	if taskKey == "" {
		return base, errors.New("task key is required")
	}
	tasks, err := s.ListTasks(ctx)
	if err != nil {
		return base, err
	}
	if input.viaAI && base.TaskKey != "" && base.TaskKey != taskKey {
		if _, err := scheduledTask(tasks, base.TaskKey, true); err != nil {
			return base, err
		}
	}
	spec, err := scheduledTask(tasks, taskKey, input.viaAI)
	if err != nil {
		return base, err
	}
	base.OwnerID = 0
	if spec.RunAsAdministrator {
		base.OwnerID = managedOwnerID
		if base.OwnerID == 0 {
			actor, err := s.kit.ReportActor(ctx)
			if err != nil {
				return base, err
			}
			base.OwnerID = actor.ID
		}
	}
	if strings.TrimSpace(input.Queue) == "" {
		input.Queue = spec.DefaultQueue
	}
	runs, err := ValidateAndPreviewCron(cronExpr, input.Timezone, 1)
	if err != nil {
		return base, err
	}
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	if mode != "direct" {
		mode = "queue"
	}
	queueName := strings.TrimSpace(input.Queue)
	if queueName == "" {
		queueName = queue.DefaultQueue
	}
	params := strings.TrimSpace(input.Params)
	if params != "" {
		var check map[string]any
		if err := json.Unmarshal([]byte(params), &check); err != nil {
			return base, fmt.Errorf("params must be a valid JSON object: %w", err)
		}
		if check == nil {
			return base, errors.New("params must be a JSON object")
		}
	}
	prevName := base.Name
	prevNameKey := base.NameKey
	prevTaskKey := base.TaskKey
	isUpdate := base.ID > 0
	switch {
	case input.managed:
		base.Name = name
		base.NameKey = strings.TrimSpace(input.nameKey)
	case !isUpdate:
		base.Name = name
		base.NameKey = ""
	case prevTaskKey != "" && prevTaskKey != taskKey:
		base.Name = name
		base.NameKey = ""
	case name == prevName:
		base.Name = prevName
		base.NameKey = prevNameKey
	default:
		var translate aula.Translate
		if s.kit != nil {
			translate = s.kit.TranslatorFor(s.kit.Locale(aula.LocaleFromContext(ctx)))
		}
		currentDisplay := ResolveScheduledJobDisplayName(base, map[string]aula.ScheduledTask{spec.Key: spec}, translate)
		wasLocalized := strings.TrimSpace(prevNameKey) != "" || (strings.TrimSpace(spec.LabelKey) != "" && prevName == spec.Label)
		if wasLocalized && currentDisplay != "" && name == currentDisplay {
			base.Name = prevName
			base.NameKey = prevNameKey
		} else {
			base.Name = name
			base.NameKey = ""
		}
	}
	base.TaskKey = taskKey
	base.CronExpr = cronExpr
	base.Timezone = strings.TrimSpace(input.Timezone)
	base.Mode = mode
	base.Queue = queueName
	base.Params = params
	base.AllowConcurrent = input.AllowConcurrent
	base.Enabled = input.Enabled
	base.Description = strings.TrimSpace(input.Description)
	if base.Enabled && len(runs) > 0 {
		next := runs[0]
		base.NextRunAt = &next
	} else {
		base.NextRunAt = nil
	}
	return base, nil
}
