package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/duxweb/aula"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

// RecordUsage persists a usage record and broadcasts ai.usage.recorded.
func (state *Service) RecordUsage(ctx context.Context, usage model.Usage, caller aula.Caller) error {
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	if usage.APIKeyID == 0 && caller.Extra != nil {
		switch v := caller.Extra["api_key_id"].(type) {
		case uint64:
			usage.APIKeyID = v
		case int64:
			if v > 0 {
				usage.APIKeyID = uint64(v)
			}
		case int:
			if v > 0 {
				usage.APIKeyID = uint64(v)
			}
		case float64:
			if v > 0 {
				usage.APIKeyID = uint64(v)
			}
		}
	}
	if usage.Source == "" {
		usage.Source = "admin_chat"
	}
	if usage.Status == "" {
		if usage.Error != "" {
			usage.Status = "error"
		} else {
			usage.Status = "success"
		}
	}
	if _, err := state.Kit.DB().Use[model.Usage]().Create(ctx, &usage); err != nil {
		return err
	}
	_ = state.Kit.Events().Emit(ctx, aiContract.UsageRecorded, aiContract.UsageEvent{
		Caller:           caller,
		AssistantID:      usage.AssistantID,
		ProviderID:       usage.ProviderID,
		ModelID:          usage.ModelID,
		ModelName:        usage.ModelName,
		Source:           usage.Source,
		Status:           usage.Status,
		PromptTokens:     usage.PromptTokens,
		CachedTokens:     usage.CachedTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
		TTFTMs:           usage.TTFTMs,
		DurationMs:       usage.Duration.Milliseconds(),
	})
	return nil
}

// UsageStatsFilter scopes the multi-dimensional usage dashboard query.
type UsageStatsFilter struct {
	Start       time.Time
	End         time.Time
	Granularity string // "hour" | "day" | "week" | "month"
	GroupBy     string // "" | "total" | "model" | "assistant" | "source"
	ProviderID  uint64
	ModelID     uint64
	AssistantID uint64
	Source      string
}

type UsageSummary struct {
	Requests         int64   `json:"requests"`
	RequestsDelta    float64 `json:"requests_delta"`
	PromptTokens     int64   `json:"prompt_tokens"`
	CachedTokens     int64   `json:"cached_tokens"`
	CacheHitRate     float64 `json:"cache_hit_rate"`
	CompletionTokens int64   `json:"completion_tokens"`
	TotalTokens      int64   `json:"total_tokens"`
	TokensDelta      float64 `json:"tokens_delta"`
	AvgDurationMs    int64   `json:"avg_duration_ms"`
	P95DurationMs    int64   `json:"p95_duration_ms"`
	AvgTTFTMs        int64   `json:"avg_ttft_ms"`
	P95TTFTMs        int64   `json:"p95_ttft_ms"`
	TokensPerSec     float64 `json:"tokens_per_sec"`
	SuccessRate      float64 `json:"success_rate"`
	ErrorCount       int64   `json:"error_count"`
	ActiveCallers    int     `json:"active_callers"`
}

type UsageTrendPoint struct {
	Key              string `json:"key"`
	Label            string `json:"label"`
	Requests         int64  `json:"requests"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CachedTokens     int64  `json:"cached_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	AvgDurationMs    int64  `json:"avg_duration_ms"`
	AvgTTFTMs        int64  `json:"avg_ttft_ms"`
	Errors           int64  `json:"errors"`

	durationSum int64
	ttftSum     int64
	ttftCount   int64
}

type UsageTrendSeriesPoint struct {
	Key           string `json:"key"`
	Label         string `json:"label"`
	Series        string `json:"series"`
	Requests      int64  `json:"requests"`
	TotalTokens   int64  `json:"total_tokens"`
	AvgDurationMs int64  `json:"avg_duration_ms"`
	AvgTTFTMs     int64  `json:"avg_ttft_ms"`
}

type UsageDimensionItem struct {
	Key           string  `json:"key"`
	Label         string  `json:"label"`
	Requests      int64   `json:"requests"`
	PromptTokens  int64   `json:"prompt_tokens"`
	Completion    int64   `json:"completion_tokens"`
	TotalTokens   int64   `json:"total_tokens"`
	AvgDurationMs int64   `json:"avg_duration_ms"`
	AvgTTFTMs     int64   `json:"avg_ttft_ms"`
	ErrorRate     float64 `json:"error_rate"`
}

