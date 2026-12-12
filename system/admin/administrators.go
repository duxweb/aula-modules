package admin

import (
	"errors"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
	orostore "github.com/duxweb/runa/crud/orostore"
	"github.com/duxweb/runa/route"
)

type relatedNames struct {
	roles, departments map[string]string
	superuser          string
}

// administratorNames loads role and department names once per list request,
// so each row shows names without a query per row.
func administratorNames(ctx *crud.Context[model.Administrator], kit *aula.Kit) relatedNames {
	const key = "system.administrator.names"
	if cached, ok := ctx.Locals(key).(relatedNames); ok {
		return cached
	}
	roleIDs := make([]uint64, 0, len(ctx.ListModels()))
	departmentIDs := make([]uint64, 0, len(ctx.ListModels()))
	for _, row := range ctx.ListModels() {
		if row.RoleID != 0 {
			roleIDs = append(roleIDs, row.RoleID)
		}
		if row.DepartmentID != 0 {
			departmentIDs = append(departmentIDs, row.DepartmentID)
		}
	}
	names := relatedNames{superuser: kit.Translator(ctx.Context)("system.role.superuser", "Superuser")}
	names.roles, _ = aula.NamesByID[model.Role](kit, "Name", roleIDs...)(ctx.Context.Context())
	names.departments, _ = aula.NamesByID[model.Department](kit, "Name", departmentIDs...)(ctx.Context.Context())
	ctx.Locals(key, names)
	return names
}

