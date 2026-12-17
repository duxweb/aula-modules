package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
)

func TestPreferencesRequireTitleAndSaveTheGroupAtomically(t *testing.T) {
	test := newUploadTest(t)
	response := test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "Original site", "copyright": "Original copyright"}, "valid")
	test.expect(response, http.StatusOK)
	response = test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "Original site", "copyright": "Original copyright"}, "valid")
	test.expect(response, http.StatusOK)
	response = test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "  ", "copyright": "Changed copyright"}, "valid")
	test.expect(response, http.StatusUnprocessableEntity)
	var invalid struct {
		Errors []struct{ Path, Message string } `json:"errors"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &invalid); err != nil || len(invalid.Errors) != 1 || invalid.Errors[0].Path != "title" || invalid.Errors[0].Message == "" {
		t.Fatalf("missing title field error: %s, %v", response.Body, err)
	}
	sqlDB, err := test.db.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqlDB.ExecContext(context.Background(), `CREATE TRIGGER reject_preference BEFORE INSERT ON system_settings WHEN NEW.key = 'site.copyright' AND NEW.value = 'reject' BEGIN SELECT RAISE(ABORT, 'test grouped save failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	response = test.json(http.MethodPut, "/system/preferences/site", map[string]any{"title": "Must roll back", "copyright": "reject"}, "valid")
	test.expect(response, http.StatusInternalServerError)
	for key, expected := range map[string]string{"site.title": "Original site", "site.copyright": "Original copyright"} {
		row, err := test.db.Use[model.Setting]().Where("Key", key).First(context.Background())
		if err != nil || row == nil || row.Value != expected {
			t.Fatalf("group save changed %s after failure: %#v, %v", key, row, err)
		}
	}
}

func TestBrandingRefreshesAfterGroupedAndCRUDSettingsCommits(t *testing.T) {
	fixture := newUploadTest(t)
	title := func() string {
		w := fixture.request("GET", "/admin/config.json", nil, "", "valid")
		fixture.expect(w, 200)
		var config struct {
			Panels struct{ Login struct{ Title string } }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &config); err != nil {
			t.Fatal(err)
		}
		return config.Panels.Login.Title
	}
	_ = title()
	fixture.expect(fixture.json("PUT", "/system/preferences/site", map[string]string{"title": "Grouped title"}, "valid"), 200)
	if title() != "Grouped title" {
		t.Fatal("group save did not invalidate branding")
	}
	row, err := fixture.db.Use[model.Setting]().Where("Key", "site.title").First(context.Background())
	if err != nil || row == nil {
		t.Fatalf("site setting missing: %v", err)
	}
	target := fmt.Sprintf("/settings/%d", row.ID)
	fixture.expect(fixture.json("PUT", target, map[string]string{"key": "site.title", "value": "CRUD title"}, "valid"), 200)
	if title() != "CRUD title" {
		t.Fatal("CRUD commit did not invalidate branding")
	}
	fixture.expect(fixture.json("DELETE", target, nil, "valid"), 200)
	if title() != "Aula" {
		t.Fatal("CRUD deletion left stale branding")
	}
}

// extraSettingsModule adds its own section, as a plugin would: an inline
// fragment, typed settings and a check that runs through the save event.
type extraSettingsModule struct{}

func (extraSettingsModule) Name() string { return "extra" }

func (extraSettingsModule) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.AddSettingsSection(aula.SettingsSection{
		Name: "extra", Label: "Extra", Sort: 500,
		Fragment: json.RawMessage(`{"state":{"extra":{}},"elements":{"extra-form":{"type":"SettingsForm","props":{"resource":"system/preferences","id":"extra"},"children":[]}},"children":["extra-form"]}`),
		Settings: []aula.SettingDefinition{
			{Key: "extra.on", Default: "true", Type: aula.SettingBool},
			{Key: "extra.limit", Default: "5", Type: aula.SettingNumber},
		},
	}); err != nil {
		return err
	}
	kit.ValidateSettings("extra", func(_ context.Context, values map[string]string) map[string]string {
		if values["extra.limit"] == "13" {
			return map[string]string{"limit": "Not that one"}
		}
		return nil
	})
	return nil
}

