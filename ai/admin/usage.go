package admin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	systemContract "github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
	"github.com/duxweb/runa/route"
)

type usageStatsQuery struct {
	Granularity string `query:"granularity" desc:"Time bucket granularity: hour, day, week, or month"`
	GroupBy     string `query:"group_by" desc:"Breakdown dimension: model, provider, assistant, or source"`
	Source      string `query:"source" desc:"Filter by call source (e.g. admin_chat, external_api)"`
	Start       string `query:"start" desc:"Start date or RFC3339 timestamp"`
	End         string `query:"end" desc:"End date or RFC3339 timestamp"`
	ProviderID  uint64 `query:"provider_id" desc:"Filter by provider ID"`
	ModelID     uint64 `query:"model_id" desc:"Filter by model ID"`
	AssistantID uint64 `query:"assistant_id" desc:"Filter by assistant ID"`
}

func registerUsage(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "ai.usage.list",
		Path:     "/ai/usage",
		Module:   "pages/usage.js",
		Title:    "Usage",
		TitleKey: "ai.usage",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("ai.usage.list").Icon("analytics-01").Parent("ai.ops").Sort(10)); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:       "ai.usage.logs",
		Permission: "ai.usage.list",
		Path:       "/ai/usage-logs",
		Module:     "pages/usage-logs.js",
		Title:      "Call logs",
		TitleKey:   "ai.usageLogs",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("ai.usage.logs").Icon("activity-01").Parent("ai.ops").Sort(15)); err != nil {
		return err
	}

	kit.Admin().Group.Get("/ai/usage/filters", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "ai.usage.list") {
			return ctx.Error(403, "Permission denied")
		}
		assistants, _ := state.Kit.DB().Use[model.Assistant]().Select("ID", "Name").OrderBy("Name").Get(ctx.Context())
		models, _ := state.Kit.DB().Use[model.Model]().Select("ID", "ModelName").OrderBy("ModelName").Get(ctx.Context())
		assistantOpts := make([]map[string]any, 0, len(assistants))
		for _, a := range assistants {
			assistantOpts = append(assistantOpts, map[string]any{"value": strconv.FormatUint(a.ID, 10), "label": a.Name})
		}
		modelOpts := make([]map[string]any, 0, len(models))
		for _, m := range models {
			modelOpts = append(modelOpts, map[string]any{"value": strconv.FormatUint(m.ID, 10), "label": m.ModelName})
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"assistants": assistantOpts, "models": modelOpts}})
	}).Name("ai.usage.filters").Summary("List filter options for AI usage analytics and call logs").SkipPermission().Schema(route.TypedSchema[struct{}, map[string]any]())

	kit.Admin().Group.Get("/ai/usage/stats", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "ai.usage.list") {
			return ctx.Error(403, "Permission denied")
		}
		q := ctx.Request().URL.Query()
		filter := service.UsageStatsFilter{
			Granularity: strings.TrimSpace(q.Get("granularity")),
			GroupBy:     strings.TrimSpace(q.Get("group_by")),
			Source:      strings.TrimSpace(q.Get("source")),
		}
		if raw := strings.TrimSpace(q.Get("start")); raw != "" {
			if parsed, err := parseQueryTime(raw, false); err == nil {
				filter.Start = parsed
			}
		}
		if raw := strings.TrimSpace(q.Get("end")); raw != "" {
			if parsed, err := parseQueryTime(raw, true); err == nil {
				filter.End = parsed
			}
		}
		if id, err := strconv.ParseUint(strings.TrimSpace(q.Get("provider_id")), 10, 64); err == nil {
			filter.ProviderID = id
		}
		if id, err := strconv.ParseUint(strings.TrimSpace(q.Get("model_id")), 10, 64); err == nil {
			filter.ModelID = id
		}
		if id, err := strconv.ParseUint(strings.TrimSpace(q.Get("assistant_id")), 10, 64); err == nil {
			filter.AssistantID = id
		}
		stats, err := state.UsageStats(ctx.Context(), filter)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": stats})
	}).Name("ai.usage.stats").Summary("Multi-dimensional AI usage statistics").SkipPermission().Schema(route.TypedSchema[usageStatsQuery, map[string]any]())

	return aula.Resource[model.Usage](kit, "ai.usage", "/ai/usage").
		Summary("Usage").
		Label("Usage", "ai.usage").
		Search("ModelName", "OwnerID", "Error").
		Filters(
			filter.Eq[uint64]("assistant_id"),
			filter.Eq[uint64]("model_id"),
			filter.Eq[string]("source"),
			filter.Eq[string]("status"),
		).
		DateRange("created_at", "CreatedAt").
		CRUD(func(builder *crud.Builder[model.Usage, *oro.ModelQuery[model.Usage]]) {
			builder.Actions(crud.ListAction, crud.ShowAction)
			builder.ListQuery(func(_ *crud.Context[model.Usage], query *oro.ModelQuery[model.Usage]) (*oro.ModelQuery[model.Usage], error) {
				return query.OrderByDesc("ID"), nil
			})
			builder.TransformMap(func(ctx *crud.Context[model.Usage], row *model.Usage) core.Map {
				names := usageRowNames(ctx, kit, row)
				ownerName := names.owners[row.OwnerID]
				if ownerName == "" {
					ownerName = row.OwnerID
				}
				total := row.TotalTokens
				if total == 0 {
					total = row.PromptTokens + row.CompletionTokens
				}
				status := row.Status
				if status == "" {
					if row.Error != "" {
						status = "error"
					} else {
						status = "success"
					}
				}
				ttftDisplay := formatDurationMs(row.TTFTMs)
				durationMs := row.Duration.Milliseconds()
				durationDisplay := formatDurationMs(durationMs)
				if durationMs == 0 && row.Duration > 0 {
					durationDisplay = "<1 ms"
				}
				return core.Map{
					"id":                        row.ID,
					"created_at":                row.CreatedAt,
					"owner_id":                  row.OwnerID,
					"owner_name":                ownerName,
					"session_id":                row.SessionID,
					"assistant_id":              row.AssistantID,
					"assistant_name":            names.assistants[strconv.FormatUint(row.AssistantID, 10)],
					"provider_id":               row.ProviderID,
					"provider_name":             names.providers[strconv.FormatUint(row.ProviderID, 10)],
					"model_id":                  row.ModelID,
					"model":                     row.ModelName,
					"source":                    row.Source,
					"status":                    status,
					"prompt_tokens":             row.PromptTokens,
					"prompt_tokens_display":     formatCompactCount(row.PromptTokens),
					"cached_tokens":             row.CachedTokens,
					"cached_tokens_display":     formatCacheHitDisplay(row.CachedTokens, row.PromptTokens),
					"completion_tokens":         row.CompletionTokens,
					"completion_tokens_display": formatCompactCount(row.CompletionTokens),
					"total_tokens":              total,
					"total_tokens_display":      formatCompactCount(total),
					"ttft_ms":                   row.TTFTMs,
					"ttft_display":              ttftDisplay,
					"duration_ms":               durationMs,
					"duration_display":          durationDisplay,
					"error":                     row.Error,
				}
			}, crud.ListAction, crud.ShowAction)
		}).Register()
}

