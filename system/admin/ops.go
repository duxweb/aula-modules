package admin

import (
	"net/http"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type opsController struct {
	kit *aula.Kit
	ops *service.OpsService
}

type scheduledTaskView struct {
	aula.ScheduledTask
	DefaultLabel string `json:"default_label,omitempty"`
}

type scheduleListQuery struct {
	Keyword string `query:"keyword" desc:"Filter by job name, task key, or description"`
	Status  string `query:"status" desc:"Filter by enabled status: enabled or disabled"`
}

type schedulePreviewQuery struct {
	CronExpr string `query:"cron_expr" desc:"5-field cron expression or descriptor"`
	Timezone string `query:"timezone" desc:"Optional IANA timezone"`
	Count    int    `query:"count" desc:"Number of upcoming runs to preview (1-20)"`
}

type scheduleIDInput struct {
	ID uint64 `param:"id" desc:"Scheduled job ID"`
}

type scheduleUpdateInput struct {
	ID uint64 `param:"id" desc:"Scheduled job ID"`
	service.ScheduledJobInput
}

type scheduleLogsQuery struct {
	ID       uint64 `param:"id" desc:"Scheduled job ID"`
	Page     int    `query:"page" desc:"Page number (starting at 1)"`
	PageSize int    `query:"pageSize" desc:"Items per page (1-100)"`
}

type queueJobsQuery struct {
	Queue    string `query:"queue" desc:"Filter by queue name"`
	Worker   string `query:"worker" desc:"Filter by worker group name"`
	Status   string `query:"status" desc:"Filter by job status"`
	Keyword  string `query:"keyword" desc:"Filter by job ID, task name, or error text"`
	Page     int    `query:"page" desc:"Page number (starting at 1)"`
	PageSize int    `query:"pageSize" desc:"Items per page (1-100)"`
}

type queueJobIDInput struct {
	ID uint64 `param:"id" desc:"Queue job record ID"`
}

type queuePurgeInput struct {
	Status        string `json:"status" desc:"Records to purge: completed, succeeded, failed, or all (including active records)"`
	OlderThanDays int    `json:"older_than_days" desc:"Only purge records older than this many days (0 = all matching)"`
}

func registerOps(kit *aula.Kit, ops *service.OpsService) error {
	c := &opsController{kit: kit, ops: ops}

	if err := kit.Permissions().Resource("system.schedule", "Scheduled tasks", "system.schedules"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "system.schedule.list",
		Path:     "/system/schedules",
		Module:   "pages/schedules.js",
		Title:    "Scheduled tasks",
		TitleKey: "system.schedules",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("system.schedule.list").Icon("clock-01").Parent("system.ops").Sort(10)); err != nil {
		return err
	}

	sched := kit.Admin().Resource("/system/schedules").Name("system.schedule")
	sched.Get("list", "", c.listSchedules).Summary("List configured scheduled jobs").Schema(route.TypedSchema[scheduleListQuery, core.Map]())
	sched.Get("tasks", "/tasks", c.listTasks).Summary("List registered schedulable tasks").SkipPermission().Schema(route.TypedSchema[emptyInput, core.Map]())
	sched.Get("preview", "/preview", c.previewCron).Summary("Validate a cron expression and preview next run times").SkipPermission().Schema(route.TypedSchema[schedulePreviewQuery, core.Map]())
	sched.Post("create", "", c.createSchedule).Summary("Create a scheduled job").Use(audited(kit)).Schema(route.TypedSchema[service.ScheduledJobInput, core.Map]())
	sched.Put("edit", "/{id}", c.updateSchedule).Summary("Update a scheduled job").Use(audited(kit)).Schema(route.TypedSchema[scheduleUpdateInput, core.Map]())
	sched.Delete("delete", "/{id}", c.deleteSchedule).Summary("Delete a scheduled job").Use(audited(kit)).Schema(route.TypedSchema[scheduleIDInput, core.Map]())
	sched.Post("run", "/{id}/run", c.runSchedule).Summary("Trigger a scheduled job immediately").Meta("labelKey", "system.action.scheduleRun").Use(audited(kit)).Schema(route.TypedSchema[scheduleIDInput, core.Map]())
	sched.Get("logs", "/{id}/logs", c.listScheduleLogs).Summary("List execution history for a scheduled job").SkipPermission().Schema(route.TypedSchema[scheduleLogsQuery, core.Map]())

	if err := kit.Permissions().Resource("system.queue", "Queue monitor", "system.queues"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "system.queue.list",
		Path:     "/system/queues",
		Module:   "pages/queues.js",
		Title:    "Queue monitor",
		TitleKey: "system.queues",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("system.queue.list").Icon("layers-01").Parent("system.ops").Sort(20)); err != nil {
		return err
	}

	q := kit.Admin().Resource("/system/queues").Name("system.queue")
	q.Get("list", "", c.listQueueJobs).Summary("List persisted queue job records").Schema(route.TypedSchema[queueJobsQuery, core.Map]())
	q.Get("overview", "/overview", c.queueOverview).Summary("Read live queue depths, worker instances, and 24h metrics").SkipPermission().Schema(route.TypedSchema[emptyInput, core.Map]())
	q.Get("show", "/jobs/{id}", c.showQueueJob).Summary("Read one queue job record").SkipPermission().Schema(route.TypedSchema[queueJobIDInput, core.Map]())
	q.Post("retry", "/jobs/{id}/retry", c.retryQueueJob).Summary("Re-enqueue a queue job").Meta("labelKey", "system.action.queueRetry").Use(audited(kit)).Schema(route.TypedSchema[queueJobIDInput, core.Map]())
	q.Delete("delete", "/jobs/{id}", c.deleteQueueJob).Summary("Delete a queue job record").Use(audited(kit)).Schema(route.TypedSchema[queueJobIDInput, core.Map]())
	q.Post("purge", "/purge", c.purgeQueueJobs).Summary("Purge queue job history records").Meta("labelKey", "system.action.queuePurge").Use(audited(kit)).Schema(route.TypedSchema[queuePurgeInput, core.Map]())
	return nil
}

func (c *opsController) taskMap(ctx *route.Context) (map[string]aula.ScheduledTask, error) {
	tasks, err := c.ops.ListTasks(ctx.Context())
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]aula.ScheduledTask, len(tasks))
	for _, spec := range tasks {
		byKey[spec.Key] = spec
	}
	return byKey, nil
}

