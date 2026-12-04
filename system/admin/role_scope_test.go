package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
)

const roleScopeResource = "role_scope_test.record"

type roleScopeModule struct{}

func (roleScopeModule) Name() string { return "role_scope_test" }
func (roleScopeModule) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Permissions().Resource(roleScopeResource, "Records", "system.roles"); err != nil {
		return err
	}
	return kit.DeclareDataScope(roleScopeResource, aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"})
}

func TestRoleDataScopeOptionsUseEditorPermission(t *testing.T) {
	fixture := newUploadTest(t, roleScopeModule{})
	kit := fixture.app.Kit()
	const path = "/api/admin/system/roles/data-scope-options"
	fixture.expect(fixture.request(http.MethodGet, path, nil, "", ""), http.StatusUnauthorized)
	messages, err := kit.AssetRegistry().Messages("zh-CN")
	if err != nil || messages["system.roles"] == "" {
		t.Fatalf("role translation: %v, %v", messages["system.roles"], err)
	}
	for _, permission := range []string{"system.role.list", "system.role.create", "system.role.edit"} {
		t.Run(permission, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.Header.Set("Accept-Language", "zh-CN")
			r = r.WithContext(auth.WithInfo(r.Context(), &auth.Info{Data: map[string]any{"id": uint64(1), "permissions": []string{permission}}}))
			w := httptest.NewRecorder()
			kit.RouteRegistry().Handler().ServeHTTP(w, r)
			want := http.StatusOK
			if permission == "system.role.list" {
				want = http.StatusForbidden
			}
			if w.Code != want {
				t.Fatalf("response = %d %s, want %d", w.Code, w.Body, want)
			}
			if want != http.StatusOK {
				return
			}
			var payload map[string][]map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || len(payload) != 1 {
				t.Fatalf("options response = %s, error = %v", w.Body, err)
			}
			var names []string
			for _, option := range payload["data"] {
				value, label := option["value"], option["label"]
				if len(option) != 2 || value == "" || label == "" || value == roleScopeResource && label != messages["system.roles"] {
					t.Fatalf("invalid option: %#v", option)
				}
				names = append(names, value)
			}
			if !slices.Equal(names, kit.DataScopeResources()) || !slices.Contains(names, roleScopeResource) || slices.Contains(names, "system.role") {
				t.Fatalf("scope options = %v", names)
			}
		})
	}
}

func TestRoleDataScopeArrayRoundTrip(t *testing.T) {
	fixture := newUploadTest(t, roleScopeModule{})
	ctx := context.Background()
	const rule = `{"resource":"` + roleScopeResource + `","read":"self","write":"department"}`
	const active = `[` + rule + `]`
	read := func(w *httptest.ResponseRecorder, want string) uint64 {
		t.Helper()
		var result struct {
			ID     uint64
			Scopes []map[string]string `json:"data_scopes"`
		}
		var rules []map[string]string
		if err := json.Unmarshal([]byte(want), &rules); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.ID == 0 || !reflect.DeepEqual(result.Scopes, rules) {
			t.Fatalf("role response = %s, wanted data_scopes %s, error = %v", w.Body, want, err)
		}
		return result.ID
	}
	w := fixture.json(http.MethodPost, "/roles", map[string]any{"name": "Scoped editor", "data_scopes": json.RawMessage(active)}, "valid")
	fixture.expect(w, http.StatusOK, http.StatusCreated)
	roleID := read(w, active)
	path := fmt.Sprintf("/roles/%d", roleID)
	w = fixture.request(http.MethodGet, path, nil, "", "valid")
	fixture.expect(w, http.StatusOK)
	read(w, active)

	stale := oro.JSONRaw(`[` + rule + `,{"resource":"unloaded.record","read":"all","write":"none"}]`)
	if _, err := fixture.db.Use[model.Role]().Where("ID", roleID).Update(ctx, oro.Map{"DataScopes": stale}); err != nil {
		t.Fatal(err)
	}
	w = fixture.json(http.MethodPut, path, map[string]any{"name": "Renamed"}, "valid")
	fixture.expect(w, http.StatusOK)
	read(w, active)

	for _, invalid := range []string{
		`null`, `"[]"`, `{}`, `[null]`,
		`[{"resource":"` + roleScopeResource + `","read":"any","write":"none"}]`,
		`[{"resource":"` + roleScopeResource + `","read":"self","write":"ALL"}]`,
		`[{"resource":"` + roleScopeResource + `","read":"none"}]`,
		`[` + rule + `,` + rule + `]`,
		`[{"resource":"unloaded.record","read":"all","write":"none"}]`,
	} {
		w = fixture.json(http.MethodPut, path, map[string]any{"name": "Invalid", "data_scopes": json.RawMessage(invalid)}, "valid")
		fixture.expect(w, http.StatusBadRequest, http.StatusUnprocessableEntity)
	}
	role, err := fixture.db.Use[model.Role]().Where("ID", roleID).First(ctx)
	if err != nil || role == nil || role.Name != "Renamed" || !slices.Equal(role.DataScopes, stale) {
		t.Fatalf("omission or rejected update changed stored data: %#v, %v", role, err)
	}
	const replacement = `[{"resource":"` + roleScopeResource + `","read":"department_tree","write":"all"}]`
	w = fixture.json(http.MethodPut, path, map[string]any{"data_scopes": json.RawMessage(replacement)}, "valid")
	fixture.expect(w, http.StatusOK)
	read(w, replacement)
	role, err = fixture.db.Use[model.Role]().Where("ID", roleID).First(ctx)
	if err != nil || role == nil || string(role.DataScopes) != replacement {
		t.Fatalf("replacing rules did not drop the unloaded resource: %#v, %v", role, err)
	}
	w = fixture.json(http.MethodPut, path, map[string]any{"data_scopes": []any{}}, "valid")
	fixture.expect(w, http.StatusOK)
	read(w, `[]`)
	role, err = fixture.db.Use[model.Role]().Where("ID", roleID).First(ctx)
	if err != nil || role == nil || string(role.DataScopes) != `[]` {
		t.Fatalf("cleared role = %#v, error = %v", role, err)
	}
	for action, want := range map[string]int64{"system.role.create": 1, "system.role.edit": 3} {
		if got, err := fixture.db.Use[model.Log]().Where("Kind", "operation").Where("Action", action).Where("Success", true).Count(ctx); err != nil || got != want {
			t.Fatalf("successful role audit logs for %s = %d, want %d: %v", action, got, want, err)
		}
	}
}

