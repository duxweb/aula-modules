package admin_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/route"
)

// crmModule declares a dictionary its code relies on.
type crmModule struct{}

func (crmModule) Name() string      { return "crm" }
func (crmModule) Depends() []string { return []string{"system"} }
func (crmModule) Register(_ context.Context, kit *aula.Kit) error {
	return kit.Dictionaries().Register(aula.DictionaryDefinition{Code: "crm.source", Label: "Customer source", Entries: []aula.DictionaryEntry{
		{Value: "web", Label: "Website", Tone: "info", Sort: 10},
		{Value: "ads", Label: "Advertising", Sort: 20},
	}})
}

func newDictionaryTest(t *testing.T) *uploadTest {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "system.db")})
	if err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{}, uploadIdentityModule{}, crmModule{})
	app.Kit().RouteRegistry().OnError(func(_ *route.Context, err error) error { t.Logf("route error: %v", err); return err })
	if err := app.Freeze(ctx); err != nil {
		db.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx); _ = db.Close(ctx) })
	return &uploadTest{t: t, app: app, db: db, root: root}
}

type editorItem struct {
	Value        string                       `json:"value"`
	Label        string                       `json:"label"`
	Translations map[string]map[string]string `json:"translations"`
	Tone         string                       `json:"tone"`
	Sort         int                          `json:"sort"`
	Enabled      bool                         `json:"enabled"`
	Builtin      bool                         `json:"builtin"`
	Changed      bool                         `json:"changed"`
}

func (test *uploadTest) dictionaryItems(code string) []editorItem {
	test.t.Helper()
	w := test.request("GET", "/system/dictionaries/"+code+"/items", nil, "", "valid")
	test.expect(w, 200)
	var body struct{ Data []editorItem }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		test.t.Fatal(err)
	}
	return body.Data
}

func (test *uploadTest) options(code, token string) []map[string]any {
	test.t.Helper()
	w := test.request("GET", "/dictionaries/"+code, nil, "", token)
	test.expect(w, 200)
	var body struct{ Data []map[string]any }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		test.t.Fatal(err)
	}
	return body.Data
}

