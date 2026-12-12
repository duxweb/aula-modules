package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/components/embedding"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	runaai "github.com/duxweb/runa/ai"
)

func (state *Service) Assistant(ctx context.Context, id uint64) (*model.Assistant, error) {
	query := state.Kit.DB().Use[model.Assistant]().Where("Enabled", true)
	if id != 0 {
		query = query.Where("ID", id)
	}
	value, err := query.First(ctx)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, &InputError{Status: http.StatusNotFound, Code: "no_assistant", Message: "No enabled agent is configured"}
	}
	return value, nil
}

func (state *Service) ChatModel(ctx context.Context, id uint64) (einomodel.ToolCallingChatModel, *model.Model, *model.Provider, error) {
	selected, err := state.Kit.DB().Use[model.Model]().Where("ID", id).First(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if selected == nil || !selected.Enabled || selected.Kind != "chat" {
		return nil, nil, nil, &InputError{Status: http.StatusConflict, Code: "no_model", Message: "The agent's chat model is missing or disabled"}
	}
	provider, err := state.Kit.DB().Use[model.Provider]().SelectHidden("APIKeyCiphertext").Where("ID", selected.ProviderID).First(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if provider == nil || !provider.Enabled {
		return nil, nil, nil, &InputError{Status: http.StatusConflict, Code: "provider_disabled", Message: "The model provider is disabled"}
	}
	chatModel, err := state.newChatModel(ctx, selected, provider)
	return chatModel, selected, provider, err
}

func (state *Service) newChatModel(ctx context.Context, selected *model.Model, provider *model.Provider) (einomodel.ToolCallingChatModel, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(provider.APIKeyCiphertext)
	config := runaai.ModelConfig{Protocol: provider.Protocol, Model: selected.ModelName, APIKey: apiKey, BaseURL: provider.BaseURL}
	if selected.MaxTokens > 0 {
		config.MaxTokens = &selected.MaxTokens
	}
	temperature := selected.Temperature
	config.Temperature = &temperature
	return state.Models.NewChatModel(ctx, config)
}

func (state *Service) EmbeddingModel(ctx context.Context, id uint64) (embedding.Embedder, error) {
	selected, err := state.Kit.DB().Use[model.Model]().Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if selected == nil || !selected.Enabled || selected.Kind != "embedding" {
		return nil, errors.New("an enabled embedding model is required")
	}
	provider, err := state.Kit.DB().Use[model.Provider]().SelectHidden("APIKeyCiphertext").Where("ID", selected.ProviderID).First(ctx)
	if err != nil {
		return nil, err
	}
	if provider == nil || !provider.Enabled {
		return nil, errors.New("the model provider is disabled")
	}
	apiKey := strings.TrimSpace(provider.APIKeyCiphertext)
	return state.Models.NewEmbedder(ctx, runaai.ModelConfig{Protocol: provider.Protocol, Model: selected.ModelName, APIKey: apiKey, BaseURL: provider.BaseURL})
}

func (state *Service) WriteAudit(ctx context.Context, value model.ToolAudit) error {
	_, err := state.Kit.DB().Use[model.ToolAudit]().Create(ctx, &value)
	return err
}

func randomID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func title(message string) string {
	message = strings.Join(strings.Fields(message), " ")
	runes := []rune(message)
	if len(runes) > 64 {
		return string(runes[:64])
	}
	return message
}

func (state *Service) ModelNames(ctx context.Context, ids []uint64) (map[string]string, error) {
	query := state.Kit.DB().Use[model.Model]().Select("ID", "Name")
	if len(ids) > 0 {
		raw := make([]any, len(ids))
		for i, id := range ids {
			raw[i] = id
		}
		query = query.Where(oro.Field("ID").In(raw...))
	}
	rows, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.Name != "" {
			names[strconv.FormatUint(row.ID, 10)] = row.Name
		}
	}
	return names, nil
}
