package admin_test

import (
	"context"
	"os"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula/aulatest"
	"github.com/duxweb/aula/setup"
)

func TestModulePages(t *testing.T) {
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "page-check-test-key")
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "pages.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	// The system module serves the settings page the AI section joins.
	app := aula.New().Database(db).Use(system.Module{}, ai.Module{})
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	aulatest.CheckModule(t, "..", os.DirFS(".."), []string{"en-US", "zh-CN"}, aulatest.Options{Module: "ai", Kit: app.Kit()})
}
