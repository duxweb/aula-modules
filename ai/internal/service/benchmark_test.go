package service

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	runaai "github.com/duxweb/runa/ai"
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

type benchStubDriver struct {
	name string
	fn   func(context.Context, runaai.ModelConfig) (einomodel.ToolCallingChatModel, error)
}

func (d benchStubDriver) Name() string { return d.name }
func (d benchStubDriver) NewChatModel(ctx context.Context, cfg runaai.ModelConfig) (einomodel.ToolCallingChatModel, error) {
	if d.fn != nil {
		return d.fn(ctx, cfg)
	}
	return benchStubChatModel{}, nil
}

type benchStubChatModel struct{}

func (benchStubChatModel) Generate(context.Context, []*schema.Message, ...einomodel.Option) (*schema.Message, error) {
	return &schema.Message{Role: schema.Assistant, Content: "ok"}, nil
}

func (benchStubChatModel) Stream(context.Context, []*schema.Message, ...einomodel.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, nil
}

func (benchStubChatModel) WithTools([]*schema.ToolInfo) (einomodel.ToolCallingChatModel, error) {
	return benchStubChatModel{}, nil
}

func BenchmarkResolveModelRoutes_Failover(b *testing.B) {
	b.Setenv("AULA_AI_ENCRYPTION_KEY", "bench-encryption-key-failover-32bytes!")
	ctx := context.Background()
	root := b.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "bench_failover.sqlite"),
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close(ctx) })

	if err := db.Register(&model.Provider{}, &model.Model{}, &model.Assistant{}, &model.AssistantModel{}); err != nil {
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
	if err := svc.Models.RegisterDriver(benchStubDriver{name: "bench_stub"}); err != nil {
		b.Fatal(err)
	}

	encKey, err := svc.Secrets.Encrypt("sk-bench-secret-key")
	if err != nil {
		b.Fatal(err)
	}
	prov, err := db.Use[model.Provider]().Create(ctx, &model.Provider{
		Name:             "BenchProvider",
		Protocol:         "bench_stub",
		BaseURL:          "https://api.example.com/v1",
		APIKeyCiphertext: encKey,
		Enabled:          true,
	})
	if err != nil {
		b.Fatal(err)
	}
	asst, err := db.Use[model.Assistant]().Create(ctx, &model.Assistant{
		Name:          "Failover Agent",
		ModelStrategy: StrategyFailover,
		Enabled:       true,
	})
	if err != nil {
		b.Fatal(err)
	}
	for i := range 4 {
		m, err := db.Use[model.Model]().Create(ctx, &model.Model{
			ProviderID: prov.ID,
			Name:       fmt.Sprintf("Model %d", i+1),
			ModelName:  fmt.Sprintf("bench-model-%d", i+1),
			Kind:       "chat",
			Enabled:    true,
		})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := db.Use[model.AssistantModel]().Create(ctx, &model.AssistantModel{
			AssistantID: asst.ID,
			ModelID:     m.ID,
			Sort:        i,
			Weight:      1,
			Enabled:     true,
		}); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		candidates, err := svc.ResolveModelRoutes(ctx, asst, 0)
		if err != nil {
			b.Fatal(err)
		}
		if len(candidates) != 4 || candidates[0].ChatModel == nil || candidates[1].ChatModel != nil {
			b.Fatalf("unexpected candidates: len=%d primary=%v backup=%v", len(candidates), candidates[0].ChatModel != nil, candidates[1].ChatModel != nil)
		}
	}
}
