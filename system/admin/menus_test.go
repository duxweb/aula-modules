package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro/extensions/translation"
)

type menuView struct {
	ID           uint64
	ParentID     uint64 `json:"parent_id"`
	Kind         string
	Source       string
	Custom       bool
	PresetKey    string `json:"preset_key"`
	Route        string
	Path         string
	Hidden       bool
	Title        string
	Translations map[string]map[string]string
	DefaultTitle string `json:"default_title"`
	Icon         string
	Available    bool
	Children     []menuView
}

func (test *uploadTest) menuTree(locale string) []menuView {
	test.t.Helper()
	r := httptest.NewRequest("GET", "/api/admin/system/menus/tree", nil)
	r.Header.Set("Authorization", "Bearer valid")
	r.Header.Set("Accept-Language", locale)
	w := httptest.NewRecorder()
	test.app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
	test.expect(w, 200)
	var response struct{ Data []menuView }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		test.t.Fatal(err)
	}
	return response.Data
}

func findMenu(nodes []menuView, match func(menuView) bool) *menuView {
	for index := range nodes {
		if match(nodes[index]) {
			return &nodes[index]
		}
		if found := findMenu(nodes[index].Children, match); found != nil {
			return found
		}
	}
	return nil
}

func byRoute(route string) func(menuView) bool {
	return func(node menuView) bool { return node.Route == route }
}

func byPreset(key string) func(menuView) bool {
	return func(node menuView) bool { return node.PresetKey == key }
}

func (test *uploadTest) created(w *httptest.ResponseRecorder) menuView {
	test.t.Helper()
	test.expect(w, 200, 201)
	var response struct{ Data menuView }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.ID == 0 {
		test.t.Fatalf("menu response = %s, error = %v", w.Body, err)
	}
	return response.Data
}

func (test *uploadTest) navigation() ([]map[string]any, []map[string]any) {
	test.t.Helper()
	nodes, err := aula.Request(context.Background(), test.app.Kit(), aula.MenuTree, struct{}{})
	if err != nil {
		test.t.Fatal(err)
	}
	document, err := test.app.Kit().Manifest(aula.FrontendConfig{ID: "test", App: map[string]any{"layout": "single"}}, nodes, nil)
	if err != nil {
		test.t.Fatal(err)
	}
	return document["routes"].([]map[string]any), document["menu"].([]map[string]any)
}

func names(items []map[string]any) []string {
	result := []string{}
	for _, item := range items {
		result = append(result, fmt.Sprint(item["name"]))
	}
	return result
}