type HeatmapCell struct {
	Row   int    `json:"row"`
	Col   int    `json:"col"`
	Value int64  `json:"value"`
	Label string `json:"label,omitempty"`
}

type HeatmapData struct {
	Rows    []string      `json:"rows"`
	Columns []string      `json:"columns"`
	Cells   []HeatmapCell `json:"cells"`
}

type UsageStatsResult struct {
	Granularity     string                  `json:"granularity"`
	GroupBy         string                  `json:"group_by"`
	Start           time.Time               `json:"start"`
	End             time.Time               `json:"end"`
	Summary         UsageSummary            `json:"summary"`
	Trend           []UsageTrendPoint       `json:"trend"`
	TrendSeries     []UsageTrendSeriesPoint `json:"trend_series,omitempty"`
	ByModel         []UsageDimensionItem    `json:"by_model"`
	ByProvider      []UsageDimensionItem    `json:"by_provider"`
	ByAssistant     []UsageDimensionItem    `json:"by_assistant"`
	BySource        []UsageDimensionItem    `json:"by_source"`
	CalendarHeatmap HeatmapData             `json:"calendar_heatmap"`
	HourlyHeatmap   HeatmapData             `json:"hourly_heatmap"`
}

// UsageStats computes multi-dimensional usage analytics in a dialect-agnostic way.
func (state *Service) UsageStats(ctx context.Context, filter UsageStatsFilter) (*UsageStatsResult, error) {
	now := time.Now().UTC()
	if filter.End.IsZero() {
		filter.End = now
	}
	if filter.Start.IsZero() || !filter.Start.Before(filter.End) {
		filter.Start = filter.End.AddDate(0, 0, -7)
	}
	span := filter.End.Sub(filter.Start)
	granularity := filter.Granularity
	if granularity != "hour" && granularity != "day" && granularity != "week" && granularity != "month" {
		switch {
		case span <= 48*time.Hour:
			granularity = "hour"
		case span <= 90*24*time.Hour:
			granularity = "day"
		case span <= 365*24*time.Hour:
			granularity = "week"
		default:
			granularity = "month"
		}
	}
	granularity = trendGranularity(filter.Start, filter.End, granularity)
	if granularity == "" {
		return nil, inputError(400, "Usage range exceeds 400 monthly buckets")
	}
	groupBy := filter.GroupBy
	if groupBy != "model" && groupBy != "assistant" && groupBy != "source" {
		groupBy = "total"
	}

	prevStart := filter.Start.Add(-span)
	rawCalStart := now.AddDate(0, 0, -363)
	calendarStart := time.Date(rawCalStart.Year(), rawCalStart.Month(), rawCalStart.Day(), 0, 0, 0, 0, time.UTC)

	db := state.Kit.DB()
	dialectName := ""
	if d, err := db.Dialect(); err == nil && d != nil {
		dialectName = d.Name()
	}

	const (
		totalTokensExpr = "CASE WHEN total_tokens > 0 THEN total_tokens ELSE prompt_tokens + completion_tokens END"
		errorFlagExpr   = "CASE WHEN status = 'error' OR (error IS NOT NULL AND error <> '') THEN 1 ELSE 0 END"
	)
	durMsExpr := sqlUsageDurationMsExpr(dialectName)

	scopedUsage := func(start, end time.Time, inclusiveEnd bool) *oro.TableQuery {
		q := db.Table("ai_usage").Where(oro.Field("created_at").Gte(start))
		if inclusiveEnd {
			q = q.Where(oro.Field("created_at").Lte(end))
		} else {
			q = q.Where(oro.Field("created_at").Lt(end))
		}
		if filter.ProviderID != 0 {
			q = q.Where("provider_id", filter.ProviderID)
		}
		if filter.ModelID != 0 {
			q = q.Where("model_id", filter.ModelID)
		}
		if filter.AssistantID != 0 {
			q = q.Where("assistant_id", filter.AssistantID)
		}
		if filter.Source != "" {
			q = q.Where("source", filter.Source)
		}
		return q
	}

	// 1. Previous period totals for delta %.
	prevRow, err := scopedUsage(prevStart, filter.Start, false).
		Select(
			oro.Raw("COUNT(*) AS reqs"),
			oro.Raw("COALESCE(SUM("+totalTokensExpr+"), 0) AS total_tokens"),
		).
		First(ctx)
	if err != nil {
		return nil, err
	}
	prevRequests := parseInt64Any(prevRow["reqs"])
	prevTotal := parseInt64Any(prevRow["total_tokens"])

	// 2. Current period summary aggregates.
	sumRow, err := scopedUsage(filter.Start, filter.End, true).
		Select(
			oro.Raw("COUNT(*) AS reqs"),
			oro.Raw("COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens"),
			oro.Raw("COALESCE(SUM(cached_tokens), 0) AS cached_tokens"),
			oro.Raw("COALESCE(SUM(completion_tokens), 0) AS completion_tokens"),
			oro.Raw("COALESCE(SUM("+totalTokensExpr+"), 0) AS total_tokens"),
			oro.Raw("COALESCE(SUM("+durMsExpr+"), 0) AS duration_ms"),
			oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN ttft_ms ELSE 0 END), 0) AS ttft_ms"),
			oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN 1 ELSE 0 END), 0) AS ttft_cnt"),
			oro.Raw("COALESCE(SUM("+errorFlagExpr+"), 0) AS errors"),
			oro.Raw("COUNT(DISTINCT CASE WHEN owner_id <> '' THEN owner_id ELSE NULL END) AS active_callers"),
		).
		First(ctx)
	if err != nil {
		return nil, err
	}

	curRequests := parseInt64Any(sumRow["reqs"])
	curPrompt := parseInt64Any(sumRow["prompt_tokens"])
	curCached := parseInt64Any(sumRow["cached_tokens"])
	curCompletion := parseInt64Any(sumRow["completion_tokens"])
	curTotal := parseInt64Any(sumRow["total_tokens"])
	curDurationMs := parseInt64Any(sumRow["duration_ms"])
	curTTFTMs := parseInt64Any(sumRow["ttft_ms"])
	curTTFTCount := parseInt64Any(sumRow["ttft_cnt"])
	curErrors := parseInt64Any(sumRow["errors"])
	activeCallers := int(parseInt64Any(sumRow["active_callers"]))

	summary := UsageSummary{
		Requests:         curRequests,
		RequestsDelta:    percentDelta(curRequests, prevRequests),
		PromptTokens:     curPrompt,
		CachedTokens:     curCached,
		CompletionTokens: curCompletion,
		TotalTokens:      curTotal,
		TokensDelta:      percentDelta(curTotal, prevTotal),
		ErrorCount:       curErrors,
		ActiveCallers:    activeCallers,
		SuccessRate:      100,
	}
	if curPrompt > 0 && curCached > 0 {
		rate := math.Round(float64(curCached)*1000/float64(curPrompt)) / 10
		if rate > 100 {
			rate = 100
		}
		summary.CacheHitRate = rate
	}
	if curRequests > 0 {
		summary.AvgDurationMs = curDurationMs / curRequests
		summary.SuccessRate = math.Round(float64(curRequests-curErrors)*1000/float64(curRequests)) / 10
		idx := max(min(int(math.Ceil(float64(curRequests)*0.95))-1, int(curRequests)-1), 0)
		if p95Row, err := scopedUsage(filter.Start, filter.End, true).
			Select("duration").
			OrderBy("duration").
			Limit(1).
			Offset(idx).
			First(ctx); err == nil && p95Row != nil {
			summary.P95DurationMs = time.Duration(parseInt64Any(p95Row["duration"])).Milliseconds()
		}
	}
	if curTTFTCount > 0 {
		summary.AvgTTFTMs = curTTFTMs / curTTFTCount
		idx := max(min(int(math.Ceil(float64(curTTFTCount)*0.95))-1, int(curTTFTCount)-1), 0)
		if p95Row, err := scopedUsage(filter.Start, filter.End, true).
			Select("ttft_ms").
			Where(oro.Field("ttft_ms").Gt(0)).
			OrderBy("ttft_ms").
			Limit(1).
			Offset(idx).
			First(ctx); err == nil && p95Row != nil {
			summary.P95TTFTMs = parseInt64Any(p95Row["ttft_ms"])
		}
	}
	if curCompletion > 0 && curDurationMs > 0 {
		summary.TokensPerSec = math.Round(float64(curCompletion)*10000/float64(curDurationMs)) / 10
	}

	// 3. 52-week calendar heatmap via SQL GROUP BY day.
	calDayExpr, err := sqlUsageBucketExpr(dialectName, "day")
	if err != nil {
		return nil, err
	}
	calRows, err := scopedUsage(calendarStart, now, true).
		Select(
			oro.Raw(calDayExpr+" AS day_key"),
			oro.Raw("COUNT(*) AS cnt"),
		).
		GroupBy("day_key").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	calDayCounts := make(map[string]int64, len(calRows))
	for _, row := range calRows {
		if key := usageStringAny(row["day_key"]); key != "" {
			calDayCounts[key] += parseInt64Any(row["cnt"])
		}
	}

	// 4. 7x24 weekday x hour heatmap via SQL GROUP BY dow, hr.
	var hourly [7][24]int64
	if curRequests > 0 {
		dowExpr, hrExpr := sqlUsageHourlyExpr(dialectName)
		hourRows, err := scopedUsage(filter.Start, filter.End, true).
			Select(
				oro.Raw(dowExpr+" AS dow"),
				oro.Raw(hrExpr+" AS hr"),
				oro.Raw("COUNT(*) AS cnt"),
			).
			GroupBy("dow", "hr").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range hourRows {
			dow := int(parseInt64Any(row["dow"]))
			hr := int(parseInt64Any(row["hr"]))
			if dow >= 0 && dow < 7 && hr >= 0 && hr < 24 {
				wd := (dow + 6) % 7
				hourly[wd][hr] += parseInt64Any(row["cnt"])
			}
		}
	}

	// 5. Lookup tables for provider and assistant display names.
	providerNames := map[uint64]string{}
	if providers, err := db.Use[model.Provider]().Select("ID", "Name").Get(ctx); err == nil {
		for _, p := range providers {
			providerNames[p.ID] = p.Name
		}
	}
	assistantNames := map[uint64]string{}
	if assistants, err := db.Use[model.Assistant]().Select("ID", "Name").Get(ctx); err == nil {
		for _, a := range assistants {
			assistantNames[a.ID] = a.Name
		}
	}

	// 6. Timeseries trend (for "week", group by day in SQL and roll up to ISO weeks in Go).
	trendMap := map[string]*UsageTrendPoint{}
	if curRequests > 0 {
		sqlGran := granularity
		if granularity == "week" {
			sqlGran = "day"
		}
		bucketExpr, err := sqlUsageBucketExpr(dialectName, sqlGran)
		if err != nil {
			return nil, err
		}
		trendRows, err := scopedUsage(filter.Start, filter.End, true).
			Select(
				oro.Raw(bucketExpr+" AS bucket_key"),
				oro.Raw("COUNT(*) AS reqs"),
				oro.Raw("COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens"),
				oro.Raw("COALESCE(SUM(cached_tokens), 0) AS cached_tokens"),
				oro.Raw("COALESCE(SUM(completion_tokens), 0) AS completion_tokens"),
				oro.Raw("COALESCE(SUM("+totalTokensExpr+"), 0) AS total_tokens"),
				oro.Raw("COALESCE(SUM("+durMsExpr+"), 0) AS duration_ms"),
				oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN ttft_ms ELSE 0 END), 0) AS ttft_ms"),
				oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN 1 ELSE 0 END), 0) AS ttft_cnt"),
				oro.Raw("COALESCE(SUM("+errorFlagExpr+"), 0) AS errors"),
			).
			GroupBy("bucket_key").
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range trendRows {
			rawKey := usageStringAny(row["bucket_key"])
			bKey, bLabel, ok := resolveUsageBucket(rawKey, granularity)
			if !ok {
				continue
			}
			pt := trendMap[bKey]
			if pt == nil {
				pt = &UsageTrendPoint{Key: bKey, Label: bLabel}
				trendMap[bKey] = pt
			}
			pt.Requests += parseInt64Any(row["reqs"])
			pt.PromptTokens += parseInt64Any(row["prompt_tokens"])
			pt.CachedTokens += parseInt64Any(row["cached_tokens"])
			pt.CompletionTokens += parseInt64Any(row["completion_tokens"])
			pt.TotalTokens += parseInt64Any(row["total_tokens"])
			pt.durationSum += parseInt64Any(row["duration_ms"])
			pt.ttftSum += parseInt64Any(row["ttft_ms"])
			pt.ttftCount += parseInt64Any(row["ttft_cnt"])
			pt.Errors += parseInt64Any(row["errors"])
		}
	}
	for _, pt := range trendMap {
		if pt.Requests > 0 {
			pt.AvgDurationMs = pt.durationSum / pt.Requests
		}
		if pt.ttftCount > 0 {
			pt.AvgTTFTMs = pt.ttftSum / pt.ttftCount
		}
	}
	trend := buildTrendSeries(filter.Start, filter.End, granularity, trendMap)

	// 7. Grouped trend series (when groupBy != "total").
	var trendSeries []UsageTrendSeriesPoint
	if groupBy != "total" && curRequests > 0 {
		type seriesBucket struct {
			requests    int64
			totalTokens int64
			durationSum int64
			ttftSum     int64
			ttftCount   int64
		}
		seriesByBucket := map[string]map[string]*seriesBucket{}
		seriesTotals := map[string]int64{}

		sqlGran := granularity
		if granularity == "week" {
			sqlGran = "day"
		}
		bucketExpr, err := sqlUsageBucketExpr(dialectName, sqlGran)
		if err != nil {
			return nil, err
		}
		seriesCol := "model_name"
		switch groupBy {
		case "assistant":
			seriesCol = "assistant_id"
		case "source":
			seriesCol = "source"
		}
		seriesRows, err := scopedUsage(filter.Start, filter.End, true).
			Select(
				oro.Raw(bucketExpr+" AS bucket_key"),
				seriesCol,
				oro.Raw("COUNT(*) AS reqs"),
				oro.Raw("COALESCE(SUM("+totalTokensExpr+"), 0) AS total_tokens"),
				oro.Raw("COALESCE(SUM("+durMsExpr+"), 0) AS duration_ms"),
				oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN ttft_ms ELSE 0 END), 0) AS ttft_ms"),
				oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN 1 ELSE 0 END), 0) AS ttft_cnt"),
				oro.Raw("COALESCE(SUM(CASE WHEN ("+totalTokensExpr+") > 0 THEN ("+totalTokensExpr+") ELSE 1 END), 0) AS score"),
			).
			GroupBy("bucket_key", seriesCol).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range seriesRows {
			rawKey := usageStringAny(row["bucket_key"])
			bKey, _, ok := resolveUsageBucket(rawKey, granularity)
			if !ok {
				continue
			}
			var seriesName string
			switch groupBy {
			case "assistant":
				aid := parseUint64Any(row["assistant_id"])
				if aid == 0 {
					seriesName = "-"
				} else if name := assistantNames[aid]; name != "" {
					seriesName = name
				} else {
					seriesName = fmt.Sprintf("#%d", aid)
				}
			case "source":
				seriesName = usageStringAny(row["source"])
				if seriesName == "" {
					seriesName = "admin_chat"
				}
			default:
				seriesName = usageStringAny(row["model_name"])
				if seriesName == "" {
					seriesName = "unknown"
				}
			}
			bucketMap := seriesByBucket[bKey]
			if bucketMap == nil {
				bucketMap = map[string]*seriesBucket{}
				seriesByBucket[bKey] = bucketMap
			}
			sb := bucketMap[seriesName]
			if sb == nil {
				sb = &seriesBucket{}
				bucketMap[seriesName] = sb
			}
			sb.requests += parseInt64Any(row["reqs"])
			sb.totalTokens += parseInt64Any(row["total_tokens"])
			sb.durationSum += parseInt64Any(row["duration_ms"])
			sb.ttftSum += parseInt64Any(row["ttft_ms"])
			sb.ttftCount += parseInt64Any(row["ttft_cnt"])
			seriesTotals[seriesName] += parseInt64Any(row["score"])
		}

		if len(seriesTotals) > 0 {
			type ranked struct {
				name  string
				score int64
			}
			list := make([]ranked, 0, len(seriesTotals))
			for name, score := range seriesTotals {
				list = append(list, ranked{name: name, score: score})
			}
			sort.Slice(list, func(i, j int) bool {
				if list[i].score != list[j].score {
					return list[i].score > list[j].score
				}
				return list[i].name < list[j].name
			})
			if len(list) > 5 {
				list = list[:5]
			}
			topNames := make([]string, len(list))
			for i, item := range list {
				topNames[i] = item.name
			}
			trendSeries = make([]UsageTrendSeriesPoint, 0, len(trend)*len(topNames))
			for _, pt := range trend {
				bucketMap := seriesByBucket[pt.Key]
				for _, name := range topNames {
					entry := UsageTrendSeriesPoint{Key: pt.Key, Label: pt.Label, Series: name}
					if bucketMap != nil {
						if sb := bucketMap[name]; sb != nil {
							entry.Requests = sb.requests
							entry.TotalTokens = sb.totalTokens
							if sb.requests > 0 {
								entry.AvgDurationMs = sb.durationSum / sb.requests
							}
							if sb.ttftCount > 0 {
								entry.AvgTTFTMs = sb.ttftSum / sb.ttftCount
							}
						}
					}
					trendSeries = append(trendSeries, entry)
				}
			}
		}
	}

	// 8. Dimension breakdowns via SQL GROUP BY.
	type agg struct {
		label      string
		requests   int64
		prompt     int64
		completion int64
		total      int64
		durationMs int64
		ttftMs     int64
		ttftCount  int64
		errors     int64
	}
	toDimList := func(m map[string]*agg) []UsageDimensionItem {
		out := make([]UsageDimensionItem, 0, len(m))
		for key, item := range m {
			var avgDur, avgTTFT int64
			var errRate float64
			if item.requests > 0 {
				avgDur = item.durationMs / item.requests
				errRate = math.Round(float64(item.errors)*1000/float64(item.requests)) / 10
			}
			if item.ttftCount > 0 {
				avgTTFT = item.ttftMs / item.ttftCount
			}
			out = append(out, UsageDimensionItem{
				Key:           key,
				Label:         item.label,
				Requests:      item.requests,
				PromptTokens:  item.prompt,
				Completion:    item.completion,
				TotalTokens:   item.total,
				AvgDurationMs: avgDur,
				AvgTTFTMs:     avgTTFT,
				ErrorRate:     errRate,
			})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].TotalTokens != out[j].TotalTokens {
				return out[i].TotalTokens > out[j].TotalTokens
			}
			return out[i].Requests > out[j].Requests
		})
		return out
	}

	queryDimension := func(groupCol string, nonZeroOnly bool, keyLabel func(row oro.Map) (string, string)) ([]UsageDimensionItem, error) {
		if curRequests == 0 {
			return []UsageDimensionItem{}, nil
		}
		q := scopedUsage(filter.Start, filter.End, true)
		if nonZeroOnly {
			q = q.Where(groupCol, "!=", 0)
		}
		rows, err := q.
			Select(
				groupCol,
				oro.Raw("COUNT(*) AS reqs"),
				oro.Raw("COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens"),
				oro.Raw("COALESCE(SUM(completion_tokens), 0) AS completion_tokens"),
				oro.Raw("COALESCE(SUM("+totalTokensExpr+"), 0) AS total_tokens"),
				oro.Raw("COALESCE(SUM("+durMsExpr+"), 0) AS duration_ms"),
				oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN ttft_ms ELSE 0 END), 0) AS ttft_ms"),
				oro.Raw("COALESCE(SUM(CASE WHEN ttft_ms > 0 THEN 1 ELSE 0 END), 0) AS ttft_cnt"),
				oro.Raw("COALESCE(SUM("+errorFlagExpr+"), 0) AS errors"),
			).
			GroupBy(groupCol).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		m := make(map[string]*agg, len(rows))
		for _, row := range rows {
			key, label := keyLabel(row)
			item := m[key]
			if item == nil {
				item = &agg{label: label}
				m[key] = item
			}
			item.requests += parseInt64Any(row["reqs"])
			item.prompt += parseInt64Any(row["prompt_tokens"])
			item.completion += parseInt64Any(row["completion_tokens"])
			item.total += parseInt64Any(row["total_tokens"])
			item.durationMs += parseInt64Any(row["duration_ms"])
			item.ttftMs += parseInt64Any(row["ttft_ms"])
			item.ttftCount += parseInt64Any(row["ttft_cnt"])
			item.errors += parseInt64Any(row["errors"])
		}
		return toDimList(m), nil
	}

	byModel, err := queryDimension("model_name", false, func(row oro.Map) (string, string) {
		name := usageStringAny(row["model_name"])
		if name == "" {
			name = "unknown"
		}
		return name, name
	})
	if err != nil {
		return nil, err
	}
	byProvider, err := queryDimension("provider_id", false, func(row oro.Map) (string, string) {
		pid := parseUint64Any(row["provider_id"])
		label := providerNames[pid]
		if label == "" {
			label = fmt.Sprintf("#%d", pid)
		}
		return fmt.Sprint(pid), label
	})
	if err != nil {
		return nil, err
	}
	byAssistant, err := queryDimension("assistant_id", true, func(row oro.Map) (string, string) {
		aid := parseUint64Any(row["assistant_id"])
		label := assistantNames[aid]
		if label == "" {
			label = fmt.Sprintf("#%d", aid)
		}
		return fmt.Sprint(aid), label
	})
	if err != nil {
		return nil, err
	}
	bySource, err := queryDimension("source", false, func(row oro.Map) (string, string) {
		src := usageStringAny(row["source"])
		if src == "" {
			src = "admin_chat"
		}
		return src, src
	})
	if err != nil {
		return nil, err
	}

	return &UsageStatsResult{
		Granularity:     granularity,
		GroupBy:         groupBy,
		Start:           filter.Start,
		End:             filter.End,
		Summary:         summary,
		Trend:           trend,
		TrendSeries:     trendSeries,
		ByModel:         byModel,
		ByProvider:      byProvider,
		ByAssistant:     byAssistant,
		BySource:        bySource,
		CalendarHeatmap: buildCalendarHeatmap(now, calDayCounts),
		HourlyHeatmap:   buildHourlyHeatmap(hourly),
	}, nil
}

