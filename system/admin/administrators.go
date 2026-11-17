package admin

import (
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
)

type relatedNames struct {
	roles, departments map[uint64]string
	superuser          string
}

// administratorNames loads role and department names once per list request,
// so each row shows names without a query per row.
func administratorNames(ctx *crud.Context[model.Administrator], kit *aula.Kit) relatedNames {
	const key = "system.administrator.names"
	if cached, ok := ctx.Locals(key).(relatedNames); ok {
		return cached
	}
	names := relatedNames{roles: map[uint64]string{}, departments: map[uint64]string{}, superuser: "Superuser"}
	if translate, err := translator(ctx.Context, kit); err == nil {
		names.superuser = translate("system.role.superuser", names.superuser)
	}
	if roles, err := kit.DB().Use[model.Role]().Get(ctx.Context.Context()); err == nil {
		for _, role := range roles {
			names.roles[role.ID] = role.Name
		}
	}
	if departments, err := kit.DB().Use[model.Department]().Get(ctx.Context.Context()); err == nil {
		for _, department := range departments {
			names.departments[department.ID] = department.Name
		}
	}
	ctx.Locals(key, names)
	return names
}

func registerAdministrators(kit *aula.Kit) error {
	return aula.Resource[model.Administrator](kit, "system.administrator", "/administrators").
		Summary("Administrator").
		Label("Administrators", "system.administrators").
		Parent("system.access").
		FrontendPath("/system/administrators").
		Page("pages/administrators.json").
		CRUD(func(userCRUD *crud.Builder[model.Administrator, *oro.ModelQuery[model.Administrator]]) {
			userCRUD.Format(func(ctx *crud.Context[model.Administrator], fields *crud.Formatter[model.Administrator]) {
				fields.Field("username").To(&ctx.Model.Username)
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("role_id").To(&ctx.Model.RoleID)
				fields.Field("department_id").To(&ctx.Model.DepartmentID)
				fields.Field("enabled").To(&ctx.Model.Enabled)
				fields.Field("password").To(&ctx.Model.PasswordHash)
			}).Before(func(ctx *crud.Context[model.Administrator]) error {
				if ctx.Model.Username == "" {
					return errors.New("username is required")
				}
				if ctx.Action == crud.EditAction && ctx.IsDirty("PasswordHash") && ctx.Model.PasswordHash == "" {
					current, err := kit.DB().Use[model.Administrator]().SelectHidden("PasswordHash").Where("ID", ctx.Model.ID).First(ctx.Context.Context())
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
			userCRUD.TransformMap(func(ctx *crud.Context[model.Administrator], admin *model.Administrator) core.Map {
				names := administratorNames(ctx, kit)
				role := names.roles[admin.RoleID]
				if role == "" && admin.Superuser {
					role = names.superuser
				}
				return core.Map{
					"id": admin.ID, "username": admin.Username, "name": admin.Name,
					"role_id": admin.RoleID, "role_name": role,
					"department_id": admin.DepartmentID, "department_name": names.departments[admin.DepartmentID],
					"enabled": admin.Enabled, "superuser": admin.Superuser,
				}
			}, crud.ListAction)
			// Last, so the transform does not replace the documented list schema.
			configureCRUDDocs(userCRUD, "administrator", "administrators")

		}).Register()
}
