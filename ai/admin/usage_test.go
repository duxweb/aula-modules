package admin

import (
	"context"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	systemContract "github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula/setup"
)

func TestUsageDisplayFormatters(t *testing.T) {
	countCases := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{618, "618"},
		{1_000, "1k"},
		{20_315, "20.3k"},
		{1_250_000, "1.2M"},
		{2_000_000_000, "2B"},
	}
	for _, tc := range countCases {
		if got := formatCompactCount(tc.in); got != tc.want {
			t.Errorf("formatCompactCount(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}

	durCases := []struct {
		in   int64
		want string
	}{
		{0, "-"},
		{850, "850 ms"},
		{2_106, "2.11 s"},
		{14_681, "14.7 s"},
		{60_000, "1m"},
		{85_000, "1m 25s"},
		{3_600_000, "1h"},
		{4_320_000, "1h 12m"},
	}
	for _, tc := range durCases {
		if got := formatDurationMs(tc.in); got != tc.want {
			t.Errorf("formatDurationMs(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := formatCacheHitDisplay(0, 1000); got != "-" {
		t.Errorf("formatCacheHitDisplay(0, 1000) = %q, want -", got)
	}
	if got := formatCacheHitDisplay(12_400, 20_000); got != "62% (12.4k)" {
		t.Errorf("formatCacheHitDisplay(12400, 20000) = %q, want 62%% (12.4k)", got)
	}
}

func TestUsageStatsCacheHitRate(t *testing.T) {
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "usage_cache.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db)
	if err := db.Register(&model.Provider{}, &model.Model{}, &model.Assistant{}, &model.Usage{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	svc, err := service.New(app.Kit())
	if err != nil {
		t.Fatal(err)
	}

	caller := aula.Caller{Kind: aula.CallerAdmin, UID: "1"}
	if err := svc.RecordUsage(ctx, model.Usage{
		OwnerID:          "1",
		ModelName:        "gpt-5",
		Source:           "admin_chat",
		Status:           "success",
		PromptTokens:     20_000,
		CachedTokens:     15_000,
		CompletionTokens: 500,
		TTFTMs:           1_200,
		Duration:         3 * time.Second,
	}, caller); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordUsage(ctx, model.Usage{
		OwnerID:          "1",
		ModelName:        "gpt-5",
		Source:           "admin_chat",
		Status:           "success",
		PromptTokens:     10_000,
		CachedTokens:     0,
		CompletionTokens: 200,
		TTFTMs:           800,
		Duration:         2 * time.Second,
	}, caller); err != nil {
		t.Fatal(err)
	}

	res, err := svc.UsageStats(ctx, service.UsageStatsFilter{
		Start:       time.Now().UTC().Add(-24 * time.Hour),
		End:         time.Now().UTC().Add(time.Minute),
		Granularity: "day",
	})
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().UTC().Add(time.Minute)
	trend, err := svc.UsageStats(ctx, service.UsageStatsFilter{Start: end.AddDate(0, 0, -30), End: end, Granularity: "hour"})
	if err != nil {
		t.Fatal(err)
	}
	if trend.Granularity != "day" || len(trend.Trend) != 31 || trend.Trend[0].Key != end.AddDate(0, 0, -30).Format(time.DateOnly) || trend.Trend[30].Key != end.Format(time.DateOnly) {
		t.Fatalf("trend did not cover the requested dates: %s, %v", trend.Granularity, trend.Trend)
	}
	if res.Summary.CachedTokens != 15_000 {
		t.Fatalf("CachedTokens = %d, want 15000", res.Summary.CachedTokens)
	}
	if res.Summary.CacheHitRate != 50 {
		t.Fatalf("CacheHitRate = %.1f, want 50.0", res.Summary.CacheHitRate)
	}
}

func TestUsageStatsCalendarHeatmapFull52Weeks(t *testing.T) {
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "usage_cal.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db)
	if err := db.Register(&model.Provider{}, &model.Model{}, &model.Assistant{}, &model.Usage{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	svc, err := service.New(app.Kit())
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	oldDay1 := now.AddDate(0, 0, -60)
	oldDay2 := now.AddDate(0, 0, -200)
	for _, ts := range []time.Time{oldDay1, oldDay1, oldDay2, now.Add(-time.Hour)} {
		rec := &model.Usage{
			OwnerID:      "1",
			ModelName:    "gpt-5",
			Source:       "admin_chat",
			Status:       "success",
			PromptTokens: 100,
			TotalTokens:  150,
			CreatedAt:    ts,
		}
		if _, err := db.Use[model.Usage]().Create(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}

	// Query a narrow 7-day window; calendar heatmap must still cover the full 52 weeks.
	res, err := svc.UsageStats(ctx, service.UsageStatsFilter{
		Start:       now.AddDate(0, 0, -7),
		End:         now.Add(time.Minute),
		Granularity: "day",
	})
	if err != nil {
		t.Fatal(err)
	}
	byDate := map[string]int64{}
	for _, cell := range res.CalendarHeatmap.Cells {
		if len(cell.Label) >= 10 {
			byDate[cell.Label[:10]] = cell.Value
		}
	}
	if got := byDate[oldDay1.Format("2006-01-02")]; got != 2 {
		t.Fatalf("calendar heatmap count for -60d = %d, want 2", got)
	}
	if got := byDate[oldDay2.Format("2006-01-02")]; got != 1 {
		t.Fatalf("calendar heatmap count for -200d = %d, want 1", got)
	}
}

func TestRelatedNamesFetchOnlyCurrentPage(t *testing.T) {
	ctx := t.Context()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "usage_names.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	app := aula.New().Database(db)
	if err := db.Register(&model.Provider{}, &model.Assistant{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	requests := 0
	if err := aula.Handle(app.Kit(), systemContract.AdminNames, func(ctx context.Context, in systemContract.AdminNamesInput) (map[string]string, error) {
		requests++
		if len(in.IDs) != 1 || in.IDs[0] != 8 {
			t.Fatalf("owner IDs: %v", in.IDs)
		}
		return map[string]string{"8": "Owner"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	for _, name := range []string{"current", "other"} {
		if _, err := db.Use[model.Provider]().Create(ctx, &model.Provider{Name: name, Protocol: "openai"}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Use[model.Assistant]().Create(ctx, &model.Assistant{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	var ids relatedNameIDs
	ids.add("external", 0, 0)
	empty := ids.load(ctx, app.Kit())
	if requests != 0 || len(empty.assistants)+len(empty.providers) != 0 {
		t.Fatal("empty page loaded names")
	}
	ids.add("8", 1, 1)
	names := ids.load(ctx, app.Kit())
	if requests != 1 || names.owners["8"] != "Owner" || len(names.assistants) != 1 || len(names.providers) != 1 || names.assistants["1"] != "current" || names.providers["1"] != "current" {
		t.Fatalf("page names: %+v", names)
	}
}