func TestRoleDataScopeResolverUsesCurrentAdministrator(t *testing.T) {
	fixture := newUploadTest(t, roleScopeModule{})
	ctx := context.Background()
	db, kit := fixture.db, fixture.app.Kit()
	department := func(name string, parent uint64) uint64 {
		t.Helper()
		row, err := db.Use[model.Department]().Create(ctx, &model.Department{Name: name, ParentID: parent})
		if err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	root := department("Root", 0)
	branch := department("Branch", root)
	leaf := department("Leaf", branch)
	other := department("Other", 0)
	role, err := db.Use[model.Role]().Create(ctx, &model.Role{Name: "Restricted", Permissions: `["*"]`, DataScopes: oro.JSONRaw(`[{"resource":"` + roleScopeResource + `","read":"department_tree","write":"self"}]`)})
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := db.Use[model.Role]().Create(ctx, &model.Role{Name: "Legacy", Permissions: `["*"]`})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "scoped", Name: "Scoped", Enabled: true, RoleID: role.ID, DepartmentID: root})
	if err != nil {
		t.Fatal(err)
	}
	identity := auth.WithInfo(ctx, &auth.Info{Data: map[string]any{
		"id": strconv.FormatUint(actor.ID, 10), "role_id": legacy.ID, "department_id": other, "superuser": true, "permissions": []string{"*"},
	}})
	grant := func(read, write aula.DataScope, dept uint64, subtree ...uint64) aula.DataScopeGrant {
		t.Helper()
		got, err := kit.ResolveDataScope(identity, roleScopeResource)
		if err != nil || got.ActorID != actor.ID || got.Read != read || got.Write != write || got.DepartmentID != dept || !slices.Equal(got.DepartmentIDs, subtree) {
			t.Fatalf("grant = %#v, want read=%s write=%s department=%d subtree=%v: %v", got, read, write, dept, subtree, err)
		}
		return got
	}
	move := func(id, parent uint64) {
		t.Helper()
		if _, err := db.Use[model.Department]().Where("ID", id).Update(ctx, oro.Map{"ParentID": parent}); err != nil {
			t.Fatal(err)
		}
	}
	updateActor := func(fields oro.Map) {
		t.Helper()
		if _, err := db.Use[model.Administrator]().Where("ID", actor.ID).Update(ctx, fields); err != nil {
			t.Fatal(err)
		}
	}

	initial := grant(aula.ScopeDepartmentTree, aula.ScopeSelf, root, root, branch, leaf)
	if !initial.Allows(actor.ID, leaf, true) || initial.Allows(actor.ID, other, true) || initial.Allows(actor.ID+1, leaf, true) {
		t.Fatal("write was not limited by both scopes")
	}
	move(branch, other)
	grant(aula.ScopeDepartmentTree, aula.ScopeSelf, root, root)
	updateActor(oro.Map{"DepartmentID": branch})
	grant(aula.ScopeDepartmentTree, aula.ScopeSelf, branch, branch, leaf)
	move(other, leaf)
	grant(aula.ScopeNone, aula.ScopeSelf, 0)
	move(other, other+100)
	grant(aula.ScopeNone, aula.ScopeSelf, 0)
	updateActor(oro.Map{"DepartmentID": other + 100})
	if _, err := db.Use[model.Role]().Where("ID", role.ID).Update(ctx, oro.Map{"DataScopes": oro.JSONRaw(`[{"resource":"` + roleScopeResource + `","read":"self","write":"department"}]`)}); err != nil {
		t.Fatal(err)
	}
	grant(aula.ScopeSelf, aula.ScopeNone, 0)
	updateActor(oro.Map{"RoleID": legacy.ID})
	grant(aula.ScopeNone, aula.ScopeNone, 0)
	updateActor(oro.Map{"Superuser": true})
	grant(aula.ScopeAll, aula.ScopeAll, 0)
	updateActor(oro.Map{"Enabled": false})
	for _, denied := range []context.Context{ctx, identity, auth.WithInfo(ctx, &auth.Info{Data: map[string]any{"id": actor.ID + 100}})} {
		if got, err := kit.ResolveDataScope(denied, roleScopeResource); !errors.Is(err, aula.ErrDataScopeDenied) {
			t.Fatalf("unverified administrator grant = %#v, error = %v", got, err)
		}
	}
}

