package service

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula/setup"
)

func makeBenchChunks(n int) []ChunkDraft {
	drafts := make([]ChunkDraft, n)
	for i := range n {
		drafts[i] = ChunkDraft{
			Seq:         i + 1,
			HeadingPath: fmt.Sprintf("产品手册 > 第%d章 系统配置", (i/20)+1),
			Content:     fmt.Sprintf("第%d条知识片段：Aula 知识库支持中文全文检索、表格数据解析与企业级权限隔离。配置参数 max_batch=%d，建议在生产环境开启索引持久化。", i+1, i%500),
			CharCount:   72,
		}
	}
	return drafts
}

func BenchmarkGseTokenize(b *testing.B) {
	_ = getSegmenter()
	tok := &gseTokenizer{}
	sample := []byte("Aula 知识库全文检索引擎支持中文分词、企业级权限隔离、数据库事务原子性保障以及批量索引写入性能优化。")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tokens := tok.Tokenize(sample)
		if len(tokens) == 0 {
			b.Fatal("expected tokens")
		}
	}
}

func BenchmarkBleveIndexChunks_2000(b *testing.B) {
	_ = getSegmenter()
	chunks := make([]*model.Chunk, 2000)
	for i := range chunks {
		chunks[i] = &model.Chunk{
			ID:              uint64(i + 1),
			KnowledgeBaseID: 1,
			DocumentID:      1,
			Seq:             i + 1,
			HeadingPath:     fmt.Sprintf("产品手册 > 第%d章 系统配置", (i/20)+1),
			Content:         fmt.Sprintf("第%d条知识片段：Aula 知识库支持中文全文检索、表格数据解析与企业级权限隔离。配置参数 max_batch=%d。", i+1, i%500),
			CharCount:       60,
			Enabled:         true,
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		b.StopTimer()
		eng, err := OpenBleveEngine(":memory:")
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if err := eng.IndexChunks(chunks, "general", "", "产品操作手册", "file"); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		_ = eng.Close()
		b.StartTimer()
	}
}

func BenchmarkFinalizePreview_2000Chunks(b *testing.B) {
	ctx := context.Background()
	root := b.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "bench_finalize.sqlite"),
	})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close(ctx) })

	if err := db.Register(&model.KnowledgeBase{}, &model.Document{}, &model.Chunk{}); err != nil {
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

	base, err := db.Use[model.KnowledgeBase]().Create(ctx, &model.KnowledgeBase{
		Name:    "Bench Base",
		Scope:   "general",
		Enabled: true,
	})
	if err != nil {
		b.Fatal(err)
	}
	svc := &Service{Kit: app.Kit(), Index: nil}
	drafts := makeBenchChunks(2000)
	preview := ChunkPreview{
		Chunks:      drafts,
		TotalChunks: len(drafts),
		TotalChars:  len(drafts) * 72,
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		b.StopTimer()
		doc, err := db.Use[model.Document]().Create(ctx, &model.Document{
			KnowledgeBaseID: base.ID,
			Title:           "Bench Doc",
			SourceType:      "text",
			Status:          "processing",
			Enabled:         true,
		})
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()

		if _, err := svc.finalizePreview(ctx, base, doc, preview); err != nil {
			b.Fatal(err)
		}

		b.StopTimer()
		_, _ = db.Use[model.Chunk]().Where("DocumentID", doc.ID).Delete(ctx)
		_, _ = db.Use[model.Document]().Where("ID", doc.ID).Delete(ctx)
		b.StartTimer()
	}
}
