package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

// MaxImportModels bounds one import request.
const MaxImportModels = 500

// ProviderView is a provider with its models, as the model management page shows it.
type ProviderView struct {
	ID        uint64      `json:"id"`
	Name      string      `json:"name"`
	Protocol  string      `json:"protocol"`
	BaseURL   string      `json:"base_url"`
	APIKey    string      `json:"api_key,omitempty"`
	Enabled   bool        `json:"enabled"`
	HasKey    bool        `json:"has_key"`
	CreatedAt time.Time   `json:"created_at"`
	Models    []ModelView `json:"models"`
}

// ModelView is a model with the number of assistants that use it.
type ModelView struct {
	ID               uint64   `json:"id"`
	ProviderID       uint64   `json:"provider_id"`
	Name             string   `json:"name"`
	ModelName        string   `json:"model"`
	Kind             string   `json:"kind"`
	ContextWindow    int      `json:"context_window"`
	MaxTokens        int      `json:"max_tokens"`
	Temperature      float32  `json:"temperature"`
	ReasoningEfforts []string `json:"reasoning_efforts"`
	InputModalities  []string `json:"input_modalities"`
	OutputModalities []string `json:"output_modalities"`
	Enabled          bool     `json:"enabled"`
	Assistants       int      `json:"assistants"`
}

// ImportItem is one remote model chosen for import.
type ImportItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// ImportResult reports which chosen models were added and which already existed.
type ImportResult struct {
	Created []model.Model `json:"created"`
	Skipped []string      `json:"skipped"`
}

// Providers returns every provider with its models, oldest first.
// When includeSecrets is true, stored API keys are decrypted for authorized editors.
func (state *Service) Providers(ctx context.Context, includeSecrets bool) ([]ProviderView, error) {
	db := state.Kit.DB()
	providers, err := db.Use[model.Provider]().SelectHidden("APIKeyCiphertext").OrderBy("ID").Get(ctx)
	if err != nil {
		return nil, err
	}
	models, err := db.Use[model.Model]().OrderBy("ID").Get(ctx)
	if err != nil {
		return nil, err
	}
	usage, err := assistantUsage(ctx, db)
	if err != nil {
		return nil, err
	}
	result := make([]ProviderView, 0, len(providers))
	index := make(map[uint64]int, len(providers))
	for _, provider := range providers {
		index[provider.ID] = len(result)
		var apiKey string
		if includeSecrets && provider.APIKeyCiphertext != "" {
			if decrypted, err := state.Secrets.Decrypt(provider.APIKeyCiphertext); err == nil {
				apiKey = decrypted
			}
		}
		result = append(result, ProviderView{
			ID: provider.ID, Name: provider.Name, Protocol: provider.Protocol, BaseURL: provider.BaseURL, APIKey: apiKey,
			Enabled: provider.Enabled, HasKey: provider.APIKeyCiphertext != "", CreatedAt: provider.CreatedAt, Models: []ModelView{},
		})
	}
	for _, item := range models {
		position, ok := index[item.ProviderID]
		if !ok {
			continue
		}
		contextWindow := item.ContextWindow
		if contextWindow <= 0 {
			contextWindow = DefaultContextWindow
		}
		efforts := decodeStringList(item.ReasoningEfforts)
		if efforts == nil {
			efforts = []string{}
		}
		inputMods := decodeStringList(item.InputModalities)
		if inputMods == nil {
			inputMods = []string{"text"}
		}
		outputMods := decodeStringList(item.OutputModalities)
		if outputMods == nil {
			outputMods = defaultOutputModalities(item.Kind)
		}
		result[position].Models = append(result[position].Models, ModelView{
			ID: item.ID, ProviderID: item.ProviderID, Name: item.Name, ModelName: item.ModelName, Kind: item.Kind,
			ContextWindow: contextWindow, MaxTokens: item.MaxTokens, Temperature: item.Temperature,
			ReasoningEfforts: efforts, InputModalities: inputMods, OutputModalities: outputMods,
			Enabled: item.Enabled, Assistants: usage[item.ID],
		})
	}
	return result, nil
}

// assistantUsage counts, per model, the assistants that reference it in
// ai_assistant_models (or legacy ModelID/FallbackModelID).
func assistantUsage(ctx context.Context, db *oro.DB) (map[uint64]int, error) {
	assistants, err := db.Use[model.Assistant]().Get(ctx)
	if err != nil {
		return nil, err
	}
	routes, err := db.Use[model.AssistantModel]().Get(ctx)
	if err != nil {
		return nil, err
	}
	byAssistant := map[uint64]map[uint64]bool{}
	for _, route := range routes {
		if route.ModelID == 0 {
			continue
		}
		if byAssistant[route.AssistantID] == nil {
			byAssistant[route.AssistantID] = map[uint64]bool{}
		}
		byAssistant[route.AssistantID][route.ModelID] = true
	}
	usage := map[uint64]int{}
	for _, assistant := range assistants {
		seen := byAssistant[assistant.ID]
		if len(seen) == 0 {
			seen = map[uint64]bool{}
			if assistant.ModelID != 0 {
				seen[assistant.ModelID] = true
			}
		}
		for modelID := range seen {
			usage[modelID]++
		}
	}
	return usage, nil
}

