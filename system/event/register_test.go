package event

import (
	"context"
	"slices"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/setup"
)

func TestSettingsSelectionAndRoleOptionsByID(t *testing.T) {
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "roles.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if err := db.Register(&model.Role{}, &model.Setting{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	kit := app.Kit()
	if err := Register(kit, service.NewMenus(kit), service.NewLanguages(kit), nil, nil, nil, &service.Service{DB: db}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	for _, key := range []string{"first", "other"} {
		if _, err := db.Use[model.Setting]().Create(ctx, &model.Setting{Key: key, Value: key + "-value"}); err != nil {
			t.Fatal(err)
		}
	}
	selected, err := aula.Request(ctx, kit, aula.SettingsGet, aula.SettingValuesInput{Keys: []string{"first", "first", "missing"}})
	if err != nil || len(selected) != 1 || selected["first"] != "first-value" {
		t.Fatalf("selected settings: %+v, %v", selected, err)
	}
	all, err := aula.Request(ctx, kit, aula.SettingsGet, aula.SettingValuesInput{})
	if err != nil || len(all) != 2 {
		t.Fatalf("all settings: %+v, %v", all, err)
	}
	var want []contract.RoleOption
	for _, name := range []string{"Support", "Accounting"} {
		row, err := db.Use[model.Role]().Create(ctx, &model.Role{Name: name, Permissions: "[]"})
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, contract.RoleOption{ID: row.ID, Name: name})
	}
	got, err := aula.Request(ctx, kit, contract.RoleOptions, struct{}{})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("options = %+v, %v, want %+v", got, err, want)
	}
}
