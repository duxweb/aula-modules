package admin

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/crud"
	crudorostore "github.com/duxweb/runa/crud/orostore"
	"github.com/duxweb/runa/route"
)

type providerDiscoverInput struct {
	ID uint64 `param:"id" desc:"Provider ID"`
	service.DiscoveryDraft
}

// registerProviders mounts the provider API. Providers have no page of their
// own: the model management page shows them with their models.
func registerProviders(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	admin := kit.Admin().Group
	admin.Get("/ai/protocols", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"data": state.ProtocolInfos()})
	}).Name("ai.provider.protocols").Summary("List registered model protocols").SkipPermission().Schema(route.TypedSchema[struct{}, map[string]any]())

	admin.Post("/ai/providers/models/discover", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "ai.provider.discover") || (!aula.Allowed(kit, ctx, "ai.provider.create") && !aula.Allowed(kit, ctx, "ai.provider.edit")) {
			return ctx.Error(http.StatusForbidden, "Permission denied")
		}
		var draft service.DiscoveryDraft
		if ctx.Request().ContentLength != 0 {
			input, err := ctx.Input[service.DiscoveryDraft]()
			if err != nil {
				return err
			}
			draft = *input
		}
		models, err := state.DiscoverDraftModels(ctx.Context(), draft)
		if err != nil {
			return err
		}
		ctx.Response().Header().Set("Cache-Control", "no-store")
		return ctx.JSON(map[string]any{"data": models, "meta": map[string]int{"total": len(models)}})
	}).Name("ai.provider.discoverDraft").Summary("Fetch models with unsaved provider settings").SkipPermission().Schema(route.TypedSchema[service.DiscoveryDraft, map[string]any]())

	admin.Post("/ai/providers/{id}/models/discover", func(ctx *route.Context) error {
		// The form sends what it holds, saved or not. Pointing the stored key
		// at another address is an edit, so only an editor may send a draft.
		var draft service.DiscoveryDraft
		if ctx.Request().ContentLength != 0 {
			input, err := ctx.Input[service.DiscoveryDraft]()
			if err != nil {
				return err
			}
			draft = *input
		}
		if draft != (service.DiscoveryDraft{}) && kit.Auth().Checker().Check(ctx, auth.InfoFromContext(ctx.Context()), "ai.provider.edit") != nil {
			return ctx.Error(http.StatusForbidden, "Editing the provider is required to fetch with unsaved settings")
		}
		models, err := state.DiscoverModels(ctx.Context(), ctx.Param[uint64]("id"), draft)
		if err != nil {
			return err
		}
		ctx.Response().Header().Set("Cache-Control", "no-store")
		return ctx.JSON(map[string]any{"data": models, "meta": map[string]int{"total": len(models)}})
	}).Name("ai.provider.discover").Meta("labelKey", "ai.action.discover").Summary("Fetch a provider's models").Schema(route.TypedSchema[providerDiscoverInput, map[string]any]())

	return aula.Resource[model.Provider](kit, "ai.provider", "/ai/providers").
		Summary("AI provider").
		Label("Providers", "ai.providers").
		CRUD(func(builder *crud.Builder[model.Provider, *oro.ModelQuery[model.Provider]]) {
			builder.Format(func(ctx *crud.Context[model.Provider], fields *crud.Formatter[model.Provider]) {
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("protocol").To(&ctx.Model.Protocol)
				fields.Field("base_url").To(&ctx.Model.BaseURL)
				fields.Field("api_key").To(&ctx.Model.APIKeyCiphertext)
				fields.Field("enabled").To(&ctx.Model.Enabled)
			}).Before(func(ctx *crud.Context[model.Provider]) error {
				translate := state.Kit.Translator(ctx.Context)
				ctx.Model.Name = strings.TrimSpace(ctx.Model.Name)
				ctx.Model.Protocol = strings.ToLower(strings.TrimSpace(ctx.Model.Protocol))
				ctx.Model.BaseURL = strings.TrimSpace(ctx.Model.BaseURL)
				invalid := map[string]string{}
				if ctx.Model.Name == "" {
					invalid["name"] = translate("ai.error.providerName", "Enter a provider name")
				}
				found := false
				for _, protocol := range state.Models.Protocols() {
					if protocol.Name == ctx.Model.Protocol {
						found = true
					}
				}
				if !found {
					invalid["protocol"] = translate("ai.error.providerProtocol", "Choose a supported protocol.")
				}
				if ctx.Model.BaseURL != "" && !validBaseURL(ctx.Model.BaseURL) {
					invalid["base_url"] = translate("ai.error.providerBaseUrl", "Enter an http or https address")
				}
				if len(invalid) > 0 {
					return service.Invalid(invalid)
				}
				if ctx.Action == crud.EditAction {
					current, err := crudorostore.Database(ctx, state.Kit.DB()).Use[model.Provider]().SelectHidden("APIKeyCiphertext").Where("ID", ctx.Model.ID).First(ctx.Context.Context())
					if err != nil {
						return err
					}
					if current == nil {
						return ctx.Error(http.StatusNotFound, "provider not found")
					}
					newKeySupplied := ctx.IsDirty("APIKeyCiphertext") && ctx.Model.APIKeyCiphertext != ""
					if !newKeySupplied && current.APIKeyCiphertext != "" {
						oldOrigin := service.NormalizedProviderOrigin(current.Protocol, current.BaseURL)
						newOrigin := service.NormalizedProviderOrigin(ctx.Model.Protocol, ctx.Model.BaseURL)
						if newOrigin != oldOrigin {
							return service.Invalid(map[string]string{
								"api_key": translate("ai.error.providerKeyRequiredOnHostChange", "Enter an API key when changing the provider host"),
							})
						}
					}
					if !ctx.IsDirty("APIKeyCiphertext") || ctx.Model.APIKeyCiphertext == "" {
						ctx.Model.APIKeyCiphertext = current.APIKeyCiphertext
						return nil
					}
				}
				if !ctx.IsDirty("APIKeyCiphertext") {
					return nil
				}
				value, err := state.Secrets.Encrypt(ctx.Model.APIKeyCiphertext)
				if err != nil {
					return err
				}
				ctx.Model.APIKeyCiphertext = value
				return nil
			}, crud.CreateAction, crud.EditAction)
			// A provider goes with its models, unless an assistant still uses one.
			builder.Before(func(ctx *crud.Context[model.Provider]) error {
				return service.ProviderRemovable(ctx.Context.Context(), crudorostore.Database(ctx, state.Kit.DB()), ctx.Model.ID)
			}, crud.DeleteAction)
			builder.After(func(ctx *crud.Context[model.Provider]) error {
				return service.RemoveProviderModels(ctx.Context.Context(), crudorostore.Database(ctx, state.Kit.DB()), ctx.Model.ID)
			}, crud.DeleteAction)
			if list := builder.Route(crud.ListAction); list != nil {
				list.Summary("List AI providers")
			}
		}).Register()
}

func validBaseURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" && parsed.User == nil
}
