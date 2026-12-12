package admin

import (
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula/setup"
)

func TestDashboardTypedUsageTotals(t *testing.T) {
	ctx := t.Context()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "dashboard.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if err := db.Register(&model.Assistant{}, &model.Usage{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	app := aula.New().Database(db)
	if err := registerDashboard(app.Kit()); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	check := func(requests, tokens, errors, tone string) {
		t.Helper()
		widgets, err := app.Kit().CollectDashboardWidgets(ctx, 7, func(string) bool { return true })
		if err != nil || len(widgets) != 1 {
			t.Fatalf("dashboard widgets: %+v, %v", widgets, err)
		}
		items := widgets[0].Items
		if len(items) != 4 || items[0].Value != requests || items[1].Value != tokens || items[3].Value != errors || items[3].Tone != tone {
			t.Fatalf("unexpected usage items: %+v", items)
		}
	}
	check("0", "0", "0", "")
	if _, err := db.Use[model.Usage]().CreateMany(ctx, []*model.Usage{{Status: "success", TotalTokens: 1100}, {Status: "error", TotalTokens: 100}}); err != nil {
		t.Fatal(err)
	}
	check("2", "1.2K", "1", "warning")
}