func sqlUsageDurationMsExpr(dialectName string) string {
	if oro.IsMySQL(dialectName) {
		return "(duration DIV 1000000)"
	}
	return "(duration / 1000000)"
}

const mysqlUTCCreatedAt = "IFNULL(CONVERT_TZ(created_at, @@session.time_zone, '+00:00'), created_at)"

func sqlUsageBucketExpr(dialectName, granularity string) (string, error) {
	return oro.Time("created_at").BucketSQL(dialectName, granularity, oro.TimeBucketOptions{UTC: true, Compact: true})
}

func sqlUsageHourlyExpr(dialectName string) (string, string) {
	switch oro.NormalizeDialectName(dialectName) {
	case oro.DialectMySQL:
		return "(DAYOFWEEK(" + mysqlUTCCreatedAt + ") - 1)", "HOUR(" + mysqlUTCCreatedAt + ")"
	case oro.DialectPgSQL:
		return "CAST(EXTRACT(DOW FROM (created_at AT TIME ZONE 'UTC')) AS INTEGER)", "CAST(EXTRACT(HOUR FROM (created_at AT TIME ZONE 'UTC')) AS INTEGER)"
	default:
		return "CAST(COALESCE(strftime('%w', created_at), strftime('%w', substr(created_at, 1, 19))) AS INTEGER)", "CAST(COALESCE(strftime('%H', created_at), strftime('%H', substr(created_at, 1, 19))) AS INTEGER)"
	}
}

