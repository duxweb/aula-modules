package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/sqlite"
)

func TestAccessChecksShareWriteTransaction(t *testing.T) {
	root := t.TempDir()
	open := func(path, replica string) *aula.App {
		t.Helper()
		conn := oro.ConnectionConfig{Driver: sqlite.Open(path)}
		if replica != "" {
			conn.Reads = []oro.Driver{sqlite.Open(replica)}
		}
		db, err := oro.Open(oro.Config{
			Connections: map[string]oro.ConnectionConfig{"default": conn},
			Pool:        oro.PoolConfig{MaxOpenConns: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		app := aula.New().Database(db).Frontend(aula.FrontendConfig{}).Use(system.Module{})
		if err := app.Kit().Config().Set("app.system.local_auth_cache", true); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = app.Runa().Shutdown(context.Background())
			_ = db.Close(context.Background())
		})
		if err := app.Freeze(t.Context()); err != nil {
			t.Fatal(err)
		}
		return app
	}

	// The read replica has the schema but none of the new references.
	replica := filepath.Join(root, "replica.sqlite")
	open(replica, "")
	app := open(filepath.Join(root, "primary.sqlite"), replica)
	db := app.Kit().DB()
	ctx := t.Context()
	role, err := db.Use[model.Role]().Create(ctx, &model.Role{Name: "Manager", Permissions: `["system.role.list","system.role.edit","system.role.delete","system.department.list","system.department.delete","system.administrator.list","system.administrator.edit"]`})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: "Child", ParentID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "manager", Enabled: true, RoleID: role.ID, DepartmentID: child.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[model.Session]().Create(ctx, &model.Session{AdminID: actor.ID, TokenHash: service.TokenHash("valid"), Expires: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	peer, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "peer", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	check := func(method, path, body string, want int) {
		t.Helper()
		// A second primary lookup while the transaction holds the only
		// connection would otherwise block forever.
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		r := httptest.NewRequestWithContext(ctx, method, "/api/admin"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer valid")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s %s returned %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
	}
	check(http.MethodDelete, fmt.Sprintf("/roles/%d", role.ID), "", http.StatusConflict)
	check(http.MethodDelete, fmt.Sprintf("/departments/%d", child.ID), "", http.StatusConflict)
	check(http.MethodDelete, fmt.Sprintf("/departments/%d", parent.ID), "", http.StatusConflict)
	check(http.MethodPut, fmt.Sprintf("/roles/%d", role.ID), `{"name":"Renamed"}`, http.StatusOK)
	check(http.MethodPut, fmt.Sprintf("/administrators/%d", actor.ID), `{"name":"Editor"}`, http.StatusOK)
	check(http.MethodPut, fmt.Sprintf("/administrators/%d", peer.ID), fmt.Sprintf(`{"role_id":%d}`, role.ID), http.StatusOK)
	check(http.MethodPost, "/logout", "", http.StatusOK)
	check(http.MethodGet, "/me", "", http.StatusUnauthorized)
}
