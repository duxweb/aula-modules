package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/validate"
)

type roleController struct{ kit *aula.Kit }

func registerRoles(kit *aula.Kit, authSvc *service.Service) error {
	c := &roleController{kit: kit}
	// Choices share the role editor's permissions, rather than requiring a second grant.
	kit.Admin().Get("/system/roles/permissions", c.permissions).Name("system.role.permissions").Summary("List role permission choices").Meta("module", "system").SkipPermission().Schema(route.TypedSchema[emptyInput, core.Map]())
	kit.Admin().Get("/system/roles/data-scope-options", c.dataScopeOptions).Name("system.role.data_scope_options").Summary("List role data scope choices").Meta("module", "system").SkipPermission().Schema(route.TypedSchema[emptyInput, core.Map]())
	if err := aula.Resource[model.Role](kit, "system.role", "/roles").
		Summary("Role").Label("Roles", "system.roles").Parent("system.access").Icon("shield-01").
		FrontendPath("/system/roles").Page("pages/roles.json").Search("Name").Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Role, *oro.ModelQuery[model.Role]]) {
			configureCRUDDocs(builder, "role", "roles")
			builder.Before(func(ctx *crud.Context[model.Role]) error {
				used, err := kit.DB().Use[model.Administrator]().Where("RoleID", ctx.Model.ID).Count(ctx.Context.Context())
				if err != nil {
					return err
				}
				if used > 0 {
					return ctx.Error(http.StatusConflict, "system.error.role_in_use")
				}
				return nil
			}, crud.DeleteAction)
			builder.Validate(c.validate, crud.CreateAction, crud.EditAction).
				Before(c.enforceRolePrivilege, crud.CreateAction, crud.EditAction).
				Format(func(ctx *crud.Context[model.Role], fields *crud.Formatter[model.Role]) {
					fields.Field("name").To(&ctx.Model.Name)
					fields.Field("permissions").To(&ctx.Model.Permissions).Set(func() string { return ctx.Get[string]("permissions") })
					if ctx.Has("data_scopes") {
						fields.Field("data_scopes").To(&ctx.Model.DataScopes).Set(func() oro.JSONRaw { return ctx.Get[oro.JSONRaw]("data_scopes") })
					}
				}).After(func(ctx *crud.Context[model.Role]) error {
				authSvc.InvalidateRole(ctx.Model.ID)
				return nil
			}, crud.CreateAction, crud.EditAction, crud.DeleteAction).TransformMap(c.describe)
		}).Register(); err != nil {
		return err
	}
	markRoutesRequireApproval(kit, "system.role.create", "system.role.edit")
	return nil
}

func markRoutesRequireApproval(kit *aula.Kit, names ...string) {
	if kit == nil || len(names) == 0 {
		return
	}
	want := make(map[string]struct{}, len(names))
	for _, n := range names {
		want[n] = struct{}{}
	}
	changed := false
	for _, r := range kit.RouteRegistry().Routes() {
		if r == nil {
			continue
		}
		if _, ok := want[r.RouteName]; ok {
			r.Meta(aula.AdminAPIRequireApproval, true)
			changed = true
		}
	}
	if changed {
		kit.InvalidateCapabilities()
	}
}

func (c *roleController) describe(_ *crud.Context[model.Role], record *model.Role) core.Map {
	permissions := []string{}
	_ = json.Unmarshal([]byte(record.Permissions), &permissions)
	rules := []service.RoleDataScope{}
	if stored, err := service.DecodeRoleDataScopes(record.DataScopes); err == nil && len(stored) > 0 {
		resources := c.kit.DataScopeResources()
		rules = slices.DeleteFunc(stored, func(rule service.RoleDataScope) bool {
			return !slices.Contains(resources, rule.Resource)
		})
	}
	return core.Map{"id": record.ID, "name": record.Name, "permissions": permissions, "permission_count": len(permissions), "data_scopes": rules, "created_at": record.CreatedAt, "updated_at": record.UpdatedAt}
}