func (c *opsController) decorateSchedule(row model.ScheduledJob, taskByKey map[string]aula.ScheduledTask, t aula.Translate) service.ScheduledJobView {
	return service.ScheduledJobView{
		ScheduledJob: row,
		DisplayName:  service.ResolveScheduledJobDisplayName(row, taskByKey, t),
	}
}

func (c *opsController) listSchedules(ctx *route.Context) error {
	rows, err := c.ops.ListJobs(ctx.Context(), "", ctx.Query[string]("status"))
	if err != nil {
		return err
	}
	taskByKey, err := c.taskMap(ctx)
	if err != nil {
		return err
	}
	items := service.FilterAndDecorateJobs(rows, taskByKey, c.kit.Translator(ctx), ctx.Query[string]("keyword"))
	return ctx.JSON(map[string]any{"data": items})
}

func (c *opsController) listTasks(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.schedule.list", "system.schedule.create", "system.schedule.edit") {
		return ctx.Error(http.StatusForbidden, "Permission denied")
	}
	tasks, err := c.ops.ListTasks(ctx.Context())
	if err != nil {
		return err
	}
	t := c.kit.Translator(ctx)
	items := make([]scheduledTaskView, len(tasks))
	for i := range tasks {
		defaultLabel := tasks[i].Label
		if tasks[i].LabelKey != "" {
			tasks[i].Label = t(tasks[i].LabelKey, tasks[i].Label)
		}
		for j := range tasks[i].Params {
			if tasks[i].Params[j].LabelKey != "" {
				tasks[i].Params[j].Label = t(tasks[i].Params[j].LabelKey, tasks[i].Params[j].Label)
			}
		}
		items[i] = scheduledTaskView{
			ScheduledTask: tasks[i],
			DefaultLabel:  defaultLabel,
		}
	}
	return ctx.JSON(map[string]any{"data": items})
}

func (c *opsController) previewCron(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.schedule.list", "system.schedule.create", "system.schedule.edit") {
		return ctx.Error(http.StatusForbidden, "Permission denied")
	}
	expr := strings.TrimSpace(ctx.Query[string]("cron_expr"))
	tz := strings.TrimSpace(ctx.Query[string]("timezone"))
	count := ctx.Query[int]("count")
	if count <= 0 {
		count = 5
	}
	runs, err := service.ValidateAndPreviewCron(expr, tz, count)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	return ctx.JSON(map[string]any{"data": map[string]any{"valid": true, "runs": runs}})
}

func (c *opsController) createSchedule(ctx *route.Context) error {
	var req struct {
		Body service.ScheduledJobInput `body:"json"`
	}
	if err := ctx.Bind(&req); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	row, err := c.ops.CreateJob(ctx.Context(), req.Body)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	taskByKey, _ := c.taskMap(ctx)
	return ctx.JSON(map[string]any{"data": c.decorateSchedule(*row, taskByKey, c.kit.Translator(ctx))})
}

