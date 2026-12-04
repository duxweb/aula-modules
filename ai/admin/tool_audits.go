package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerToolAudits(kit *aula.Kit) error {
	return aula.Resource[model.ToolAudit](kit, "ai.tool-audit", "/ai/tool-audits").
		Summary("Tool audit").
		Label("Tool audits", "ai.toolAudits").
		CRUD(func(builder *crud.Builder[model.ToolAudit, *oro.ModelQuery[model.ToolAudit]]) {
			builder.Actions(crud.ListAction, crud.ShowAction)
		}).Register()
}
