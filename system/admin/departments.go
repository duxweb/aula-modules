package admin

import (
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/orostore"
)

func registerDepartments(kit *aula.Kit) error {
	return aula.Resource[model.Department](kit, "system.department", "/departments").
		Summary("Department").
		Label("Departments", "system.departments").
		Names("parent_id", "parent_name", aula.NamesOf[model.Department](kit, "Name")).
		Parent("system.access").Icon("building-03").
		FrontendPath("/system/departments").
		Page("pages/departments.json").
		Search("Name").
		Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Department, *oro.ModelQuery[model.Department]]) {
			configureCRUDDocs(builder, "department", "departments")
			builder.Sort("sort", "asc").Sort("id", "asc")
			builder.Tree(crud.TreeOptions{ID: "id", ParentID: "parent_id", Children: "children", Paginate: true})
			builder.Format(func(ctx *crud.Context[model.Department], fields *crud.Formatter[model.Department]) {
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("parent_id").To(&ctx.Model.ParentID)
				fields.Field("sort").To(&ctx.Model.Sort)
			})
			builder.Before(func(ctx *crud.Context[model.Department]) error {
				db := orostore.Database(ctx, kit.DB())
				members, err := db.Use[model.Administrator]().UsePrimary().Where("DepartmentID", ctx.Model.ID).Exists(ctx.Context.Context())
				if err != nil {
					return err
				}
				if members {
					return ctx.Error(http.StatusConflict, "system.error.department_in_use")
				}
				children, err := db.Use[model.Department]().UsePrimary().Where("ParentID", ctx.Model.ID).Exists(ctx.Context.Context())
				if err != nil {
					return err
				}
				if children {
					return ctx.Error(http.StatusConflict, "system.error.department_in_use")
				}
				return nil
			}, crud.DeleteAction)
		}).Register()
}
