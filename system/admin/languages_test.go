package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
)

type languageView struct {
	Code        string
	Name        string
	DefaultName string `json:"default_name"`
	Enabled     bool
	Builtin     bool
	Total       int
	Translated  int
	Overridden  int
	Deletable   bool
	Fallback    bool
}

type translationView struct {
	Key        string
	Module     string
	Source     string
	Default    string
	Value      string
	Overridden bool
}

type importView struct {
	Imported    int
	Unchanged   int
	Unknown     int
	UnknownKeys []string `json:"unknown_keys"`
}

// data decodes the "data" member of a successful response.
func data[T any](test *uploadTest, w *httptest.ResponseRecorder) T {
	test.t.Helper()
	test.expect(w, 200, 201)
	var response struct{ Data T }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		test.t.Fatalf("response = %s, error = %v", w.Body, err)
	}
	return response.Data
}

// fieldError checks a 422 that names one form field.
func (test *uploadTest) fieldError(w *httptest.ResponseRecorder, path string) {
	test.t.Helper()
	var response struct {
		Errors []struct{ Path, Message string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != 422 || len(response.Errors) != 1 || response.Errors[0].Path != path || response.Errors[0].Message == "" {
		test.t.Fatalf("want a field error on %s: %d %s", path, w.Code, w.Body)
	}
}

func (test *uploadTest) languages() map[string]languageView {
	test.t.Helper()
	items := map[string]languageView{}
	for _, item := range data[[]languageView](test, test.request("GET", "/system/languages", nil, "", "valid")) {
		items[item.Code] = item
	}
	return items
}

func (test *uploadTest) translations(query string) ([]translationView, int, []string) {
	test.t.Helper()
	w := test.request("GET", "/system/translations?"+query, nil, "", "valid")
	test.expect(w, 200)
	var response struct {
		Data []translationView
		Meta struct {
			Total   int
			Modules []struct{ Value, Label string }
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		test.t.Fatal(err)
	}
	modules := []string{}
	for _, module := range response.Meta.Modules {
		modules = append(modules, module.Value)
	}
	return response.Data, response.Meta.Total, modules
}

func (test *uploadTest) setText(locale, key, value string) translationView {
	test.t.Helper()
	return data[translationView](test, test.json("PUT", "/system/translations", map[string]string{"locale": locale, "key": key, "value": value}, "valid"))
}

// served returns what the browser loads for a locale.
func (test *uploadTest) served(locale string) map[string]string {
	test.t.Helper()
	w := test.request("GET", "/admin/i18n/"+locale, nil, "", "")
	test.expect(w, 200)
	var messages map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &messages); err != nil {
		test.t.Fatal(err)
	}
	return messages
}

// switcher returns the language choices the shell offers, by locale.
func switcher(t *testing.T, app *aula.App) map[string]string {
	t.Helper()
	document, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, choice := range document["app"].(map[string]any)["locales"].([]map[string]string) {
		labels[choice["value"]] = choice["label"]
	}
	return labels
}

func TestLanguageListShowsBuiltinsAndAnAddedLanguageIsOfferedEverywhere(t *testing.T) {
	fixture := newUploadTest(t)
	registry := fixture.app.Kit().AssetRegistry()
	english, err := registry.ModuleMessages("en-US")
	if err != nil {
		t.Fatal(err)
	}
	chinese, err := registry.ModuleMessages("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	items := fixture.languages()
	if want := (languageView{Code: "en-US", Name: "English", DefaultName: "English", Enabled: true, Builtin: true, Total: len(english), Translated: len(english), Fallback: true}); items["en-US"] != want {
		t.Fatalf("English = %#v, want %#v", items["en-US"], want)
	}
	if got := items["zh-CN"]; len(items) != 2 || !got.Builtin || !got.Enabled || got.Deletable || got.Name != "简体中文" || got.Total != len(english) || got.Translated == 0 || got.Translated > len(chinese) || got.Overridden != 0 {
		t.Fatalf("languages = %#v", items)
	}
	// Built-in languages are listed without being stored.
	if count, err := fixture.db.Use[model.Language]().Count(context.Background()); err != nil || count != 0 {
		t.Fatalf("stored languages = %d, error = %v", count, err)
	}

	// A code is normalized, and must be one the request matcher understands.
	created := data[languageView](fixture, fixture.json("POST", "/system/languages", map[string]string{"code": " fr-fr ", "name": " Français "}, "valid"))
	if want := (languageView{Code: "fr-FR", Name: "Français", Enabled: true, Total: len(english), Deletable: true}); created != want {
		t.Fatalf("created = %#v, want %#v", created, want)
	}
	for _, code := range []string{"", "f", "french", "fr_FR", "fr-", "-FR", "fr--FR", "fr-FR-x-y", "fr-F", "12-34", "../fr", "qq-ZZ"} {
		fixture.fieldError(fixture.json("POST", "/system/languages", map[string]string{"code": code, "name": "Name"}, "valid"), "code")
	}
	for _, code := range []string{"fr-FR", "FR-fr", "en-us", "zh-CN"} {
		fixture.fieldError(fixture.json("POST", "/system/languages", map[string]string{"code": code, "name": "Name"}, "valid"), "code")
	}
	fixture.fieldError(fixture.json("POST", "/system/languages", map[string]string{"code": "de-DE", "name": " "}, "valid"), "name")
	fixture.fieldError(fixture.json("POST", "/system/languages", map[string]string{"code": "de-DE", "name": strings.Repeat("n", 65)}, "valid"), "name")
	// Errors are translated for the requester.
	r := httptest.NewRequest("POST", "/api/admin/system/languages", strings.NewReader(`{"code":"fr-FR","name":"Name"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer valid")
	r.Header.Set("Accept-Language", "zh-CN")
	w := httptest.NewRecorder()
	fixture.app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
	if w.Code != 422 || !strings.Contains(w.Body.String(), chinese["system.language.error.exists"]) {
		t.Fatalf("translated error = %d %s", w.Code, w.Body)
	}
	for code, name := range map[string]string{"pt": "Português", "zh-hant": "繁體中文", "ZH-HANT-tw": "繁體中文（台灣）"} {
		data[languageView](fixture, fixture.json("POST", "/system/languages", map[string]string{"code": code, "name": name}, "valid"))
	}

	// The language is offered wherever languages are: the registry, the
	// shell's switcher under its name, the request matcher and the browser.
	if got := registry.Locales(); !reflect.DeepEqual(got, []string{"en-US", "fr-FR", "pt", "zh-CN", "zh-Hant", "zh-Hant-TW"}) {
		t.Fatalf("locales = %v", got)
	}
	labels := switcher(t, fixture.app)
	if labels["fr-FR"] != "Français" || labels["zh-Hant"] != "繁體中文" || labels["en-US"] != "English" || labels["zh-CN"] != "简体中文" {
		t.Fatalf("switcher = %#v", labels)
	}
	if locale := fixture.app.Kit().Locale("fr-CA,fr;q=0.9,en;q=0.5"); locale != "fr-FR" {
		t.Fatalf("matched locale = %s", locale)
	}
	if messages := fixture.served("fr-FR"); len(messages) != 0 {
		t.Fatalf("a new language serves %d texts", len(messages))
	}

	// Its texts arrive as a language pack and are served at once.
	result := data[importView](fixture, fixture.json("POST", "/system/languages/fr-FR/import", map[string]string{"system.title": "Système", "system.roles": "Rôles"}, "valid"))
	if result.Imported != 2 || result.Unchanged != 0 || result.Unknown != 0 {
		t.Fatalf("import = %#v", result)
	}
	if messages := fixture.served("fr-FR"); !reflect.DeepEqual(messages, map[string]string{"system.title": "Système", "system.roles": "Rôles"}) {
		t.Fatalf("French texts = %#v", messages)
	}
	// A key it lacks falls back to the caller's English on the server.
	french := fixture.app.Kit().TranslatorFor("fr-FR")
	if french("system.title", "System") != "Système" || french("system.logs", "Logs") != "Logs" {
		t.Fatalf("French translator = %q, %q", french("system.title", "System"), french("system.logs", "Logs"))
	}
	if got := fixture.languages()["fr-FR"]; got.Translated != 2 || got.Overridden != 2 || got.Builtin || !got.Deletable {
		t.Fatalf("French = %#v", got)
	}
}

func TestChangingATextOverridesTheModuleAndTheDefaultRestoresIt(t *testing.T) {
	fixture := newUploadTest(t)
	kit := fixture.app.Kit()
	chinese, err := kit.AssetRegistry().ModuleMessages("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	before := fixture.request("GET", "/admin/i18n/en-US", nil, "", "")
	tag := before.Header().Get("ETag")
	if before.Header().Get("Cache-Control") != "no-cache" || tag == "" {
		t.Fatalf("locale headers = %v", before.Header())
	}

	row := fixture.setText("en-US", "system.title", "Console")
	if want := (translationView{Key: "system.title", Module: "system", Source: "System", Default: "System", Value: "Console", Overridden: true}); row != want {
		t.Fatalf("changed text = %#v", row)
	}
	row = fixture.setText("zh-CN", "system.roles", "岗位")
	if row.Source != "Roles" || row.Default != chinese["system.roles"] || row.Value != "岗位" || !row.Overridden {
		t.Fatalf("changed Chinese text = %#v", row)
	}
	// The browser's copy is stale, and both browser and server see the change.
	r := httptest.NewRequest("GET", "/admin/i18n/en-US", nil)
	r.Header.Set("If-None-Match", tag)
	w := httptest.NewRecorder()
	kit.RouteRegistry().Handler().ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("ETag") == tag {
		t.Fatalf("a changed text answered %d with the old tag", w.Code)
	}
	if fixture.served("en-US")["system.title"] != "Console" || fixture.served("zh-CN")["system.roles"] != "岗位" {
		t.Fatal("the browser does not receive changed texts")
	}
	if kit.TranslatorFor("en-US")("system.title", "System") != "Console" || kit.TranslatorFor("zh-CN")("system.roles", "Roles") != "岗位" {
		t.Fatal("the server does not translate with changed texts")
	}
	// Server-translated data follows, such as the menu editor's tree.
	if group := findMenu(fixture.menuTree("en-US"), byPreset("system")); group.Title != "Console" {
		t.Fatalf("menu title = %q", group.Title)
	}
	if got := fixture.languages(); got["en-US"].Overridden != 1 || got["zh-CN"].Overridden != 1 {
		t.Fatalf("languages = %#v", got)
	}
	// The same text again is stored once.
	fixture.setText("en-US", "system.title", "Console")
	fixture.setText("en-US", "system.title", "Workspace")
	if count, err := fixture.db.Use[model.Translation]().Where("Locale", "en-US").Count(context.Background()); err != nil || count != 1 {
		t.Fatalf("stored English overrides = %d, error = %v", count, err)
	}

	// The module's own text, or no text, removes the override.
	if row = fixture.setText("en-US", "system.title", "System"); row.Overridden || row.Value != "System" {
		t.Fatalf("restored text = %#v", row)
	}
	if row = fixture.setText("zh-CN", "system.roles", "  "); row.Overridden || row.Value != chinese["system.roles"] {
		t.Fatalf("cleared text = %#v", row)
	}
	if count, err := fixture.db.Use[model.Translation]().Count(context.Background()); err != nil || count != 0 {
		t.Fatalf("stored overrides = %d, error = %v", count, err)
	}
	r = httptest.NewRequest("GET", "/admin/i18n/en-US", nil)
	r.Header.Set("If-None-Match", tag)
	w = httptest.NewRecorder()
	kit.RouteRegistry().Handler().ServeHTTP(w, r)
	if w.Code != 304 {
		t.Fatalf("restored texts answered %d", w.Code)
	}

	// Only keys modules define in English can be changed.
	fixture.fieldError(fixture.json("PUT", "/system/translations", map[string]string{"locale": "en-US", "key": "shop.title", "value": "Shop"}, "valid"), "key")
	fixture.fieldError(fixture.json("PUT", "/system/translations", map[string]string{"locale": "en-US", "key": "", "value": "Shop"}, "valid"), "key")
	fixture.fieldError(fixture.json("PUT", "/system/translations", map[string]string{"locale": "en-US", "key": "system.title", "value": strings.Repeat("字", 4001)}, "valid"), "value")
	fixture.expect(fixture.json("PUT", "/system/translations", map[string]string{"locale": "de-DE", "key": "system.title", "value": "System"}, "valid"), 404)
	fixture.expect(fixture.request("GET", "/system/translations?locale=de-DE", nil, "", "valid"), 404)
}

func TestTranslationListFiltersSearchesAndPaginates(t *testing.T) {
	fixture := newUploadTest(t)
	english, err := fixture.app.Kit().AssetRegistry().ModuleMessages("en-US")
	if err != nil {
		t.Fatal(err)
	}
	data[languageView](fixture, fixture.json("POST", "/system/languages", map[string]string{"code": "fr-FR", "name": "Français"}, "valid"))
	fixture.setText("fr-FR", "system.title", "Système")
	fixture.setText("fr-FR", "system.roles", "Rôles")

	rows, total, modules := fixture.translations("locale=fr-FR&pageSize=5")
	if total != len(english) || len(rows) != 5 || !slices.Contains(modules, "system") || !slices.Contains(modules, "aula") || !slices.IsSorted(modules) {
		t.Fatalf("first page: %d rows of %d, modules %v", len(rows), total, modules)
	}
	// Pages follow key order and do not overlap.
	keys := []string{}
	for page := 1; page <= 3; page++ {
		rows, _, _ := fixture.translations(fmt.Sprintf("locale=fr-FR&pageSize=5&page=%d", page))
		for _, row := range rows {
			keys = append(keys, row.Key)
		}
	}
	if len(keys) != 15 || !slices.IsSorted(keys) || len(slices.Compact(slices.Clone(keys))) != 15 {
		t.Fatalf("paged keys = %v", keys)
	}
	if rows, _, _ := fixture.translations("locale=fr-FR&page=9999"); len(rows) != 0 {
		t.Fatalf("a page past the end holds %d rows", len(rows))
	}
	if rows, _, _ := fixture.translations("locale=fr-FR&pageSize=100000"); len(rows) != 200 && len(rows) != len(english) {
		t.Fatalf("an oversized page holds %d rows", len(rows))
	}

	rows, total, _ = fixture.translations("locale=fr-FR&status=overridden")
	if total != 2 || rows[0].Key != "system.roles" || rows[1].Key != "system.title" || rows[1].Value != "Système" || rows[1].Default != "" || rows[1].Source != "System" {
		t.Fatalf("changed rows = %#v", rows)
	}
	if _, total, _ = fixture.translations("locale=fr-FR&status=missing"); total != len(english)-2 {
		t.Fatalf("missing = %d, want %d", total, len(english)-2)
	}
	if _, total, _ = fixture.translations("locale=en-US&status=missing"); total != 0 {
		t.Fatalf("English lacks %d of its own texts", total)
	}
	rows, total, _ = fixture.translations("locale=fr-FR&module=aula&pageSize=200")
	if total == 0 || total != len(rows) {
		t.Fatalf("module filter: %d rows of %d", len(rows), total)
	}
	for _, row := range rows {
		if row.Module != "aula" || !strings.HasPrefix(row.Key, "aula.") {
			t.Fatalf("module filter returned %#v", row)
		}
	}
	// Search reads the key, the English text and the text in effect, in any case.
	for query, want := range map[string]string{"q=SYSTEM.TITLE": "system.title", "q=syst%C3%A8me": "system.title", "q=r%C3%94les": "system.roles"} {
		rows, total, _ = fixture.translations("locale=fr-FR&status=overridden&" + query)
		if total != 1 || rows[0].Key != want {
			t.Fatalf("%s found %#v", query, rows)
		}
	}
	rows, _, _ = fixture.translations("locale=fr-FR&q=" + "Upload+settings")
	if len(rows) == 0 || rows[0].Source == "" || !strings.Contains(strings.ToLower(rows[0].Source), "upload settings") {
		t.Fatalf("search by English text found %#v", rows)
	}
	if _, total, _ = fixture.translations("locale=fr-FR&q=no-such-text-anywhere"); total != 0 {
		t.Fatalf("a search for nothing found %d rows", total)
	}
}

func TestLanguagePacksImportCountsAndExportRoundTrips(t *testing.T) {
	fixture := newUploadTest(t)
	registry := fixture.app.Kit().AssetRegistry()
	english, err := registry.ModuleMessages("en-US")
	if err != nil {
		t.Fatal(err)
	}
	chinese, err := registry.ModuleMessages("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	data[languageView](fixture, fixture.json("POST", "/system/languages", map[string]string{"code": "fr-FR", "name": "Français"}, "valid"))
	pack := map[string]string{
		"system.title": "Système", "system.roles": "Rôles",
		// Left as the template's English, and left empty.
		"system.logs": english["system.logs"], "system.menus": "",
		"shop.title": "Boutique", "unknown": "?",
	}
	result := data[importView](fixture, fixture.json("POST", "/system/languages/fr-FR/import", pack, "valid"))
	if want := (importView{Imported: 2, Unchanged: 2, Unknown: 2, UnknownKeys: []string{"shop.title", "unknown"}}); !reflect.DeepEqual(result, want) {
		t.Fatalf("import = %#v, want %#v", result, want)
	}
	// Importing the same pack again changes nothing.
	result = data[importView](fixture, fixture.json("POST", "/system/languages/fr-FR/import", pack, "valid"))
	if result.Imported != 0 || result.Unchanged != 4 || result.Unknown != 2 {
		t.Fatalf("second import = %#v", result)
	}
	if count, err := fixture.db.Use[model.Translation]().Where("Locale", "fr-FR").Count(context.Background()); err != nil || count != 2 {
		t.Fatalf("stored French texts = %d, error = %v", count, err)
	}
	// A pack may also arrive as an uploaded file.
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", "fr-FR.json")
	_, _ = part.Write([]byte(`{"system.title":"Système","system.departments":"Services"}`))
	_ = form.Close()
	result = data[importView](fixture, fixture.request("POST", "/system/languages/fr-FR/import", &body, form.FormDataContentType(), "valid"))
	if result.Imported != 1 || result.Unchanged != 1 {
		t.Fatalf("uploaded import = %#v", result)
	}

	// For a built-in language, the module's own text is not stored, and
	// returning a changed text to it removes the override.
	fixture.setText("zh-CN", "system.roles", "岗位")
	result = data[importView](fixture, fixture.json("POST", "/system/languages/zh-CN/import", map[string]string{
		"system.title": chinese["system.title"], "system.roles": chinese["system.roles"], "system.logs": "审计日志",
	}, "valid"))
	if result.Imported != 2 || result.Unchanged != 1 || result.Unknown != 0 {
		t.Fatalf("Chinese import = %#v", result)
	}
	rows, total, _ := fixture.translations("locale=zh-CN&status=overridden")
	if total != 1 || rows[0].Key != "system.logs" || rows[0].Value != "审计日志" {
		t.Fatalf("Chinese overrides = %#v", rows)
	}

	// Refused packs change nothing.
	fixture.fieldError(fixture.request("POST", "/system/languages/fr-FR/import", strings.NewReader(`["system.title"]`), "application/json", "valid"), "file")
	fixture.fieldError(fixture.request("POST", "/system/languages/fr-FR/import", strings.NewReader(`{"system.title":{"nested":"x"}}`), "application/json", "valid"), "file")
	fixture.fieldError(fixture.request("POST", "/system/languages/fr-FR/import", strings.NewReader(`{"system.title":`), "application/json", "valid"), "file")
	fixture.fieldError(fixture.request("POST", "/system/languages/fr-FR/import", strings.NewReader(`null`), "application/json", "valid"), "file")
	fixture.fieldError(fixture.json("POST", "/system/languages/fr-FR/import", map[string]string{"system.title": strings.Repeat("x", 4001)}, "valid"), "file")
	fixture.expect(fixture.json("POST", "/system/languages/fr-FR/import", map[string]string{"system.title": "Fits", "system.users": strings.Repeat("x", 2<<20)}, "valid"), 413)
	fixture.expect(fixture.json("POST", "/system/languages/de-DE/import", map[string]string{"system.title": "System"}, "valid"), 404)
	if fixture.served("fr-FR")["system.title"] != "Système" {
		t.Fatal("a refused pack changed a text")
	}

	// An export is the table in effect, in the format an import reads.
	fixture.setText("en-US", "system.administrators", "Admins")
	w := fixture.request("GET", "/system/languages/fr-FR/export", nil, "", "valid")
	fixture.expect(w, 200)
	if w.Header().Get("Content-Disposition") != `attachment; filename="fr-FR.json"` || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("export headers = %v", w.Header())
	}
	var exported map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}
	if want := (map[string]string{"system.title": "Système", "system.roles": "Rôles", "system.departments": "Services"}); !reflect.DeepEqual(exported, want) {
		t.Fatalf("French export = %#v", exported)
	}
	w = fixture.request("GET", "/system/languages/zh-CN/export", nil, "", "valid")
	exported = nil
	if err := json.Unmarshal(w.Body.Bytes(), &exported); err != nil {
		t.Fatal(err)
	}
	if exported["system.logs"] != "审计日志" || exported["system.title"] != chinese["system.title"] || len(exported) != len(chinese) {
		t.Fatalf("Chinese export holds %d texts, logs = %q", len(exported), exported["system.logs"])
	}
	// The template of missing keys carries the English wording in use.
	w = fixture.request("GET", "/system/languages/fr-FR/export?missing=1", nil, "", "valid")
	fixture.expect(w, 200)
	var template map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &template); err != nil {
		t.Fatal(err)
	}
	if len(template) != len(english)-3 || template["system.administrators"] != "Admins" || template["system.logs"] != english["system.logs"] {
		t.Fatalf("template holds %d keys, administrators = %q", len(template), template["system.administrators"])
	}
	if _, translated := template["system.title"]; translated {
		t.Fatal("the template lists a translated key")
	}
	// Importing an untouched template stores nothing; a filled line is stored.
	template["system.logs"] = "Journaux"
	result = data[importView](fixture, fixture.json("POST", "/system/languages/fr-FR/import", template, "valid"))
	if result.Imported != 1 || result.Unchanged != len(template)-1 || result.Unknown != 0 {
		t.Fatalf("template import = %#v", result)
	}
	fixture.expect(fixture.request("GET", "/system/languages/de-DE/export", nil, "", "valid"), 404)
}

func TestLanguagesAreDisabledRenamedAndDeletedWithinTheirLimits(t *testing.T) {
	fixture := newUploadTest(t)
	kit := fixture.app.Kit()
	ctx := context.Background()
	disabled, enabled := false, true
	update := func(code string, body map[string]any) *httptest.ResponseRecorder {
		return fixture.json("PUT", "/system/languages/"+code, body, "valid")
	}

	// Disabling hides a built-in language from every reader and keeps it listed here.
	if got := data[languageView](fixture, update("zh-CN", map[string]any{"enabled": disabled})); got.Enabled || got.Name != "简体中文" || !got.Builtin {
		t.Fatalf("disabled language = %#v", got)
	}
	if got := kit.AssetRegistry().Locales(); !reflect.DeepEqual(got, []string{"en-US"}) {
		t.Fatalf("locales = %v", got)
	}
	if got := kit.AssetRegistry().AllLocales(); !reflect.DeepEqual(got, []string{"en-US", "zh-CN"}) {
		t.Fatalf("all locales = %v", got)
	}
	fixture.expect(fixture.request("GET", "/admin/i18n/zh-CN", nil, "", ""), 404)
	if _, offered := switcher(t, fixture.app)["zh-CN"]; offered || kit.Locale("zh-CN") != "en-US" {
		t.Fatal("a disabled language is still offered")
	}
	if got := fixture.languages()["zh-CN"]; got.Enabled || got.Translated == 0 {
		t.Fatalf("listed disabled language = %#v", got)
	}
	// Its texts can still be prepared while it is hidden.
	if row := fixture.setText("zh-CN", "system.roles", "岗位"); !row.Overridden {
		t.Fatalf("text of a disabled language = %#v", row)
	}
	// English is what every language falls back to.
	fixture.fieldError(update("en-US", map[string]any{"enabled": disabled}), "enabled")
	if !kit.AssetRegistry().LocaleEnabled("en-US") {
		t.Fatal("English was disabled")
	}
	data[languageView](fixture, update("zh-CN", map[string]any{"enabled": enabled}))
	fixture.expect(fixture.request("GET", "/admin/i18n/zh-CN", nil, "", ""), 200)
	// A built-in language back at its defaults is no longer stored.
	if count, err := fixture.db.Use[model.Language]().Count(ctx); err != nil || count != 0 {
		t.Fatalf("stored languages = %d, error = %v", count, err)
	}

	// Renaming a built-in language stores it; clearing the name restores the default.
	if got := data[languageView](fixture, update("zh-CN", map[string]any{"name": " 中文 "})); got.Name != "中文" || got.DefaultName != "简体中文" || !got.Enabled {
		t.Fatalf("renamed language = %#v", got)
	}
	if label := switcher(t, fixture.app)["zh-CN"]; label != "中文" {
		t.Fatalf("switcher label = %q", label)
	}
	if got := data[languageView](fixture, update("zh-CN", map[string]any{"name": ""})); got.Name != "简体中文" {
		t.Fatalf("language with a cleared name = %#v", got)
	}
	if label := switcher(t, fixture.app)["zh-CN"]; label != "简体中文" {
		t.Fatalf("switcher label = %q", label)
	}
	fixture.expect(update("de-DE", map[string]any{"name": "Deutsch"}), 404)

	// An added language is renamed and disabled the same way, but keeps a name.
	data[languageView](fixture, fixture.json("POST", "/system/languages", map[string]string{"code": "fr-FR", "name": "Français"}, "valid"))
	fixture.setText("fr-FR", "system.title", "Système")
	fixture.fieldError(update("fr-FR", map[string]any{"name": " "}), "name")
	if got := data[languageView](fixture, update("fr-FR", map[string]any{"name": "French", "enabled": disabled})); got.Name != "French" || got.Enabled {
		t.Fatalf("updated language = %#v", got)
	}
	if kit.AssetRegistry().LocaleEnabled("fr-FR") || !slices.Contains(kit.AssetRegistry().AllLocales(), "fr-FR") {
		t.Fatal("a disabled added language is offered or forgotten")
	}

	// Only an added language can be deleted, and its texts go with it.
	for _, code := range []string{"en-US", "zh-CN"} {
		fixture.fieldError(fixture.request("DELETE", "/system/languages/"+code, nil, "", "valid"), "code")
	}
	fixture.expect(fixture.request("DELETE", "/system/languages/de-DE", nil, "", "valid"), 404)
	fixture.expect(fixture.request("DELETE", "/system/languages/fr-FR", nil, "", "valid"), 200)
	if slices.Contains(kit.AssetRegistry().AllLocales(), "fr-FR") {
		t.Fatal("a deleted language is still known")
	}
	if count, err := fixture.db.Use[model.Translation]().Where("Locale", "fr-FR").Count(ctx); err != nil || count != 0 {
		t.Fatalf("texts of a deleted language = %d, error = %v", count, err)
	}
	if count, err := fixture.db.Use[model.Translation]().Where("Locale", "zh-CN").Count(ctx); err != nil || count != 1 {
		t.Fatalf("texts of another language = %d, error = %v", count, err)
	}
	if _, listed := fixture.languages()["fr-FR"]; listed {
		t.Fatal("a deleted language is still listed")
	}
	fixture.expect(fixture.request("GET", "/admin/i18n/fr-FR", nil, "", ""), 404)
	// The code is free again.
	data[languageView](fixture, fixture.json("POST", "/system/languages", map[string]string{"code": "fr-FR", "name": "Français"}, "valid"))
	if messages := fixture.served("fr-FR"); len(messages) != 0 {
		t.Fatalf("a language added again serves %#v", messages)
	}
}

func TestLanguageRoutesRequireAuthenticationAndPermission(t *testing.T) {
	fixture := newUploadTest(t)
	for _, call := range []struct {
		method, target string
		body           any
	}{
		{"GET", "/system/languages", nil},
		{"POST", "/system/languages", map[string]string{"code": "fr-FR", "name": "Français"}},
		{"PUT", "/system/languages/zh-CN", map[string]any{"enabled": false}},
		{"DELETE", "/system/languages/zh-CN", nil},
		{"GET", "/system/languages/zh-CN/export", nil},
		{"POST", "/system/languages/zh-CN/import", map[string]string{"system.title": "系统"}},
		{"GET", "/system/translations?locale=zh-CN", nil},
		{"PUT", "/system/translations", map[string]string{"locale": "zh-CN", "key": "system.title", "value": "系统"}},
	} {
		send := func(owner string) *httptest.ResponseRecorder {
			if call.body == nil {
				return fixture.request(call.method, call.target, nil, "", owner)
			}
			return fixture.json(call.method, call.target, call.body, owner)
		}
		if w := send(""); w.Code != 401 {
			t.Errorf("%s %s without a session: %d", call.method, call.target, w.Code)
		}
		if w := send("denied"); w.Code != 403 {
			t.Errorf("%s %s without the permission: %d", call.method, call.target, w.Code)
		}
	}
	if got := fixture.app.Kit().AssetRegistry().Locales(); !reflect.DeepEqual(got, []string{"en-US", "zh-CN"}) {
		t.Fatalf("a refused request changed the languages: %v", got)
	}
	// Each action is a permission of its own, named by its route.
	names := fixture.app.Kit().Permissions().Names()
	for _, name := range []string{"system.language.list", "system.language.create", "system.language.edit", "system.language.delete", "system.language.export", "system.language.import", "system.translation.list", "system.translation.edit"} {
		if !names[name] {
			t.Errorf("permission %s is not registered", name)
		}
	}
	// The page is a route of its own, with a preset menu.
	if page, ok := fixture.app.Kit().PageRegistry().Get("system.language.list"); !ok || page.Path != "/system/languages" || page.Module != "pages/languages.js" {
		t.Fatalf("page route = %#v", page)
	}
	if menu := findMenu(fixture.menuTree("en-US"), byRoute("system.language.list")); menu == nil || menu.Title != "Languages" {
		t.Fatalf("preset menu = %#v", menu)
	}
}

func TestLanguagesAndTextsSurviveARestart(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "system.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	start := func() *aula.App {
		t.Helper()
		app := aula.New().Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{}, uploadIdentityModule{})
		if err := app.Freeze(ctx); err != nil {
			t.Fatal(err)
		}
		return app
	}
	first := &uploadTest{t: t, app: start(), db: db, root: root}
	data[languageView](first, first.json("POST", "/system/languages", map[string]string{"code": "fr-FR", "name": "Français"}, "valid"))
	data[languageView](first, first.json("POST", "/system/languages", map[string]string{"code": "ja-JP", "name": "日本語"}, "valid"))
	data[importView](first, first.json("POST", "/system/languages/fr-FR/import", map[string]string{"system.title": "Système"}, "valid"))
	first.setText("en-US", "system.title", "Console")
	data[languageView](first, first.json("PUT", "/system/languages/zh-CN", map[string]any{"enabled": false, "name": "中文"}, "valid"))
	data[languageView](first, first.json("PUT", "/system/languages/ja-JP", map[string]any{"enabled": false}, "valid"))
	if err := first.app.Runa().Shutdown(ctx); err != nil {
		t.Fatal(err)
	}

	// A new process knows nothing until boot loads the stored languages.
	second := &uploadTest{t: t, app: start(), db: db, root: root}
	t.Cleanup(func() { _ = second.app.Runa().Shutdown(ctx) })
	kit := second.app.Kit()
	if got := kit.AssetRegistry().Locales(); !reflect.DeepEqual(got, []string{"en-US", "fr-FR"}) {
		t.Fatalf("locales after a restart = %v", got)
	}
	if got := kit.AssetRegistry().AllLocales(); !reflect.DeepEqual(got, []string{"en-US", "fr-FR", "ja-JP", "zh-CN"}) {
		t.Fatalf("all locales after a restart = %v", got)
	}
	if labels := switcher(t, second.app); !reflect.DeepEqual(labels, map[string]string{"en-US": "English", "fr-FR": "Français"}) {
		t.Fatalf("switcher after a restart = %#v", labels)
	}
	if second.served("fr-FR")["system.title"] != "Système" || second.served("en-US")["system.title"] != "Console" {
		t.Fatal("changed texts were not loaded at boot")
	}
	if kit.TranslatorFor("en-US")("system.title", "System") != "Console" || kit.TranslatorFor("fr-FR")("system.title", "System") != "Système" {
		t.Fatal("the server does not translate with stored texts after a restart")
	}
	second.expect(second.request("GET", "/admin/i18n/zh-CN", nil, "", ""), 404)
	items := second.languages()
	if got := items["zh-CN"]; got.Enabled || got.Name != "中文" || !got.Builtin {
		t.Fatalf("Chinese after a restart = %#v", got)
	}
	if got := items["fr-FR"]; !got.Enabled || got.Builtin || got.Overridden != 1 || got.Name != "Français" {
		t.Fatalf("French after a restart = %#v", got)
	}
	if got := items["ja-JP"]; got.Enabled || !got.Deletable {
		t.Fatalf("Japanese after a restart = %#v", got)
	}
	if items["en-US"].Overridden != 1 {
		t.Fatalf("English after a restart = %#v", items["en-US"])
	}
}
