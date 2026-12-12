package event

import (
	"context"
	"errors"

	"github.com/duxweb/aula"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/ai/internal/service"
	runaai "github.com/duxweb/runa/ai"
	"github.com/duxweb/runa/ai/model/ark"
	"github.com/duxweb/runa/ai/model/claude"
	"github.com/duxweb/runa/ai/model/deepseek"
	"github.com/duxweb/runa/ai/model/gemini"
	"github.com/duxweb/runa/ai/model/ollama"
	"github.com/duxweb/runa/ai/model/openai"
	"github.com/duxweb/runa/ai/model/qwen"
	aisearch "github.com/duxweb/runa/ai/search"
	"github.com/duxweb/runa/event"
)

func Register(kit *aula.Kit, state *service.Service) error {
	kit.Events().OnSource(aiContract.ModelDrivers, func(_ context.Context, item *event.EventOf[*aiContract.Drivers]) error {
		for _, driver := range []runaai.ChatModelDriver{
			openai.Driver{},
			openai.ResponsesDriver{},
			claude.Driver{},
			gemini.Driver{},
			deepseek.Driver{},
			ark.Driver{},
			qwen.Driver{},
			ollama.Driver{},
		} {
			if err := item.Payload.Registry.RegisterDriver(driver); err != nil {
				return err
			}
		}
		for _, driver := range []runaai.EmbeddingDriver{
			openai.Driver{},
			openai.ResponsesDriver{},
			gemini.Driver{},
			ark.Driver{},
			qwen.Driver{},
			ollama.Driver{},
		} {
			if err := item.Payload.Registry.RegisterEmbeddingDriver(driver); err != nil {
				return err
			}
		}
		return nil
	}, event.ListenerName("ai.builtin.model.drivers"), event.Priority(100))
	kit.Events().OnSource(aiContract.SearchDrivers, func(_ context.Context, item *event.EventOf[*aiContract.SearchDriversPayload]) error {
		if item.Payload == nil || item.Payload.Registry == nil {
			return nil
		}
		for _, driver := range aisearch.BuiltinDrivers() {
			if err := item.Payload.Registry.Register(driver); err != nil {
				return err
			}
		}
		return nil
	}, event.ListenerName("ai.builtin.search.drivers"), event.Priority(100))
	if err := aula.Handle(kit, aiContract.EmbeddingModel, func(ctx context.Context, input aiContract.EmbeddingModelInput) (aiContract.EmbeddingModelInfo, error) {
		result := aiContract.EmbeddingModelInfo{ModelID: input.ModelID}
		embedder, err := state.EmbeddingModel(ctx, input.ModelID)
		if err != nil {
			return result, err
		}
		values, err := embedder.EmbedStrings(ctx, []string{"Embedding dimension probe"}, runaai.WithEmbeddingTask(runaai.EmbeddingTaskDocument))
		if err != nil {
			return result, err
		}
		if len(values) != 1 || len(values[0]) == 0 {
			return result, errors.New("embedding provider returned an empty dimension probe")
		}
		result.Dimensions = len(values[0])
		return result, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aiContract.Embed, func(ctx context.Context, input aiContract.EmbedInput) ([][]float64, error) {
		if len(input.Texts) == 0 || len(input.Texts) > 128 {
			return nil, errors.New("embedding requests require 1 to 128 texts")
		}
		total := 0
		for _, text := range input.Texts {
			total += len(text)
		}
		if total > 2<<20 {
			return nil, errors.New("embedding request exceeds 2 MiB")
		}
		embedder, err := state.EmbeddingModel(ctx, input.ModelID)
		if err != nil {
			return nil, err
		}
		return embedder.EmbedStrings(ctx, input.Texts, runaai.WithEmbeddingTask(runaai.EmbeddingTask(input.Task)))
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aiContract.ModelNames, func(ctx context.Context, input aiContract.ModelNamesInput) (map[string]string, error) {
		return state.ModelNames(ctx, input.IDs)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.SkillsListRequest, state.SkillSummaries); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.SkillsInstallRequest, state.SaveSkillPackage); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.SkillsImportURLRequest, state.ImportMarketSkill); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.MCPListRequest, state.MCPServerSummaries); err != nil {
		return err
	}
	return aula.Handle(kit, aula.MCPInstallRequest, state.UpsertMCPServer)
}
