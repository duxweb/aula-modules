package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula-modules/knowledge/event"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
)

func readerTestApp(t *testing.T) *aula.App {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	db, err := aula.OpenDatabase(t.Context(), root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "reader.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	return aula.New().Database(db)
}

func TestKnowledgeReaderManifest(t *testing.T) {
	ctx := t.Context()
	app := readerTestApp(t).Use(knowledge.Module{IndexPath: ":memory:"}).Frontend(aula.FrontendConfig{})
	kit := app.Kit()
	perms := []string{"knowledge.base.list", "knowledge.document.list", "knowledge.chunk.list"}
	kit.Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
		return &auth.Info{Data: map[string]any{"id": 7, "permissions": perms}}, nil
	}))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(ctx)
	state, err := service.FromKit(kit)
	if err != nil {
		t.Fatal(err)
	}

	type entry struct {
		Name, Path, Label, Icon string
		Page                    struct{ Module string }
		Menu                    struct{ Label string }
		Group                   struct{ Name string }
		Access                  struct{ Resource, Action string }
	}
	check := func(want ...*model.KnowledgeBase) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/admin/manifest.json", nil)
		req.Header.Set("Authorization", "Bearer reader")
		w := httptest.NewRecorder()
		kit.RouteRegistry().Handler().ServeHTTP(w, req)
		var manifest struct{ Menu, Routes []entry }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &manifest) != nil {
			t.Fatalf("manifest: %d %s", w.Code, w.Body)
		}
		for kind, entries := range map[string][]entry{"menu": manifest.Menu, "routes": manifest.Routes} {
			n := 0
			for _, item := range entries {
				if !strings.HasPrefix(item.Name, "knowledge.reader.") {
					continue
				}
				if n >= len(want) {
					t.Fatalf("unexpected %s entry: %+v, permissions %v", kind, item, perms)
				}
				base := want[n]
				id := strconv.FormatUint(base.ID, 10)
				if item.Name != "knowledge.reader."+id || item.Path != "/knowledge/bases/"+id+"/read" || item.Access.Resource != "knowledge.document" || item.Access.Action != "list" {
					t.Fatalf("invalid %s entry for %s: %+v", kind, id, item)
				}
				if kind == "menu" && (item.Group.Name != "knowledge.content" || item.Label != base.Name || item.Icon != base.Icon) {
					t.Fatalf("invalid reader menu: %+v", item)
				}
				if kind == "routes" && (item.Menu.Label != base.Name || item.Page.Module != "/admin/assets/knowledge/pages/documents.js") {
					t.Fatalf("invalid reader route: %+v", item)
				}
				n++
			}
			if n != len(want) {
				t.Fatalf("%s: got %d readers, want %d: %s", kind, n, len(want), w.Body)
			}
		}
	}
	check()
	first, err := state.CreateBase(ctx, &model.KnowledgeBase{Name: "Reference", Enabled: true, Icon: "file-02"})
	if err != nil {
		t.Fatal(err)
	}
	check(first)
	second, err := state.CreateBase(ctx, &model.KnowledgeBase{Name: "Archive", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	check(first, second)
	full := perms
	for i := range full {
		perms = append([]string{}, full[:i]...)
		perms = append(perms, full[i+1:]...)
		check()
	}
	perms = nil
	check()
	perms = full
	update := func(name string, enabled bool) {
		t.Helper()
		first, err = state.UpdateBase(ctx, first.ID, func(base *model.KnowledgeBase) {
			base.Name, base.Enabled = name, enabled
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	update(strings.Repeat("Reference ", 10)+"Guide", true)
	check(first, second)
	update(first.Name, false)
	check(second)
	update(first.Name, true)
	check(first, second)
	if err := state.DeleteBase(ctx, first); err != nil {
		t.Fatal(err)
	}
	check(second)
}

func TestKnowledgeReaderQueryFailureKeepsOtherPages(t *testing.T) {
	// Register only the listeners so the isolated database has no knowledge tables.
	kit := readerTestApp(t).Kit()
	state := &service.Service{Kit: kit}
	if err := event.RegisterHandlers(kit, state); err != nil {
		t.Fatal(err)
	}
	kit.AddDynamicPages("other.pages", func(context.Context) ([]aula.DynamicPage, error) {
		return []aula.DynamicPage{{Name: "other.page"}}, nil
	})
	ctx := auth.WithInfo(t.Context(), &auth.Info{Data: map[string]any{"id": 7, "permissions": []string{"*"}}})
	if _, err := state.ReaderPages(ctx); err == nil {
		t.Fatal("expected a missing table error")
	}
	var pages aula.DynamicPages
	if err := kit.Events().Emit(ctx, aula.DynamicPagesEvent, &pages); err != nil {
		t.Fatal(err)
	}
	if len(pages.Items) != 1 || pages.Items[0].Name != "other.page" {
		t.Fatalf("unexpected dynamic pages: %+v", pages.Items)
	}
}
