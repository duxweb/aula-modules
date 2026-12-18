package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
)

func searchPage(t *testing.T, svc *Service, in SearchInput, count int, more bool) *SearchResponse {
	t.Helper()
	res, err := svc.Search(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != count || len(res.Items) != count || (res.NextCursor != "") != more || res.Engine != "bleve-bm25" {
		t.Fatalf("got total=%d items=%d more=%v engine=%q, want %d hits and more=%v", res.Total, len(res.Items), res.NextCursor != "", res.Engine, count, more)
	}
	return res
}

func TestSearchCursorStableTiesAndLimitContract(t *testing.T) {
	ctx := t.Context()
	svc, base, _ := newFeatureTestService(t)
	pairs := make([]QAPair, 63)
	for i := range pairs {
		pairs[i] = QAPair{Question: "tiedneedle", Answer: "identical"}
	}
	doc, err := svc.IngestQA(ctx, base, "Guide", pairs)
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := svc.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).Get(ctx)
	if err != nil || len(chunks) != len(pairs) {
		t.Fatalf("chunks=%d err=%v", len(chunks), err)
	}
	want := make([]string, len(chunks))
	for i, ch := range chunks {
		want[i] = chunkBleveID(ch.ID)
	}
	slices.Sort(want)
	var in SearchInput
	if err := json.Unmarshal([]byte(`{"query":"tiedneedle","pageSize":9,"limit":2}`), &in); err != nil {
		t.Fatal(err)
	}
	var score float64
	for offset := 0; offset < len(want); offset += 9 {
		res := searchPage(t, svc, in, 9, offset+9 < len(want))
		if offset == 0 {
			score = res.Items[0].Score
			data, err := json.Marshal(res)
			if err != nil || !strings.Contains(string(data), `"next_cursor":"`+res.NextCursor+`"`) {
				t.Fatalf("missing next_cursor: %s, %v", data, err)
			}
		}
		for i, hit := range res.Items {
			if hit.Score != score || chunkBleveID(hit.ChunkID) != want[offset+i] {
				t.Fatalf("hit %d: got %d at %g, want %s at %g", offset+i, hit.ChunkID, hit.Score, want[offset+i], score)
			}
		}
		in.Cursor = res.NextCursor
	}
	if err := svc.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.Kit.DB().Use[model.SearchLog]().Count(ctx); err != nil || n != 1 {
		t.Fatalf("logs=%d err=%v", n, err)
	}
	if n, err := svc.Kit.DB().Use[model.Chunk]().Where("HitCount", 1).Count(ctx); err != nil || n != int64(len(pairs)) {
		t.Fatalf("chunks counted exactly once=%d err=%v", n, err)
	}
	for limit, count := range map[int]int{0: 5, 2: 2, 999: 50} {
		res := searchPage(t, svc, SearchInput{Query: in.Query, Limit: limit}, count, false)
		data, err := json.Marshal(res)
		if err != nil || strings.Contains(string(data), `"next_cursor"`) {
			t.Fatalf("legacy response: %s, %v", data, err)
		}
	}
}

func TestSearchCursorFiltersBeforeLookahead(t *testing.T) {
	ctx := t.Context()
	svc, base, other := newFeatureTestService(t)
	pairs := make([]QAPair, 9)
	for i := range pairs {
		pairs[i] = QAPair{Question: "scopedneedle", Answer: "identical"}
	}
	doc, err := svc.IngestQA(ctx, base, "Guide", pairs)
	if err != nil {
		t.Fatal(err)
	}
	q := svc.Kit.DB().Use[model.Chunk]()
	rows, err := q.Where("DocumentID", doc.ID).OrderBy("ID").Get(ctx)
	if err != nil || len(rows) != 9 {
		t.Fatalf("chunks=%d err=%v", len(rows), err)
	}
	// Leave the index untouched: only two hits survive across several batches.
	if _, err := q.Where("ID", rows[0].ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Where("ID", rows[1].ID).Update(ctx, oro.Map{"KnowledgeBaseID": other.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Where(oro.Field("ID").In(rows[3].ID, rows[4].ID, rows[5].ID, rows[6].ID, rows[8].ID)).Update(ctx, oro.Map{"Enabled": false}); err != nil {
		t.Fatal(err)
	}
	in := SearchInput{Query: "scopedneedle", KnowledgeBaseID: base.ID, PageSize: 1}
	first := searchPage(t, svc, in, 1, true)
	in.Cursor = first.NextCursor
	last := searchPage(t, svc, in, 1, false)
	if first.Items[0].ChunkID != rows[2].ID || last.Items[0].ChunkID != rows[7].ID {
		t.Fatalf("unexpected visible chunks %d, %d", first.Items[0].ChunkID, last.Items[0].ChunkID)
	}
	if _, err := svc.Search(contract.WithBaseSelection(ctx, []uint64{other.ID}), in); err == nil {
		t.Fatal("cursor bypassed current selection")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.Search(canceled, in); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled continuation: %v", err)
	}
	in.Scope = "different"
	searchPage(t, svc, in, 0, false)
	in.Scope = ""
	if _, err := svc.Kit.DB().Use[model.Document]().Where("ID", doc.ID).Update(ctx, oro.Map{"Status": "pending"}); err != nil {
		t.Fatal(err)
	}
	searchPage(t, svc, in, 0, false)
	in.Cursor = "malformed"
	if _, err := svc.Search(ctx, in); err == nil {
		t.Fatal("accepted invalid cursor")
	}
}

func TestSearchCursorStrictFallbackAndMinScore(t *testing.T) {
	ctx := t.Context()
	svc, base, _ := newFeatureTestService(t)
	_, err := svc.IngestQA(ctx, base, "titleneedle", []QAPair{
		{Question: "alpha beta", Answer: "sample"},
		{Question: "alpha beta", Answer: "sample"},
		{Question: "alpha", Answer: "sample"},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := SearchInput{Query: "alpha beta", PageSize: 1}
	first := searchPage(t, svc, in, 1, true)
	in.Cursor = first.NextCursor
	last := searchPage(t, svc, in, 1, false)
	if first.Items[0].ChunkID == last.Items[0].ChunkID || last.Items[0].Content != "alpha beta" {
		t.Fatalf("strict continuation: %+v", last.Items)
	}
	in = SearchInput{Query: "alpha absentneedle", PageSize: 2}
	first = searchPage(t, svc, in, 2, true)
	in.Cursor = first.NextCursor
	last = searchPage(t, svc, in, 1, false)
	if last.Items[0].ChunkID == first.Items[0].ChunkID || last.Items[0].ChunkID == first.Items[1].ChunkID {
		t.Fatal("repeated fallback hit")
	}
	in = SearchInput{Query: "alpha", PageSize: 1}
	top := searchPage(t, svc, in, 1, true).Items[0]
	in.MinScore = top.Score
	searchPage(t, svc, in, 1, false)
	in.MinScore++
	searchPage(t, svc, in, 0, false)
	in = SearchInput{Query: "titleneedle", PageSize: 2}
	in.Cursor = searchPage(t, svc, in, 2, true).NextCursor
	searchPage(t, svc, in, 1, false)
	in.TitleBoost = new(false)
	searchPage(t, svc, in, 0, false)
}
