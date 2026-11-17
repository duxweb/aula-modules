package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerApprovals(kit *aula.Kit) error {
	return aula.Resource[model.Approval](kit, "ai.approval", "/ai/approvals").
		Summary("Approval").
		Label("Approvals", "ai.approvals").
		Parent("ai.agents").
		Page("pages/approvals.json").
		CRUD(func(builder *crud.Builder[model.Approval, *oro.ModelQuery[model.Approval]]) {
			builder.Actions(crud.ListAction, crud.ShowAction)
		}).Register()
}
