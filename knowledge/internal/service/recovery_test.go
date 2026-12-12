package service

import (
	"context"
	"errors"
	"testing"

	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/runa/storage"
)

type failingDeleteDriver struct{ storage.Driver }

func (failingDeleteDriver) Delete(context.Context, ...string) error {
	return errors.New("storage unavailable")
}

func TestDeleteBaseRecovery(t *testing.T) {
	for _, failure := range []string{"sql", "index", "storage"} {
		t.Run(failure, func(t *testing.T) {
			ctx := t.Context()
			svc, b, _ := newFeatureTestService(t)
			doc, err := svc.IngestDocument(ctx, b, DocumentSource{Filename: "file.txt", Text: "file content", Data: []byte("file content"), ContentType: "text/plain"}, ".txt", nil)
			if err != nil {
				t.Fatal(err)
			}
			registry := svc.Kit.Storage()
			disk, err := registry.Of(storage.DiskPrivate)
			if err != nil {
				t.Fatal(err)
			}
			checkFile := func(expected bool) {
				t.Helper()
				ok, err := disk.Exists(ctx, doc.StoragePath)
				if err != nil || ok != expected {
					t.Fatalf("file exists=%t want=%t error=%v", ok, expected, err)
				}
			}
			checkFile(true)
			db := svc.Kit.DB()
			original := svc.Index
			local := registry.Driver(storage.DefaultDriver)
			switch failure {
			case "sql":
				sqlDB, err := db.SQLDB()
				if err != nil {
					t.Fatal(err)
				}
				if _, err = sqlDB.ExecContext(ctx, "create trigger refuse_delete before delete on knowledge_bases begin select raise(abort, 'refuse delete'); end"); err != nil {
					t.Fatal(err)
				}
			case "index":
				svc.Index, err = OpenBleveEngine(":memory:")
				if err != nil {
					t.Fatal(err)
				}
				_ = svc.Index.Close()
			case "storage":
				registry.RegisterDriver(storage.DefaultDriver, failingDeleteDriver{local})
			}
			err = svc.DeleteBase(ctx, b)
			svc.Index = original
			registry.RegisterDriver(storage.DefaultDriver, local)
			if err == nil {
				t.Fatal("expected deletion failure")
			}
			checkFile(true)
			docs, e := db.Use[model.Document]().Where("KnowledgeBaseID", b.ID).Count(ctx)
			if e != nil {
				t.Fatal(e)
			}
			count, e := db.Use[model.PendingCleanup]().Count(ctx)
			if e != nil {
				t.Fatal(e)
			}
			if failure == "sql" {
				if count != 0 || docs != 1 {
					t.Fatalf("cleanup=%d docs=%d after rollback", count, docs)
				}
				return
			}
			if count == 0 || docs != 0 {
				t.Fatalf("cleanup=%d docs=%d after SQL commit error=%v", count, docs, err)
			}
			for range 2 {
				if e = svc.RecoverCleanup(ctx); e != nil {
					t.Fatal(e)
				}
			}
			checkFile(false)
			if n, e := db.Use[model.PendingCleanup]().Count(ctx); n != 0 || e != nil {
				t.Fatalf("pending=%d err=%v", n, e)
			}
		})
	}
}

func TestSyncRepairsInterruptedChunkEdit(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := context.Background()
	s, b, _ := newFeatureTestService(t)
	d, e := s.IngestText(ctx, b, "Review", "oldtoken123", "", nil)
	if e != nil {
		t.Fatal(e)
	}
	chunk, e := s.Kit.DB().Use[model.Chunk]().Where("DocumentID", d.ID).First(ctx)
	if e != nil {
		t.Fatal(e)
	}
	idx := s.Index
	s.Index, e = OpenBleveEngine(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	_ = s.Index.index.Close()
	val := "newtoken789"
	_, e = s.UpdateChunk(ctx, chunk.ID, nil, &val, nil, nil)
	if e == nil {
		t.Fatal("expected index error")
	}
	s.Index = idx
	if e = s.SyncFromDB(ctx); e != nil {
		t.Fatal(e)
	}
	res, e := s.Search(ctx, SearchInput{KnowledgeBaseID: b.ID, Query: val})
	if e != nil {
		t.Fatal(e)
	}
	if res.Total != 1 {
		t.Fatalf("expected one hit after sync, got %d", res.Total)
	}
	ch, err := s.Kit.DB().Use[model.Chunk]().Where("ID", chunk.ID).First(ctx)
	if err != nil || ch == nil || ch.IndexPending != "" {
		t.Fatalf("pending edit: %+v, err=%v", ch, err)
	}
}

func TestSyncAcrossChunkBatchesPreservesOtherBases(t *testing.T) {
	ctx := t.Context()
	s, base, other := newFeatureTestService(t)
	if _, err := s.IngestText(ctx, other, "Other", "unrelated", "", nil); err != nil {
		t.Fatal(err)
	}
	db := s.Kit.DB()
	doc, err := db.Use[model.Document]().Create(ctx, &model.Document{KnowledgeBaseID: base.ID, Title: "Document", Status: "ready", Enabled: true, SourceType: "text"})
	if err != nil {
		t.Fatal(err)
	}
	chunks := make([]*model.Chunk, 501)
	for i := range chunks {
		chunks[i] = &model.Chunk{KnowledgeBaseID: base.ID, DocumentID: doc.ID, Seq: i + 1, Content: "example", Enabled: true}
	}
	if _, err = db.Use[model.Chunk]().CreateMany(ctx, chunks); err != nil {
		t.Fatal(err)
	}
	if err = s.SyncFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if count, err := s.Index.DocCount(); err != nil || count != 502 {
		t.Fatalf("synced=%d err=%v", count, err)
	}
	if n, err := s.RebuildBaseIndex(ctx, base.ID); err != nil || n != 501 {
		t.Fatalf("rebuilt=%d err=%v", n, err)
	}
	if count, err := s.Index.DocCount(); err != nil || count != 502 {
		t.Fatalf("count after rebuild=%d err=%v", count, err)
	}
}
