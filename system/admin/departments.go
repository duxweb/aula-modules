package admin

import (
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerDepartments(kit *aula.Kit, authSvc *service.Service) error {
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
				members, err := kit.DB().Use[model.Administrator]().Where("DepartmentID", ctx.Model.ID).Count(ctx.Context.Context())
				if err != nil {
					return err
				}
				children, err := kit.DB().Use[model.Department]().Where("ParentID", ctx.Model.ID).Count(ctx.Context.Context())
				if err != nil {
					return err
				}
				if members > 0 || children > 0 {
					return ctx.Error(http.StatusConflict, kit.Translator(ctx.Context)("system.error.department_in_use", "Move its administrators and sub-departments out first"))
				}
				return nil
			}, crud.DeleteAction)
			builder.After(func(_ *crud.Context[model.Department]) error {
				authSvc.InvalidateDepartments()
				return nil
			}, crud.CreateAction, crud.EditAction, crud.DeleteAction)

		}).Register()
}
