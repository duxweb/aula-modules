package admin

import (
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

func registerAssistants(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}

	return aula.Resource[model.Assistant](kit, "ai.assistant", "/ai/assistants").
		Summary("AI assistant").
		Label("Assistants", "ai.assistants").
		Parent("ai.agents").
		Page("pages/assistants.json").
		CRUD(func(builder *crud.Builder[model.Assistant, *oro.ModelQuery[model.Assistant]]) {
			builder.Format(func(ctx *crud.Context[model.Assistant], fields *crud.Formatter[model.Assistant]) {
				fields.Field("name").To(&ctx.Model.Name)
				fields.Field("description").To(&ctx.Model.Description)
				fields.Field("instruction").To(&ctx.Model.Instruction)
				fields.Field("model_id").To(&ctx.Model.ModelID)
				fields.Field("fallback_model_id").To(&ctx.Model.FallbackModelID)
				fields.Field("approval_mode").To(&ctx.Model.ApprovalMode)
				fields.Field("max_iterations").To(&ctx.Model.MaxIterations)
				fields.Field("enabled").To(&ctx.Model.Enabled)
			}).Before(func(ctx *crud.Context[model.Assistant]) error {
				if ctx.Model.Name == "" || ctx.Model.Instruction == "" || (ctx.Model.ApprovalMode != "ask" && ctx.Model.ApprovalMode != "auto") {
					return errors.New("assistant name, instruction, and approval mode are required")
				}
				selected, err := state.Kit.DB().Use[model.Model]().Where("ID", ctx.Model.ModelID).First(ctx.Context.Context())
				if err != nil {
					return err
				}
				if selected == nil || !selected.Enabled || selected.Kind != "chat" {
					return errors.New("an enabled chat model is required")
				}
				if ctx.Model.FallbackModelID != 0 {
					fallback, err := state.Kit.DB().Use[model.Model]().Where("ID", ctx.Model.FallbackModelID).First(ctx.Context.Context())
					if err != nil {
						return err
					}
					if fallback == nil || !fallback.Enabled || fallback.Kind != "chat" {
						return errors.New("fallback model must be an enabled chat model")
					}
				}
				if ctx.Model.MaxIterations < 1 || ctx.Model.MaxIterations > 100 {
					return errors.New("maximum iterations must be between 1 and 100")
				}
				return nil
			}, crud.CreateAction, crud.EditAction)
			if list := builder.Route(crud.ListAction); list != nil {
				list.Summary("List AI assistants")
			}

		}).Register()
}
