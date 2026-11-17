package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/validate"
)

type roleController struct{ kit *aula.Kit }

func registerRoles(kit *aula.Kit) error {
	c := &roleController{kit: kit}
	// Choices share the role editor's permissions, rather than requiring a second grant.
	kit.Admin().Get("/system/roles/permissions", c.permissions).Name("system.role.permissions").Summary("List role permission choices").SkipPermission()
	return aula.Resource[model.Role](kit, "system.role", "/roles").
		Summary("Role").Label("Roles", "system.roles").Parent("system.access").
		FrontendPath("/system/roles").Page("pages/roles.json").Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Role, *oro.ModelQuery[model.Role]]) {
			configureCRUDDocs(builder, "role", "roles")
			builder.Validate(c.validate, crud.CreateAction, crud.EditAction).
				Format(func(ctx *crud.Context[model.Role], fields *crud.Formatter[model.Role]) {
					fields.Field("name").To(&ctx.Model.Name)
					fields.Field("permissions").To(&ctx.Model.Permissions).Set(func() string { return ctx.Get[string]("permissions") })
				}).TransformMap(func(_ *crud.Context[model.Role], record *model.Role) core.Map {
				permissions := []string{}
				_ = json.Unmarshal([]byte(record.Permissions), &permissions)
				return core.Map{"id": record.ID, "name": record.Name, "permissions": permissions, "permission_count": len(permissions), "created_at": record.CreatedAt, "updated_at": record.UpdatedAt}
			})
		}).Register()
}

func (c *roleController) validate(ctx *crud.Context[model.Role], validator *validate.Validator) {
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
	allowed := map[string]bool{}
	for _, permission := range authmiddleware.PermissionInfo(c.kit.RouteRegistry().Routes()) {
		allowed[permission.ID] = true
	}
	unique := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, permission := range values {
		if !allowed[permission] {
			validator.AddError(validate.FieldError{Name: "permissions", Field: "permissions", Code: "permission", Message: fmt.Sprintf("Permission %q is not a registered route", permission)})
			return
		}
		if !seen[permission] {
			seen[permission] = true
			unique = append(unique, permission)
		}
	}
	encoded, _ := json.Marshal(unique)
	ctx.Set("permissions", string(encoded))
}

type permissionNode struct {
	Label    string            `json:"label"`
	Value    string            `json:"value"`
	Children []*permissionNode `json:"children,omitempty"`
}

func (c *roleController) permissions(ctx *route.Context) error {
	info := auth.InfoFromContext(ctx.Context())
	checker := c.kit.Auth().Checker()
	if checker.Check(ctx, info, "system.role.create") != nil && checker.Check(ctx, info, "system.role.edit") != nil {
		return ctx.Error(http.StatusForbidden, "Role editing permission is required")
	}
	locale := c.kit.Locale(ctx.Request().Header.Get("Accept-Language"))
	messages, err := c.kit.AssetRegistry().Messages(locale)
	if err != nil {
		return err
	}
	label := func(key, fallback string) string {
		if translated := messages[key]; translated != "" {
			return translated
		}
		return fallback
	}
	titles := map[string]string{}
	var walk func([]*menu.Item)
	walk = func(items []*menu.Item) {
		for _, item := range items {
			titles[item.Alias] = label(item.TitleKey, item.Title)
			if strings.HasSuffix(item.Alias, ".list") {
				titles[strings.TrimSuffix(item.Alias, ".list")] = titles[item.Alias]
			}
			if item.Kind != menu.Directory {
				group := auth.GroupName(item.Alias)
				if group != "" && titles[group] == "" {
					titles[group] = titles[item.Alias]
				}
			}
			walk(item.ChildItems)
		}
	}
	walk(c.kit.MenuRegistry().Items())
	modules, resources := map[string]*permissionNode{}, map[string]*permissionNode{}
	items := []*permissionNode{}
	permissions := authmiddleware.PermissionInfo(c.kit.RouteRegistry().Routes())
	sort.Slice(permissions, func(i, j int) bool { return permissions[i].ID < permissions[j].ID })
	for _, permission := range permissions {
		module := core.Cast[string](permission.Meta["module"])
		if module == "" {
			module = strings.Split(permission.ID, ".")[0]
		}
		parent := modules[module]
		if parent == nil {
			title := titles[module]
			if title == "" {
				title = module
			}
			parent = &permissionNode{Label: title, Value: "@module:" + module}
			modules[module] = parent
			items = append(items, parent)
		}
		group := permission.Group
		if group == module || group == "" {
			group = permission.ID
		}
		key := module + ":" + group
		resource := resources[key]
		if resource == nil {
			title := titles[group]
			if title == "" {
				title = group
			}
			resource = &permissionNode{Label: title, Value: "@resource:" + key}
			resources[key] = resource
			parent.Children = append(parent.Children, resource)
		}
		title := label("system.permission."+permission.Name, permission.Label)
		if title == "" {
			title = permission.Name
		}
		resource.Children = append(resource.Children, &permissionNode{Label: title, Value: permission.ID})
	}
	return ctx.JSON(map[string]any{"data": items})
}
