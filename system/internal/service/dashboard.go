package service

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
)

const (
	defaultDashboardDays = 14
	dashboardActivity    = 6
)

// Dashboard returns language-neutral operational metrics, trends, alerts,
// background job health, shortcuts, and module widgets for the home dashboard.
func Dashboard(ctx context.Context, kit *aula.Kit, started time.Time, days int, can func(string) bool) (core.Map, error) {
	if days != 7 && days != 14 && days != 30 {
		days = defaultDashboardDays
	}
	allowed := func(permission string) bool {
		return can == nil || can(permission)
	}
	canReadLogs := allowed("system.log.list")
	canReadSchedules := allowed("system.schedule.list")
	canReadQueues := allowed("system.queue.list")

	db := kit.DB()
	now := time.Now()

	// 1. Administrators & active online sessions.
	admins, err := db.Use[model.Administrator]().Count(ctx)
	if err != nil {
		return nil, err
	}
	enabledAdmins, err := db.Use[model.Administrator]().Where("Enabled", true).Count(ctx)
	if err != nil {
		return nil, err
	}
	activeSessions, err := db.Use[model.Session]().Where("Expires", ">", now.Unix()).Count(ctx)
	if err != nil {
		return nil, err
	}

	// 2. Audit logs across current + previous window for trend, delta, and breakdown.
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := today.AddDate(0, 0, -(days - 1))
	prevSince := since.AddDate(0, 0, -days)
	last24h := now.Add(-24 * time.Hour)

	logs, err := db.Use[model.Log]().Select("Kind", "Action", "Success", "CreatedAt").Where("CreatedAt", ">=", prevSince).Get(ctx)
	if err != nil {
		return nil, err
	}

	operations := make([]int, days)
	logins := make([]int, days)
	failedByDay := make([]int, days)
	prevTotalOps := 0
	currTotalOps := 0
	currTotalLogins := 0
	currTotalFailed := 0
	failedLogins24h := 0
	breakdownCounts := map[string]int{}

	for _, entry := range logs {
		if entry == nil {
			continue
		}
		created := entry.CreatedAt.In(now.Location())
		if entry.Kind == "login" && !entry.Success && !created.Before(last24h) {
			failedLogins24h++
		}
		if created.Before(since) {
			if entry.Kind != "login" {
				prevTotalOps++
			}
			continue
		}
		day := int(time.Date(created.Year(), created.Month(), created.Day(), 0, 0, 0, 0, now.Location()).Sub(since).Hours() / 24)
		if day < 0 || day >= days {
			continue
		}
		if !entry.Success {
			failedByDay[day]++
			currTotalFailed++
		}
		if entry.Kind == "login" {
			if entry.Success {
				logins[day]++
				currTotalLogins++
			}
		} else {
			operations[day]++
			currTotalOps++
		}
		if canReadLogs {
			bucket := classifyLogAction(entry.Kind, entry.Action)
			breakdownCounts[bucket]++
		}
	}

	points := make([]core.Map, days)
	peakValue := 0
	peakDate := ""
	for day := range days {
		date := since.AddDate(0, 0, day)
		total := operations[day]
		if total > peakValue {
			peakValue = total
			peakDate = date.Format("01-02")
		}
		point := core.Map{
			"key":        date.Format("2006-01-02"),
			"label":      date.Format("01-02"),
			"value":      total,
			"operations": operations[day],
			"logins":     logins[day],
			"failed":     failedByDay[day],
		}
		if failedByDay[day] > 0 {
			point["tone"] = "warning"
		}
		points[day] = point
	}

	opsChange := formatPercentDelta(currTotalOps, prevTotalOps)
	dailyAvg := 0.0
	if days > 0 {
		dailyAvg = math.Round(float64(currTotalOps)/float64(days)*10) / 10
	}

	// 3. Background jobs (scheduled jobs + queue jobs).
	schedulesTotal, err := db.Use[model.ScheduledJob]().Count(ctx)
	if err != nil {
		return nil, err
	}
	schedulesEnabled, err := db.Use[model.ScheduledJob]().Where("Enabled", true).Count(ctx)
	if err != nil {
		return nil, err
	}
	schedulesFailed, err := db.Use[model.ScheduledJob]().Where("Enabled", true).Where("LastStatus", "failed").Count(ctx)
	if err != nil {
		return nil, err
	}
	queuePending, err := db.Use[model.QueueJobRecord]().Where("Status", "queued").Count(ctx)
	if err != nil {
		return nil, err
	}
	queueRunning, err := db.Use[model.QueueJobRecord]().Where("Status", "running").Count(ctx)
	if err != nil {
		return nil, err
	}
	queueFailed, err := db.Use[model.QueueJobRecord]().Where("Status", "failed").Count(ctx)
	if err != nil {
		return nil, err
	}
	queueCompleted, err := db.Use[model.QueueJobRecord]().Where("Status", "completed").Where("QueuedAt", ">=", since).Count(ctx)
	if err != nil {
		return nil, err
	}

	totalJobIssues := schedulesFailed + queueFailed
	jobRate := 100
	if totalRuns := queueCompleted + queueFailed; totalRuns > 0 {
		jobRate = int(math.Round(float64(queueCompleted) * 100 / float64(totalRuns)))
	}
	jobTone := ""
	if totalJobIssues > 0 {
		jobTone = "warning"
	}

	// 4. Files & storage usage.
	files, err := db.Use[model.UploadedFile]().Select("Size", "UploadedAt").Where("Completed", true).Where("Retired", false).Get(ctx)
	if err != nil {
		return nil, err
	}
	var totalBytes int64
	fileSeries := make([]int, days)
	for _, f := range files {
		if f == nil {
			continue
		}
		if f.Size > 0 {
			totalBytes += f.Size
		}
		if f.UploadedAt > 0 {
			ts := f.UploadedAt
			if ts > 1_000_000_000_000 {
				ts = ts / 1000
			}
			uploaded := time.Unix(ts, 0).In(now.Location())
			if !uploaded.Before(since) {
				day := int(time.Date(uploaded.Year(), uploaded.Month(), uploaded.Day(), 0, 0, 0, 0, now.Location()).Sub(since).Hours() / 24)
				if day >= 0 && day < days {
					fileSeries[day]++
				}
			}
		}
	}
	defaultStorageName := ""
	if storages, err := db.Use[model.Storage]().Select("Title", "Name", "Enabled").Where("Enabled", true).OrderBy("ID").Limit(1).Get(ctx); err == nil && len(storages) > 0 && storages[0] != nil {
		defaultStorageName = firstNonEmpty(storages[0].Title, storages[0].Name)
	}

	// 5. Conditional alerts (empty when everything is healthy).
	alerts := make([]core.Map, 0)
	if canReadQueues && queueFailed > 0 {
		alerts = append(alerts, core.Map{
			"key":            "queue_failed",
			"tone":           "danger",
			"titleKey":       "system.dashboard.alert.queueFailedTitle",
			"descriptionKey": "system.dashboard.alert.queueFailedDesc",
			"params":         core.Map{"count": queueFailed},
			"href":           "/system/queues",
			"actionKey":      "system.dashboard.alert.viewQueues",
		})
	}
	if canReadSchedules && schedulesFailed > 0 {
		alerts = append(alerts, core.Map{
			"key":            "schedule_failed",
			"tone":           "warning",
			"titleKey":       "system.dashboard.alert.scheduleFailedTitle",
			"descriptionKey": "system.dashboard.alert.scheduleFailedDesc",
			"params":         core.Map{"count": schedulesFailed},
			"href":           "/system/schedules",
			"actionKey":      "system.dashboard.alert.viewSchedules",
		})
	}
	if canReadLogs && failedLogins24h >= 3 {
		alerts = append(alerts, core.Map{
			"key":            "login_failed",
			"tone":           "warning",
			"titleKey":       "system.dashboard.alert.loginFailedTitle",
			"descriptionKey": "system.dashboard.alert.loginFailedDesc",
			"params":         core.Map{"count": failedLogins24h},
			"href":           "/system/logs",
			"actionKey":      "system.dashboard.alert.viewLogs",
		})
	}

	// 6. Action breakdown (top 5 + other).
	breakdown := buildBreakdown(breakdownCounts)

	// 7. Recent audit activity.
	activity := make([]core.Map, 0)
	if canReadLogs {
		recent, err := db.Use[model.Log]().Select("ID", "AdminID", "Kind", "Success", "Action", "IP", "CreatedAt").OrderByDesc("ID").Limit(dashboardActivity).Get(ctx)
		if err != nil {
			return nil, err
		}
		names := map[uint64]string{}
		seenIDs := map[uint64]struct{}{}
		adminIDs := make([]any, 0, len(recent))
		for _, entry := range recent {
			if entry.AdminID == 0 {
				continue
			}
			if _, seen := seenIDs[entry.AdminID]; seen {
				continue
			}
			seenIDs[entry.AdminID] = struct{}{}
			adminIDs = append(adminIDs, entry.AdminID)
		}
		if len(adminIDs) > 0 {
			adminRows, err := db.Use[model.Administrator]().Select("ID", "Name", "Username").Where(oro.Field("ID").In(adminIDs...)).Get(ctx)
			if err != nil {
				return nil, err
			}
			for _, admin := range adminRows {
				if admin != nil {
					names[admin.ID] = firstNonEmpty(admin.Name, admin.Username)
				}
			}
		}
		for _, entry := range recent {
			who := names[entry.AdminID]
			kind := "operation"
			if entry.Kind == "login" {
				kind = "login"
			}
			titleKey := "system.dashboard.activity." + kind
			if who == "" {
				titleKey += ".system"
			}
			status, tone := "system.dashboard.ok", "success"
			if !entry.Success {
				status, tone = "system.dashboard.failed", "danger"
			}
			desc := firstNonEmpty(entry.Action, "—")
			if entry.IP != "" {
				desc = desc + " (" + entry.IP + ")"
			}
			activity = append(activity, core.Map{
				"key":         fmt.Sprint(entry.ID),
				"titleKey":    titleKey,
				"titleParams": core.Map{"actor": who},
				"description": desc,
				"status":      core.Map{"labelKey": status, "tone": tone},
				"timestamp":   entry.CreatedAt.UTC().Format(time.RFC3339),
			})
		}
	}

	// 8. Permission-filtered quick shortcuts.
	type shortcutSpec struct {
		key, labelKey, icon, href, perm string
	}
	shortcutCandidates := []shortcutSpec{
		{"administrators", "system.dashboard.shortcut.administrators", "users", "/system/administrators", "system.administrator.list"},
		{"files", "system.dashboard.shortcut.files", "folder-01", "/system/files", "system.file.list"},
		{"schedules", "system.dashboard.shortcut.schedules", "clock", "/system/schedules", "system.schedule.list"},
		{"queues", "system.dashboard.shortcut.queues", "layers-01", "/system/queues", "system.queue.list"},
		{"menus", "system.dashboard.shortcut.menus", "menu-01", "/system/menus", "system.menu.list"},
		{"settings", "system.dashboard.shortcut.settings", "settings-02", "/system/settings", "system.preference.show"},
	}
	shortcuts := make([]core.Map, 0, len(shortcutCandidates))
	for _, sc := range shortcutCandidates {
		if allowed(sc.perm) {
			shortcuts = append(shortcuts, core.Map{
				"key":      sc.key,
				"labelKey": sc.labelKey,
				"icon":     sc.icon,
				"href":     sc.href,
			})
		}
	}

	// 9. Module extension widgets.
	widgets, err := kit.CollectDashboardWidgets(ctx, days, allowed)
	if err != nil {
		kit.Logger().Warn("dashboard widgets collection skipped", "error", err)
		widgets = nil
	}
	if widgets == nil {
		widgets = []aula.DashboardWidget{}
	}

	// 10. System runtime & DB pool telemetry.
	driver := ""
	if manager := kit.Setup(); manager != nil {
		if config, err := manager.Database(); err == nil && config.Driver != "" {
			driver = config.Driver
		}
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	dbOpen, dbInUse, dbIdle := 0, 0, 0
	if sqlDB, err := db.SQLDB(); err == nil && sqlDB != nil {
		st := sqlDB.Stats()
		dbOpen, dbInUse, dbIdle = st.OpenConnections, st.InUse, st.Idle
	}
	elapsed := now.Sub(started)
	system := core.Map{
		"runtime":       strings.TrimPrefix(runtime.Version(), "go"),
		"platform":      runtime.GOOS + "/" + runtime.GOARCH,
		"database":      driver,
		"uptimeDays":    int(elapsed.Hours()) / 24,
		"uptimeHours":   int(elapsed.Hours()) % 24,
		"uptimeMinutes": int(elapsed.Minutes()) % 60,
		"serverTime":    now.UTC().Format(time.RFC3339),
		"memAllocBytes": mem.Alloc,
		"memSysBytes":   mem.Sys,
		"gcCycles":      mem.NumGC,
		"goroutines":    runtime.NumGoroutine(),
		"cpuCores":      runtime.NumCPU(),
		"dbOpenConns":   dbOpen,
		"dbInUseConns":  dbInUse,
		"dbIdleConns":   dbIdle,
	}

	// 11. Four operational KPI metrics.
	metrics := []core.Map{
		{
			"key":      "sessions",
			"labelKey": "system.dashboard.metric.sessions",
			"icon":     "users",
			"value":    activeSessions,
			"enabled":  enabledAdmins,
			"total":    admins,
			"series":   toFloats(logins),
			"href":     "/system/administrators",
		},
		{
			"key":      "operations",
			"labelKey": "system.dashboard.metric.operations",
			"icon":     "activity-01",
			"value":    currTotalOps,
			"change":   opsChange,
			"failed":   currTotalFailed,
			"series":   toFloats(operations),
			"href":     "/system/logs",
		},
		{
			"key":      "jobs",
			"labelKey": "system.dashboard.metric.jobs",
			"icon":     "clock",
			"value":    jobRate,
			"unit":     "%",
			"progress": jobRate,
			"tone":     jobTone,
			"enabled":  schedulesEnabled,
			"pending":  queuePending + queueRunning,
			"failed":   totalJobIssues,
			"href":     "/system/schedules",
		},
		{
			"key":      "storage",
			"labelKey": "system.dashboard.metric.storage",
			"icon":     "hard-drive",
			"bytes":    totalBytes,
			"count":    len(files),
			"storage":  defaultStorageName,
			"series":   toFloats(fileSeries),
			"href":     "/system/files",
		},
	}

	return core.Map{
		"days":            days,
		"alerts":          alerts,
		"metrics":         metrics,
		"operations":      currTotalOps,
		"operationPoints": points,
		"trendSummary": core.Map{
			"total":     currTotalOps,
			"dailyAvg":  dailyAvg,
			"peakDate":  peakDate,
			"peakValue": peakValue,
			"failed":    currTotalFailed,
			"logins":    currTotalLogins,
		},
		"breakdown":   breakdown,
		"activity":    activity,
		"canReadLogs": canReadLogs,
		"ops": core.Map{
			"canReadSchedules": canReadSchedules,
			"canReadQueues":    canReadQueues,
			"schedulesTotal":   schedulesTotal,
			"schedulesEnabled": schedulesEnabled,
			"schedulesFailed":  schedulesFailed,
			"queuePending":     queuePending,
			"queueRunning":     queueRunning,
			"queueFailed":      queueFailed,
			"queueCompleted":   queueCompleted,
		},
		"shortcuts": shortcuts,
		"widgets":   widgets,
		"system":    system,
	}, nil
}

func formatPercentDelta(curr, prev int) string {
	if prev == 0 {
		if curr == 0 {
			return ""
		}
		return "+100%"
	}
	pct := int(math.Round(float64(curr-prev) * 100 / float64(prev)))
	if pct > 0 {
		return fmt.Sprintf("+%d%%", pct)
	}
	return fmt.Sprintf("%d%%", pct)
}

func classifyLogAction(kind, action string) string {
	if kind == "login" {
		return "login"
	}
	cleaned := strings.TrimSpace(action)
	if cleaned == "" {
		return "other"
	}
	// Strip HTTP method prefix if present (e.g. "POST /api/admin/roles").
	if idx := strings.IndexByte(cleaned, ' '); idx > 0 {
		cleaned = strings.TrimSpace(cleaned[idx+1:])
	}
	cleaned = strings.TrimPrefix(cleaned, "/api/admin/")
	cleaned = strings.TrimPrefix(cleaned, "/")
	if idx := strings.IndexAny(cleaned, "./"); idx > 0 {
		return strings.ToLower(cleaned[:idx])
	}
	return strings.ToLower(cleaned)
}

func buildBreakdown(counts map[string]int) []core.Map {
	if len(counts) == 0 {
		return []core.Map{}
	}
	type pair struct {
		key   string
		value int
	}
	items := make([]pair, 0, len(counts))
	for k, v := range counts {
		if v > 0 {
			items = append(items, pair{key: k, value: v})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].value != items[j].value {
			return items[i].value > items[j].value
		}
		return items[i].key < items[j].key
	})
	const maxItems = 5
	out := make([]core.Map, 0, min(len(items), maxItems+1))
	otherTotal := 0
	for i, item := range items {
		if i < maxItems && item.key != "other" {
			entry := core.Map{"key": item.key, "label": item.key, "value": item.value}
			if item.key == "login" {
				entry["labelKey"] = "system.dashboard.breakdown.login"
			}
			out = append(out, entry)
		} else {
			otherTotal += item.value
		}
	}
	if otherTotal > 0 {
		out = append(out, core.Map{
			"key":      "other",
			"labelKey": "system.dashboard.breakdown.other",
			"value":    otherTotal,
			"other":    true,
		})
	}
	return out
}

func toFloats(values []int) []float64 {
	result := make([]float64, len(values))
	for i, value := range values {
		result[i] = float64(value)
	}
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
