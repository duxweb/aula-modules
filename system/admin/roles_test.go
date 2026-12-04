package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
)

func TestRolePermissionTreeAndArrayRoundTrip(t *testing.T) {
	fixture := newUploadTest(t)
	for _, owner := range []string{"", "denied"} {
		fixture.expect(fixture.request("GET", "/system/roles/permissions", nil, "", owner), 401, 403)
	}
	r := httptest.NewRequest("GET", "/api/admin/system/roles/permissions", nil)
	r.Header.Set("Authorization", "Bearer valid")
	r.Header.Set("Accept-Language", "zh-CN")
	w := httptest.NewRecorder()
	fixture.app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
	fixture.expect(w, 200)
	type node struct {
		Label    string
		Value    string
		Children []node
	}
	var result struct{ Data []node }
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	messages, err := fixture.app.Kit().AssetRegistry().Messages("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	var system *node
	for index, module := range result.Data {
		if !strings.HasPrefix(module.Value, "@module:") {
			t.Fatal("missing module grouping")
		}
		if module.Value == "@module:system" {
			system = &result.Data[index]
		}
		// Module → group → resource → action, or module → resource → action
		// for a module with no preset groups.
		var leaves func(nodes []node)
		leaves = func(nodes []node) {
			for _, item := range nodes {
				if len(item.Children) > 0 {
					if !strings.HasPrefix(item.Value, "@") {
						t.Fatalf("grouping value %q could be taken for a permission", item.Value)
					}
					leaves(item.Children)
					continue
				}
				if _, duplicate := got[item.Value]; duplicate {
					t.Fatalf("duplicate permission %s", item.Value)
				}
				got[item.Value] = item.Label
			}
		}
		leaves(module.Children)
	}
	if system == nil || system.Label != messages["system.title"] {
		t.Fatalf("module labels are not localized: %s", w.Body)
	}
	// Groups follow the preset menu, with their translated titles.
	access := system.Children[0]
	if access.Value != "@group:system:system.access" || access.Label != messages["system.group.access"] || access.Children[0].Label != messages["system.administrators"] {
		t.Fatalf("first group = %#v", access)
	}
	for permission, label := range map[string]string{
		"system.role.edit": messages["aula.action.edit"], "system.role.list": messages["aula.action.list"],
		"system.menu.sync": messages["system.action.menuSync"], "system.upload.sign": messages["system.action.uploadSign"],
	} {
		if label == "" || got[permission] != label {
			t.Errorf("label of %s = %q, want %q", permission, got[permission], label)
		}
	}
	for _, permission := range authmiddleware.PermissionInfo(fixture.app.Kit().RouteRegistry().Routes()) {
		if _, listed := got[permission.ID]; !listed {
			t.Errorf("missing registered permission %s", permission.ID)
		}
	}
	for label := range got {
		if strings.HasPrefix(got[label], "system.") || strings.HasPrefix(got[label], "aula.") {
			t.Errorf("permission %s shows a key or route name: %q", label, got[label])
		}
	}
	for _, invalid := range []any{[]any{42}, nil, "not json"} {
		fixture.expect(fixture.json("POST", "/roles", map[string]any{"name": "Invalid", "permissions": invalid}, "valid"), 400, 422)
	}
	// Grouping values and names of permissions that no longer exist are
	// dropped, and any action brings its resource's list permission with it.
	w = fixture.json("POST", "/roles", map[string]any{"name": "Editor", "permissions": []string{"@module:system", "@resource:system:system.role", "plugin.removed.list", "system.role.edit"}}, "valid")
	fixture.expect(w, 200, 201)
	var editor struct{ Permissions []string }
	if err := json.Unmarshal(w.Body.Bytes(), &editor); err != nil || strings.Join(editor.Permissions, ",") != "system.role.list,system.role.edit" {
		t.Fatalf("normalized permissions = %v, error = %v", editor.Permissions, err)
	}
	w = fixture.json("POST", "/roles", map[string]any{"name": "Reviewer", "permissions": []string{"system.department.list", "system.department.list"}}, "valid")
	fixture.expect(w, 200, 201)
	var role struct {
		ID              uint64
		Permissions     []string
		PermissionCount int `json:"permission_count"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &role); err != nil {
		t.Fatal(err)
	}
	if role.ID == 0 || len(role.Permissions) != 1 || role.PermissionCount != 1 {
		t.Fatalf("array response=%s", w.Body)
	}
	w = fixture.json("PUT", fmt.Sprintf("/roles/%d", role.ID), map[string]any{"name": "Edited", "permissions": []string{}}, "valid")
	fixture.expect(w, 200)
	record, err := fixture.db.Use[model.Role]().Where("ID", role.ID).First(context.Background())
	if err != nil || record == nil || record.Permissions != "[]" {
		t.Fatalf("cleared permissions=%#v error=%v", record, err)
	}
	fixture.expect(fixture.json("POST", "/roles", map[string]any{"name": "Legacy", "permissions": `["system.role.list"]`}, "valid"), 200, 201)
}

func TestNonSuperuserCannotEscalateRolePermissionsOrDataScopes(t *testing.T) {
	fixture := newUploadTest(t, &systemAuthOverrideModule{})
	ctx := context.Background()
	svc := &service.Service{DB: fixture.db}
	hash, err := service.HashPassword("long-and-secure-password")
	if err != nil {
		t.Fatal(err)
	}
	limitedRole, err := fixture.db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "LimitedRoleEditor",
		Permissions: `["system.role.list","system.role.create","system.role.edit","system.department.list"]`,
		DataScopes:  []byte(`[{"resource":"system.file","read":"department","write":"self"}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	highRole, err := fixture.db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "HighRole",
		Permissions: `["system.role.list","system.administrator.delete"]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "roleeditor", Name: "RoleEditor", PasswordHash: hash, Enabled: true, RoleID: limitedRole.ID}); err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, "roleeditor", "long-and-secure-password", false)
	if err != nil {
		t.Fatal(err)
	}

	// Cannot grant unheld permission or broader data scope.
	fixture.expect(fixture.json("POST", "/roles", map[string]any{"name": "TooHigh", "permissions": []string{"system.administrator.delete"}}, login.Token), 403)
	fixture.expect(fixture.json("POST", "/roles", map[string]any{
		"name":        "TooWide",
		"permissions": []string{"system.department.list"},
		"data_scopes": []map[string]string{{"resource": "system.file", "read": "all", "write": "none"}},
	}, login.Token), 403)
	// Cannot edit a role already holding higher permissions.
	fixture.expect(fixture.json("PUT", fmt.Sprintf("/roles/%d", highRole.ID), map[string]any{"name": "Downgraded", "permissions": []string{"system.department.list"}}, login.Token), 403)
	// Can create and edit a role within own permissions and narrower scopes.
	fixture.expect(fixture.json("POST", "/roles", map[string]any{
		"name":        "AllowedSubset",
		"permissions": []string{"system.department.list"},
		"data_scopes": []map[string]string{{"resource": "system.file", "read": "self", "write": "self"}},
	}, login.Token), 200, 201)
}