func (c *opsController) updateSchedule(ctx *route.Context) error {
	var req struct {
		Body service.ScheduledJobInput `body:"json"`
	}
	if err := ctx.Bind(&req); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	reqCtx := aula.WithLocale(ctx.Context(), c.kit.RequestLocale(ctx))
	row, err := c.ops.UpdateJob(reqCtx, ctx.Param[uint64]("id"), req.Body)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	taskByKey, _ := c.taskMap(ctx)
	return ctx.JSON(map[string]any{"data": c.decorateSchedule(*row, taskByKey, c.kit.Translator(ctx))})
}

func (c *opsController) deleteSchedule(ctx *route.Context) error {
	if err := c.ops.DeleteJob(ctx.Context(), ctx.Param[uint64]("id")); err != nil {
		return err
	}
	return ctx.JSON(map[string]any{"data": map[string]any{"deleted": true}})
}

func (c *opsController) runSchedule(ctx *route.Context) error {
	logRow, err := c.ops.RunJob(ctx.Context(), ctx.Param[uint64]("id"), "manual")
	if err != nil && logRow == nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	return ctx.JSON(map[string]any{"data": logRow})
}

func (c *opsController) listScheduleLogs(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.schedule.list") {
		return ctx.Error(http.StatusForbidden, "Permission denied")
	}
	page := ctx.Query[int]("page")
	pageSize := ctx.Query[int]("pageSize", ctx.Query[int]("page_size"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	rows, total, err := c.ops.ListJobLogs(ctx.Context(), ctx.Param[uint64]("id"), page, pageSize)
	if err != nil {
		return err
	}
	return ctx.JSON(map[string]any{"data": rows, "meta": map[string]any{"total": total, "page": page, "page_size": pageSize}})
}

func (c *opsController) queueOverview(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.queue.list", "system.schedule.list", "system.schedule.create", "system.schedule.edit") {
		return ctx.Error(http.StatusForbidden, "Permission denied")
	}
	overview, err := c.ops.QueueOverview(ctx.Context())
	if err != nil {
		return err
	}
	t := c.kit.Translator(ctx)
	for i := range overview.Queues {
		if overview.Queues[i].LabelKey != "" {
			overview.Queues[i].Label = t(overview.Queues[i].LabelKey, overview.Queues[i].Label)
		}
	}
	for i := range overview.Workers {
		if overview.Workers[i].LabelKey != "" {
			overview.Workers[i].Label = t(overview.Workers[i].LabelKey, overview.Workers[i].Label)
		}
	}
	return ctx.JSON(map[string]any{"data": overview})
}

func (c *opsController) listQueueJobs(ctx *route.Context) error {
	page := ctx.Query[int]("page")
	pageSize := ctx.Query[int]("pageSize", ctx.Query[int]("page_size"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	rows, total, err := c.ops.ListQueueJobs(ctx.Context(), service.QueueJobQuery{
		Queue:    ctx.Query[string]("queue"),
		Worker:   ctx.Query[string]("worker"),
		Status:   ctx.Query[string]("status"),
		Keyword:  ctx.Query[string]("keyword"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return err
	}
	return ctx.JSON(map[string]any{"data": rows, "meta": map[string]any{"total": total, "page": page, "page_size": pageSize}})
}

func (c *opsController) showQueueJob(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.queue.list") {
		return ctx.Error(http.StatusForbidden, "Permission denied")
	}
	row, err := c.ops.GetQueueJob(ctx.Context(), ctx.Param[uint64]("id"))
	if err != nil {
		return ctx.Error(http.StatusNotFound, err)
	}
	return ctx.JSON(map[string]any{"data": row})
}

func (c *opsController) retryQueueJob(ctx *route.Context) error {
	jobID, err := c.ops.RetryQueueJob(ctx.Context(), ctx.Param[uint64]("id"))
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	return ctx.JSON(map[string]any{"data": map[string]any{"job_id": jobID}})
}

func (c *opsController) deleteQueueJob(ctx *route.Context) error {
	if err := c.ops.DeleteQueueJob(ctx.Context(), ctx.Param[uint64]("id")); err != nil {
		return err
	}
	return ctx.JSON(map[string]any{"data": map[string]any{"deleted": true}})
}

func (c *opsController) purgeQueueJobs(ctx *route.Context) error {
	var req struct {
		Body queuePurgeInput `body:"json"`
	}
	if err := ctx.Bind(&req); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	deleted, err := c.ops.PurgeQueueJobs(ctx.Context(), req.Body.Status, req.Body.OlderThanDays)
	if err != nil {
		return err
	}
	return ctx.JSON(map[string]any{"data": map[string]any{"deleted": deleted}})
}
