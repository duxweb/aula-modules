package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/install"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
)

func TestInstallCreatesFirstAdministratorAndStartsSession(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	manager := setup.New(root)
	const databasePath, completePath = "/api/admin/install/database", "/api/admin/install/complete"
	const databaseBody = `{"driver":"sqlite","dsn":"storage/aula.sqlite"}`
	const otherAdmin = `{"username":"other","password":"other-password"}`
	newApp := func() *aula.App {
		return aula.New().
			Setup(aula.SetupConfig{Root: root}).
			OpenAPI().
			Frontend(aula.FrontendConfig{ID: "test", Title: "Test"}).
			Module(system.Module{}, install.Module{})
	}
	serve := func(app *aula.App, method, path, body, token string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(response, request)
		return response
	}
	assertMissing := func(paths ...string) {
		t.Helper()
		for _, path := range paths {
			if _, err := os.Stat(filepath.Join(root, path)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s should not exist: stat error = %v", path, err)
			}
		}
	}
	assertRestart := func(response *httptest.ResponseRecorder) {
		t.Helper()
		var result struct {
			Data struct {
				RestartRequired bool `json:"restart_required"`
			} `json:"data"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || !result.Data.RestartRequired {
			t.Fatalf("expected successful restart response, got %d %s", response.Code, response.Body)
		}
	}

	setupApp := newApp()
	if err := setupApp.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	response := serve(setupApp, http.MethodGet, "/admin/manifest.json", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("unconfigured manifest status = %d, body = %s", response.Code, response.Body.String())
	}
	var setupManifest struct {
		Routes []struct {
			Path   string `json:"path"`
			Public bool   `json:"public"`
		} `json:"routes"`
		Menu []struct {
			Name string `json:"name"`
		} `json:"menu"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &setupManifest); err != nil {
		t.Fatal(err)
	}
	if len(setupManifest.Routes) != 1 || !setupManifest.Routes[0].Public || setupManifest.Routes[0].Path != "/" {
		t.Fatalf("unconfigured routes = %#v", setupManifest.Routes)
	}
	if len(setupManifest.Menu) != 1 || setupManifest.Menu[0].Name != "install.status" {
		t.Fatalf("unconfigured menu = %#v", setupManifest.Menu)
	}
	for _, path := range []string{"/install", "/api/admin/install/status", "/api/admin/install/environment"} {
		if public := serve(setupApp, http.MethodGet, path, "", ""); public.Code != http.StatusOK {
			t.Fatalf("public %s status = %d", path, public.Code)
		}
	}
	assertMissing("config/database.toml", "storage/aula.sqlite", "storage/install.lock")
	if bad := serve(setupApp, http.MethodPost, databasePath, `{"driver":"sqlite","dsn":"storage/aula.sqlite","table_prefix":"bad;prefix"}`, ""); bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid table_prefix status = %d, want 400", bad.Code)
	}
	assertRestart(serve(setupApp, http.MethodPost, databasePath, databaseBody, ""))
	if state, err := manager.State(); err != nil || state != setup.Installing {
		t.Fatalf("database setup state = %q, %v", state, err)
	}

	beforeRestart := serve(setupApp, http.MethodGet, "/api/admin/install/status", "", "")
	if !bytes.Contains(beforeRestart.Body.Bytes(), []byte(`"database_ready":false`)) || !bytes.Contains(beforeRestart.Body.Bytes(), []byte(`"admin_ready":false`)) {
		t.Fatalf("old instance announced readiness: %s", beforeRestart.Body)
	}
	early := serve(setupApp, http.MethodPost, completePath, `{"username":"admin","name":"Administrator","password":"long-and-secure-password"}`, "")
	if early.Code != http.StatusConflict || !bytes.Contains(early.Body.Bytes(), []byte("restart")) {
		t.Fatalf("premature completion = %d %s", early.Code, early.Body)
	}
	assertMissing("storage/install.lock")
	if err := setupApp.Runa().Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	app := newApp()
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	afterRestart := serve(app, http.MethodGet, "/api/admin/install/status", "", "")
	if !bytes.Contains(afterRestart.Body.Bytes(), []byte(`"database_ready":true`)) || !bytes.Contains(afterRestart.Body.Bytes(), []byte(`"admin_ready":true`)) {
		t.Fatalf("new instance did not announce readiness: %s", afterRestart.Body)
	}
	// A freshly loaded wizard and status polling must both see the next step.
	for _, path := range []string{"/install", "/api/admin/install/status"} {
		resumed := serve(app, http.MethodGet, path, "", "")
		if resumed.Code != http.StatusOK || !bytes.Contains(resumed.Body.Bytes(), []byte(`"state":"installing"`)) {
			t.Fatalf("%s did not resume at the administrator step", path)
		}
	}
	if repeated := serve(app, http.MethodPost, databasePath, `{"driver":"sqlite","dsn":"storage/replay.sqlite"}`, ""); repeated.Code != http.StatusBadRequest {
		t.Fatalf("repeated configuration status = %d, want 400", repeated.Code)
	}
	assertMissing("storage/replay.sqlite")
	for _, registered := range app.Kit().RouteRegistry().Routes() {
		if registered.MetaAs[string]("resource") != "system.log" {
			continue
		}
		if registered.Method == http.MethodPost || registered.Method == http.MethodPut || registered.Method == http.MethodDelete {
			t.Fatalf("read-only system log resource exposed %s %s", registered.Method, registered.FullPath)
		}
	}
	settings, err := aula.Request(ctx, app.Kit(), aula.SettingsGet, aula.SettingValuesInput{})
	if err != nil {
		t.Fatal(err)
	}
	if settings["site.title"] != "Aula" || settings["site.locale"] != "en-US" {
		t.Fatalf("default settings = %#v", settings)
	}
	// Installing seeds each module's preset menus into the stored tree. A
	// seeded menu stores no title or icon of its own; it inherits its page's.
	menus, err := aula.Request(ctx, app.Kit(), aula.MenuTree, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	seeded := 0
	var walk func([]*menu.Node)
	walk = func(nodes []*menu.Node) {
		for _, node := range nodes {
			seeded++
			if node.Route == "system.administrator.list" && (len(node.Titles) != 0 || node.Icon != "" || node.Hidden || node.Source != "system") {
				t.Fatalf("a seeded menu stored values of its own: %#v", node)
			}
			if node.Route == "install.status" {
				t.Fatal("the installer was stored as a menu")
			}
			walk(node.Children)
		}
	}
	walk(menus)
	if seeded < 10 {
		t.Fatalf("preset menus were not seeded: %d", seeded)
	}
	assertMissing("storage/install.guard", "storage/install.pending", "storage/install.created", "storage/install.lock")
	assertRestart(serve(app, http.MethodPost, completePath, `{"username":"admin","name":"Administrator","password":"long-and-secure-password"}`, ""))
	if state, err := manager.State(); err != nil || state != setup.Ready {
		t.Fatalf("installation state = %q, %v", state, err)
	}
	checkReplay := func(app *aula.App) {
		t.Helper()
		for path, body := range map[string]string{databasePath: `{"driver":"sqlite","dsn":"storage/replay.sqlite"}`, completePath: otherAdmin} {
			if replay := serve(app, http.MethodPost, path, body, ""); replay.Code != http.StatusNotFound {
				t.Fatalf("replayed %s: got %d, want 404", path, replay.Code)
			}
		}
		assertMissing("storage/replay.sqlite")
	}
	checkReplay(app)
	if err := app.Runa().Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	app = newApp()
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	checkReplay(app)
	status := serve(app, http.MethodGet, "/api/admin/install/status", "", "")
	if status.Code != http.StatusOK || !bytes.Contains(status.Body.Bytes(), []byte(`"state":"ready"`)) {
		t.Fatalf("wizard cannot confirm completion: %d %s", status.Code, status.Body)
	}
	response = serve(app, http.MethodPost, "/api/admin/login", `{"username":"admin","password":"long-and-secure-password"}`, "")
	if response.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", response.Code, response.Body.String())
	}
	var login struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	if login.Data.Token == "" {
		t.Fatalf("login response has no bearer token: %s", response.Body.String())
	}
	response = serve(app, http.MethodGet, "/api/admin/me", "", login.Data.Token)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"username":"admin"`)) {
		t.Fatalf("me status = %d, body = %s", response.Code, response.Body.String())
	}
	response = serve(app, http.MethodGet, "/api/admin/system/dashboard", "", login.Data.Token)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"key":"administrators"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"canReadLogs":true`)) {
		t.Fatalf("dashboard status = %d, body = %s", response.Code, response.Body.String())
	}
	response = serve(app, http.MethodGet, "/admin/manifest.json", "", login.Data.Token)
	if !bytes.Contains(response.Body.Bytes(), []byte(`"path":"/"`)) || !bytes.Contains(response.Body.Bytes(), []byte(`"name":"system.dashboard"`)) {
		t.Fatalf("manifest has no dashboard home: %s", response.Body.String())
	}
	response = serve(app, http.MethodGet, "/api/admin/administrators?page=1&pageSize=10", "", login.Data.Token)
	if response.Code != http.StatusOK {
		t.Fatalf("administrator list status = %d, body = %s", response.Code, response.Body.String())
	}
	var list struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 1 || list.Meta.Total != 1 || list.Data[0]["username"] != "admin" {
		t.Fatalf("administrator list response = %#v, body = %s", list, response.Body.String())
	}
	response = serve(app, http.MethodPut, "/api/admin/administrators/1", `{"username":"admin","name":"Updated Administrator","password":""}`, login.Data.Token)
	if response.Code != http.StatusOK {
		t.Fatalf("administrator update with blank password status = %d, body = %s", response.Code, response.Body.String())
	}
	response = serve(app, http.MethodPost, "/api/admin/login", `{"username":"admin","password":"long-and-secure-password"}`, "")
	if response.Code != http.StatusOK {
		t.Fatalf("login after administrator update status = %d, body = %s", response.Code, response.Body.String())
	}
	response = serve(app, http.MethodGet, "/api/admin/openapi.json", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("administrator OpenAPI contract status = %d, body = %s", response.Code, response.Body.String())
	}
	var document struct {
		Paths map[string]map[string]struct {
			Summary    string `json:"summary"`
			Parameters []struct {
				Name string `json:"name"`
			} `json:"parameters"`
			Responses map[string]struct {
				Content map[string]struct {
					Schema struct {
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	listDoc := document.Paths["/api/admin/administrators"]["get"]
	parameterNames := make(map[string]struct{}, len(listDoc.Parameters))
	for _, parameter := range listDoc.Parameters {
		parameterNames[parameter.Name] = struct{}{}
	}
	responseSchema := listDoc.Responses["200"].Content["application/json"].Schema.Properties
	if listDoc.Summary != "List administrators" || len(parameterNames) != 2 || responseSchema["data"] == nil || responseSchema["meta"] == nil {
		t.Fatalf("administrator list OpenAPI operation = %#v", listDoc)
	}
	response = serve(app, http.MethodGet, "/admin/manifest.json", "", login.Data.Token)
	if response.Code != http.StatusOK {
		t.Fatalf("ready manifest status = %d, body = %s", response.Code, response.Body.String())
	}
	if bytes.Contains(response.Body.Bytes(), []byte(`"name":"install.status"`)) {
		t.Fatalf("ready manifest still exposes installer menu: %s", response.Body.String())
	}
	if !bytes.Contains(response.Body.Bytes(), []byte(`"name":"system.administrator.list"`)) {
		t.Fatalf("ready manifest does not expose system menu: %s", response.Body.String())
	}
	var readyManifest struct {
		App struct {
			Locales []struct {
				Value string `json:"value"`
			} `json:"locales"`
		} `json:"app"`
		Routes []struct {
			Path     string `json:"path"`
			Redirect string `json:"redirect"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &readyManifest); err != nil {
		t.Fatal(err)
	}
	if len(readyManifest.App.Locales) != 2 || readyManifest.App.Locales[0].Value != "en-US" || readyManifest.App.Locales[1].Value != "zh-CN" {
		t.Fatalf("ready manifest locales = %#v", readyManifest.App.Locales)
	}
	if len(readyManifest.Routes) < 2 || readyManifest.Routes[0].Path != "/" || readyManifest.Routes[0].Redirect != "" {
		t.Fatalf("ready manifest default route = %#v", readyManifest.Routes)
	}
}

func TestStandaloneInstallPage(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	app := aula.New().Setup(aula.SetupConfig{Root: root}).Frontend(aula.FrontendConfig{Title: "Test"}).Module(system.Module{}, install.Module{})
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	get := func(path string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Accept", "text/html")
		response := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(response, request)
		return response
	}
	page := get("/install")
	body := page.Body.String()
	if page.Code != http.StatusOK || !bytes.Contains(page.Body.Bytes(), []byte(`id="form-database"`)) {
		t.Fatalf("install page = %d %s", page.Code, body)
	}
	if bytes.Contains(page.Body.Bytes(), []byte(`data-credential`)) {
		t.Fatal("install page must not prompt for an install token")
	}
	for _, want := range []string{`"state":"unconfigured"`, `"zh-CN"`, `lumi`} {
		if want == "lumi" {
			if bytes.Contains(page.Body.Bytes(), []byte("lumi-admin")) {
				t.Fatal("install page must not load the admin UI")
			}
			continue
		}
		if !bytes.Contains(page.Body.Bytes(), []byte(want)) {
			t.Fatalf("install page missing %s", want)
		}
	}
	if welcome := get("/"); !bytes.Contains(welcome.Body.Bytes(), []byte(`href="/install"`)) {
		t.Fatalf("welcome does not link to installer: %s", welcome.Body)
	}

	if err := os.MkdirAll(filepath.Join(root, "storage"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config", "database.toml"), []byte("driver = \"sqlite\"\ndsn = \"storage/aula.sqlite\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "storage", "install.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if ready := get("/install"); ready.Code < 300 || ready.Code >= 400 || ready.Header().Get("Location") != "/admin" {
		t.Fatalf("ready install page = %d %s", ready.Code, ready.Header().Get("Location"))
	}
}
