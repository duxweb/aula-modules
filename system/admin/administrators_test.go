package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/auth"
)

// Switching off a superuser or the signed-in account would lock the panel
// out, so the list marks those rows locked and the update refuses them.
func TestAdministratorLockedRows(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	admins := []*model.Administrator{
		{Username: "self", Name: "Self", Enabled: true},
		{Username: "root", Name: "Root", Enabled: true, Superuser: true},
		{Username: "plain", Name: "Plain", Enabled: true},
	}
	for _, admin := range admins {
		if _, err := fixture.db.Use[model.Administrator]().Create(ctx, admin); err != nil {
			t.Fatal(err)
		}
	}
	// The fixture signs requests in as administrator 1.
	if admins[0].ID != 1 {
		t.Fatalf("self id = %d, want 1", admins[0].ID)
	}

	w := fixture.request("GET", "/administrators", nil, "", "valid")
	fixture.expect(w, 200)
	var list struct {
		Data []struct {
			Username string `json:"username"`
			Locked   bool   `json:"locked"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	locked := map[string]bool{}
	for _, row := range list.Data {
		locked[row.Username] = row.Locked
	}
	if !locked["self"] || !locked["root"] || locked["plain"] {
		t.Fatalf("locked = %v", locked)
	}

	for _, admin := range admins[:2] {
		fixture.expect(fixture.json("PUT", fmt.Sprintf("/administrators/%d", admin.ID), map[string]any{"enabled": false}, "valid"), 422)
		current, err := fixture.db.Use[model.Administrator]().Where("ID", admin.ID).First(ctx)
		if err != nil || !current.Enabled {
			t.Fatalf("%s was disabled: %v", admin.Username, err)
		}
	}
	fixture.expect(fixture.json("PUT", fmt.Sprintf("/administrators/%d", admins[2].ID), map[string]any{"enabled": false}, "valid"), 200)
	// Renaming a locked row is still fine.
	fixture.expect(fixture.json("PUT", fmt.Sprintf("/administrators/%d", admins[1].ID), map[string]any{"name": "Root Renamed"}, "valid"), 200)

	// Locked rows cannot be deleted either; a plain one can.
	for _, admin := range admins[:2] {
		fixture.expect(fixture.request("DELETE", fmt.Sprintf("/administrators/%d", admin.ID), nil, "", "valid"), 409)
	}
	fixture.expect(fixture.request("DELETE", fmt.Sprintf("/administrators/%d", admins[2].ID), nil, "", "valid"), 200)
}

// The list page's role and created-date filters reach the query.
func TestAdministratorListFilters(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	for _, admin := range []*model.Administrator{{Username: "a", RoleID: 2}, {Username: "b", RoleID: 3}} {
		if _, err := fixture.db.Use[model.Administrator]().Create(ctx, admin); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string) int {
		w := fixture.request("GET", "/administrators?"+query, nil, "", "valid")
		fixture.expect(w, 200)
		var list struct{ Data []map[string]any }
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		return len(list.Data)
	}
	today := time.Now().Format("2006-01-02")
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	for query, want := range map[string]int{
		"role_id=2": 1,
		"created_at[gte]=" + today + "&created_at[lte]=" + today: 2,
		"created_at[lte]=" + yesterday:                           0,
	} {
		if got := count(query); got != want {
			t.Errorf("%s: %d rows, want %d", query, got, want)
		}
	}
}

// An administrator without a role or department reads back without those
// keys, so the form's selects show their placeholder; clearing a select
// sends null, which saves as none.
func TestAdministratorEmptyRelations(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	admin := &model.Administrator{Username: "x", RoleID: 2, DepartmentID: 3, Enabled: true}
	if _, err := fixture.db.Use[model.Administrator]().Create(ctx, admin); err != nil {
		t.Fatal(err)
	}
	fixture.expect(fixture.json("PUT", fmt.Sprintf("/administrators/%d", admin.ID), map[string]any{"role_id": nil, "department_id": nil}, "valid"), 200)
	current, err := fixture.db.Use[model.Administrator]().Where("ID", admin.ID).First(ctx)
	if err != nil || current.RoleID != 0 || current.DepartmentID != 0 {
		t.Fatalf("after clearing: %+v %v", current, err)
	}
	w := fixture.request("GET", fmt.Sprintf("/administrators/%d", admin.ID), nil, "", "valid")
	fixture.expect(w, 200)
	if body := w.Body.String(); strings.Contains(body, "role_id") || strings.Contains(body, "department_id") {
		t.Fatalf("zero ids still sent: %s", body)
	}
}

// A department row names its parent, and the list nests sub-departments under their root.
func TestDepartmentListNamesParent(t *testing.T) {
	fixture := newUploadTest(t)
	ctx := context.Background()
	parent := &model.Department{Name: "Head office", Sort: 1}
	if _, err := fixture.db.Use[model.Department]().Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.Department]().Create(ctx, &model.Department{Name: "Sales", ParentID: parent.ID, Sort: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.Department]().Create(ctx, &model.Department{Name: "Branch office", Sort: 2}); err != nil {
		t.Fatal(err)
	}

	// Default list returns paginated roots with full nested subtrees.
	w := fixture.request("GET", "/departments?page=1&pageSize=1", nil, "", "valid")
	fixture.expect(w, 200)
	var list struct {
		Data []map[string]any `json:"data"`
		Meta map[string]any   `json:"meta"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if int(list.Meta["total"].(float64)) != 2 || len(list.Data) != 1 {
		t.Fatalf("expected 2 total roots and 1 on page 1, got meta=%v data=%v", list.Meta, list.Data)
	}
	root := list.Data[0]
	if root["name"] != "Head office" || root["parent_name"] != nil {
		t.Fatalf("root = %v", root)
	}
	children, _ := root["children"].([]any)
	if len(children) != 1 {
		t.Fatalf("expected 1 child under Head office, got %v", root["children"])
	}
	child := children[0].(map[string]any)
	if child["name"] != "Sales" || child["parent_name"] != "Head office" {
		t.Fatalf("child = %v", child)
	}

	// Searching by keyword finds nested sub-departments directly.
	search := fixture.request("GET", "/departments?keyword=Sales", nil, "", "valid")
	fixture.expect(search, 200)
	var searched struct {
		Data []map[string]any `json:"data"`
		Meta map[string]any   `json:"meta"`
	}
	if err := json.Unmarshal(search.Body.Bytes(), &searched); err != nil {
		t.Fatal(err)
	}
	if int(searched.Meta["total"].(float64)) != 1 || len(searched.Data) != 1 {
		t.Fatalf("search result = meta=%v data=%v", searched.Meta, searched.Data)
	}
	if searched.Data[0]["name"] != "Sales" || searched.Data[0]["parent_name"] != "Head office" {
		t.Fatalf("searched row = %v", searched.Data[0])
	}
}

func TestAdministratorPrivilegeIsolationAndSessionRevocationOnDisable(t *testing.T) {
	fixture := newUploadTest(t, &systemAuthOverrideModule{})
	ctx := context.Background()
	svc := &service.Service{DB: fixture.db}
	hash, err := service.HashPassword("long-and-secure-password")
	if err != nil {
		t.Fatal(err)
	}
	lowRole, err := fixture.db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "UserManager",
		Permissions: `["system.administrator.list","system.administrator.create","system.administrator.edit"]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	highRole, err := fixture.db.Use[model.Role]().Create(ctx, &model.Role{
		Name:        "RoleManager",
		Permissions: `["system.administrator.list","system.role.list","system.role.edit"]`,
	})
	if err != nil {
		t.Fatal(err)
	}
	rootAdmin, err := fixture.db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "rootuser", Name: "Root", PasswordHash: hash, Enabled: true, Superuser: true})
	if err != nil {
		t.Fatal(err)
	}
	subAdmin, err := fixture.db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "sub", Name: "Sub", PasswordHash: hash, Enabled: true, RoleID: lowRole.ID})
	if err != nil {
		t.Fatal(err)
	}
	victim, err := fixture.db.Use[model.Administrator]().Create(ctx, &model.Administrator{Username: "victim", Name: "Victim", PasswordHash: hash, Enabled: true, RoleID: lowRole.ID})
	if err != nil {
		t.Fatal(err)
	}
	subLogin, err := svc.Login(ctx, "sub", "long-and-secure-password", false)
	if err != nil {
		t.Fatal(err)
	}
	victimLogin, err := svc.Login(ctx, "victim", "long-and-secure-password", false)
	if err != nil {
		t.Fatal(err)
	}

	// Non-superuser cannot edit a superuser, even on rename or password reset.
	fixture.expect(fixture.json("PUT", fmt.Sprintf("/administrators/%d", rootAdmin.ID), map[string]any{"name": "Takeover"}, subLogin.Token), 403)
	// Non-superuser cannot change their own role or assign a role with unheld permissions.
	fixture.expect(fixture.json("PUT", fmt.Sprintf("/administrators/%d", subAdmin.ID), map[string]any{"role_id": highRole.ID}, subLogin.Token), 403)
	fixture.expect(fixture.json("POST", "/administrators", map[string]any{"username": "escalate", "password": "long-and-secure-password", "role_id": highRole.ID, "enabled": true}, subLogin.Token), 403)
	// Non-superuser can assign their own/subset role.
	fixture.expect(fixture.json("POST", "/administrators", map[string]any{"username": "peer", "password": "long-and-secure-password", "role_id": lowRole.ID, "enabled": true}, subLogin.Token), 200, 201)

	// Disabling victim invalidates their active session immediately (both ValidateSession and DB session).
	fixture.expect(fixture.json("PUT", fmt.Sprintf("/administrators/%d", victim.ID), map[string]any{"enabled": false}, "valid"), 200)
	if resp := fixture.request("GET", "/administrators", nil, "", victimLogin.Token); resp.Code != 401 {
		t.Fatalf("disabled admin session status = %d, want 401", resp.Code)
	}
	if count, err := fixture.db.Use[model.Session]().Where("AdminID", victim.ID).Count(ctx); err != nil || count != 0 {
		t.Fatalf("sessions remaining after disable = %d, err = %v", count, err)
	}
}

type systemAuthOverrideModule struct{}

func (systemAuthOverrideModule) Name() string      { return "test_real_auth_bridge" }
func (systemAuthOverrideModule) Depends() []string { return []string{"system", "upload_identity"} }
func (systemAuthOverrideModule) Register(_ context.Context, kit *aula.Kit) error {
	svc := &service.Service{DB: kit.DB()}
	kit.Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		header := value.(auth.Context).Request().Header.Get("Authorization")
		if header == "Bearer valid" {
			return &auth.Info{Data: map[string]any{"id": "1000", "permissions": []string{"*"}}}, nil
		}
		return svc.Authenticate(value)
	}))
	return nil
}
