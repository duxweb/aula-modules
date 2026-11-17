package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerLogs(kit *aula.Kit) error {
	return aula.Resource[model.Log](kit, "system.log", "/logs").
		Summary("Log").
		Label("Logs", "system.logs").
		Parent("system.audit").
		FrontendPath("/system/logs").
		Page("pages/logs.json").
		Group(auditResource(kit)).
		CRUD(func(builder *crud.Builder[model.Log, *oro.ModelQuery[model.Log]]) {
			configureCRUDDocs(builder, "log", "logs")
			builder.Actions(crud.ListAction, crud.ShowAction)

		}).Register()
}
