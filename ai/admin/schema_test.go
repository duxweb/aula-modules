package admin_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestAIAdminRoutesExposeOpenAPIAndToolSchemas(t *testing.T) {
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "a-test-only-encryption-key")
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "ai_schema.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db).Module(ai.Module{})
	app.Kit().Auth().Permission(auth.PermissionFunc(func(any, *auth.Info, string) error { return nil }))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	for _, r := range app.Kit().RouteRegistry().Routes() {
		if r == nil || (!strings.HasPrefix(r.Path, "/api/admin/ai/") && !strings.HasPrefix(r.Path, "/api/admin/agent-sessions")) {
			continue
		}
		if r.Path == "/api/admin/ai/chat" {
			continue
		}
		if r.SchemaDef == nil {
			t.Errorf("route %s %s (%s) is missing OpenAPI SchemaDef", r.Method, r.Path, r.RouteName)
		}
	}

	// Verify admin.api.list surfaces request_body & parameters from the same SchemaDef.
	listTool, err := app.Kit().Tools().Get("admin.api.list")
	if err != nil {
		t.Fatal(err)
	}
	superCtx := aula.WithCaller(
		auth.WithInfo(ctx, &auth.Info{Name: "default", Data: core.Map{"id": "1"}}),
		aula.Caller{Kind: aula.CallerAdmin, UID: "1"},
	)

	checkBodyField := func(method, path, field string) {
		t.Helper()
		raw, err := listTool.Invoke(superCtx, json.RawMessage(`{"prefix":"`+path+`","method":"`+method+`","include_schema":true}`))
		if err != nil {
			t.Fatalf("admin.api.list %s %s failed: %v", method, path, err)
		}
		var out aula.AdminAPIListOutput
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		for _, ep := range out.Endpoints {
			if ep.Path == path && ep.Method == method {
				if ep.RequestBody == nil || ep.RequestBody.Properties[field] == nil {
					t.Fatalf("expected request_body.%s on %s %s, got %+v", field, method, path, ep.RequestBody)
				}
				return
			}
		}
		t.Fatalf("endpoint %s %s not found in admin.api.list", method, path)
	}

	checkBodyField("PUT", "/api/admin/ai/assistants/{id}", "instruction")
	checkBodyField("POST", "/api/admin/ai/skills", "content")
	checkBodyField("POST", "/api/admin/ai/skills/import", "markdown")
	checkBodyField("POST", "/api/admin/ai/mcp-servers", "endpoint")
	checkBodyField("POST", "/api/admin/ai/api-keys", "scopes")

	rawUsage, err := listTool.Invoke(superCtx, json.RawMessage(`{"prefix":"/api/admin/ai/usage/stats","method":"GET","include_schema":true}`))
	if err != nil {
		t.Fatalf("admin.api.list usage/stats failed: %v", err)
	}
	if !strings.Contains(string(rawUsage), `"granularity"`) || !strings.Contains(string(rawUsage), `"group_by"`) {
		t.Fatalf("expected query params in usage/stats schema, got: %s", string(rawUsage))
	}
}
