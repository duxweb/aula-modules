package admin

import (
	"net/http"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	crudorostore "github.com/duxweb/runa/crud/orostore"
	"github.com/duxweb/runa/route"
)

// registerModels mounts the model API and the model management page, which
// shows providers as cards holding their models.
func registerModels(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	admin := kit.Admin().Group
	// The page's own read: it needs no grant beyond the page's.
	admin.Get("/ai/model-overview", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "ai.model.list") {
			return ctx.Error(http.StatusForbidden, "Permission denied")
		}
		providers, err := state.Providers(ctx.Context(), aula.Allowed(kit, ctx, "ai.provider.edit"))
		if err != nil {
			return err
		}
		state.MaybeRefreshCatalog(ctx.Context())
		ctx.Response().Header().Set("Cache-Control", "no-store")
		return ctx.JSON(map[string]any{"data": map[string]any{"providers": providers, "protocols": state.ProtocolInfos(), "catalog": state.CatalogMeta(ctx.Context())}})
	}).Name("ai.model.overview").Summary("Providers with their models").SkipPermission().Schema(route.TypedSchema[struct{}, map[string]any]())

	admin.Post("/ai/models/catalog/refresh", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "ai.model.store") && !aula.Allowed(kit, ctx, "ai.provider.edit") {
			return ctx.Error(http.StatusForbidden, "Permission denied")
		}
		info, err := state.RefreshCatalog(ctx.Context())
		if err != nil {
			return err
		}
		ctx.Response().Header().Set("Cache-Control", "no-store")
		return ctx.JSON(map[string]any{"data": info})
	}).Name("ai.model.catalogRefresh").Summary("Refresh model catalog from models.dev").SkipPermission().Schema(route.TypedSchema[struct{}, map[string]any]())

	admin.Post("/ai/providers/{id}/models/import", func(ctx *route.Context) error {
		input, err := ctx.Input[importModelsInput]()
		if err != nil {
			return err
		}
		result, err := state.ImportModels(ctx.Context(), ctx.Param[uint64]("id"), input.Models)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": result})
	}).Name("ai.model.import").Summary("Add fetched models to a provider").Schema(route.TypedSchema[importProviderModelsInput, map[string]any]())

	// The provider form holds its models as one list and saves it whole.
	admin.Put("/ai/providers/{id}/models", func(ctx *route.Context) error {
		input, err := ctx.Input[saveModelsInput]()
		if err != nil {
			return err
		}
		models, err := state.SaveModels(ctx.Context(), ctx.Param[uint64]("id"), input.Models, kit.Translator(ctx))
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": models})
	}).Name("ai.model.store").Summary("Save a provider's model list").Schema(route.TypedSchema[saveProviderModelsInput, map[string]any]())

	if err := aula.Resource[model.Model](kit, "ai.model", "/ai/models").
		Summary("AI model").
		Label("Models", "ai.models").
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
				translate := state.Kit.Translator(ctx.Context)
				ctx.Model.Name = strings.TrimSpace(ctx.Model.Name)
				ctx.Model.ModelName = strings.TrimSpace(ctx.Model.ModelName)
				invalid := map[string]string{}
				if ctx.Model.ModelName == "" {
					invalid["model"] = translate("ai.error.modelIdentifier", "Enter the model identifier")
				}
				if ctx.Model.Name == "" {
					// The identifier is a good enough name until someone writes a better one.
					ctx.Model.Name = ctx.Model.ModelName
				}
				if ctx.Model.Kind != "chat" && ctx.Model.Kind != "embedding" {
					invalid["kind"] = translate("ai.error.modelKind", "Choose chat or embedding")
				}
				if ctx.Model.MaxTokens < 0 {
					invalid["max_tokens"] = translate("ai.error.modelMaxTokens", "Max tokens cannot be negative")
				}
				if ctx.Model.Temperature < 0 || ctx.Model.Temperature > 2 {
					invalid["temperature"] = translate("ai.error.modelTemperature", "Temperature must be between 0 and 2")
				}
				if len(invalid) > 0 {
					return service.Invalid(invalid)
				}
				provider, err := crudorostore.Database(ctx, state.Kit.DB()).Use[model.Provider]().Where("ID", ctx.Model.ProviderID).First(ctx.Context.Context())
				if err != nil {
					return err
				}
				return state.ModelAllowed(provider, ctx.Model.Kind)
			}, crud.CreateAction, crud.EditAction)
			builder.Before(func(ctx *crud.Context[model.Model]) error {
				return service.ModelRemovable(ctx.Context.Context(), crudorostore.Database(ctx, state.Kit.DB()), ctx.Model.ID)
			}, crud.DeleteAction)
			builder.After(func(ctx *crud.Context[model.Model]) error {
				state.ResetModelRouter(ctx.Model.ID)
				return nil
			}, crud.DeleteAction)
			if list := builder.Route(crud.ListAction); list != nil {
				list.Summary("List AI models")
			}
		}).Register(); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "ai.model.list", Path: "/ai/models", Module: "pages/models.js", Title: "Models", TitleKey: "ai.models"}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("ai.model.list").Icon("cpu").Parent("ai.setup"))
}

type saveModelsInput struct {
	Models []service.ModelItem `json:"models" required:"true" desc:"Complete list of models for the provider"`
}

type saveProviderModelsInput struct {
	ID uint64 `param:"id" desc:"Provider ID"`
	saveModelsInput
}

type importModelsInput struct {
	Models []service.ImportItem `json:"models" required:"true" desc:"Discovered models to import"`
}

type importProviderModelsInput struct {
	ID uint64 `param:"id" desc:"Provider ID"`
	importModelsInput
}
