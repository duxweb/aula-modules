package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/runtime"
)

func BenchmarkListChunksPage(b *testing.B) {
	ctx := context.Background()
	root := b.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "bench_list_chunks.sqlite"),
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db).Use(knowledge.Module{
		IndexPath: ":memory:",
	})
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
		return &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"*"}}}, nil
	}))
	if err := app.Freeze(ctx); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	runtime.MustInvoke[*runalog.Registry](app.Runa()).Set(runalog.HTTP, runalog.Discard())

	base, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{
		Name:    "Bench Base",
		Scope:   "general",
		Enabled: true,
	})
	if err != nil {
		b.Fatal(err)
	}
	doc, err := db.Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		Title:           "2000 Chunks Doc",
		SourceType:      "text",
		Status:          "ready",
		ChunkCount:      2000,
		Enabled:         true,
	})
	if err != nil {
		b.Fatal(err)
	}

	if err := db.Transaction(ctx, func(tx *oro.DB) error {
		batch := make([]*model.Chunk, 0, 250)
		for i := range 2000 {
			batch = append(batch, &model.Chunk{
				KnowledgeBaseID: base.ID,
				DocumentID:      doc.ID,
				Seq:             i + 1,
				HeadingPath:     fmt.Sprintf("产品手册 > 第%d章", (i/50)+1),
				Content:         fmt.Sprintf("第%d条知识片段：用于测试分页查询性能的文本内容，包含关键词 benchmark_target_%d。", i+1, i%10),
				CharCount:       48,
				Enabled:         true,
			})
			if len(batch) == 250 {
				if _, err := tx.Use[model.Chunk]().CreateMany(ctx, batch); err != nil {
					return err
				}
				batch = batch[:0]
			}
		}
		if len(batch) > 0 {
			_, err := tx.Use[model.Chunk]().CreateMany(ctx, batch)
			return err
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	handler := app.Kit().RouteRegistry().Handler()
	url := fmt.Sprintf("/api/admin/knowledge/documents/%d/chunks?page=2&pageSize=30", doc.ID)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodGet, url, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
}
