package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/storage"
)

func TestKnowledgeGovernanceSuiteAPI(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "governance.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)

	app := aula.New().Database(db).Use(knowledge.Module{
		IndexPath: ":memory:",
	})
	app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(filepath.Join(root, "storage"))))
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
		return &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"*"}}}, nil
	}))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)

	request := func(method, path string, body io.Reader, contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/admin"+path, body)
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
		return w
	}

	createBase := func(name string) uint64 {
		w := request("POST", "/knowledge-bases", strings.NewReader(fmt.Sprintf(`{"name":%q,"scope":"general"}`, name)), "application/json")
		if w.Code != http.StatusCreated {
			t.Fatalf("create base %s: status=%d body=%s", name, w.Code, w.Body.String())
		}
		var res struct{ Data model.KnowledgeBase }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res.Data.ID
	}

	base1 := createBase("KB One")
	base2 := createBase("KB Two")

	// 1. Text import with tags + metadata + SHA-256 skip/overwrite dedup.
	textPayload := fmt.Sprintf(`{"knowledge_base_id":%d,"title":"API Guide","content":"# API\n\nRate limiting uses token buckets.","tags":["api","v1"],"metadata":{"team":"platform"}}`, base1)
	w := request("POST", "/knowledge/documents/text", strings.NewReader(textPayload), "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("import text: status=%d body=%s", w.Code, w.Body.String())
	}
	var docResp struct {
		Data      model.Document `json:"data"`
		Duplicate bool           `json:"duplicate"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &docResp); err != nil {
		t.Fatal(err)
	}
	if docResp.Duplicate || docResp.Data.ContentHash == "" {
		t.Fatalf("expected non-duplicate doc with content_hash, got %+v", docResp)
	}
	doc1ID := docResp.Data.ID

	// Skip duplicate.
	skipPayload := fmt.Sprintf(`{"knowledge_base_id":%d,"title":"API Guide Dup","content":"# API\n\nRate limiting uses token buckets.","duplicate_policy":"skip"}`, base1)
	wSkip := request("POST", "/knowledge/documents/text", strings.NewReader(skipPayload), "application/json")
	if wSkip.Code != http.StatusOK {
		t.Fatalf("skip duplicate: status=%d body=%s", wSkip.Code, wSkip.Body.String())
	}
	var skipResp struct {
		Data      model.Document `json:"data"`
		Duplicate bool           `json:"duplicate"`
	}
	_ = json.Unmarshal(wSkip.Body.Bytes(), &skipResp)
	if !skipResp.Duplicate || skipResp.Data.ID != doc1ID {
		t.Fatalf("expected duplicate=true id=%d, got %+v", doc1ID, skipResp)
	}

	// Overwrite duplicate preserves ID.
	overPayload := fmt.Sprintf(`{"knowledge_base_id":%d,"title":"API Guide v2","content":"# API\n\nRate limiting uses token buckets.","duplicate_policy":"overwrite","tags":["api","v2"]}`, base1)
	wOver := request("POST", "/knowledge/documents/text", strings.NewReader(overPayload), "application/json")
	if wOver.Code != http.StatusCreated {
		t.Fatalf("overwrite duplicate: status=%d body=%s", wOver.Code, wOver.Body.String())
	}
	var overResp struct {
		Data model.Document `json:"data"`
	}
	_ = json.Unmarshal(wOver.Body.Bytes(), &overResp)
	if overResp.Data.ID != doc1ID || overResp.Data.Title != "API Guide v2" {
		t.Fatalf("expected overwrite preserving id=%d title='API Guide v2', got %+v", doc1ID, overResp.Data)
	}

	// 2. Multipart upload with tags and skip dedup.
	uploadFile := func(policy string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("knowledge_base_id", fmt.Sprintf("%d", base1))
		_ = mw.WriteField("tags", "ops,runbook")
		if policy != "" {
			_ = mw.WriteField("duplicate_policy", policy)
		}
		fw, _ := mw.CreateFormFile("files", "runbook.md")
		_, _ = fw.Write([]byte("# Runbook\n\nRestarting the gateway safely."))
		_ = mw.Close()
		return request("POST", "/knowledge/documents", &buf, mw.FormDataContentType())
	}
	wUp1 := uploadFile("")
	if wUp1.Code != http.StatusCreated {
		t.Fatalf("upload file: status=%d body=%s", wUp1.Code, wUp1.Body.String())
	}
	var up1Resp struct{ Data model.Document }
	_ = json.Unmarshal(wUp1.Body.Bytes(), &up1Resp)
	doc2ID := up1Resp.Data.ID

	wUpSkip := uploadFile("skip")
	if wUpSkip.Code != http.StatusOK {
		t.Fatalf("upload file skip: status=%d body=%s", wUpSkip.Code, wUpSkip.Body.String())
	}
	var upSkipResp struct {
		Data      model.Document `json:"data"`
		Duplicate bool           `json:"duplicate"`
	}
	_ = json.Unmarshal(wUpSkip.Body.Bytes(), &upSkipResp)
	if !upSkipResp.Duplicate || upSkipResp.Data.ID != doc2ID {
		t.Fatalf("expected file skip duplicate id=%d, got %+v", doc2ID, upSkipResp)
	}

	// 3. PATCH /knowledge/documents/{id} updates tags & metadata.
	wPatch := request("PATCH", fmt.Sprintf("/knowledge/documents/%d", doc1ID), strings.NewReader(`{"tags":["api","gateway"],"metadata":{"tier":"gold"}}`), "application/json")
	if wPatch.Code != http.StatusOK {
		t.Fatalf("patch doc: status=%d body=%s", wPatch.Code, wPatch.Body.String())
	}

	// 4. Search with tags filter + verify HitCount & search-logs (including zero_hit=true).
	wSearch := request("POST", "/knowledge/search", strings.NewReader(fmt.Sprintf(`{"knowledge_base_id":%d,"query":"token buckets","tags":["gateway"]}`, base1)), "application/json")
	if wSearch.Code != http.StatusOK {
		t.Fatalf("search with tags: status=%d body=%s", wSearch.Code, wSearch.Body.String())
	}
	var searchResp struct{ Data service.SearchResponse }
	_ = json.Unmarshal(wSearch.Body.Bytes(), &searchResp)
	if len(searchResp.Data.Items) != 1 || searchResp.Data.Items[0].DocumentID != doc1ID {
		t.Fatalf("expected 1 hit for doc %d, got %+v", doc1ID, searchResp.Data.Items)
	}

	// Verify chunk hit_count incremented via chunks API.
	wChunks := request("GET", fmt.Sprintf("/knowledge/documents/%d/chunks", doc1ID), nil, "")
	if wChunks.Code != http.StatusOK {
		t.Fatalf("list chunks: status=%d body=%s", wChunks.Code, wChunks.Body.String())
	}
	var chunksResp struct{ Data []model.Chunk }
	_ = json.Unmarshal(wChunks.Body.Bytes(), &chunksResp)
	if len(chunksResp.Data) == 0 || chunksResp.Data[0].HitCount != 1 {
		t.Fatalf("expected chunk hit_count=1, got %+v", chunksResp.Data)
	}

	// Zero-hit search.
	wZero := request("POST", "/knowledge/search", strings.NewReader(fmt.Sprintf(`{"knowledge_base_id":%d,"query":"zzznomatch999"}`, base1)), "application/json")
	if wZero.Code != http.StatusOK {
		t.Fatalf("zero search: status=%d body=%s", wZero.Code, wZero.Body.String())
	}

	// List search logs with zero_hit=true.
	wLogs := request("GET", fmt.Sprintf("/knowledge/search-logs?knowledge_base_id=%d&zero_hit=true", base1), nil, "")
	if wLogs.Code != http.StatusOK {
		t.Fatalf("search logs: status=%d body=%s", wLogs.Code, wLogs.Body.String())
	}
	var logsResp struct {
		Data []model.SearchLog `json:"data"`
		Meta struct {
			Total int64 `json:"total"`
		} `json:"meta"`
	}
	_ = json.Unmarshal(wLogs.Body.Bytes(), &logsResp)
	if logsResp.Meta.Total != 1 || len(logsResp.Data) != 1 || logsResp.Data[0].Query != "zzznomatch999" {
		t.Fatalf("expected 1 zero-hit search log, got %+v", logsResp)
	}

	// 5. Batch operations: disable -> enable -> move -> delete.
	batchCall := func(payload string) int {
		wb := request("POST", "/knowledge/documents/batch", strings.NewReader(payload), "application/json")
		if wb.Code != http.StatusOK {
			t.Fatalf("batch %s: status=%d body=%s", payload, wb.Code, wb.Body.String())
		}
		var res struct {
			Data struct {
				Affected int `json:"affected"`
			} `json:"data"`
		}
		_ = json.Unmarshal(wb.Body.Bytes(), &res)
		return res.Data.Affected
	}

	if n := batchCall(fmt.Sprintf(`{"action":"disable","ids":[%d,%d]}`, doc1ID, doc2ID)); n != 2 {
		t.Fatalf("expected 2 disabled, got %d", n)
	}
	if n := batchCall(fmt.Sprintf(`{"action":"enable","ids":[%d,%d]}`, doc1ID, doc2ID)); n != 2 {
		t.Fatalf("expected 2 enabled, got %d", n)
	}
	if n := batchCall(fmt.Sprintf(`{"action":"move","ids":[%d,%d],"target_base_id":%d}`, doc1ID, doc2ID, base2)); n != 2 {
		t.Fatalf("expected 2 moved, got %d", n)
	}
	wSearchMoved := request("POST", "/knowledge/search", strings.NewReader(fmt.Sprintf(`{"knowledge_base_id":%d,"query":"gateway"}`, base2)), "application/json")
	var movedResp struct{ Data service.SearchResponse }
	_ = json.Unmarshal(wSearchMoved.Body.Bytes(), &movedResp)
	if len(movedResp.Data.Items) == 0 {
		t.Fatalf("expected hits in base2 after batch move")
	}
	if n := batchCall(fmt.Sprintf(`{"action":"delete","ids":[%d,%d]}`, doc1ID, doc2ID)); n != 2 {
		t.Fatalf("expected 2 deleted, got %d", n)
	}
}