func (c *roleController) validate(ctx *crud.Context[model.Role], validator *validate.Validator) {
	if ctx.Action == crud.EditAction {
		ctx.Set("existing_permissions", ctx.Model.Permissions)
		ctx.Set("existing_data_scopes", ctx.Model.DataScopes)
	}
	var input struct {
		Values map[string]json.RawMessage `body:"json"`
	}
	if err := ctx.Bind(&input); err != nil {
		validator.AddError(validate.FieldError{Name: "permissions", Field: "permissions", Code: "json", Message: "Invalid role data"})
		return
	}
	raw, present := input.Values["permissions"]
	if !present {
		raw = json.RawMessage(ctx.Model.Permissions)
	}
	if len(raw) == 0 {
		raw = json.RawMessage("[]")
	}
	// Accept the previous JSON-string representation for existing API clients.
	if raw[0] == '"' {
		var encoded string
		if json.Unmarshal(raw, &encoded) == nil {
			raw = json.RawMessage(encoded)
		}
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		validator.AddError(validate.FieldError{Name: "permissions", Field: "permissions", Code: "type", Message: "Permissions must be an array of route names"})
		return
	}
	// The tree's group values, and permissions of a removed plugin, are dropped
	// rather than rejected; granting any action also grants its resource's list.
	unique := c.kit.Permissions().Normalize(values)
	encoded, _ := json.Marshal(unique)
	ctx.Set("permissions", string(encoded))
	if scopes, present := input.Values["data_scopes"]; present {
		c.validateDataScopes(ctx, validator, scopes)
	}
}

func (c *roleController) enforceRolePrivilege(ctx *crud.Context[model.Role]) error {
	actor, err := actorPrivileges(ctx.Context, c.kit)
	if err != nil {
		return err
	}
	if actor.superuser {
		return nil
	}
	if ctx.Action == crud.EditAction {
		if !actor.allowsRoleData(ctx.Get[string]("existing_permissions"), ctx.Get[oro.JSONRaw]("existing_data_scopes")) {
			return ctx.Context.Error(http.StatusForbidden, "Cannot modify a role holding permissions or data scopes you do not hold")
		}
	}
	if !actor.allowsRoleData(ctx.Model.Permissions, ctx.Model.DataScopes) {
		return ctx.Context.Error(http.StatusForbidden, "Cannot grant permissions or data scopes beyond your own")
	}
	return nil
}

func (c *roleController) validateDataScopes(ctx *crud.Context[model.Role], validator *validate.Validator, raw json.RawMessage) {
	rules, err := service.DecodeRoleDataScopes(raw)
	if err == nil {
		resources := c.kit.DataScopeResources()
		for _, rule := range rules {
			if !slices.Contains(resources, rule.Resource) {
				err = errors.New("Data scope resources must be registered")
				break
			}
		}
	}
	if err != nil {
		validator.AddError(validate.FieldError{Name: "data_scopes", Field: "data_scopes", Code: "scope", Message: err.Error()})
		return
	}
	encoded, _ := json.Marshal(rules)
	ctx.Set("data_scopes", oro.JSONRaw(encoded))
}

func (c *roleController) permissions(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.role.create", "system.role.edit") {
		return ctx.Error(http.StatusForbidden, "Role editing permission is required")
	}
	return ctx.JSON(map[string]any{"data": c.kit.Permissions().Tree(ctx)})
}

func (c *roleController) dataScopeOptions(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.role.create", "system.role.edit") {
		return ctx.Error(http.StatusForbidden, "Role editing permission is required")
	}
	resources := c.kit.DataScopeResources()
	labels := make(map[string]aula.PermissionResource)
	for _, resource := range c.kit.Permissions().Resources() {
		labels[resource.Name] = resource
	}
	translate := c.kit.Translator(ctx)
	options := make([]core.Map, 0, len(resources))
	for _, name := range resources {
		label := name
		if resource, ok := labels[name]; ok {
			label = translate(resource.LabelKey, resource.Label)
		}
		options = append(options, core.Map{"value": name, "label": label})
	}
	return ctx.JSON(core.Map{"data": options})
}

