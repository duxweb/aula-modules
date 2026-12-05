package service

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
)

const (
	dashboardDays     = 14
	dashboardActivity = 8
)

// Dashboard returns language-neutral workspace metrics and activity.
func Dashboard(ctx context.Context, kit *aula.Kit, started time.Time, canReadLogs bool) (core.Map, error) {
	db := kit.DB()
	admins, err := db.Use[model.Administrator]().Count(ctx)
	if err != nil {
		return nil, err
	}
	enabled, err := db.Use[model.Administrator]().Where("Enabled", true).Count(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := db.Use[model.Role]().Count(ctx)
	if err != nil {
		return nil, err
	}
	departments, err := db.Use[model.Department]().Count(ctx)
	if err != nil {
		return nil, err
	}

	// Bucket the last two weeks of audit entries by day.
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := today.AddDate(0, 0, -(dashboardDays - 1))
	logs, err := db.Use[model.Log]().Select("Kind", "Success", "CreatedAt").Where("CreatedAt", ">=", since).Get(ctx)
	if err != nil {
		return nil, err
	}
	operations, logins := make([]int, dashboardDays), make([]int, dashboardDays)
	for _, entry := range logs {
		created := entry.CreatedAt.In(now.Location())
		day := int(time.Date(created.Year(), created.Month(), created.Day(), 0, 0, 0, 0, now.Location()).Sub(since).Hours() / 24)
		if day < 0 || day >= dashboardDays {
			continue
		}
		if entry.Kind == "login" {
			if entry.Success {
				logins[day]++
			}
		} else {
			operations[day]++
		}
	}
	points := make([]core.Map, dashboardDays)
	totalOperations := 0
	for day := range dashboardDays {
		date := since.AddDate(0, 0, day)
		points[day] = core.Map{"key": date.Format("2006-01-02"), "label": date.Format("01-02"), "value": operations[day]}
		totalOperations += operations[day]
	}
	weekLogins, weekSeries := 0, logins[dashboardDays-7:]
	for _, count := range weekSeries {
		weekLogins += count
	}

	var activity []core.Map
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
		activity = make([]core.Map, 0, len(recent))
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
			activity = append(activity, core.Map{
				"key":         fmt.Sprint(entry.ID),
				"titleKey":    titleKey,
				"titleParams": core.Map{"actor": who},
				"description": firstNonEmpty(entry.Action, "—") + "  " + entry.IP,
				"status":      core.Map{"labelKey": status, "tone": tone},
				"timestamp":   entry.CreatedAt.UTC().Format(time.RFC3339),
			})
		}
	}

	driver := ""
	if manager := kit.Setup(); manager != nil {
		if config, err := manager.Database(); err == nil && config.Driver != "" {
			driver = config.Driver
		}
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
	}

	if activity == nil {
		activity = []core.Map{}
	}
	metrics := []core.Map{
		{"key": "administrators", "labelKey": "system.dashboard.admins", "value": admins, "enabled": enabled},
		{"key": "roles", "labelKey": "system.dashboard.roles", "value": roles},
		{"key": "departments", "labelKey": "system.dashboard.departments", "value": departments},
		{"key": "logins", "labelKey": "system.dashboard.logins", "value": weekLogins, "series": toFloats(weekSeries)},
	}
	return core.Map{
		"metrics":         metrics,
		"operations":      totalOperations,
		"operationPoints": points,
		"activity":        activity,
		"canReadLogs":     canReadLogs,
		"system":          system,
	}, nil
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
