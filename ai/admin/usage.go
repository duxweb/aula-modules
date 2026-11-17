package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerUsage(kit *aula.Kit) error {
	return aula.Resource[model.Usage](kit, "ai.usage", "/ai/usage").
		Summary("Usage").
		Label("Usage", "ai.usage").
		Parent("ai.ops").
		Page("pages/usage.json").
		CRUD(func(builder *crud.Builder[model.Usage, *oro.ModelQuery[model.Usage]]) {
			builder.Actions(crud.ListAction, crud.ShowAction)
		}).Register()
}