type actorPrivilege struct {
	id          uint64
	superuser   bool
	permissions map[string]bool
	scopes      map[string]service.RoleDataScope
}

func actorPrivileges(ctx *route.Context, kit *aula.Kit) (actorPrivilege, error) {
	result := actorPrivilege{
		id:          signedInID(ctx),
		permissions: map[string]bool{},
		scopes:      map[string]service.RoleDataScope{},
	}
	info := auth.InfoFromContext(ctx.Context())
	var infoPerms []string
	var infoSuperuser, hasSuperuserFlag bool
	if info != nil {
		infoSuperuser, hasSuperuserFlag = info.Data["superuser"].(bool)
		infoPerms = core.Cast[[]string](info.Data["permissions"])
	}
	hasWildcard := slices.Contains(infoPerms, "*")

	var admin *model.Administrator
	if result.id != 0 {
		var err error
		admin, err = kit.DB().Use[model.Administrator]().UsePrimary().Where("ID", result.id).First(ctx.Context())
		if err != nil {
			return result, err
		}
	}
	if admin != nil {
		if !admin.Enabled {
			return result, nil
		}
		if admin.Superuser && (!hasSuperuserFlag || infoSuperuser) {
			result.superuser = true
			return result, nil
		}
		if !hasSuperuserFlag && hasWildcard {
			result.superuser = true
			return result, nil
		}
		if admin.RoleID != 0 {
			role, err := kit.DB().Use[model.Role]().UsePrimary().Where("ID", admin.RoleID).First(ctx.Context())
			if err != nil {
				return result, err
			}
			if role != nil {
				var perms []string
				_ = json.Unmarshal([]byte(role.Permissions), &perms)
				for _, p := range kit.Permissions().Normalize(perms) {
					result.permissions[p] = true
				}
				if rules, err := service.DecodeRoleDataScopes(role.DataScopes); err == nil {
					for _, rule := range rules {
						result.scopes[rule.Resource] = rule
					}
				}
			}
			return result, nil
		}
		return result, nil
	}
	if infoSuperuser || hasWildcard {
		result.superuser = true
		return result, nil
	}
	for _, p := range infoPerms {
		result.permissions[p] = true
	}
	return result, nil
}

func (actor actorPrivilege) canGrantRole(ctx context.Context, kit *aula.Kit, roleID uint64) (bool, error) {
	if actor.superuser || roleID == 0 {
		return true, nil
	}
	role, err := kit.DB().Use[model.Role]().UsePrimary().Where("ID", roleID).First(ctx)
	if err != nil || role == nil {
		return role != nil, err
	}
	return actor.allowsRoleData(role.Permissions, role.DataScopes), nil
}

func (actor actorPrivilege) allowsRoleData(rawPermissions string, rawScopes []byte) bool {
	if actor.superuser {
		return true
	}
	var perms []string
	if strings.TrimSpace(rawPermissions) != "" {
		if err := json.Unmarshal([]byte(rawPermissions), &perms); err != nil {
			return false
		}
		for _, perm := range perms {
			if !actor.permissions[perm] {
				return false
			}
		}
	}
	if len(rawScopes) > 0 && string(rawScopes) != "null" {
		rules, err := service.DecodeRoleDataScopes(rawScopes)
		if err != nil {
			return false
		}
		for _, rule := range rules {
			held := actor.scopes[rule.Resource]
			if dataScopeRank(rule.Read) > dataScopeRank(held.Read) || dataScopeRank(rule.Write) > dataScopeRank(held.Write) {
				return false
			}
		}
	}
	return true
}

func dataScopeRank(value aula.DataScope) int {
	switch value {
	case aula.ScopeAll:
		return 4
	case aula.ScopeDepartmentTree:
		return 3
	case aula.ScopeDepartment:
		return 2
	case aula.ScopeSelf:
		return 1
	default:
		return 0
	}
}
