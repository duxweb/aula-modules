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
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/ai/rag"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/storage"
)

type countingParser struct {
	calls int
}

func (p *countingParser) Parse(_ context.Context, _ string, data []byte) (string, error) {
	p.calls++
	return string(data), nil
}

type embeddingModule struct{}

func (embeddingModule) Name() string { return "test_embeddings" }
func (embeddingModule) Register(_ context.Context, kit *aula.Kit) error {
	if err := aula.Handle(kit, aiContract.EmbeddingModel, func(_ context.Context, input aiContract.EmbeddingModelInput) (aiContract.EmbeddingModelInfo, error) {
		return aiContract.EmbeddingModelInfo{ModelID: input.ModelID, Dimensions: 2}, nil
	}); err != nil {
		return err
	}
	return aula.Handle(kit, aiContract.Embed, func(_ context.Context, input aiContract.EmbedInput) ([][]float64, error) {
		result := make([][]float64, len(input.Texts))
		for index, text := range input.Texts {
			if strings.Contains(text, "cats") {
				result[index] = []float64{1, 0}
			} else {
				result[index] = []float64{0, 1}
			}
		}
		return result, nil
	})
}

func TestKnowledgeDocumentLifecycleAndCollectionIsolation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "knowledge.db"), TablePrefix: "test_"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	parser := &countingParser{}
	app := aula.New().Database(db).Use(embeddingModule{}, knowledge.Module{Parsers: map[string]rag.Parser{"parseonce": parser}})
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
	create := func(name string) uint64 {
		w := request("POST", "/knowledge-bases", strings.NewReader(fmt.Sprintf("{\"name\":%q,\"embedding_model_id\":1,\"chunk_size\":100,\"chunk_overlap\":10}", name)), "application/json")
		if w.Code != 201 {
			t.Fatalf("create=%d %s", w.Code, w.Body)
		}
		var result struct{ Data model.KnowledgeBase }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Data.Dimensions != 2 {
			t.Fatalf("dimensions=%d", result.Data.Dimensions)
		}
		return result.Data.ID
	}
	first, second := create("First"), create("Second")
	if w := request("PUT", fmt.Sprintf("/knowledge-bases/%d", first), strings.NewReader(`{"name":"Renamed","driver_config":null}`), "application/json"); w.Code != http.StatusOK {
		t.Fatalf("edit with null driver configuration=%d %s", w.Code, w.Body)
	}
	if w := request("PUT", fmt.Sprintf("/knowledge-bases/%d", first), strings.NewReader("{\"embedding_model_id\":2}"), "application/json"); w.Code != http.StatusConflict {
		t.Fatalf("model change=%d %s", w.Code, w.Body)
	}
	upload := func(base uint64, text string) uint64 {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("knowledge_base_id", fmt.Sprint(base))
		file, err := form.CreateFormFile("file", "notes.txt")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(file, text)
		form.Close()
		w := request("POST", "/knowledge/documents", &body, form.FormDataContentType())
		if w.Code != 201 {
			t.Fatalf("upload=%d %s", w.Code, w.Body)
		}
		var result struct {
			Data struct {
				ID     uint64
				Chunks int
				URL    string
				Name   string
			}
		}
		json.Unmarshal(w.Body.Bytes(), &result)
		if result.Data.Chunks < 1 {
			t.Fatal("no document chunks were indexed")
		}
		if result.Data.URL == "" || result.Data.Name != "notes.txt" {
			t.Fatal("upload result is missing its admin URL or filename")
		}
		return result.Data.ID
	}
	document := upload(first, "cats live in a warm home")
	upload(second, "dogs live in another home")
	search := func(base uint64) string {
		w := request("POST", "/knowledge/search", strings.NewReader(fmt.Sprintf("{\"knowledge_base_id\":%d,\"query\":\"cats\",\"limit\":10}", base)), "application/json")
		if w.Code != 200 {
			t.Fatalf("search=%d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	if result := search(first); !strings.Contains(result, "cats live") || strings.Contains(result, "dogs live") {
		t.Fatalf("collection isolation: %s", result)
	}
	if result := search(second); !strings.Contains(result, "dogs live") {
		t.Fatalf("second collection: %s", result)
	}
	if w := request("DELETE", fmt.Sprintf("/knowledge/documents/%d", document), nil, ""); w.Code != 200 {
		t.Fatalf("delete document=%d %s", w.Code, w.Body)
	}
	if result := search(first); strings.Contains(result, "cats live") {
		t.Fatalf("deleted vector remained: %s", result)
	}
	upload(first, "cats return home")
	if w := request("DELETE", fmt.Sprintf("/knowledge-bases/%d", first), nil, ""); w.Code != 200 {
		t.Fatalf("delete base=%d %s", w.Code, w.Body)
	}
	if count, err := db.Use[model.Document]().Where("KnowledgeBaseID", first).Count(ctx); err != nil || count != 0 {
		t.Fatalf("orphan documents=%d %v", count, err)
	}
	disk := app.Kit().Storage().MustOf(storage.DiskPrivate)
	files, err := disk.List(ctx, fmt.Sprintf("knowledge/%d", first), storage.Recursive())
	if err != nil || len(files.Items) != 0 {
		t.Fatalf("orphan stored files=%v,%v", files, err)
	}
	if result := search(second); !strings.Contains(result, "dogs live") {
		t.Fatal("deleting one collection removed another")
	}

	// Verify documents are parsed once during HTTP upload + ingest.
	var parseBody bytes.Buffer
	parseForm := multipart.NewWriter(&parseBody)
	_ = parseForm.WriteField("knowledge_base_id", fmt.Sprint(second))
	pf, _ := parseForm.CreateFormFile("file", "single.parseonce")
	_, _ = io.WriteString(pf, "dogs parsed once")
	_ = parseForm.Close()
	if w := request("POST", "/knowledge/documents", &parseBody, parseForm.FormDataContentType()); w.Code != 201 {
		t.Fatalf("parseonce upload=%d %s", w.Code, w.Body)
	}
	if parser.calls != 1 {
		t.Fatalf("parser calls = %d, want 1", parser.calls)
	}
}
