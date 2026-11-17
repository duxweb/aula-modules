package admin

import (
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	crudorostore "github.com/duxweb/runa/crud/orostore"
)

func registerModels(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}

	return aula.Resource[model.Model](kit, "ai.model", "/ai/models").
		Summary("AI model").
		Label("Models", "ai.models").
		Parent("ai.setup").
		Page("pages/models.json").
		CRUD(func(builder *crud.Builder[model.Model, *oro.ModelQuery[model.Model]]) {
			builder.Format(func(ctx *crud.Context[model.Model], fields *crud.Formatter[model.Model]) {
				fields.Field("provider_id").To(&ctx.Model.ProviderID)
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("model").To(&ctx.Model.ModelName)
				fields.Field("kind").To(&ctx.Model.Kind)
				fields.Field("max_tokens").To(&ctx.Model.MaxTokens)
				fields.Field("temperature").To(&ctx.Model.Temperature)
				fields.Field("enabled").To(&ctx.Model.Enabled)
			}).Before(func(ctx *crud.Context[model.Model]) error {
				if ctx.Model.Name == "" || ctx.Model.ModelName == "" || (ctx.Model.Kind != "chat" && ctx.Model.Kind != "embedding") {
					return errors.New("model name, model identifier, and kind are required")
				}
				provider, err := crudorostore.Database(ctx, state.Kit.DB()).Use[model.Provider]().Where("ID", ctx.Model.ProviderID).First(ctx.Context.Context())
				if err != nil {
					return err
				}
				if provider == nil || !provider.Enabled {
					return errors.New("an enabled provider is required")
				}
				supported := false
				for _, protocol := range state.Models.Protocols() {
					if protocol.Name == provider.Protocol {
						supported = ctx.Model.Kind == "chat" && protocol.Chat || ctx.Model.Kind == "embedding" && protocol.Embedding
					}
				}
				if !supported {
					return errors.New("the selected protocol does not provide embeddings")
				}
				return nil
			}, crud.CreateAction, crud.EditAction)
			if list := builder.Route(crud.ListAction); list != nil {
				list.Summary("List AI models")
			}

		}).Register()
}
