package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula-modules/system/internal/model"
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
	var result struct {
		Data []struct {
			Label    string
			Value    string
			Children []struct {
				Children []struct{ Value string }
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	localized := false
	messages, err := fixture.app.Kit().AssetRegistry().Messages("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	for _, module := range result.Data {
		if module.Label == messages["system.title"] {
			localized = true
		}
		if !strings.HasPrefix(module.Value, "@module:") {
			t.Fatal("missing module grouping")
		}
		for _, resource := range module.Children {
			for _, action := range resource.Children {
				if got[action.Value] {
					t.Fatalf("duplicate permission %s", action.Value)
				}
				got[action.Value] = true
			}
		}
	}
	if !localized {
		t.Fatalf("module labels are not localized: %s", w.Body)
	}
	for _, permission := range authmiddleware.PermissionInfo(fixture.app.Kit().RouteRegistry().Routes()) {
		if !got[permission.ID] {
			t.Errorf("missing registered permission %s", permission.ID)
		}
	}
	for _, invalid := range []any{[]string{"@module:system"}, []string{"system.missing.list"}, []any{42}, nil, "not json"} {
		fixture.expect(fixture.json("POST", "/roles", map[string]any{"name": "Invalid", "permissions": invalid}, "valid"), 400, 422)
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