// ModelRemovable refuses to remove a model an assistant still uses.
func ModelRemovable(ctx context.Context, db *oro.DB, id uint64) error {
	usage, err := assistantUsage(ctx, db)
	if err != nil {
		return err
	}
	if usage[id] > 0 {
		return &Failure{Status: http.StatusConflict, Code: "model_in_use", Message: "an assistant uses this model; choose another model for it first"}
	}
	return nil
}

// ProviderRemovable refuses to remove a provider while an assistant uses one of its models.
func ProviderRemovable(ctx context.Context, db *oro.DB, id uint64) error {
	models, err := db.Use[model.Model]().Where("ProviderID", id).Get(ctx)
	if err != nil {
		return err
	}
	usage, err := assistantUsage(ctx, db)
	if err != nil {
		return err
	}
	for _, item := range models {
		if usage[item.ID] > 0 {
			return &Failure{Status: http.StatusConflict, Code: "provider_in_use", Message: "an assistant uses a model of this provider; choose another model for it first"}
		}
	}
	return nil
}

// RemoveProviderModels deletes the models of a removed provider.
func RemoveProviderModels(ctx context.Context, db *oro.DB, id uint64) error {
	_, err := db.Use[model.Model]().Where("ProviderID", id).Delete(ctx)
	return err
}

// ModelAllowed applies the rules shared by creating, editing and importing a
// model: an enabled provider whose protocol offers the model's kind.
func (state *Service) ModelAllowed(provider *model.Provider, kind string) error {
	if provider == nil || !provider.Enabled {
		return &Failure{Status: http.StatusUnprocessableEntity, Code: "provider_disabled", Message: "an enabled provider is required"}
	}
	for _, protocol := range state.Models.Protocols() {
		if protocol.Name == provider.Protocol && (kind == "chat" && protocol.Chat || kind == "embedding" && protocol.Embedding) {
			return nil
		}
	}
	if kind == "embedding" {
		return &Failure{Status: http.StatusUnprocessableEntity, Code: "kind_unsupported", Message: "the selected protocol does not provide embeddings"}
	}
	return &Failure{Status: http.StatusUnprocessableEntity, Code: "kind_unsupported", Message: "the selected protocol does not provide chat models"}
}

// ImportModels adds the chosen remote models to a provider. A model the
// provider already has is skipped, so repeating an import is harmless.
func (state *Service) ImportModels(ctx context.Context, providerID uint64, items []ImportItem) (ImportResult, error) {
	result := ImportResult{Created: []model.Model{}, Skipped: []string{}}
	if len(items) == 0 || len(items) > MaxImportModels {
		return result, &Failure{Status: http.StatusUnprocessableEntity, Code: "import_size", Message: "choose between 1 and 500 models"}
	}
	err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		provider, err := tx.Use[model.Provider]().Where("ID", providerID).First(ctx)
		if err != nil {
			return err
		}
		if provider == nil {
			return &Failure{Status: http.StatusNotFound, Code: "provider_not_found", Message: "provider not found"}
		}
		existing, err := tx.Use[model.Model]().Where("ProviderID", providerID).Get(ctx)
		if err != nil {
			return err
		}
		known := make(map[string]bool, len(existing))
		for _, item := range existing {
			known[item.ModelName] = true
		}
		for _, item := range items {
			id := strings.TrimSpace(item.ID)
			if id == "" || len(id) > 191 {
				return &Failure{Status: http.StatusUnprocessableEntity, Code: "import_invalid", Message: "a model identifier is required"}
			}
			if known[id] {
				result.Skipped = append(result.Skipped, id)
				continue
			}
			known[id] = true
			kind := item.Kind
			if kind == "" {
				kind = GuessModelKind(id)
			}
			if kind != "chat" && kind != "embedding" {
				return &Failure{Status: http.StatusUnprocessableEntity, Code: "import_invalid", Message: "model kind must be chat or embedding"}
			}
			if err := state.ModelAllowed(provider, kind); err != nil {
				return err
			}
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = id
			}
			if runes := []rune(name); len(runes) > 128 {
				name = string(runes[:128])
			}
			defaults := state.LookupCatalog(ctx, provider.Protocol, id, kind)
			created, err := tx.Use[model.Model]().Create(ctx, &model.Model{
				ProviderID: providerID, Name: name, ModelName: id, Kind: kind,
				ContextWindow: defaults.ContextWindow, MaxTokens: defaults.MaxOutput,
				ReasoningEfforts: encodeStringList(defaults.ReasoningEfforts),
				InputModalities:  encodeStringList(defaults.InputModalities),
				OutputModalities: encodeStringList(defaults.OutputModalities),
				Enabled:          true,
			})
			if err != nil {
				return err
			}
			result.Created = append(result.Created, *created)
		}
		return nil
	})
	if err != nil {
		return ImportResult{Created: []model.Model{}, Skipped: []string{}}, err
	}
	return result, nil
}
