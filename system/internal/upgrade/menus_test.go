package upgrade

import (
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
)

func TestKnowledgeSearchMenuUpgrade(t *testing.T) {
	ctx := t.Context()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "menu.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if err := db.Register(&model.Menu{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	rows := db.Use[model.Menu]()
	create := func(row *model.Menu) uint64 {
		row.Source = "knowledge"
		created, err := rows.Create(ctx, row)
		if err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	for _, custom := range []bool{false, true} {
		if _, err := db.Use[model.Menu]().Where("Source", "knowledge").Delete(ctx); err != nil {
			t.Fatal(err)
		}
		target := create(&model.Menu{Kind: "group", PresetKey: "knowledge.content"})
		create(&model.Menu{Kind: "route", Route: "knowledge.document.list", ParentID: target, Sort: 60})
		old := create(&model.Menu{Kind: "group", PresetKey: "knowledge.tools"})
		id := create(&model.Menu{Kind: "route", Route: "knowledge.search", ParentID: old, Title: "Find", Hidden: true})
		if custom {
			create(&model.Menu{Kind: "link", ParentID: old, Title: "Extra"})
		}
		for range 2 {
			if err := knowledgeSearchMenu(ctx, db); err != nil {
				t.Fatal(err)
			}
		}
		entry, err := db.Use[model.Menu]().Where("ID", id).First(ctx)
		if err != nil || entry == nil || !entry.Hidden || entry.Title != "Find" {
			t.Fatalf("search: %+v, %v", entry, err)
		}
		count, err := db.Use[model.Menu]().Where("ID", old).Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if custom && (count != 1 || entry.ParentID != old) {
			t.Fatal("custom group was changed")
		}
		if !custom && (count != 0 || entry.ParentID != target || entry.Sort <= 60) {
			t.Fatal("search was not moved after documents")
		}
	}
}
