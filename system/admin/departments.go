package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerDepartments(kit *aula.Kit) error {
	return aula.Resource[model.Department](kit, "system.department", "/departments").
		Summary("Department").
		Label("Departments", "system.departments").
		Parent("system.access").
		FrontendPath("/system/departments").
		Page("pages/departments.json").
		Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Department, *oro.ModelQuery[model.Department]]) {
			configureCRUDDocs(builder, "department", "departments")
			builder.Format(func(ctx *crud.Context[model.Department], fields *crud.Formatter[model.Department]) {
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("parent_id").To(&ctx.Model.ParentID)
				fields.Field("sort").To(&ctx.Model.Sort)
			})

		}).Register()
}
