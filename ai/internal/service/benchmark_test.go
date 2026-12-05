package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
)

func BenchmarkUsageStats(b *testing.B) {
	ctx := context.Background()
	root := b.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "bench_usage.sqlite"),
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close(ctx) })

	if err := db.Register(&model.Provider{}, &model.Model{}, &model.Assistant{}, &model.Usage{}); err != nil {
		b.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		b.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := app.Freeze(ctx); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	svc, err := New(app.Kit())
	if err != nil {
		b.Fatal(err)
	}

	prov, err := db.Use[model.Provider]().Create(ctx, &model.Provider{Name: "OpenAI", Protocol: "openai", Enabled: true})
	if err != nil {
		b.Fatal(err)
	}
	asst, err := db.Use[model.Assistant]().Create(ctx, &model.Assistant{Name: "Helper", Enabled: true})
	if err != nil {
		b.Fatal(err)
	}

	now := time.Now().UTC()
	const totalRows = 3000
	if err := db.Transaction(ctx, func(tx *oro.DB) error {
		batch := make([]*model.Usage, 0, 250)
		for i := range totalRows {
			// Spread 3000 rows over 360 days (~8 rows/day, so ~56 rows in last 7d).
			ts := now.Add(-time.Duration(i*3) * time.Hour)
			batch = append(batch, &model.Usage{
				Model:            oro.Model{CreatedAt: ts},
				ProviderID:       prov.ID,
				AssistantID:      asst.ID,
				ModelName:        "gpt-5",
				Source:           "admin_chat",
				Status:           "success",
				PromptTokens:     1000,
				CachedTokens:     200,
				CompletionTokens: 300,
				TotalTokens:      1300,
				TTFTMs:           450,
				Duration:         1200 * time.Millisecond,
			})
			if len(batch) == 250 {
				if _, err := tx.Use[model.Usage]().CreateMany(ctx, batch); err != nil {
					return err
				}
				batch = batch[:0]
			}
		}
		if len(batch) > 0 {
			_, err := tx.Use[model.Usage]().CreateMany(ctx, batch)
			return err
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	filter := UsageStatsFilter{
		Start:       now.AddDate(0, 0, -7),
		End:         now,
		Granularity: "day",
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		res, err := svc.UsageStats(ctx, filter)
		if err != nil {
			b.Fatal(err)
		}
		if res.Summary.Requests == 0 {
			b.Fatal("expected usage requests")
		}
	}
}