type roleBeforeDataScopes struct {
	oro.Model
	Name, Permissions string
}

func (roleBeforeDataScopes) Define(s *oro.SchemaBuilder) {
	s.Table("system_roles")
	s.Field("Name").String().Size(128)
	s.Field("Permissions").Text()
}

func TestRoleDataScopeSchemaUpgrade(t *testing.T) {
	for _, driver := range []string{"sqlite", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			ctx, root := context.Background(), t.TempDir()
			cfg := setup.DatabaseConfig{Driver: driver, DSN: filepath.Join(root, "legacy.db")}
			if driver == "mysql" {
				cfg.DSN = os.Getenv("AULA_TEST_MYSQL_DSN")
				if cfg.DSN == "" {
					t.Skip("set AULA_TEST_MYSQL_DSN to a database on an owned disposable MySQL server")
				}
				cfg.TablePrefix = fmt.Sprintf("role_scope_%x_", time.Now().UnixNano())
			}
			open := func() *oro.DB {
				t.Helper()
				db, err := aula.OpenDatabase(ctx, root, cfg)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = db.Close(ctx) })
				return db
			}
			old := open()
			if driver == "mysql" {
				t.Cleanup(func() {
					for _, name := range []string{"system_roles", "oro_schema"} {
						if _, err := old.Raw("DROP TABLE IF EXISTS `" + old.TableName(name) + "`").Exec(ctx); err != nil {
							t.Error(err)
						}
					}
				})
			}
			if err := old.Register(roleBeforeDataScopes{}); err != nil {
				t.Fatal(err)
			}
			if err := old.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			const permissions = `["system.role.list"]`
			original, err := old.Use[roleBeforeDataScopes]().Create(ctx, &roleBeforeDataScopes{Name: "Legacy", Permissions: permissions})
			if err != nil {
				t.Fatal(err)
			}
			current := open()
			if err := current.Register(model.Role{}); err != nil {
				t.Fatal(err)
			}
			plan, err := current.SyncPlan(ctx)
			if err != nil || len(plan) != 1 || plan[0].Kind != oro.SchemaAddColumn || plan[0].Column.ColumnName != "data_scopes" || !plan[0].Column.Nullable {
				t.Fatalf("expected one safe, nullable column addition, got %#v: %v", plan, err)
			}
			if err := current.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			loaded, err := current.Use[model.Role]().Where("ID", original.ID).First(ctx)
			if err != nil || loaded == nil || loaded.Name != "Legacy" || loaded.Permissions != permissions || len(loaded.DataScopes) != 0 {
				t.Fatalf("migrated role = %#v, %v", loaded, err)
			}
			rules := oro.JSONRaw(`[{"resource":"` + roleScopeResource + `","read":"department","write":"none"}]`)
			if _, err := current.Use[model.Role]().Where("ID", original.ID).Update(ctx, oro.Map{"DataScopes": rules}); err != nil {
				t.Fatal(err)
			}
			loaded, err = current.Use[model.Role]().Where("ID", original.ID).First(ctx)
			var scopes []map[string]string
			if err != nil || loaded == nil || loaded.Permissions != permissions || json.Unmarshal(loaded.DataScopes, &scopes) != nil || len(scopes) != 1 || scopes[0]["resource"] != roleScopeResource || scopes[0]["read"] != "department" || scopes[0]["write"] != "none" {
				t.Fatalf("updated role = %#v, %v", loaded, err)
			}
		})
	}
}
