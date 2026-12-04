package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	ai "github.com/duxweb/aula-modules/ai"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula/setup"
	aisearch "github.com/duxweb/runa/ai/search"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
)

type customSearchDriver struct {
	name string
	fail bool
}

func (d customSearchDriver) Name() string { return d.name }

func (d customSearchDriver) Meta() aisearch.DriverMeta {
	return aisearch.DriverMeta{Name: d.name, Label: "Custom " + d.name, Free: true}
}

func (d customSearchDriver) Search(_ context.Context, _ aisearch.Config, req aisearch.Request) (*aisearch.Response, error) {
	if d.fail {
		return nil, errors.New("upstream unavailable")
	}
	return &aisearch.Response{
		Provider: d.name,
		Query:    req.Query,
		Results: []aisearch.Result{
			{Title: "Custom Hit", URL: "https://example.com/" + d.name, Snippet: "Matched " + req.Query},
		},
	}, nil
}

func TestSearchEnginesCRUDFailoverAndCustomDriverEvent(t *testing.T) {
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "test-search-encryption-key-32-bytes!")
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "search_engines.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db).Module(ai.Module{})
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		if value.(auth.Context).Request().Header.Get("Authorization") == "Bearer super" {
			return &auth.Info{Name: "default", Data: core.Map{"id": "1", "role": "super", "permissions": []string{"*"}}}, nil
		}
		return nil, auth.ErrNoCredentials{}
	}))
	app.Kit().Auth().Permission(auth.PermissionFunc(func(_ any, info *auth.Info, _ string) error {
		if info == nil {
			return auth.ErrNoCredentials{}
		}
		return nil
	}))
	// Register two custom drivers via the ai.search.drivers extension event.
	app.Kit().Events().On(aiContract.SearchDrivers, func(_ context.Context, item *event.EventOf[*aiContract.SearchDriversPayload]) error {
		if err := item.Payload.Registry.Register(customSearchDriver{name: "failing_primary", fail: true}); err != nil {
			return err
		}
		return item.Payload.Registry.Register(customSearchDriver{name: "backup_custom"})
	}, event.ListenerName("test.custom.search.drivers"))

	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}

	req := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, path, &buf)
		r.Header.Set("Authorization", "Bearer super")
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(rec, r)
		return rec
	}

	// 1. Drivers endpoint lists all 9 built-in drivers plus the 2 event-registered drivers.
	driversRes := req(http.MethodGet, "/api/admin/ai/search-engines/drivers", nil)
	if driversRes.Code != 200 || !strings.Contains(driversRes.Body.String(), `"duckduckgo"`) || !strings.Contains(driversRes.Body.String(), `"bing"`) || !strings.Contains(driversRes.Body.String(), `"searxng"`) || !strings.Contains(driversRes.Body.String(), `"exa"`) || !strings.Contains(driversRes.Body.String(), `"backup_custom"`) {
		t.Fatalf("unexpected drivers response: %d %s", driversRes.Code, driversRes.Body.String())
	}

	// 1b. Default seed populates the 3 built-in free search engines.
	seededRes := req(http.MethodGet, "/api/admin/ai/search-engines", nil)
	if seededRes.Code != 200 {
		t.Fatalf("list seeded search engines failed: %d %s", seededRes.Code, seededRes.Body.String())
	}
	var seededPayload struct {
		Data []service.SearchEngineView `json:"data"`
	}
	if err := json.Unmarshal(seededRes.Body.Bytes(), &seededPayload); err != nil {
		t.Fatalf("decode seeded search engines: %v", err)
	}
	if len(seededPayload.Data) != 3 {
		t.Fatalf("expected 3 seeded free search engines, got %d: %+v", len(seededPayload.Data), seededPayload.Data)
	}
	byDriver := map[string]service.SearchEngineView{}
	for _, item := range seededPayload.Data {
		byDriver[item.Driver] = item
	}
	if !byDriver["duckduckgo"].Enabled || !byDriver["duckduckgo"].IsDefault {
		t.Fatalf("expected duckduckgo enabled and default: %+v", byDriver["duckduckgo"])
	}
	if !byDriver["wikipedia"].Enabled {
		t.Fatalf("expected wikipedia enabled: %+v", byDriver["wikipedia"])
	}
	if byDriver["searxng"].Enabled || byDriver["searxng"].BaseURL != "http://127.0.0.1:8080" {
		t.Fatalf("expected searxng disabled with default base_url: %+v", byDriver["searxng"])
	}

	// 2. Create failing primary (default, priority 10) and healthy backup (priority 20) with API key masked.
	p1 := req(http.MethodPost, "/api/admin/ai/search-engines", map[string]any{
		"name": "Primary", "driver": "failing_primary", "api_key": "secret-123", "priority": 10, "is_default": true, "enabled": true,
	})
	if p1.Code != 200 || strings.Contains(p1.Body.String(), "secret-123") || !strings.Contains(p1.Body.String(), `"has_api_key":true`) {
		t.Fatalf("create primary failed or leaked secret: %d %s", p1.Code, p1.Body.String())
	}
	p2 := req(http.MethodPost, "/api/admin/ai/search-engines", map[string]any{
		"name": "Backup", "driver": "backup_custom", "priority": 20, "enabled": true,
	})
	if p2.Code != 200 {
		t.Fatalf("create backup failed: %d %s", p2.Code, p2.Body.String())
	}

	// 3. Test draft endpoint succeeds against backup_custom.
	testRes := req(http.MethodPost, "/api/admin/ai/search-engines/test", map[string]any{
		"name": "Draft", "driver": "backup_custom", "query": "aula",
	})
	if testRes.Code != 200 || !strings.Contains(testRes.Body.String(), "https://example.com/backup_custom") {
		t.Fatalf("draft test failed: %d %s", testRes.Code, testRes.Body.String())
	}

	// 4. Built-in web.search tool is visible to both admin and user assistants and fails over automatically.
	state, err := service.FromKit(app.Kit())
	if err != nil {
		t.Fatal(err)
	}
	hasWebSearch := func(kind string) bool {
		for _, item := range state.ListTools(kind) {
			if item.Name == "web.search" {
				return true
			}
		}
		return false
	}
	if !hasWebSearch("admin") || !hasWebSearch("user") {
		t.Fatalf("expected web.search tool for both admin and user assistants")
	}
	out, err := state.WebSearch(ctx, service.WebSearchInput{Query: "failover test"})
	if err != nil {
		t.Fatalf("expected failover to backup_custom, got error: %v", err)
	}
	if out.Provider != "backup_custom" || len(out.Results) != 1 {
		t.Fatalf("unexpected failover result: %+v", out)
	}
}