func TestInstallationSeedsPresetMenusOnceAndSyncRestoresDeletedOnes(t *testing.T) {
	fixture := newUploadTest(t)
	tree := fixture.menuTree("zh-CN")
	messages, err := fixture.app.Kit().AssetRegistry().Messages("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	system := findMenu(tree, byPreset("system"))
	roles := findMenu(tree, byRoute("system.role.list"))
	if system == nil || roles == nil || system.Kind != "group" || system.Title != messages["system.title"] || system.Icon != "settings" {
		t.Fatalf("seeded tree = %#v", tree)
	}
	// A seeded menu stores no title: it shows the page's, in the requested language.
	if roles.Title != messages["system.roles"] || len(roles.Translations) != 0 || roles.Path != "/system/roles" || roles.Source != "system" || roles.Custom || !roles.Available {
		t.Fatalf("seeded route menu = %#v", roles)
	}
	if parent := findMenu(tree, func(node menuView) bool { return node.ID == roles.ParentID }); parent == nil || parent.PresetKey != "system.access" {
		t.Fatalf("roles sit under %#v", parent)
	}
	if english := findMenu(fixture.menuTree("en-US"), byRoute("system.role.list")); english.Title != "Roles" {
		t.Fatalf("English title = %q", english.Title)
	}
	routesBefore, _ := fixture.navigation()

	// Deleting a preset menu removes only the navigation entry.
	fixture.expect(fixture.request("DELETE", fmt.Sprintf("/system/menus/%d", roles.ID), nil, "", "valid"), 200)
	routes, navigation := fixture.navigation()
	if len(routes) != len(routesBefore) {
		t.Fatalf("deleting a menu changed the routes: %d, was %d", len(routes), len(routesBefore))
	}
	if strings.Contains(fmt.Sprint(navigation), "system.role.list") {
		t.Fatal("a deleted menu is still in navigation")
	}
	// An ordinary start does not bring it back: the module is already installed.
	if _, err := aula.Request(context.Background(), fixture.app.Kit(), aula.RequestOf[struct{}, bool]("system.menus.install"), struct{}{}); err != nil {
		t.Fatal(err)
	}
	if findMenu(fixture.menuTree("en-US"), byRoute("system.role.list")) != nil {
		t.Fatal("a start restored a deleted preset menu")
	}

	// A change an administrator made survives a sync, which only adds what is missing.
	logs := findMenu(tree, byRoute("system.log.list"))
	fixture.created(fixture.json("PUT", fmt.Sprintf("/system/menus/%d", logs.ID), map[string]any{"route": "system.log.list", "parent_id": logs.ParentID, "translations": map[string]map[string]string{"zh-CN": {"title": "审计记录"}}, "icon": "eye"}, "valid"))
	w := fixture.json("POST", "/system/menus/sync", map[string]any{}, "valid")
	fixture.expect(w, 200)
	if !strings.Contains(w.Body.String(), `"added":1`) {
		t.Fatalf("sync result = %s", w.Body)
	}
	tree = fixture.menuTree("zh-CN")
	restored, logs := findMenu(tree, byRoute("system.role.list")), findMenu(tree, byRoute("system.log.list"))
	if restored == nil || restored.ParentID != roles.ParentID {
		t.Fatalf("sync did not restore the menu to its default group: %#v", restored)
	}
	if logs.Title != "审计记录" || logs.Icon != "eye" {
		t.Fatalf("sync changed an edited menu: %#v", logs)
	}
	// Only the entered language is replaced; others keep the page's translation.
	if english := findMenu(fixture.menuTree("en-US"), byRoute("system.log.list")); english.Title != "Logs" {
		t.Fatalf("English title of a menu renamed in Chinese = %q", english.Title)
	}
	// Entered titles are Oro translations, so the extension resolves them too.
	for locale, want := range map[string]string{"zh-CN": "审计记录", "en-US": "审计记录"} {
		row, err := translation.Use[model.Menu](fixture.db, translation.TranslatedFields("Title")).Locale(locale).Find(context.Background(), logs.ID)
		if err != nil || row == nil || row.Title != want {
			t.Fatalf("title read through Oro for %s = %#v, error = %v", locale, row, err)
		}
	}
	fixture.expect(fixture.json("POST", fmt.Sprintf("/system/menus/%d/reset", logs.ID), map[string]any{}, "valid"), 200)
	if logs = findMenu(fixture.menuTree("zh-CN"), byRoute("system.log.list")); logs.Title != messages["system.logs"] || logs.Icon != "file-01" || len(logs.Translations) != 0 {
		t.Fatalf("reset menu = %#v", logs)
	}
}

func TestStartAddsNewPresetsAndRemovesDroppedOnes(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	start := func() {
		t.Helper()
		if _, err := aula.Request(ctx, fixture.app.Kit(), aula.RequestOf[struct{}, bool]("system.menus.install"), struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	record, err := fixture.db.Use[model.InstalledModule]().Where("Name", "system").First(ctx)
	if err != nil || record == nil || !strings.Contains(record.Presets, `"system.log.list"`) {
		t.Fatalf("installed record = %#v, error = %v", record, err)
	}
	tree := fixture.menuTree("en-US")
	roles, logs := findMenu(tree, byRoute("system.role.list")), findMenu(tree, byRoute("system.log.list"))

	// As if the module had shipped Logs in a later version, and the
	// administrator had deleted Roles: the start adds Logs only.
	var keys []string
	if err := json.Unmarshal([]byte(record.Presets), &keys); err != nil {
		t.Fatal(err)
	}
	older := []string{"system.gone.list"}
	for _, key := range keys {
		if key != "system.log.list" {
			older = append(older, key)
		}
	}
	encoded, _ := json.Marshal(older)
	if _, err := fixture.db.Use[model.InstalledModule]().Where("ID", record.ID).Update(ctx, map[string]any{"Presets": string(encoded)}); err != nil {
		t.Fatal(err)
	}
	fixture.expect(fixture.request("DELETE", fmt.Sprintf("/system/menus/%d", logs.ID), nil, "", "valid"), 200)
	fixture.expect(fixture.request("DELETE", fmt.Sprintf("/system/menus/%d", roles.ID), nil, "", "valid"), 200)
	// A menu for a preset the module has since dropped.
	if _, err := fixture.db.Use[model.Menu]().Create(ctx, &model.Menu{ParentID: logs.ParentID, Kind: "route", Route: "system.gone.list", Source: "system", Sort: 99}); err != nil {
		t.Fatal(err)
	}
	start()
	rows, err := fixture.db.Use[model.Menu]().Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]uint64{}
	for _, row := range rows {
		found[row.Route] = row.ParentID
	}
	if parent, ok := found["system.log.list"]; !ok || parent != logs.ParentID {
		t.Fatalf("a new preset was not added to its group: %v", found)
	}
	if _, ok := found["system.role.list"]; ok {
		t.Fatal("a start restored a menu the administrator deleted")
	}
	if _, ok := found["system.gone.list"]; ok {
		t.Fatal("a start kept the menu of a dropped preset")
	}
	record, _ = fixture.db.Use[model.InstalledModule]().Where("ID", record.ID).First(ctx)
	if strings.Contains(record.Presets, "system.gone.list") || !strings.Contains(record.Presets, `"system.log.list"`) {
		t.Fatalf("recorded presets = %s", record.Presets)
	}
}

func TestMenuEditingValidatesTypesRoutesAndParents(t *testing.T) {
	fixture := newUploadTest(t)
	tree := fixture.menuTree("en-US")
	access := findMenu(tree, byPreset("system.access"))
	roles := findMenu(tree, byRoute("system.role.list"))

	for name, body := range map[string]map[string]any{
		"unknown type":         {"kind": "page", "translations": map[string]map[string]string{"en-US": {"title": "Page"}}},
		"group without title":  {"kind": "group", "translations": map[string]map[string]string{"en-US": {"title": " "}}},
		"link without title":   {"kind": "link", "url": "https://example.com"},
		"link without address": {"kind": "link", "translations": map[string]map[string]string{"en-US": {"title": "Docs"}}},
		"script address":       {"kind": "iframe", "translations": map[string]map[string]string{"en-US": {"title": "Docs"}}, "url": "javascript:alert(1)"},
		"unknown route":        {"kind": "route", "route": "system.missing.list"},
		"route already used":   {"kind": "route", "route": "system.role.list"},
		"parent is a page":     {"kind": "group", "translations": map[string]map[string]string{"en-US": {"title": "Group"}}, "parent_id": roles.ID},
		"parent is missing":    {"kind": "group", "translations": map[string]map[string]string{"en-US": {"title": "Group"}}, "parent_id": 99999},
	} {
		if w := fixture.json("POST", "/system/menus", body, "valid"); w.Code != 422 || !strings.Contains(w.Body.String(), `"path"`) {
			t.Errorf("%s: status = %d, body = %s", name, w.Code, w.Body)
		}
	}
	fixture.expect(fixture.json("PUT", "/system/menus/99999", map[string]any{"translations": map[string]map[string]string{"en-US": {"title": "Missing"}}}, "valid"), 404)

	group := fixture.created(fixture.json("POST", "/system/menus", map[string]any{"kind": "group", "translations": map[string]map[string]string{"zh-CN": {"title": "常用"}}}, "valid"))
	link := fixture.created(fixture.json("POST", "/system/menus", map[string]any{"kind": "link", "parent_id": group.ID, "translations": map[string]map[string]string{"zh-CN": {"title": "文档"}, "en-US": {"title": "Docs"}}, "url": "https://example.com/docs"}, "valid"))
	if !group.Custom || group.Source != menu.Custom || link.ParentID != group.ID {
		t.Fatalf("custom menus = %#v, %#v", group, link)
	}
	// A title entered in one language is shown in the others.
	if english := findMenu(fixture.menuTree("en-US"), func(node menuView) bool { return node.ID == group.ID }); english.Title != "常用" {
		t.Fatalf("fallback title = %q", english.Title)
	}
	_, navigation := fixture.navigation()
	custom := navigation[len(navigation)-1]
	if custom["label"] != "常用" || fmt.Sprint(custom["labels"]) != "map[zh-CN:常用]" {
		t.Fatalf("custom group in navigation = %#v", custom)
	}

	// A route menu can be rebound, but only to a page with no menu.
	fixture.expect(fixture.request("DELETE", fmt.Sprintf("/system/menus/%d", roles.ID), nil, "", "valid"), 200)
	bound := fixture.created(fixture.json("POST", "/system/menus", map[string]any{"kind": "route", "route": "system.role.list", "parent_id": group.ID}, "valid"))
	if w := fixture.json("PUT", fmt.Sprintf("/system/menus/%d", bound.ID), map[string]any{"route": "system.department.list", "parent_id": group.ID}, "valid"); w.Code != 422 {
		t.Fatalf("rebinding to a used page: %d %s", w.Code, w.Body)
	}
	// The type cannot change, and a menu cannot become its own parent.
	updated := fixture.created(fixture.json("PUT", fmt.Sprintf("/system/menus/%d", group.ID), map[string]any{"kind": "link", "translations": map[string]map[string]string{"zh-CN": {"title": "常用入口"}}, "hidden": true}, "valid"))
	if updated.Kind != "group" || !updated.Hidden || updated.Title != "常用入口" {
		t.Fatalf("updated group = %#v", updated)
	}
	if w := fixture.json("PUT", fmt.Sprintf("/system/menus/%d", access.ID), map[string]any{"parent_id": access.ID}, "valid"); w.Code != 422 {
		t.Fatalf("a group became its own parent: %d %s", w.Code, w.Body)
	}

	// The routes a menu may open: no installer, no parameters, and where each is used.
	w := fixture.request("GET", "/system/menus/routes", nil, "", "valid")
	fixture.expect(w, 200)
	var choices struct {
		Data []struct {
			Name     string
			MenuID   uint64 `json:"menu_id"`
			Location string
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &choices); err != nil {
		t.Fatal(err)
	}
	seen := map[string]uint64{}
	for _, choice := range choices.Data {
		seen[choice.Name] = choice.MenuID
		if choice.Name == "system.role.list" && choice.Location != "常用入口 / Roles" {
			t.Fatalf("location of a used page = %q", choice.Location)
		}
	}
	if seen["system.role.list"] != bound.ID || seen["system.dashboard"] == 0 {
		t.Fatalf("page choices = %#v", seen)
	}

	// The permissions behind a page are listed for information only.
	w = fixture.request("GET", "/system/menus/routes/system.role.list/actions", nil, "", "valid")
	fixture.expect(w, 200)
	for _, permission := range []string{"system.role.list", "system.role.create", "system.role.edit", "system.role.delete"} {
		if !strings.Contains(w.Body.String(), `"`+permission+`"`) {
			t.Errorf("actions omit %s: %s", permission, w.Body)
		}
	}
	for _, owner := range []string{"", "denied"} {
		fixture.expect(fixture.request("GET", "/system/menus/routes", nil, "", owner), 401, 403)
		fixture.expect(fixture.json("POST", "/system/menus/move", map[string]any{"id": link.ID}, owner), 401, 403)
	}
}

func TestMovingMenusReordersAndReparentsWithoutCycles(t *testing.T) {
	fixture := newUploadTest(t)
	tree := fixture.menuTree("en-US")
	access, config := findMenu(tree, byPreset("system.access")), findMenu(tree, byPreset("system.config"))
	system := findMenu(tree, byPreset("system"))
	order := func(parent uint64) []string {
		node := findMenu(fixture.menuTree("en-US"), func(node menuView) bool { return node.ID == parent })
		result := []string{}
		for _, child := range node.Children {
			result = append(result, child.Route+child.PresetKey)
		}
		return result
	}
	first, last := access.Children[0], access.Children[len(access.Children)-1]
	move := func(id, parent, before uint64) *httptest.ResponseRecorder {
		return fixture.json("POST", "/system/menus/move", map[string]any{"id": id, "parent_id": parent, "before_id": before}, "valid")
	}
	// Before a sibling, and to the end.
	fixture.expect(move(last.ID, access.ID, first.ID), 200)
	if got := order(access.ID); got[0] != last.Route || got[1] != first.Route {
		t.Fatalf("order after placing last first = %v", got)
	}
	fixture.expect(move(last.ID, access.ID, 0), 200)
	if got := order(access.ID); got[len(got)-1] != last.Route {
		t.Fatalf("order after moving to the end = %v", got)
	}
	// Into another group, before one of its menus.
	target := config.Children[0]
	fixture.expect(move(first.ID, config.ID, target.ID), 200)
	if got := order(config.ID); got[0] != first.Route || got[1] != target.Route || len(order(access.ID)) != len(access.Children)-1 {
		t.Fatalf("config after reparenting = %v", got)
	}
	// The stored order is what navigation shows, and it survives a reload.
	var stored []*model.Menu
	stored, err := fixture.db.Use[model.Menu]().Where("ParentID", config.ID).OrderBy("Sort").Get(context.Background())
	if err != nil || stored[0].Route != first.Route {
		t.Fatalf("stored order = %#v, error = %v", stored, err)
	}
	_, navigation := fixture.navigation()
	for _, module := range navigation {
		if module["name"] != "system" {
			continue
		}
		for _, group := range module["children"].([]map[string]any) {
			if group["name"] == "system.config" {
				if got := names(group["children"].([]map[string]any)); got[0] != first.Route {
					t.Fatalf("navigation order = %v", got)
				}
			}
		}
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"into itself":            move(system.ID, system.ID, 0),
		"into its descendant":    move(system.ID, access.ID, 0),
		"into a page":            move(last.ID, target.ID, 0),
		"before a foreign child": move(last.ID, access.ID, target.ID),
	} {
		if w.Code != 422 {
			t.Errorf("moving %s: %d %s", name, w.Code, w.Body)
		}
	}
	fixture.expect(move(99999, 0, 0), 404)
	// To the top level.
	fixture.expect(move(last.ID, 0, system.ID), 200)
	top := fixture.menuTree("en-US")
	for index, node := range top {
		if node.ID == system.ID && (index == 0 || top[index-1].ID != last.ID) {
			t.Fatalf("top level after move = %#v", top)
		}
	}
	// Deleting a group deletes what is inside it.
	w := fixture.request("DELETE", fmt.Sprintf("/system/menus/%d", config.ID), nil, "", "valid")
	fixture.expect(w, 200)
	if !strings.Contains(w.Body.String(), fmt.Sprintf(`"removed":%d`, len(config.Children)+2)) {
		t.Fatalf("delete result = %s, want the group, its %d menus and the one moved in", w.Body, len(config.Children))
	}
	if findMenu(fixture.menuTree("en-US"), byRoute(target.Route)) != nil {
		t.Fatal("a menu outlived its deleted group")
	}
}

func TestUninstallingAModuleRemovesItsMenusAndLetsItBeSeededAgain(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	events := fixture.app.Kit().Events()
	// Menus a plugin left behind: its group, a page inside it, and a page an
	// administrator moved into another module's group.
	group, err := fixture.db.Use[model.Menu]().Create(ctx, &model.Menu{Kind: "group", PresetKey: "shop", Source: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	access := findMenu(fixture.menuTree("en-US"), byPreset("system.access"))
	for _, row := range []*model.Menu{
		{ParentID: group.ID, Kind: "route", Route: "shop.order.list", Source: "shop"},
		{ParentID: access.ID, Kind: "route", Route: "shop.staff.list", Source: "shop"},
	} {
		if _, err := fixture.db.Use[model.Menu]().Create(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fixture.db.Use[model.InstalledModule]().Create(ctx, &model.InstalledModule{Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	// While the plugin is stopped its pages are gone: the rows stay, marked
	// unavailable, and navigation leaves them out.
	if err := events.Emit(ctx, aula.ModuleUnloadedEvent, "shop"); err != nil {
		t.Fatal(err)
	}
	stopped := findMenu(fixture.menuTree("en-US"), byRoute("shop.order.list"))
	if stopped == nil || stopped.Available {
		t.Fatalf("menu of a stopped module = %#v", stopped)
	}
	if _, navigation := fixture.navigation(); strings.Contains(fmt.Sprint(navigation), "shop.") {
		t.Fatal("a stopped module's menus are in navigation")
	}
	if err := events.Emit(ctx, aula.ModuleUninstalledEvent, "shop"); err != nil {
		t.Fatal(err)
	}
	tree := fixture.menuTree("en-US")
	if findMenu(tree, byPreset("shop")) != nil || findMenu(tree, byRoute("shop.order.list")) != nil || findMenu(tree, byRoute("shop.staff.list")) != nil {
		t.Fatal("an uninstalled module left menus behind")
	}
	if findMenu(tree, byPreset("system.access")) == nil {
		t.Fatal("uninstalling removed another module's group")
	}
	if count, err := fixture.db.Use[model.InstalledModule]().Where("Name", "shop").Count(ctx); err != nil || count != 0 {
		t.Fatalf("installation records for the removed module = %d, error = %v", count, err)
	}
	// A module that declares no menus is a no-op, not an error.
	if err := events.Emit(ctx, aula.ModuleLoadedEvent, "shop"); err != nil {
		t.Fatal(err)
	}
}

func TestLoadedModuleDroppingAllPresetsPrunesOldMenusAndRowsCloneIsIsolated(t *testing.T) {
	fixture := newUploadTest(t, menuDropModule{})
	ctx := context.Background()
	menus := service.NewMenus(fixture.app.Kit())
	if _, err := fixture.db.Use[model.InstalledModule]().Create(ctx, &model.InstalledModule{Name: "dropmod", Presets: `["dropmod.old.list"]`}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.Menu]().Create(ctx, &model.Menu{Kind: "route", Route: "dropmod.old.list", Source: "dropmod"}); err != nil {
		t.Fatal(err)
	}
	// Another stopped plugin with no active pages must retain its menus.
	if _, err := fixture.db.Use[model.InstalledModule]().Create(ctx, &model.InstalledModule{Name: "stoppedplugin", Presets: `["stoppedplugin.item.list"]`}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.Menu]().Create(ctx, &model.Menu{Kind: "route", Route: "stoppedplugin.item.list", Source: "stoppedplugin"}); err != nil {
		t.Fatal(err)
	}
	if err := menus.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if findMenu(fixture.menuTree("en-US"), byRoute("dropmod.old.list")) != nil {
		t.Fatal("dropped preset menu from active module was not pruned")
	}
	if findMenu(fixture.menuTree("en-US"), byRoute("stoppedplugin.item.list")) == nil {
		t.Fatal("stopped plugin menu was wrongly pruned")
	}
	rows, err := menus.Rows(ctx)
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	rows[0] = nil
	again, err := menus.Rows(ctx)
	if err != nil || again[0] == nil {
		t.Fatal("mutating returned slice corrupted cached menu rows")
	}
}

type menuDropModule struct{}

func (menuDropModule) Name() string { return "dropmod" }
func (menuDropModule) Register(_ context.Context, kit *aula.Kit) error {
	return kit.Pages().Add(aula.PageRoute{Name: "dropmod.home", Path: "/dropmod", Page: "pages/home.json", Title: "Home"})
}