// A declared dictionary lists with its module; its entries can be renamed,
// recoloured and disabled, never deleted, and restored to their defaults.
func TestDeclaredDictionaryEntries(t *testing.T) {
	fixture := newDictionaryTest(t)
	w := fixture.request("GET", "/system/dictionaries", nil, "", "valid")
	fixture.expect(w, 200)
	var list struct {
		Data []struct {
			Code    string `json:"code"`
			Name    string `json:"name"`
			Builtin bool   `json:"builtin"`
			Module  string `json:"module"`
			Count   int    `json:"count"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 1 || list.Data[0].Code != "crm.source" || !list.Data[0].Builtin || list.Data[0].Module != "crm" || list.Data[0].Count != 2 {
		t.Fatalf("list = %+v", list.Data)
	}

	change := map[string]any{"translations": map[string]any{"zh-CN": map[string]string{"label": "广告投放"}}, "tone": "warning", "sort": 5, "enabled": false}
	fixture.expect(fixture.json("PUT", "/system/dictionaries/crm.source/items/ads", change, "valid"), 200)
	items := fixture.dictionaryItems("crm.source")
	if items[0].Value != "ads" || !items[0].Changed || items[0].Enabled || items[0].Tone != "warning" || items[0].Translations["zh-CN"]["label"] != "广告投放" {
		t.Fatalf("changed = %+v", items)
	}
	// Forms read the options without the dictionary permission; a disabled entry is marked.
	options := fixture.options("crm.source", "denied")
	if len(options) != 2 || options[0]["value"] != "ads" || options[0]["disabled"] != true || options[0]["label"] != "Advertising" {
		t.Fatalf("options = %v", options)
	}
	if ok, err := fixture.app.Kit().Dictionaries().Has(context.Background(), "crm.source", "ads"); err != nil || ok {
		t.Fatalf("a disabled entry passes Has: %v", err)
	}

	fixture.expect(fixture.request("DELETE", "/system/dictionaries/crm.source/items/ads", nil, "", "valid"), 422)
	fixture.expect(fixture.request("DELETE", "/system/dictionaries/crm.source", nil, "", "valid"), 422)
	fixture.expect(fixture.request("POST", "/system/dictionaries/crm.source/items/ads/reset", nil, "", "valid"), 200)
	items = fixture.dictionaryItems("crm.source")
	if items[1].Value != "ads" || items[1].Changed || !items[1].Enabled || items[1].Tone != "neutral" {
		t.Fatalf("reset = %+v", items)
	}
	// Editing needs the permission, reading the editor too.
	fixture.expect(fixture.json("PUT", "/system/dictionaries/crm.source/items/web", change, "denied"), 403)
	fixture.expect(fixture.request("GET", "/system/dictionaries/crm.source/items", nil, "", "denied"), 403)
}

// An added dictionary takes a unique code and a name; its entries take a
// unique value and a label, and go with it when it is deleted.
func TestAddedDictionary(t *testing.T) {
	fixture := newDictionaryTest(t)
	name := func(text string) map[string]any { return map[string]any{"en-US": map[string]string{"name": text}} }
	label := func(text string) map[string]any { return map[string]any{"en-US": map[string]string{"label": text}} }
	for _, input := range []map[string]any{
		{"code": "Bad Code", "translations": name("Level")},
		{"code": "crm.source", "translations": name("Level")},
		{"code": "crm.level"},
	} {
		w := fixture.json("POST", "/system/dictionaries", input, "valid")
		fixture.expect(w, 422)
	}
	fixture.expect(fixture.json("POST", "/system/dictionaries", map[string]any{"code": "crm.level", "translations": name("Level"), "remark": "Customer tiers"}, "valid"), 200)
	fixture.expect(fixture.json("POST", "/system/dictionaries", map[string]any{"code": "crm.level", "translations": name("Again")}, "valid"), 422)

	for _, input := range []map[string]any{
		{"value": "vip", "translations": label("VIP"), "tone": "success", "sort": 20, "enabled": true},
		{"value": "basic", "translations": label("Basic"), "sort": 10, "enabled": true},
	} {
		fixture.expect(fixture.json("POST", "/system/dictionaries/crm.level/items", input, "valid"), 200)
	}
	for _, input := range []map[string]any{
		{"value": "vip", "translations": label("Again"), "enabled": true},
		{"value": "has space", "translations": label("Bad"), "enabled": true},
		{"value": "gold", "enabled": true},
		{"value": "gold", "translations": label("Gold"), "tone": "pink", "enabled": true},
	} {
		fixture.expect(fixture.json("POST", "/system/dictionaries/crm.level/items", input, "valid"), 422)
	}
	items := fixture.dictionaryItems("crm.level")
	if len(items) != 2 || items[0].Value != "basic" || items[0].Tone != "neutral" || items[1].Tone != "success" || items[1].Builtin {
		t.Fatalf("items = %+v", items)
	}

	// Dragging stores the new order, for added and declared entries alike.
	fixture.expect(fixture.json("POST", "/system/dictionaries/crm.level/items/order", map[string]any{"order": []string{"vip", "basic"}}, "valid"), 200)
	fixture.expect(fixture.json("POST", "/system/dictionaries/crm.source/items/order", map[string]any{"order": []string{"ads", "web"}}, "valid"), 200)
	if items := fixture.dictionaryItems("crm.level"); items[0].Value != "vip" {
		t.Fatalf("order = %+v", items)
	}
	if options := fixture.options("crm.source", "valid"); options[0]["value"] != "ads" || options[1]["tone"] != "info" {
		t.Fatalf("declared order = %v", options)
	}

	fixture.expect(fixture.json("PUT", "/system/dictionaries/crm.level", map[string]any{"translations": name("Tier")}, "valid"), 200)
	fixture.expect(fixture.request("DELETE", "/system/dictionaries/crm.level/items/basic", nil, "", "valid"), 200)
	if items := fixture.dictionaryItems("crm.level"); len(items) != 1 {
		t.Fatalf("after delete = %+v", items)
	}
	fixture.expect(fixture.request("DELETE", "/system/dictionaries/crm.level", nil, "", "valid"), 200)
	if count, err := fixture.db.Use[model.DictionaryItem]().Where("Dict", "crm.level").Count(context.Background()); err != nil || count != 0 {
		t.Fatalf("entries left: %d %v", count, err)
	}
	fixture.expect(fixture.request("GET", "/system/dictionaries/crm.level/items", nil, "", "valid"), 404)
}

// The upgrade moves the old one-table entries into dictionaries and drops
// the table; the example entries fresh installations seeded are left out.
func TestUpgradeMovesDictionaryEntries(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "system.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	start := func() *aula.App {
		t.Helper()
		app := aula.New().Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{}, uploadIdentityModule{}, crmModule{})
		if err := app.Freeze(ctx); err != nil {
			t.Fatal(err)
		}
		return app
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Raw(sql, args...).Exec(ctx); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	if err := start().Runa().Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE aula_module_versions SET upgrades = '["20261117-stored-menus"]' WHERE name = 'system'`)
	exec(`CREATE TABLE system_dictionaries (id integer primary key, category text, key text, label text, value text, sort integer)`)
	for _, row := range [][]any{
		{"system.status", "enabled", "Enabled", "true", 1},
		{"system.status", "disabled", "Disabled", "false", 2},
		{"Order Type", "retail", "零售", "1", 1},
		{"Order Type", "bulk", "Wholesale", "2", 2},
		{"crm.source", "fair", "Trade fair", "fair", 30},
	} {
		exec("INSERT INTO system_dictionaries (category, key, label, value, sort) VALUES (?, ?, ?, ?, ?)", row...)
	}
	app := start()
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	dicts, err := db.Use[model.Dictionary]().Get(ctx)
	if err != nil || len(dicts) != 1 || dicts[0].Code != "order_type" {
		t.Fatalf("dictionaries = %+v %v", dicts, err)
	}
	entries, err := app.Kit().Dictionaries().Get(ctx, "order_type")
	if err != nil || len(entries) != 2 || entries[0].Value != "retail" || entries[0].Labels["zh-CN"] != "零售" || entries[1].Labels["en-US"] != "Wholesale" {
		t.Fatalf("entries = %+v %v", entries, err)
	}
	// An entry for a declared dictionary joins its declared entries.
	if entries, _ := app.Kit().Dictionaries().Get(ctx, "crm.source"); len(entries) != 3 || entries[2].Value != "fair" {
		t.Fatalf("declared = %+v", entries)
	}
	if entries, _ := app.Kit().Dictionaries().Get(ctx, "system.status"); len(entries) != 0 {
		t.Fatalf("seeded examples were carried over: %+v", entries)
	}
	if _, err := db.Table("system_dictionaries").Get(ctx); err == nil {
		t.Fatal("the old table is still there")
	}
}
