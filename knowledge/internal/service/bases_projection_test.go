package service

import (
	"testing"

	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
)

func TestTypedBaseTotalsAcrossBatches(t *testing.T) {
	ctx := t.Context()
	svc, first, empty := newFeatureTestService(t)
	db := svc.Kit.DB()
	additional := make([]*model.KnowledgeBase, 500)
	for i := range additional {
		additional[i] = &model.KnowledgeBase{Name: "Extra", Enabled: true}
	}
	if _, err := db.Use[model.KnowledgeBase]().CreateMany(ctx, additional); err != nil {
		t.Fatal(err)
	}
	latest, err := db.Use[model.KnowledgeBase]().OrderByDesc("ID").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.Document]().CreateMany(ctx, []*model.Document{
		{KnowledgeBaseID: first.ID, DocumentID: "one", Title: "One", ChunkCount: 2, CharCount: 91},
		{KnowledgeBaseID: first.ID, DocumentID: "two", Title: "Two", ChunkCount: 3, CharCount: 119},
		{KnowledgeBaseID: latest.ID, DocumentID: "three", Title: "Three", ChunkCount: 6, CharCount: 470},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.ListBaseSummaries(ctx, contract.BasesListInput{})
	if err != nil || len(rows) != 502 {
		t.Fatalf("count=%d err=%v", len(rows), err)
	}
	if rows[0].ID != latest.ID || rows[0].CharCount != 470 || rows[500].ID != empty.ID || rows[500].DocCount != 0 || rows[501].ID != first.ID || rows[501].DocCount != 2 || rows[501].ChunkCount != 5 || rows[501].CharCount != 210 {
		t.Fatalf("unexpected totals: %+v %+v %+v", rows[0], rows[500], rows[501])
	}
	ids := []uint64{first.ID, first.ID}
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	selected, err := svc.ListBaseSummaries(ctx, contract.BasesListInput{IDs: ids})
	if err != nil || len(selected) != len(rows) || selected[0].ID != latest.ID || selected[501].DocCount != 2 {
		t.Fatalf("filtered count=%d err=%v", len(selected), err)
	}
}
