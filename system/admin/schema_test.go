package admin_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestSystemAdminRoutesExposeOpenAPIAndToolSchemas(t *testing.T) {
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "system_schema.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })

	app := aula.New().Database(db).Module(system.Module{})
	app.Kit().Auth().Permission(auth.PermissionFunc(func(any, *auth.Info, string) error { return nil }))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	for _, r := range app.Kit().RouteRegistry().Routes() {
		if r == nil || !strings.HasPrefix(r.Path, "/api/admin/") {
			continue
		}
		if r.Path == "/api/admin/realtime" || strings.HasPrefix(r.Path, "/api/admin/dictionaries") || strings.HasPrefix(r.Path, "/api/admin/ui") {
			continue
		}
		if r.SchemaDef == nil {
			t.Errorf("route %s %s (%s) is missing OpenAPI SchemaDef", r.Method, r.Path, r.RouteName)
		}
	}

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

	checkBodyField("POST", "/api/admin/system/dictionaries", "code")
	checkBodyField("POST", "/api/admin/system/menus", "kind")
	checkBodyField("PUT", "/api/admin/system/languages/{code}", "enabled")

	rawPref, err := listTool.Invoke(superCtx, json.RawMessage(`{"prefix":"/api/admin/system/preferences/{group}","method":"PUT","include_schema":true}`))
	if err != nil {
		t.Fatalf("admin.api.list preferences failed: %v", err)
	}
	if !strings.Contains(string(rawPref), `"group"`) || !strings.Contains(string(rawPref), `"request_body"`) {
		t.Fatalf("expected group param and request_body on PUT preferences, got: %s", string(rawPref))
	}
}
