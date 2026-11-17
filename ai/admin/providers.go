package admin

import (
	"errors"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	crudorostore "github.com/duxweb/runa/crud/orostore"
	"github.com/duxweb/runa/route"
)

func registerProviders(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}

	kit.Admin().Group.Get("/ai/protocols", func(ctx *route.Context) error { return ctx.JSON(map[string]any{"data": state.Models.Protocols()}) }).Name("ai.provider.protocols").Summary("List registered model protocols").SkipPermission()

	return aula.Resource[model.Provider](kit, "ai.provider", "/ai/providers").
		Summary("AI provider").
		Label("Providers", "ai.providers").
		Parent("ai.setup").
		Page("pages/providers.json").
		CRUD(func(builder *crud.Builder[model.Provider, *oro.ModelQuery[model.Provider]]) {
			builder.Format(func(ctx *crud.Context[model.Provider], fields *crud.Formatter[model.Provider]) {
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("protocol").To(&ctx.Model.Protocol)
				fields.Field("base_url").To(&ctx.Model.BaseURL)
				fields.Field("api_key").To(&ctx.Model.APIKeyCiphertext)
				fields.Field("enabled").To(&ctx.Model.Enabled)
			}).Before(func(ctx *crud.Context[model.Provider]) error {
				ctx.Model.Protocol = strings.ToLower(strings.TrimSpace(ctx.Model.Protocol))
				found := false
				for _, protocol := range state.Models.Protocols() {
					if protocol.Name == ctx.Model.Protocol {
						found = true
					}
				}
				if ctx.Model.Name == "" || !found {
					return errors.New("provider name and supported protocol are required")
				}
				if !ctx.IsDirty("APIKeyCiphertext") {
					return nil
				}
				if ctx.Model.APIKeyCiphertext == "" && ctx.Action == crud.EditAction {
					current, err := crudorostore.Database(ctx, state.Kit.DB()).Use[model.Provider]().SelectHidden("APIKeyCiphertext").Where("ID", ctx.Model.ID).First(ctx.Context.Context())
					if err != nil {
						return err
					}
					if current == nil {
						return errors.New("provider not found")
					}
					ctx.Model.APIKeyCiphertext = current.APIKeyCiphertext
					return nil
				}
				value, err := state.Secrets.Encrypt(ctx.Model.APIKeyCiphertext)
				if err != nil {
					return err
				}
				ctx.Model.APIKeyCiphertext = value
				return nil
			}, crud.CreateAction, crud.EditAction)
			if list := builder.Route(crud.ListAction); list != nil {
				list.Summary("List AI providers")
			}

		}).Register()
}