func resolveUsageBucket(rawKey, granularity string) (string, string, bool) {
	if rawKey == "" {
		return "", "", false
	}
	switch granularity {
	case "hour":
		t, err := time.Parse("2006-01-02 15", rawKey)
		if err != nil {
			return "", "", false
		}
		k, l := bucketFor(t, "hour")
		return k, l, true
	case "week":
		t, err := time.Parse("2006-01-02", rawKey)
		if err != nil {
			return "", "", false
		}
		k, l := bucketFor(t, "week")
		return k, l, true
	case "month":
		t, err := time.Parse("2006-01", rawKey)
		if err != nil {
			return "", "", false
		}
		k, l := bucketFor(t, "month")
		return k, l, true
	default:
		t, err := time.Parse("2006-01-02", rawKey)
		if err != nil {
			return "", "", false
		}
		k, l := bucketFor(t, "day")
		return k, l, true
	}
}

func usageStringAny(v any) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	default:
		return fmt.Sprint(s)
	}
}

func percentDelta(current, previous int64) float64 {
	if previous == 0 {
		if current == 0 {
			return 0
		}
		return 100
	}
	return math.Round(float64(current-previous)*1000/float64(previous)) / 10
}

func bucketFor(t time.Time, granularity string) (string, string) {
	switch granularity {
	case "hour":
		return t.Format("2006-01-02 15"), t.Format("01-02 15:00")
	case "week":
		year, week := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week), fmt.Sprintf("W%02d", week)
	case "month":
		return t.Format("2006-01"), t.Format("2006-01")
	default:
		return t.Format("2006-01-02"), t.Format("01-02")
	}
}

