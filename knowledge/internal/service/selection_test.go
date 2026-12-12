package service

import (
	"context"
	"errors"
	"testing"

	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
)

func TestKnowledgeToolsRespectSelectionAndReadyState(t *testing.T) {
	svc, base, other := newFeatureTestService(t)
	ctx := context.Background()
	first, err := svc.IngestText(ctx, base, "First", "# Policy\n\nSharedneedle primary.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.IngestText(ctx, other, "Second", "# Policy\n\nSharedneedle archive.", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	unrestricted, err := svc.Search(ctx, SearchInput{Query: "sharedneedle"})
	if err != nil || unrestricted.Total != 2 {
		t.Fatalf("initial search: %+v, %v", unrestricted, err)
	}
	bound := contract.WithBaseSelection(ctx, []uint64{base.ID})
	bases, err := svc.ListBasesTool(bound, ListBasesToolInput{})
	if err != nil || len(bases) != 1 || bases[0].ID != base.ID {
		t.Fatalf("bases: %+v, %v", bases, err)
	}
	toc, err := svc.GetTOC(bound, TOCInput{})
	if err != nil || len(toc) != 1 || toc[0].DocumentID != first.ID {
		t.Fatalf("toc: %+v, %v", toc, err)
	}
	if _, err := svc.GetTOC(bound, TOCInput{DocumentID: second.ID}); err == nil {
		t.Fatal("unexpected access to another base's outline")
	}
	if _, err := svc.ReadDocument(bound, ReadInput{DocumentID: second.ID}); err == nil {
		t.Fatal("unexpected access to another base's document")
	}
	if _, err := svc.Search(bound, SearchInput{Query: "sharedneedle", KnowledgeBaseID: other.ID}); err == nil {
		t.Fatal("unexpected search of another base")
	}
	result, err := svc.Search(bound, SearchInput{Query: "sharedneedle", KnowledgeBaseIDs: []uint64{base.ID, other.ID}})
	if err != nil || result.Total != 1 || result.Items[0].DocumentID != first.ID {
		t.Fatalf("search: %+v, %v", result, err)
	}
	empty, err := svc.Search(contract.WithBaseSelection(bound, []uint64{other.ID}), SearchInput{Query: "sharedneedle"})
	if err != nil || empty.Total != 0 {
		t.Fatalf("nested search: %+v, %v", empty, err)
	}
	if _, err := svc.Kit.DB().Use[model.Chunk]().Where("DocumentID", first.ID).Update(ctx, oro.Map{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	doc, err := svc.ReadDocument(bound, ReadInput{DocumentID: first.ID})
	if err != nil || len(doc.Chunks) != 0 {
		t.Fatalf("disabled chunks: %+v, %v", doc, err)
	}
	if _, err := svc.Kit.DB().Use[model.Document]().Where("ID", first.ID).Update(ctx, oro.Map{"Status": "pending"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadDocument(bound, ReadInput{DocumentID: first.ID}); err == nil {
		t.Fatal("unexpected access to a pending document")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.Search(canceled, SearchInput{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search: %v", err)
	}
}