type relatedNames struct {
	owners, assistants, providers map[string]string
}

func usageRowNames(ctx *crud.Context[model.Usage], kit *aula.Kit, row *model.Usage) *relatedNames {
	const key = "ai.usage.names"
	if cached, ok := ctx.Locals(key).(*relatedNames); ok && cached != nil {
		return cached
	}
	rows := ctx.ListModels()
	if len(rows) == 0 {
		rows = []*model.Usage{row}
	}
	var ids relatedNameIDs
	for _, row := range rows {
		ids.add(row.OwnerID, row.AssistantID, row.ProviderID)
	}
	cache := ids.load(ctx.Context.Context(), kit)
	ctx.Locals(key, cache)
	return cache
}

type relatedNameIDs struct {
	owners, assistants, providers []uint64
}

func (ids *relatedNameIDs) add(owner string, assistant, provider uint64) {
	if id, err := strconv.ParseUint(owner, 10, 64); err == nil && id != 0 {
		ids.owners = append(ids.owners, id)
	}
	if assistant != 0 {
		ids.assistants = append(ids.assistants, assistant)
	}
	if provider != 0 {
		ids.providers = append(ids.providers, provider)
	}
}

func (ids *relatedNameIDs) load(ctx context.Context, kit *aula.Kit) *relatedNames {
	cache := &relatedNames{}
	if len(ids.owners) > 0 {
		cache.owners, _ = aula.Request(ctx, kit, systemContract.AdminNames, systemContract.AdminNamesInput{IDs: ids.owners})
	}
	cache.assistants, _ = aula.NamesByID[model.Assistant](kit, "Name", ids.assistants...)(ctx)
	cache.providers, _ = aula.NamesByID[model.Provider](kit, "Name", ids.providers...)(ctx)
	return cache
}

func parseQueryTime(raw string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			return t.UTC().Add(24*time.Hour - time.Nanosecond), nil
		}
		return t.UTC(), nil
	}
	return time.Time{}, errors.New("invalid date")
}

func trimZeroDecimal(raw string) string {
	if !strings.Contains(raw, ".") {
		return raw
	}
	raw = strings.TrimRight(raw, "0")
	return strings.TrimRight(raw, ".")
}

func formatCompactCount(n int64) string {
	if n < 0 {
		return "-" + formatCompactCount(-n)
	}
	switch {
	case n >= 1_000_000_000:
		return trimZeroDecimal(fmt.Sprintf("%.1f", float64(n)/1_000_000_000)) + "B"
	case n >= 1_000_000:
		return trimZeroDecimal(fmt.Sprintf("%.1f", float64(n)/1_000_000)) + "M"
	case n >= 1_000:
		return trimZeroDecimal(fmt.Sprintf("%.1f", float64(n)/1_000)) + "k"
	default:
		return strconv.FormatInt(n, 10)
	}
}

func formatDurationMs(ms int64) string {
	if ms <= 0 {
		return "-"
	}
	switch {
	case ms < 1_000:
		return fmt.Sprintf("%d ms", ms)
	case ms < 10_000:
		return trimZeroDecimal(fmt.Sprintf("%.2f", float64(ms)/1_000)) + " s"
	case ms < 60_000:
		return trimZeroDecimal(fmt.Sprintf("%.1f", float64(ms)/1_000)) + " s"
	case ms < 3_600_000:
		totalSec := int64(math.Round(float64(ms) / 1_000))
		min := totalSec / 60
		sec := totalSec % 60
		if sec == 0 {
			return fmt.Sprintf("%dm", min)
		}
		return fmt.Sprintf("%dm %ds", min, sec)
	default:
		totalMin := int64(math.Round(float64(ms) / 60_000))
		hr := totalMin / 60
		min := totalMin % 60
		if min == 0 {
			return fmt.Sprintf("%dh", hr)
		}
		return fmt.Sprintf("%dh %dm", hr, min)
	}
}

func formatCacheHitDisplay(cached, prompt int64) string {
	if prompt <= 0 || cached <= 0 {
		return "-"
	}
	rate := math.Round(float64(cached)*1000/float64(prompt)) / 10
	if rate > 100 {
		rate = 100
	}
	return fmt.Sprintf("%s%% (%s)", trimZeroDecimal(fmt.Sprintf("%.1f", rate)), formatCompactCount(cached))
}