func bucketStart(t time.Time, granularity string) time.Time {
	u := t.UTC()
	switch granularity {
	case "hour":
		return time.Date(u.Year(), u.Month(), u.Day(), u.Hour(), 0, 0, 0, time.UTC)
	case "week":
		weekday := (int(u.Weekday()) + 6) % 7
		return time.Date(u.Year(), u.Month(), u.Day()-weekday, 0, 0, 0, 0, time.UTC)
	case "month":
		return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
	default:
		return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
	}
}

// Choose a bounded series before the SQL aggregation, counting both endpoints.
func trendGranularity(start, end time.Time, granularity string) string {
	const maxBuckets = 400
	for {
		cursor := bucketStart(start, granularity)
		var beyond time.Time
		var next string
		switch granularity {
		case "hour":
			beyond, next = cursor.Add(maxBuckets*time.Hour), "day"
		case "day":
			beyond, next = cursor.AddDate(0, 0, maxBuckets), "week"
		case "week":
			beyond, next = cursor.AddDate(0, 0, 7*maxBuckets), "month"
		case "month":
			beyond = cursor.AddDate(0, maxBuckets, 0)
		default:
			return ""
		}
		if end.Before(beyond) {
			return granularity
		}
		granularity = next
	}
}

func buildTrendSeries(start, end time.Time, granularity string, buckets map[string]*UsageTrendPoint) []UsageTrendPoint {
	seen := map[string]bool{}
	var out []UsageTrendPoint
	cursor := bucketStart(start, granularity)
	endBucket := bucketStart(end, granularity)
	for !cursor.After(endBucket) {
		key, label := bucketFor(cursor, granularity)
		if !seen[key] {
			seen[key] = true
			if existing := buckets[key]; existing != nil {
				out = append(out, *existing)
			} else {
				out = append(out, UsageTrendPoint{Key: key, Label: label})
			}
		}
		switch granularity {
		case "hour":
			cursor = cursor.Add(time.Hour)
		case "week":
			cursor = cursor.AddDate(0, 0, 7)
		case "month":
			cursor = cursor.AddDate(0, 1, 0)
		default:
			cursor = cursor.AddDate(0, 0, 1)
		}
	}
	return out
}

