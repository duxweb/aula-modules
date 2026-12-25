package service

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strconv"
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
	dialectName := ""
	if d, err := db.Dialect(); err == nil && d != nil {
		dialectName = d.Name()
	}

	// 1. Administrators & active online sessions.
	adminRow, err := db.Table("system_administrators").
		Select(
			oro.Raw("COUNT(*) AS total"),
			oro.Raw("COALESCE(SUM(CASE WHEN enabled = ? THEN 1 ELSE 0 END), 0) AS enabled", true),
		).
		First(ctx)
	if err != nil {
		return nil, err
	}
	admins := int64FromMap(adminRow, "total")
	enabledAdmins := int64FromMap(adminRow, "enabled")
	activeSessions, err := db.Use[model.Session]().Where("Expires", ">", now.Unix()).Count(ctx)
	if err != nil {
		return nil, err
	}

	// 2. Audit logs across current + previous window for trend, delta, and breakdown.
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := today.AddDate(0, 0, -(days - 1))
	endOfWindow := today.AddDate(0, 0, 1)
	prevSince := since.AddDate(0, 0, -days)
	last24h := now.Add(-24 * time.Hour)
	_, tzOffsetSec := now.Zone()

	logSummaryRow, err := db.Table("system_logs").
		Select(
			oro.Raw("COALESCE(SUM(CASE WHEN created_at >= ? AND created_at < ? AND kind <> 'login' THEN 1 ELSE 0 END), 0) AS prev_ops", prevSince, since),
			oro.Raw("COALESCE(SUM(CASE WHEN created_at >= ? AND kind = 'login' AND success = ? THEN 1 ELSE 0 END), 0) AS failed_logins_24h", last24h, false),
		).
		Where(oro.Field("created_at").Gte(prevSince)).
		First(ctx)
	if err != nil {
		return nil, err
	}
	prevTotalOps := int(int64FromMap(logSummaryRow, "prev_ops"))
	failedLogins24h := int(int64FromMap(logSummaryRow, "failed_logins_24h"))

	dayExpr := sqlLocalDayExpr(dialectName, "created_at", tzOffsetSec)
	dayRows, err := db.Table("system_logs").
		Select(
			oro.Raw(dayExpr+" AS day_key"),
			oro.Raw("COALESCE(SUM(CASE WHEN kind <> 'login' THEN 1 ELSE 0 END), 0) AS ops"),
			oro.Raw("COALESCE(SUM(CASE WHEN kind = 'login' AND success = ? THEN 1 ELSE 0 END), 0) AS logins", true),
			oro.Raw("COALESCE(SUM(CASE WHEN success = ? THEN 1 ELSE 0 END), 0) AS failed", false),
		).
		Where(oro.Field("created_at").Gte(since)).
		Where(oro.Field("created_at").Lt(endOfWindow)).
		GroupBy("day_key").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	dayIndex := make(map[string]int, days)
	for d := range days {
		dayIndex[since.AddDate(0, 0, d).Format("2006-01-02")] = d
	}

	operations := make([]int, days)
	logins := make([]int, days)
	failedByDay := make([]int, days)
	currTotalOps := 0
	currTotalLogins := 0
	currTotalFailed := 0

	for _, row := range dayRows {
		dayKey := stringFromMap(row, "day_key")
		idx, ok := dayIndex[dayKey]
		if !ok {
			continue
		}
		ops := int(int64FromMap(row, "ops"))
		lgs := int(int64FromMap(row, "logins"))
		fld := int(int64FromMap(row, "failed"))
		operations[idx] = ops
		logins[idx] = lgs
		failedByDay[idx] = fld
		currTotalOps += ops
		currTotalLogins += lgs
		currTotalFailed += fld
	}

	breakdownCounts := map[string]int{}
	if canReadLogs {
		actionRows, err := db.Table("system_logs").
			Select("kind", "action", oro.Raw("COUNT(*) AS cnt")).
			Where(oro.Field("created_at").Gte(since)).
			Where(oro.Field("created_at").Lt(endOfWindow)).
			GroupBy("kind", "action").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range actionRows {
			cnt := int(int64FromMap(row, "cnt"))
			if cnt <= 0 {
				continue
			}
			bucket := classifyLogAction(stringFromMap(row, "kind"), stringFromMap(row, "action"))
			breakdownCounts[bucket] += cnt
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

	partitioned := kit.Partition(ctx) != ""

	// 3. Background jobs (scheduled jobs + queue jobs).
	var schedulesTotal, schedulesEnabled, schedulesFailed int64
	var queuePending, queueRunning, queueFailed, queueCompleted int64
	if !partitioned {
		schedRow, err := db.Table("system_scheduled_jobs").
			Select(
				oro.Raw("COUNT(*) AS total"),
				oro.Raw("COALESCE(SUM(CASE WHEN enabled = ? THEN 1 ELSE 0 END), 0) AS enabled", true),
				oro.Raw("COALESCE(SUM(CASE WHEN enabled = ? AND last_status = 'failed' THEN 1 ELSE 0 END), 0) AS failed", true),
			).
			First(ctx)
		if err != nil {
			return nil, err
		}
		schedulesTotal = int64FromMap(schedRow, "total")
		schedulesEnabled = int64FromMap(schedRow, "enabled")
		schedulesFailed = int64FromMap(schedRow, "failed")

		queueRow, err := db.Table("system_queue_jobs").
			Select(
				oro.Raw("COALESCE(SUM(CASE WHEN status IN ('pending', 'delayed') THEN 1 ELSE 0 END), 0) AS pending"),
				oro.Raw("COALESCE(SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END), 0) AS running"),
				oro.Raw("COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0) AS failed"),
				oro.Raw("COALESCE(SUM(CASE WHEN status = 'succeeded' AND queued_at >= ? THEN 1 ELSE 0 END), 0) AS completed", since),
			).
			First(ctx)
		if err != nil {
			return nil, err
		}
		queuePending = int64FromMap(queueRow, "pending")
		queueRunning = int64FromMap(queueRow, "running")
		queueFailed = int64FromMap(queueRow, "failed")
		queueCompleted = int64FromMap(queueRow, "completed")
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
	fileAggRow, err := db.Table("system_uploaded_files").
		Select(
			oro.Raw("COUNT(*) AS total_count"),
			oro.Raw("COALESCE(SUM(CASE WHEN size > 0 THEN size ELSE 0 END), 0) AS total_bytes"),
		).
		Where("completed", true).
		Where("retired", false).
		First(ctx)
	if err != nil {
		return nil, err
	}
	filesCount := int(int64FromMap(fileAggRow, "total_count"))
	totalBytes := int64FromMap(fileAggRow, "total_bytes")

	fileSeries := make([]int, days)
	sinceUnix := since.Unix()
	endUnix := endOfWindow.Unix()
	fileDayExpr := sqlFileDayIdxExpr(dialectName, sinceUnix)
	fileDayRows, err := db.Table("system_uploaded_files").
		Select(
			oro.Raw(fileDayExpr+" AS day_idx"),
			oro.Raw("COUNT(*) AS cnt"),
		).
		Where("completed", true).
		Where("retired", false).
		WhereRaw("((uploaded_at >= ? AND uploaded_at < ?) OR (uploaded_at >= ? AND uploaded_at < ?))", sinceUnix, endUnix, sinceUnix*1000, endUnix*1000).
		GroupBy("day_idx").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range fileDayRows {
		day := int(int64FromMap(row, "day_idx"))
		if day >= 0 && day < days {
			fileSeries[day] += int(int64FromMap(row, "cnt"))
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
		actors := map[uint64]*model.Administrator{}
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
			adminRows, err := db.Use[model.Administrator]().Select("ID", "Name", "Username", "Avatar").Where(oro.Field("ID").In(adminIDs...)).Get(ctx)
			if err != nil {
				return nil, err
			}
			for _, admin := range adminRows {
				if admin != nil {
					actors[admin.ID] = admin
				}
			}
		}
		for _, entry := range recent {
			var who, avatar string
			if admin := actors[entry.AdminID]; admin != nil {
				who, avatar = firstNonEmpty(admin.Name, admin.Username), admin.Avatar
			}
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
				"kind":        kind,
				"action":      entry.Action,
				"success":     entry.Success,
				"titleKey":    titleKey,
				"titleParams": core.Map{"actor": who},
				"avatar":      avatar,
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

	// 10. System runtime & DB pool telemetry (omitted inside non-empty tenant partitions).
	system := core.Map{
		"serverTime": now.UTC().Format(time.RFC3339),
	}
	if !partitioned {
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
		system["runtime"] = strings.TrimPrefix(runtime.Version(), "go")
		system["platform"] = runtime.GOOS + "/" + runtime.GOARCH
		system["database"] = driver
		system["uptimeDays"] = int(elapsed.Hours()) / 24
		system["uptimeHours"] = int(elapsed.Hours()) % 24
		system["uptimeMinutes"] = int(elapsed.Minutes()) % 60
		system["memAllocBytes"] = mem.Alloc
		system["memSysBytes"] = mem.Sys
		system["gcCycles"] = mem.NumGC
		system["goroutines"] = runtime.NumGoroutine()
		system["cpuCores"] = runtime.NumCPU()
		system["dbOpenConns"] = dbOpen
		system["dbInUseConns"] = dbInUse
		system["dbIdleConns"] = dbIdle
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
			"count":    filesCount,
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

func sqlLocalDayExpr(dialectName, col string, offsetSec int) string {
	switch oro.NormalizeDialectName(dialectName) {
	case oro.DialectMySQL:
		if offsetSec == 0 {
			return fmt.Sprintf("DATE_FORMAT(%s, '%%Y-%%m-%%d')", col)
		}
		return fmt.Sprintf("DATE_FORMAT(DATE_ADD(%s, INTERVAL %d SECOND), '%%Y-%%m-%%d')", col, offsetSec)
	case oro.DialectPgSQL:
		if offsetSec == 0 {
			return fmt.Sprintf("TO_CHAR(%s, 'YYYY-MM-DD')", col)
		}
		return fmt.Sprintf("TO_CHAR(%s + INTERVAL '%d seconds', 'YYYY-MM-DD')", col, offsetSec)
	default:
		if offsetSec == 0 {
			return fmt.Sprintf("COALESCE(strftime('%%Y-%%m-%%d', %s), strftime('%%Y-%%m-%%d', substr(%s, 1, 19)))", col, col)
		}
		return fmt.Sprintf("COALESCE(strftime('%%Y-%%m-%%d', %s, '%+d seconds'), strftime('%%Y-%%m-%%d', substr(%s, 1, 19), '%+d seconds'))", col, offsetSec, col, offsetSec)
	}
}

func sqlFileDayIdxExpr(dialectName string, sinceUnix int64) string {
	if oro.IsMySQL(dialectName) {
		return fmt.Sprintf("FLOOR(((CASE WHEN uploaded_at > 1000000000000 THEN FLOOR(uploaded_at / 1000) ELSE uploaded_at END) - %d) / 86400)", sinceUnix)
	}
	return fmt.Sprintf("((CASE WHEN uploaded_at > 1000000000000 THEN uploaded_at / 1000 ELSE uploaded_at END) - %d) / 86400", sinceUnix)
}

func int64FromMap(row oro.Map, key string) int64 {
	if row == nil {
		return 0
	}
	switch v := row[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case uint64:
		return int64(v)
	case uint:
		return int64(v)
	case float64:
		return int64(v)
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(v)), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	default:
		return 0
	}
}

func stringFromMap(row oro.Map, key string) string {
	if row == nil || row[key] == nil {
		return ""
	}
	switch v := row[key].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return fmt.Sprint(v)
	}
}
