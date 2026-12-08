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
	groupBy := filter.GroupBy
	if groupBy != "model" && groupBy != "assistant" && groupBy != "source" {
		groupBy = "total"
	}

	prevStart := filter.Start.Add(-span)
	rawCalStart := now.AddDate(0, 0, -363)
	calendarStart := time.Date(rawCalStart.Year(), rawCalStart.Month(), rawCalStart.Day(), 0, 0, 0, 0, time.UTC)

	query := state.Kit.DB().Use[model.Usage]().
		Select("OwnerID", "AssistantID", "ProviderID", "ModelName", "Source", "Status", "PromptTokens", "CachedTokens", "CompletionTokens", "TotalTokens", "TTFTMs", "Duration", "Error", "CreatedAt").
		Where(oro.Field("CreatedAt").Gte(prevStart)).
		Where(oro.Field("CreatedAt").Lte(filter.End))
	if filter.ProviderID != 0 {
		query = query.Where("ProviderID", filter.ProviderID)
	}
	if filter.ModelID != 0 {
		query = query.Where("ModelID", filter.ModelID)
	}
	if filter.AssistantID != 0 {
		query = query.Where("AssistantID", filter.AssistantID)
	}
	if filter.Source != "" {
		query = query.Where("Source", filter.Source)
	}
	rows, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}

	calQuery := state.Kit.DB().Use[model.Usage]().
		Select("CreatedAt").
		Where(oro.Field("CreatedAt").Gte(calendarStart)).
		Where(oro.Field("CreatedAt").Lte(now))
	if filter.ProviderID != 0 {
		calQuery = calQuery.Where("ProviderID", filter.ProviderID)
	}
	if filter.ModelID != 0 {
		calQuery = calQuery.Where("ModelID", filter.ModelID)
	}
	if filter.AssistantID != 0 {
		calQuery = calQuery.Where("AssistantID", filter.AssistantID)
	}
	if filter.Source != "" {
		calQuery = calQuery.Where("Source", filter.Source)
	}
	calRows, err := calQuery.Get(ctx)
	if err != nil {
		return nil, err
	}

	providerNames := map[uint64]string{}
	if providers, err := state.Kit.DB().Use[model.Provider]().Select("ID", "Name").Get(ctx); err == nil {
		for _, p := range providers {
			providerNames[p.ID] = p.Name
		}
	}
	assistantNames := map[uint64]string{}
	if assistants, err := state.Kit.DB().Use[model.Assistant]().Select("ID", "Name").Get(ctx); err == nil {
		for _, a := range assistants {
			assistantNames[a.ID] = a.Name
		}
	}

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
	addAgg := func(m map[string]*agg, key, label string, row *model.Usage, total int64, isErr bool) {
		item := m[key]
		if item == nil {
			item = &agg{label: label}
			m[key] = item
		}
		item.requests++
		item.prompt += row.PromptTokens
		item.completion += row.CompletionTokens
		item.total += total
		item.durationMs += row.Duration.Milliseconds()
		if row.TTFTMs > 0 {
			item.ttftMs += row.TTFTMs
			item.ttftCount++
		}
		if isErr {
			item.errors++
		}
	}

	type seriesBucket struct {
		requests    int64
		totalTokens int64
		durationSum int64
		ttftSum     int64
		ttftCount   int64
	}
	seriesByBucket := map[string]map[string]*seriesBucket{}
	seriesTotals := map[string]int64{}

	var curRequests, curPrompt, curCached, curCompletion, curTotal, curErrors, curDurationMs, curTTFTMs, curTTFTCount int64
	var prevRequests, prevTotal int64
	var durations []int64
	var ttfts []int64
	callers := map[string]bool{}
	trendMap := map[string]*UsageTrendPoint{}
	byModel := map[string]*agg{}
	byProvider := map[string]*agg{}
	byAssistant := map[string]*agg{}
	bySource := map[string]*agg{}
	calDayCounts := map[string]int64{}
	for _, row := range calRows {
		created := row.CreatedAt.UTC()
		if !created.Before(calendarStart) && !created.After(now) {
			calDayCounts[created.Format("2006-01-02")]++
		}
	}
	var hourly [7][24]int64

	for _, row := range rows {
		created := row.CreatedAt.UTC()
		total := row.TotalTokens
		if total == 0 {
			total = row.PromptTokens + row.CompletionTokens
		}
		isErr := row.Status == "error" || row.Error != ""

		// Previous period for delta %
		if !created.Before(prevStart) && created.Before(filter.Start) {
			prevRequests++
			prevTotal += total
			continue
		}
		if created.Before(filter.Start) || created.After(filter.End) {
			continue
		}

		curRequests++
		curPrompt += row.PromptTokens
		curCached += row.CachedTokens
		curCompletion += row.CompletionTokens
		curTotal += total
		ms := row.Duration.Milliseconds()
		curDurationMs += ms
		durations = append(durations, ms)
		if row.TTFTMs > 0 {
			curTTFTMs += row.TTFTMs
			curTTFTCount++
			ttfts = append(ttfts, row.TTFTMs)
		}
		if isErr {
			curErrors++
		}
		if row.OwnerID != "" {
			callers[row.OwnerID] = true
		}

		// 7x24 weekday x hour heatmap (Monday=0 .. Sunday=6)
		wd := (int(created.Weekday()) + 6) % 7
		hourly[wd][created.Hour()]++

		// Trend bucket
		bKey, bLabel := bucketFor(created, granularity)
		pt := trendMap[bKey]
		if pt == nil {
			pt = &UsageTrendPoint{Key: bKey, Label: bLabel}
			trendMap[bKey] = pt
		}
		pt.Requests++
		pt.PromptTokens += row.PromptTokens
		pt.CachedTokens += row.CachedTokens
		pt.CompletionTokens += row.CompletionTokens
		pt.TotalTokens += total
		pt.durationSum += ms
		if row.TTFTMs > 0 {
			pt.ttftSum += row.TTFTMs
			pt.ttftCount++
		}
		if isErr {
			pt.Errors++
		}

		modelLabel := row.ModelName
		if modelLabel == "" {
			modelLabel = "unknown"
		}
		addAgg(byModel, modelLabel, modelLabel, row, total, isErr)

		provLabel := providerNames[row.ProviderID]
		if provLabel == "" {
			provLabel = fmt.Sprintf("#%d", row.ProviderID)
		}
		addAgg(byProvider, fmt.Sprint(row.ProviderID), provLabel, row, total, isErr)

		assistantLabel := ""
		if row.AssistantID != 0 {
			assistantLabel = assistantNames[row.AssistantID]
			if assistantLabel == "" {
				assistantLabel = fmt.Sprintf("#%d", row.AssistantID)
			}
			addAgg(byAssistant, fmt.Sprint(row.AssistantID), assistantLabel, row, total, isErr)
		}

		src := row.Source
		if src == "" {
			src = "admin_chat"
		}
		addAgg(bySource, src, src, row, total, isErr)

		if groupBy != "total" {
			seriesName := modelLabel
			if groupBy == "assistant" {
				if assistantLabel != "" {
					seriesName = assistantLabel
				} else {
					seriesName = "-"
				}
			} else if groupBy == "source" {
				seriesName = src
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
			sb.requests++
			sb.totalTokens += total
			sb.durationSum += ms
			if row.TTFTMs > 0 {
				sb.ttftSum += row.TTFTMs
				sb.ttftCount++
			}
			if total > 0 {
				seriesTotals[seriesName] += total
			} else {
				seriesTotals[seriesName] += 1
			}
		}
	}

	summary := UsageSummary{
		Requests:         curRequests,
		RequestsDelta:    percentDelta(curRequests, prevRequests),
		PromptTokens:     curPrompt,
		CachedTokens:     curCached,
		CompletionTokens: curCompletion,
		TotalTokens:      curTotal,
		TokensDelta:      percentDelta(curTotal, prevTotal),
		ErrorCount:       curErrors,
		ActiveCallers:    len(callers),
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
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		idx := int(math.Ceil(float64(len(durations))*0.95)) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(durations) {
			idx = len(durations) - 1
		}
		summary.P95DurationMs = durations[idx]
	}
	if curTTFTCount > 0 {
		summary.AvgTTFTMs = curTTFTMs / curTTFTCount
		sort.Slice(ttfts, func(i, j int) bool { return ttfts[i] < ttfts[j] })
		idx := int(math.Ceil(float64(len(ttfts))*0.95)) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(ttfts) {
			idx = len(ttfts) - 1
		}
		summary.P95TTFTMs = ttfts[idx]
	}
	if curCompletion > 0 && curDurationMs > 0 {
		summary.TokensPerSec = math.Round(float64(curCompletion)*10000/float64(curDurationMs)) / 10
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

	var trendSeries []UsageTrendSeriesPoint
	if groupBy != "total" && len(seriesTotals) > 0 {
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

	return &UsageStatsResult{
		Granularity:     granularity,
		GroupBy:         groupBy,
		Start:           filter.Start,
		End:             filter.End,
		Summary:         summary,
		Trend:           trend,
		TrendSeries:     trendSeries,
		ByModel:         toDimList(byModel),
		ByProvider:      toDimList(byProvider),
		ByAssistant:     toDimList(byAssistant),
		BySource:        toDimList(bySource),
		CalendarHeatmap: buildCalendarHeatmap(now, calDayCounts),
		HourlyHeatmap:   buildHourlyHeatmap(hourly),
	}, nil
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

func buildTrendSeries(start, end time.Time, granularity string, buckets map[string]*UsageTrendPoint) []UsageTrendPoint {
	seen := map[string]bool{}
	var out []UsageTrendPoint
	cursor := bucketStart(start, granularity)
	endBucket := bucketStart(end, granularity)
	limit := 0
	for !cursor.After(endBucket) && limit < 400 {
		limit++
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