func buildCalendarHeatmap(now time.Time, counts map[string]int64) HeatmapData {
	// 52 weeks x 7 days (Mon..Sun) so LumiHeatmap fit="window" can slice any width cleanly.
	const weeks = 52
	endDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	endWeekday := (int(endDay.Weekday()) + 6) % 7 // Mon=0..Sun=6
	startMonday := endDay.AddDate(0, 0, -((weeks-1)*7 + endWeekday))
	rows := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	cols := make([]string, weeks)
	cells := make([]HeatmapCell, 0, weeks*7)
	for week := 0; week < weeks; week++ {
		weekStart := startMonday.AddDate(0, 0, week*7)
		cols[week] = weekStart.Format("01/02")
		for day := 0; day < 7; day++ {
			d := weekStart.AddDate(0, 0, day)
			if d.After(endDay) {
				continue
			}
			key := d.Format("2006-01-02")
			val := counts[key]
			cells = append(cells, HeatmapCell{
				Row:   day,
				Col:   week,
				Value: val,
				Label: fmt.Sprintf("%s · %d", key, val),
			})
		}
	}
	return HeatmapData{Rows: rows, Columns: cols, Cells: cells}
}

func buildHourlyHeatmap(hourly [7][24]int64) HeatmapData {
	rows := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	cols := make([]string, 24)
	for h := 0; h < 24; h++ {
		cols[h] = fmt.Sprintf("%02d", h)
	}
	cells := make([]HeatmapCell, 0, 7*24)
	for r := 0; r < 7; r++ {
		for c := 0; c < 24; c++ {
			val := hourly[r][c]
			cells = append(cells, HeatmapCell{
				Row:   r,
				Col:   c,
				Value: val,
				Label: fmt.Sprintf("%s %02d:00 · %d", rows[r], c, val),
			})
		}
	}
	return HeatmapData{Rows: rows, Columns: cols, Cells: cells}
}
