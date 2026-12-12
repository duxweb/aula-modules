package admin_test

import (
	"os"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula/aulatest"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
)

func TestModulePages(t *testing.T) {
	for _, parent := range []string{"knowledge", "ai"} {
		t.Run(parent, func(t *testing.T) {
			ctx := t.Context()
			db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "pages.db"})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close(ctx)
			app := aula.New().Database(db).Use(knowledge.Module{})
			if parent == "ai" {
				// The optional integration depends only on the menu directory.
				if err := app.Kit().MenuRegistry().Add(menu.Dir("ai", "AI")); err != nil {
					t.Fatal(err)
				}
			}
			if err := app.Freeze(ctx); err != nil {
				t.Fatal(err)
			}
			defer app.Runa().Shutdown(ctx)
			trail := app.Kit().MenuRegistry().Trail("knowledge.content")
			if len(trail) != 2 || trail[0].Alias != parent {
				t.Fatalf("expected knowledge.content under %s, got %v", parent, trail)
			}
			aulatest.CheckModule(t, "..", os.DirFS(".."), []string{"en-US", "zh-CN"}, aulatest.Options{Module: "knowledge", Kit: app.Kit()})
		})
	}
}