func registerAdministrators(kit *aula.Kit, authSvc *service.Service) error {
	registerSessionRevocation(kit, authSvc)
	if err := aula.Resource[model.Administrator](kit, "system.administrator", "/administrators").
		Summary("Administrator").
		Label("Administrators", "system.administrators").
		Parent("system.access").Icon("user-multiple").
		FrontendPath("/system/administrators").
		Page("pages/administrators.json").
		Search("Username", "Name").
		Filters(filter.Eq[bool]("enabled"), filter.Eq[int64]("role_id"), filter.Eq[int64]("department_id")).
		DateRange("created_at", "CreatedAt").
		CRUD(func(userCRUD *crud.Builder[model.Administrator, *oro.ModelQuery[model.Administrator]]) {
			userCRUD.Format(func(ctx *crud.Context[model.Administrator], fields *crud.Formatter[model.Administrator]) {
				fields.Field("username").To(&ctx.Model.Username)
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("avatar").To(&ctx.Model.Avatar)
				fields.Field("role_id").To(&ctx.Model.RoleID)
				fields.Field("department_id").To(&ctx.Model.DepartmentID)
				fields.Field("enabled").To(&ctx.Model.Enabled)
				fields.Field("password").To(&ctx.Model.PasswordHash)
			}).Before(func(ctx *crud.Context[model.Administrator]) error {
				if ctx.Model.Username == "" {
					return errors.New("username is required")
				}
				actor, err := actorPrivileges(ctx.Context, kit)
				if err != nil {
					return err
				}
				if ctx.Action == crud.EditAction && ctx.Model.Superuser && !actor.superuser {
					return ctx.Context.Error(http.StatusForbidden, "Only a superuser can modify a superuser account")
				}
				if ctx.Action == crud.EditAction && ctx.Model.ID == actor.id && !actor.superuser && (ctx.IsDirty("RoleID") || ctx.IsDirty("role_id")) {
					return ctx.Context.Error(http.StatusForbidden, "You cannot change your own role")
				}
				if !actor.superuser && ctx.Model.RoleID != 0 && (ctx.Action == crud.CreateAction || ctx.IsDirty("RoleID") || ctx.IsDirty("role_id")) {
					allowedRole, err := actor.canGrantRole(ctx.Context.Context(), kit, ctx.Model.RoleID)
					if err != nil {
						return err
					}
					if !allowedRole {
						return ctx.Context.Error(http.StatusForbidden, "Cannot assign a role with permissions or data scopes you do not hold")
					}
				}
				// Switching off a superuser or oneself would lock the panel out.
				// runa names a dirty bool by its input key, so both names count.
				if ctx.Action == crud.EditAction && (ctx.IsDirty("Enabled") || ctx.IsDirty("enabled")) && !ctx.Model.Enabled && (ctx.Model.Superuser || ctx.Model.ID == signedInID(ctx.Context)) {
					message := kit.Translator(ctx.Context)("system.error.administrator_locked", "A superuser or your own account cannot be disabled")
					return aula.FieldErrors(message, map[string]string{"enabled": message})
				}
				if ctx.Action == crud.EditAction && ctx.IsDirty("PasswordHash") && ctx.Model.PasswordHash == "" {
					current, err := orostore.Database(ctx, kit.DB()).Use[model.Administrator]().SelectHidden("PasswordHash").Where("ID", ctx.Model.ID).First(ctx.Context.Context())
					if err != nil {
						return err
					}
					if current == nil {
						return errors.New("administrator not found")
					}
					ctx.Model.PasswordHash = current.PasswordHash
					return nil
				}
				if ctx.IsDirty("PasswordHash") || ctx.Action == crud.CreateAction {
					hash, err := service.HashPassword(ctx.Model.PasswordHash)
					if err != nil {
						return err
					}
					ctx.Model.PasswordHash = hash
				}
				return nil
			}, crud.CreateAction, crud.EditAction)
			userCRUD.After(func(ctx *crud.Context[model.Administrator]) error {
				authSvc.InvalidateAdmin(ctx.Model.ID)
				if ctx.Action == crud.DeleteAction || (ctx.Action == crud.EditAction && !ctx.Model.Enabled) {
					if _, err := orostore.Database(ctx, kit.DB()).Use[model.Session]().Where("AdminID", ctx.Model.ID).Delete(ctx.Context.Context()); err != nil {
						return err
					}
					authSvc.InvalidateAdminSessions(ctx.Model.ID)
				}
				return nil
			}, crud.CreateAction, crud.EditAction, crud.DeleteAction)
			// Deleting a superuser or oneself would lock the panel out, as disabling would.
			userCRUD.Before(func(ctx *crud.Context[model.Administrator]) error {
				if ctx.Model.Superuser || ctx.Model.ID == signedInID(ctx.Context) {
					return ctx.Error(http.StatusConflict, "system.error.administrator_undeletable")
				}
				return nil
			}, crud.DeleteAction)
			userCRUD.TransformMap(func(ctx *crud.Context[model.Administrator], admin *model.Administrator) core.Map {
				names := administratorNames(ctx, kit)
				actorID := signedInID(ctx.Context)
				var actorSuperuser bool
				if info := auth.InfoFromContext(ctx.Context.Context()); info != nil {
					actorSuperuser, _ = info.Data["superuser"].(bool)
				}
				role := names.roles[core.Cast[string](admin.RoleID)]
				if role == "" && admin.Superuser {
					role = names.superuser
				}
				return core.Map{
					"id": admin.ID, "username": admin.Username, "name": admin.Name, "avatar": admin.Avatar,
					"role_id": admin.RoleID, "role_name": role,
					"department_id": admin.DepartmentID, "department_name": names.departments[core.Cast[string](admin.DepartmentID)],
					"enabled": admin.Enabled, "superuser": admin.Superuser,
					"locked":              admin.Superuser || admin.ID == actorID,
					"created_at":          admin.CreatedAt,
					"can_revoke_sessions": service.CanRevokeSessions(actorID, actorSuperuser, admin),
				}
			}, crud.ListAction)
			// Last, so the transform does not replace the documented list schema.
			configureCRUDDocs(userCRUD, "administrator", "administrators")

		}).Register(); err != nil {
		return err
	}
	markRoutesRequireApproval(kit, "system.administrator.create", "system.administrator.edit")
	return nil
}

// signedInID is the administrator making the request, or 0 when unknown.
func signedInID(ctx *route.Context) uint64 {
	info := auth.InfoFromContext(ctx.Context())
	if info == nil {
		return 0
	}
	return core.Cast[uint64](info.Data["id"])
}
