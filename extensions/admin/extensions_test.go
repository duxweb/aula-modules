package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/extensions"
	"github.com/duxweb/aula-modules/extensions/internal/service"
	"github.com/duxweb/aula/aulatest"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func newExtensionsApp(t *testing.T, withAIContracts bool) (*aula.App, map[string]string) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "ext.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db).Use(extensions.Module{})
	kit := app.Kit()
	kit.Auth().Auth("default", auth.AuthFunc(func(_ any) (*auth.Info, error) {
		return &auth.Info{Data: core.Map{"id": uint64(1), "permissions": []string{"*"}}}, nil
	}))
	stored := map[string]string{}
	_ = aula.Handle(kit, aula.SettingsGet, func(_ context.Context, in aula.SettingValuesInput) (map[string]string, error) {
		out := map[string]string{}
		for k, v := range stored {
			out[k] = v
		}
		return out, nil
	})
	_ = aula.Handle(kit, aula.SettingsSave, func(_ context.Context, in map[string]string) (bool, error) {
		for k, v := range in {
			stored[k] = v
		}
		return true, nil
	})
	if withAIContracts {
		_ = aula.Handle(kit, aula.SkillsListRequest, func(_ context.Context, _ struct{}) ([]aula.SkillSummary, error) {
			return []aula.SkillSummary{{ID: 1, Slug: "installed-skill", Name: "Installed Skill", Version: "1.0.0", Enabled: true}}, nil
		})
		_ = aula.Handle(kit, aula.SkillsImportURLRequest, func(_ context.Context, in aula.SkillURLImportInput) (aula.SkillInstallResult, error) {
			if in.ExpectedSlug != "remote-skill" {
				t.Errorf("expected selected slug, got %q", in.ExpectedSlug)
			}
			return aula.SkillInstallResult{ID: 2, Slug: "remote-skill", Name: "Remote Skill", Version: "1.1.0", SkippedScripts: []string{"scripts/run.py"}}, nil
		})
		_ = aula.Handle(kit, aula.SkillsInstallRequest, func(_ context.Context, in aula.SkillInstallInput) (aula.SkillInstallResult, error) {
			return aula.SkillInstallResult{ID: 2, Slug: in.Slug, Name: in.Name}, nil
		})
		_ = aula.Handle(kit, aula.MCPListRequest, func(_ context.Context, _ struct{}) ([]aula.MCPServerSummary, error) {
			return []aula.MCPServerSummary{}, nil
		})
		_ = aula.Handle(kit, aula.MCPInstallRequest, func(_ context.Context, in aula.MCPServerInstallInput) (aula.MCPServerInstallResult, error) {
			return aula.MCPServerInstallResult{ID: 10, Name: in.Name, Endpoint: in.Endpoint, ToolCount: 3}, nil
		})
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	return app, stored
}

func TestModulePages(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	app, _ := newExtensionsApp(t, false)
	aulatest.CheckModule(t, root, os.DirFS(root), []string{"en-US", "zh-CN"}, aulatest.Options{Kit: app.Kit(), Module: "extensions"})
}

func TestExtensionsDecouplingAndMultiSourceMarket(t *testing.T) {
	// 1. Without AI module: capabilities reports has_skills=false, has_mcp=false and still works cleanly.
	appNoAI, _ := newExtensionsApp(t, false)
	w := httptest.NewRecorder()
	appNoAI.Kit().RouteRegistry().Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/admin/extensions/capabilities", nil))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"has_skills":false`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"has_mcp":false`)) {
		t.Fatalf("unexpected capabilities without AI: %d %s", w.Code, w.Body.String())
	}

	// 2. With AI contracts + custom mock market server: save sources, fetch aggregated skills/MCP, and install.
	marketSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"skills": []map[string]any{
					{"slug": "installed-skill", "name": "Installed Skill", "version": "1.0.0", "url": "https://example.com/installed/SKILL.md"},
					{"slug": "remote-skill", "name": "Remote Skill", "version": "1.1.0", "url": "https://example.com/remote/SKILL.md"},
				},
				"mcp_servers": []map[string]any{
					{"name": "Docs MCP", "transport": "streamable_http", "endpoint": "https://docs.example.com/mcp"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer marketSrv.Close()
	prevClient := service.MarketHTTPClient
	service.MarketHTTPClient = marketSrv.Client()
	t.Cleanup(func() { service.MarketHTTPClient = prevClient })

	app, _ := newExtensionsApp(t, true)
	h := app.Kit().RouteRegistry().Handler()

	// Save source via settings endpoint.
	body, _ := json.Marshal(map[string]any{
		"sources": []map[string]any{
			{"name": "Team Source", "kind": "all", "url": marketSrv.URL + "/index.json", "token": "secret-tok", "enabled": true},
		},
	})
	w = httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/admin/extensions/settings/sources", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, req)
	if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("secret-tok")) {
		t.Fatalf("save sources failed or leaked token: %d %s", w.Code, w.Body.String())
	}

	// List skills from market -> marks installed-skill as installed.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/admin/extensions/market/skills", nil))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"installed":true`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"remote-skill"`)) {
		t.Fatalf("skills market: %d %s", w.Code, w.Body.String())
	}

	// Install skill via AI contract.
	installBody, _ := json.Marshal(map[string]any{"slug": "remote-skill", "url": "https://example.com/remote/SKILL.md"})
	w = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/admin/extensions/market/skills/install", bytes.NewReader(installBody))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, req)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"scripts/run.py"`)) {
		t.Fatalf("skill install: %d %s", w.Code, w.Body.String())
	}

	// Connect MCP via AI contract.
	mcpBody, _ := json.Marshal(map[string]any{"name": "Docs MCP", "transport": "streamable_http", "endpoint": "https://docs.example.com/mcp"})
	w = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/admin/extensions/market/mcp/install", bytes.NewReader(mcpBody))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, req)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"tool_count":3`)) {
		t.Fatalf("mcp install: %d %s", w.Code, w.Body.String())
	}
}
