package admin_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/setup"
)

func TestUpgradeCarriesMenuOverridesIntoTheStoredTree(t *testing.T) {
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Raw(sql, args...).Exec(ctx); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	// Put a fresh installation back into the state the previous version left:
	// no stored menus, a table of overrides, and the upgrade not yet run.
	if err := start().Runa().Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	exec("DELETE FROM system_menus")
	exec("DELETE FROM system_installed_modules")
	exec("UPDATE aula_module_versions SET upgrades = '[]' WHERE name = 'system'")
	exec(`CREATE TABLE system_menu_overrides (id integer primary key, alias text, title text, icon text, sort integer, hidden integer, base_title text, base_icon text, base_sort integer, base_hidden integer)`)
	for _, row := range [][]any{
		// Renamed and hidden by an administrator.
		{"system.log.list", "Audit trail", "", 0, 1, "Logs", "", 0, 0},
		// Only the icon and position of a group changed.
		{"system.access", "Access control", "lock", 5, 0, "Access control", "", 10, 0},
		// Untouched, and a form route that no longer has a menu.
		{"system.role.list", "Roles", "", 0, 0, "Roles", "", 0, 0},
		{"retired.form.create", "Retired", "", 0, 0, "Old", "", 0, 0},
	} {
		exec("INSERT INTO system_menu_overrides (alias, title, icon, sort, hidden, base_title, base_icon, base_sort, base_hidden) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)", row...)
	}
	for name, permissions := range map[string]string{
		"Stale":     `["system.role.edit","plugin.removed.list"]`,
		"Unlimited": `["*"]`,
	} {
		if _, err := db.Use[model.Role]().Create(ctx, &model.Role{Name: name, Permissions: permissions}); err != nil {
			t.Fatal(err)
		}
	}

	app := start()
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	rows, err := db.Use[model.Menu]().SelectHidden("Translations").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored := map[string]*model.Menu{}
	for _, row := range rows {
		stored[row.Route+row.PresetKey] = row
	}
	logs, access, roles := stored["system.log.list"], stored["system.access"], stored["system.role.list"]
	if logs == nil || access == nil || roles == nil || stored["retired.form.create"] != nil {
		t.Fatalf("migrated menus = %#v", stored)
	}
	// One text served every language, so it becomes the title in each.
	if titles := service.Titles(logs); titles["en-US"] != "Audit trail" || titles["zh-CN"] != "Audit trail" || !logs.Hidden {
		t.Fatalf("renamed menu = %#v", logs)
	}
	if logs.Title != "Audit trail" {
		t.Fatalf("base title Oro falls back to = %q", logs.Title)
	}
	if access.Title != "" || len(access.Translations) != 0 || access.Icon != "lock" || access.Sort != 5 {
		t.Fatalf("group override = %#v", access)
	}
	if roles.Title != "" || len(roles.Translations) != 0 || roles.Icon != "" || roles.Hidden {
		t.Fatalf("an untouched menu stored a title or icon: %#v", roles)
	}
	if count, err := db.Use[model.InstalledModule]().Count(ctx); err != nil || count == 0 {
		t.Fatalf("installed modules = %d, error = %v", count, err)
	}
	granted := map[string]string{}
	saved, err := db.Use[model.Role]().Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range saved {
		granted[role.Name] = role.Permissions
	}
	if granted["Stale"] != `["system.role.list","system.role.edit"]` || granted["Unlimited"] != `["*"]` {
		t.Fatalf("role permissions = %#v", granted)
	}
	if _, err := db.Raw("SELECT 1 FROM system_menu_overrides").Get(ctx); err == nil {
		t.Fatal("the override table was left behind")
	}
}

func TestUpgradePreservesKnownStatSamples(t *testing.T) {
	f := newUploadTest(t)
	ctx := t.Context()
	for _, bucket := range []*model.StatBucket{
		{Domain: "api", Metric: "request", PV: 1},
		{Domain: "posts", Metric: "views", PV: 1},
		{Domain: "sensor", Metric: "temperature", PV: 1, MinValue: -3},
	} {
		if _, err := f.db.Use[model.StatBucket]().Create(ctx, bucket); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{
		"ALTER TABLE system_stats DROP COLUMN value_present",
		`UPDATE aula_module_versions SET upgrades = '["20261117-stored-menus","20261118-dictionaries"]' WHERE name = 'system'`,
	} {
		if _, err := f.db.Raw(sql).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := f.app.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := f.db.Use[model.StatBucket]().Get(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatalf("stat rows = %d, error = %v", len(rows), err)
	}
	for _, row := range rows {
		if row.ValuePresent != (row.Domain != "posts") {
			t.Errorf("unexpected sample flag for %+v", row)
		}
	}
}
