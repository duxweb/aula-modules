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
	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/ai/rag"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/storage"
)

type countingParser struct{ calls int }

func (p *countingParser) Parse(_ context.Context, _ string, data []byte) (string, error) {
	p.calls++
	return string(data), nil
}

func TestKnowledgeBleveLifecycleScopesAndRPC(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver:      "sqlite",
		DSN:         filepath.Join(root, "knowledge.db"),
		TablePrefix: "test_",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)

	parser := &countingParser{}
	app := aula.New().Database(db).Use(knowledge.Module{
		Parsers:   map[string]rag.Parser{"parseonce": parser},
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

	// 1. Create general & admin knowledge bases with ZERO embedding model.
	createBase := func(name, scope, scopeID string) uint64 {
		payload := fmt.Sprintf(`{"name":%q,"scope":%q,"scope_id":%q,"chunk_size":300,"chunk_overlap":30}`, name, scope, scopeID)
		w := request("POST", "/knowledge-bases", strings.NewReader(payload), "application/json")
		if w.Code != http.StatusCreated {
			t.Fatalf("create base %s: status=%d body=%s", name, w.Code, w.Body.String())
		}
		var res struct{ Data model.KnowledgeBase }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res.Data.ID
	}

	generalID := createBase("产品文档", "general", "")
	adminID := createBase("后台运维手册", "admin", "")

	// 2. Upload file once (checks parser is only called once) into general base.
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("knowledge_base_id", fmt.Sprint(generalID))
	part, err := form.CreateFormFile("file", "guide.parseonce")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, "# 部署指南\n\n## MySQL 配置\nAula 支持 MySQL 与 SQLite 数据库，无需额外向量模型即可进行中文全文检索。\n\n## 定时任务\n支持 Cron 表达式调度。")
	form.Close()

	w := request("POST", "/knowledge/documents", &body, form.FormDataContentType())
	if w.Code != http.StatusCreated {
		t.Fatalf("upload status=%d body=%s", w.Code, w.Body.String())
	}
	if parser.calls != 1 {
		t.Fatalf("expected parser called once, got %d", parser.calls)
	}
	var docRes struct{ Data model.Document }
	if err := json.Unmarshal(w.Body.Bytes(), &docRes); err != nil {
		t.Fatal(err)
	}
	if docRes.Data.ChunkCount < 2 {
		t.Fatalf("expected >=2 heading chunks, got %d", docRes.Data.ChunkCount)
	}

	// 3. Import Q&A into admin base.
	qaPayload := fmt.Sprintf(`{"knowledge_base_id":%d,"title":"运维 FAQ","pairs":[{"question":"如何重启队列服务","answer":"在系统管理队列监控页面点击重试即可恢复消费"}]}`, adminID)
	w = request("POST", "/knowledge/documents/qa", strings.NewReader(qaPayload), "application/json")
	if w.Code != http.StatusCreated {
		t.Fatalf("import QA status=%d body=%s", w.Code, w.Body.String())
	}

	// 4. Bleve BM25 Chinese search + highlight + base isolation.
	w = request("POST", "/knowledge/search", strings.NewReader(fmt.Sprintf(`{"knowledge_base_id":%d,"query":"中文全文检索","limit":5}`, generalID)), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("search status=%d body=%s", w.Code, w.Body.String())
	}
	var searchRes struct{ Data service.SearchResponse }
	if err := json.Unmarshal(w.Body.Bytes(), &searchRes); err != nil {
		t.Fatal(err)
	}
	if len(searchRes.Data.Items) == 0 {
		t.Fatalf("expected Chinese BM25 hit in general base, got 0")
	}
	if !strings.Contains(searchRes.Data.Items[0].Highlight, "<mark>") {
		t.Fatalf("expected <mark> highlight in hit, got %q", searchRes.Data.Items[0].Highlight)
	}

	// Scope isolation: searching general base for admin QA term should return 0 hits.
	w = request("POST", "/knowledge/search", strings.NewReader(fmt.Sprintf(`{"knowledge_base_id":%d,"query":"重启队列服务","limit":5}`, generalID)), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("isolated search status=%d", w.Code)
	}
	searchRes.Data = service.SearchResponse{}
	_ = json.Unmarshal(w.Body.Bytes(), &searchRes)
	if len(searchRes.Data.Items) != 0 {
		t.Fatalf("expected 0 cross-base hits, got %d", len(searchRes.Data.Items))
	}

	// Scope-based search: scope="admin" finds the QA hit.
	w = request("POST", "/knowledge/search", strings.NewReader(`{"scope":"admin","query":"重启队列服务","limit":5}`), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("scope search status=%d body=%s", w.Code, w.Body.String())
	}
	searchRes.Data = service.SearchResponse{}
	_ = json.Unmarshal(w.Body.Bytes(), &searchRes)
	if len(searchRes.Data.Items) != 1 || !strings.Contains(searchRes.Data.Items[0].Answer, "队列监控") {
		t.Fatalf("expected admin QA hit, got %+v", searchRes.Data.Items)
	}

	// 5. Extension RPC contracts: EnsureBase -> UpsertText -> Search by (scope, scope_id) -> DeleteExternal.
	extBase, err := aula.Request(ctx, app.Kit(), contract.EnsureBase, contract.EnsureBaseInput{
		Scope:   "shop",
		ScopeID: "store-42",
		Name:    "店铺42商品知识库",
	})
	if err != nil {
		t.Fatalf("EnsureBase: %v", err)
	}
	extBase2, err := aula.Request(ctx, app.Kit(), contract.EnsureBase, contract.EnsureBaseInput{
		Scope:   "shop",
		ScopeID: "store-42",
		Name:    "店铺42商品知识库",
	})
	if err != nil || extBase2.ID != extBase.ID {
		t.Fatalf("EnsureBase not idempotent: %+v vs %+v (err=%v)", extBase, extBase2, err)
	}
	if _, err := aula.Request(ctx, app.Kit(), contract.UpsertText, contract.UpsertTextInput{
		KnowledgeBaseID: extBase.ID,
		ExternalID:      "sku-99",
		Title:           "旗舰蓝牙耳机",
		Content:         "# 规格\n支持主动降噪与 40 小时超长续航。",
	}); err != nil {
		t.Fatalf("UpsertText: %v", err)
	}
	extSearch, err := aula.Request(ctx, app.Kit(), contract.Search, contract.SearchInput{
		Scope:   "shop",
		ScopeID: "store-42",
		Query:   "主动降噪",
		Limit:   5,
	})
	if err != nil || len(extSearch.Items) != 1 {
		t.Fatalf("extension scoped search failed: err=%v items=%+v", err, extSearch.Items)
	}
	deleted, err := aula.Request(ctx, app.Kit(), contract.DeleteExternal, contract.DeleteExternalInput{
		KnowledgeBaseID: extBase.ID,
		ExternalID:      "sku-99",
	})
	if err != nil || !deleted {
		t.Fatalf("DeleteExternal failed: deleted=%v err=%v", deleted, err)
	}

	// 6. Preview chunks endpoint + PageIndex TOC & Read endpoints.
	w = request("POST", "/knowledge/preview-chunks", strings.NewReader(`{"text":"# 章节一\n内容一\n\n# 章节二\n内容二","chunk_strategy":"heading","chunk_size":200}`), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("preview status=%d body=%s", w.Code, w.Body.String())
	}
	w = request("GET", fmt.Sprintf("/knowledge/documents/%d/read?around=1", docRes.Data.ID), nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("read status=%d body=%s", w.Code, w.Body.String())
	}

	// 7. QA XLSX template download + upload round-trip.
	w = request("GET", "/knowledge/documents/qa/template", nil, "")
	if w.Code != http.StatusOK || len(w.Body.Bytes()) < 200 {
		t.Fatalf("qa template download: status=%d len=%d", w.Code, len(w.Body.Bytes()))
	}
	var qaBuf bytes.Buffer
	qaForm := multipart.NewWriter(&qaBuf)
	_ = qaForm.WriteField("knowledge_base_id", fmt.Sprint(generalID))
	qaPart, err := qaForm.CreateFormFile("file", "faq-template.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = qaPart.Write(w.Body.Bytes())
	qaForm.Close()
	w = request("POST", "/knowledge/documents/qa/upload", &qaBuf, qaForm.FormDataContentType())
	if w.Code != http.StatusCreated {
		t.Fatalf("qa xlsx upload: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestDynamicScopeRegistration(t *testing.T) {
	ctx := context.Background()

	// Part 1: Standalone knowledge module exposes ONLY "general" scope by default.
	root1 := t.TempDir()
	db1, err := aula.OpenDatabase(ctx, root1, setup.DatabaseConfig{
		Driver:      "sqlite",
		DSN:         filepath.Join(root1, "default.db"),
		TablePrefix: "test_",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close(ctx)

	app1 := aula.New().Database(db1).Use(knowledge.Module{IndexPath: ":memory:"})
	app1.Kit().Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
		return &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"*"}}}, nil
	}))
	if err := app1.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app1.Runa().Shutdown(ctx)

	req := func(app *aula.App, method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/admin"+path, nil)
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
		return w
	}

	w := req(app1, "GET", "/knowledge-bases")
	if w.Code != http.StatusOK {
		t.Fatalf("list default bases: status=%d body=%s", w.Code, w.Body.String())
	}
	var listRes struct {
		Scopes []contract.ScopeSpec `json:"scopes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listRes); err != nil {
		t.Fatal(err)
	}
	if len(listRes.Scopes) != 1 || listRes.Scopes[0].Key != contract.ScopeGeneral {
		t.Fatalf("expected only default general scope, got %+v", listRes.Scopes)
	}

	// Part 2: Consumer module registers "shop" via ScopeDrivers; unregistered "cms"
	// created via EnsureBase also appears as a fallback entry with allow_manual_create=false.
	root2 := t.TempDir()
	db2, err := aula.OpenDatabase(ctx, root2, setup.DatabaseConfig{
		Driver:      "sqlite",
		DSN:         filepath.Join(root2, "ext.db"),
		TablePrefix: "test_",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close(ctx)

	app2 := aula.New().Database(db2).Use(knowledge.Module{IndexPath: ":memory:"})
	app2.Kit().Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
		return &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"*"}}}, nil
	}))
	app2.Kit().Events().On(contract.ScopeDrivers, func(_ context.Context, ev *event.EventOf[*contract.Scopes]) error {
		ev.Payload.Registry.Register(contract.ScopeSpec{
			Key:               "shop",
			Label:             "Shop",
			Tone:              "brand",
			AllowManualCreate: true,
			Order:             20,
		})
		return nil
	})
	if err := app2.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app2.Runa().Shutdown(ctx)

	if _, err := aula.Request(ctx, app2.Kit(), contract.EnsureBase, contract.EnsureBaseInput{
		Scope:   "cms",
		ScopeID: "site-1",
		Name:    "CMS Docs",
	}); err != nil {
		t.Fatalf("EnsureBase cms: %v", err)
	}

	w = req(app2, "GET", "/knowledge-bases")
	if w.Code != http.StatusOK {
		t.Fatalf("list ext bases: status=%d body=%s", w.Code, w.Body.String())
	}
	listRes.Scopes = nil
	if err := json.Unmarshal(w.Body.Bytes(), &listRes); err != nil {
		t.Fatal(err)
	}
	if len(listRes.Scopes) != 3 {
		t.Fatalf("expected 3 scopes (general, shop, cms), got %+v", listRes.Scopes)
	}
	if listRes.Scopes[0].Key != "general" || listRes.Scopes[1].Key != "shop" || !listRes.Scopes[1].AllowManualCreate {
		t.Fatalf("unexpected registered scopes: %+v", listRes.Scopes)
	}
	if listRes.Scopes[2].Key != "cms" || listRes.Scopes[2].AllowManualCreate {
		t.Fatalf("expected fallback cms scope with allow_manual_create=false, got %+v", listRes.Scopes[2])
	}
}

func TestPreviewChunksRequiresDocumentPermission(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{
		Driver: "sqlite",
		DSN:    filepath.Join(root, "preview_rbac.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)

	app := aula.New().Database(db).Use(knowledge.Module{IndexPath: ":memory:"})
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(v any) (*auth.Info, error) {
		perms := map[string][]string{
			"Bearer guest":    {},
			"Bearer viewer":   {"knowledge.document.list"},
			"Bearer uploader": {"knowledge.document.upload"},
			"Bearer editor":   {"knowledge.document.edit"},
		}
		tok := v.(auth.Context).Request().Header.Get("Authorization")
		p, ok := perms[tok]
		if !ok {
			return nil, auth.ErrNoCredentials{}
		}
		return &auth.Info{Data: map[string]any{"id": 1, "permissions": p}}, nil
	}))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)

	send := func(token string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/admin/knowledge/preview-chunks", strings.NewReader(`{"text":"hello world","chunk_size":100}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := send("guest"); code != http.StatusForbidden {
		t.Fatalf("guest preview-chunks = %d, want 403", code)
	}
	if code := send("viewer"); code != http.StatusForbidden {
		t.Fatalf("viewer preview-chunks = %d, want 403", code)
	}
	if code := send("uploader"); code != http.StatusOK {
		t.Fatalf("uploader preview-chunks = %d, want 200", code)
	}
	if code := send("editor"); code != http.StatusOK {
		t.Fatalf("editor preview-chunks = %d, want 200", code)
	}
}