func TestModulesAddSettingsSectionsAndSaveThroughTheSharedEndpoint(t *testing.T) {
	test := newUploadTest(t, extraSettingsModule{})
	// The page frame holds nothing of its own; every section is added.
	w := test.request(http.MethodGet, "/admin/assets/system/pages/settings.json", nil, "", "valid")
	test.expect(w, http.StatusOK)
	var page struct {
		State    map[string]any
		Elements map[string]map[string]any
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	sections := []string{}
	for _, item := range page.Elements["page"]["props"].(map[string]any)["sections"].([]any) {
		sections = append(sections, item.(map[string]any)["value"].(string))
	}
	if fmt.Sprint(sections) != "[site upload extra]" || page.State["section"] != "site" {
		t.Fatalf("sections = %v, opened = %v", sections, page.State["section"])
	}
	if visible := fmt.Sprint(page.Elements["extra-form"]["visible"]); visible != "map[$state:/section eq:extra]" {
		t.Fatalf("extra card visibility = %s", visible)
	}

	read := func() map[string]any {
		w := test.request(http.MethodGet, "/api/admin/system/preferences/extra", nil, "", "valid")
		test.expect(w, http.StatusOK)
		var response struct{ Data map[string]any }
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response.Data
	}
	if values := read(); values["on"] != true || values["limit"] != float64(5) {
		t.Fatalf("defaults = %#v", values)
	}
	test.expect(test.json(http.MethodPut, "/system/preferences/extra", map[string]any{"on": false, "limit": 13}, "valid"), http.StatusUnprocessableEntity)
	test.expect(test.json(http.MethodPut, "/system/preferences/extra", map[string]any{"on": "yes"}, "valid"), http.StatusUnprocessableEntity)
	test.expect(test.json(http.MethodPut, "/system/preferences/extra", map[string]any{"on": false, "limit": 8}, "valid"), http.StatusOK)
	if values := read(); values["on"] != false || values["limit"] != float64(8) {
		t.Fatalf("saved = %#v", values)
	}
	// Only groups a section declares can be read or written.
	test.expect(test.request(http.MethodGet, "/api/admin/system/preferences/storage", nil, "", "valid"), http.StatusNotFound)
}

func TestSiteHomeOptionsValidationAndManifestRefresh(t *testing.T) {
	test := newUploadTest(t)

	// 1. Options endpoint lists bindable pages with "/" first.
	w := test.request(http.MethodGet, "/api/admin/system/preferences/home-options", nil, "", "valid")
	test.expect(w, http.StatusOK)
	var optionsResp struct {
		Data []struct {
			Label       string `json:"label"`
			Value       string `json:"value"`
			Description string `json:"description"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &optionsResp); err != nil {
		t.Fatal(err)
	}
	if len(optionsResp.Data) < 2 || optionsResp.Data[0].Value != "/" {
		t.Fatalf("home options = %#v, want '/' first", optionsResp.Data)
	}

	// 2. Rejects unknown page path.
	bad := test.json(http.MethodPut, "/system/preferences/site", map[string]any{"home": "/does/not/exist"}, "valid")
	test.expect(bad, http.StatusUnprocessableEntity)

	// 3. Saves a valid page and refreshes /admin/manifest.json immediately.
	ok := test.json(http.MethodPut, "/system/preferences/site", map[string]any{"home": "/system/files"}, "valid")
	test.expect(ok, http.StatusOK)
	mw := test.request(http.MethodGet, "/admin/manifest.json", nil, "", "valid")
	test.expect(mw, http.StatusOK)
	var manifest struct {
		App    map[string]any   `json:"app"`
		Routes []map[string]any `json:"routes"`
	}
	if err := json.Unmarshal(mw.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.App["home"] != "/system/files" {
		t.Fatalf("manifest app.home = %v, want /system/files", manifest.App["home"])
	}
	if len(manifest.Routes) == 0 || manifest.Routes[0]["path"] != "/" || manifest.Routes[0]["redirect"] != "/system/files" {
		t.Fatalf("manifest first route = %#v, want redirect to /system/files", manifest.Routes[0])
	}

	// 4. Clearing home restores default dashboard at "/".
	clearResp := test.json(http.MethodPut, "/system/preferences/site", map[string]any{"home": ""}, "valid")
	test.expect(clearResp, http.StatusOK)
	mw = test.request(http.MethodGet, "/admin/manifest.json", nil, "", "valid")
	test.expect(mw, http.StatusOK)
	manifest = struct {
		App    map[string]any   `json:"app"`
		Routes []map[string]any `json:"routes"`
	}{}
	if err := json.Unmarshal(mw.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if _, hasHome := manifest.App["home"]; hasHome {
		t.Fatalf("expected cleared home to omit app.home, got %v", manifest.App["home"])
	}
	if len(manifest.Routes) == 0 || manifest.Routes[0]["path"] != "/" || manifest.Routes[0]["name"] != "system.dashboard" {
		t.Fatalf("expected restored dashboard at '/', got %#v", manifest.Routes[0])
	}
}

func TestSignInPreferenceOverridesAndRestoresConfiguration(t *testing.T) {
	f := newUploadTest(t)
	cfg := f.app.Kit().Config()
	for key, value := range map[string]string{"form_title": "From config", "hero_image": "/day.webp", "page": "/admin/login.json"} {
		if err := cfg.Set("app.admin.login."+key, value); err != nil {
			t.Fatal(err)
		}
	}
	login := func() map[string]any {
		w := f.request("GET", "/admin/config.json", nil, "", "")
		f.expect(w, 200)
		var doc struct {
			Panels struct{ Login map[string]any }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Panels.Login
	}
	save := func(data map[string]any, status int) {
		f.expect(f.json("PUT", "/system/preferences/login", data, "valid"), status)
	}
	f.expect(f.json("PUT", "/system/preferences/site", map[string]any{"title": "North Studio"}, "valid"), 200)
	save(map[string]any{"hero_image": []string{"/art.webp"}, "form_title": "Saved", "page": "/admin/untrusted.js", "hero_title": "Retired", "features": []any{map[string]string{"title": "Reports"}}}, 200)
	got := login()
	if got["title"] != "North Studio" || got["badge"] != "NORTH STUDIO / WORKSPACE" || got["heroImage"] != "/art.webp" || got["formTitle"] != "Saved" || got["page"].(map[string]any)["src"] != "/admin/login.json" {
		t.Fatalf("Saved branding = %v", got)
	}
	if got["features"] != nil || got["heroTitle"] != nil {
		t.Fatalf("Retired settings reached sign-in page: %v", got)
	}
	save(map[string]any{"hero_image": []string{}, "form_title": ""}, 200)
	got = login()
	if got["heroImage"] != "/day.webp" || got["formTitle"] != "From config" {
		t.Fatalf("Restored branding = %v", got)
	}
}

func TestSharedBrandColorOverridesAndRestoresTheme(t *testing.T) {
	f := newUploadTest(t)
	if err := f.app.Kit().Config().Set("app.admin.theme.brand", "#109968"); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		w := f.request("GET", "/admin/config.json", nil, "", "")
		f.expect(w, http.StatusOK)
		var config struct {
			Panels struct {
				Brand string
				Login struct{ Variant string }
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &config); err != nil {
			t.Fatal(err)
		}
		if config.Panels.Brand != want || config.Panels.Login.Variant != "signal" {
			t.Fatalf("public panel = %+v, want Signal with brand %q", config.Panels, want)
		}
	}
	save := func(color string, status int) {
		t.Helper()
		f.expect(f.json(http.MethodPut, "/system/preferences/site", map[string]any{"brand": color}, "valid"), status)
	}
	check("#109968")
	save("#C1FF44", http.StatusOK)
	check("#C1FF44")
	save("invalid", http.StatusUnprocessableEntity)
	check("#C1FF44")
	save("", http.StatusOK)
	check("#109968")
}
