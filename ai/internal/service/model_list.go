package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

// MaxProviderModels bounds the models one provider form may hold.
const MaxProviderModels = 1000

// ModelItem is one row of a provider's model list as its form submits it.
// ID is zero for a row that is new.
type ModelItem struct {
	ID               uint64   `json:"id"`
	ModelName        string   `json:"model"`
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	ContextWindow    int      `json:"context_window"`
	MaxTokens        int      `json:"max_tokens"`
	Temperature      float32  `json:"temperature"`
	ReasoningEfforts []string `json:"reasoning_efforts"`
	InputModalities  []string `json:"input_modalities"`
	OutputModalities []string `json:"output_modalities"`
	Enabled          bool     `json:"enabled"`
}

// SaveModels makes a provider's models match the submitted list in one
// transaction: rows with an ID are updated, rows without one are added, and
// models left out are removed. A model an assistant uses cannot be left out
// or renamed to another identifier, and nothing is saved when any row is
// invalid. Errors name the row, as "models.<index>.<field>", in the
// language translate speaks.
func (state *Service) SaveModels(ctx context.Context, providerID uint64, items []ModelItem, translate func(key, fallback string) string) ([]ModelView, error) {
	if len(items) > MaxProviderModels {
		return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "models_size", Message: "a provider holds at most 1000 models"}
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
		current := make(map[uint64]*model.Model, len(existing))
		for _, item := range existing {
			current[item.ID] = item
		}
		usage, err := assistantUsage(ctx, tx)
		if err != nil {
			return err
		}
		invalid := map[string]string{}
		field := func(index int, name string) string { return fmt.Sprintf("models.%d.%s", index, name) }
		identifiers := map[string]bool{}
		kept := map[uint64]bool{}
		for index := range items {
			item := &items[index]
			item.ModelName, item.Name = strings.TrimSpace(item.ModelName), strings.TrimSpace(item.Name)
			if item.Name == "" {
				// The identifier is a good enough name until someone writes a better one.
				item.Name = item.ModelName
			}
			if runes := []rune(item.Name); len(runes) > 128 {
				item.Name = string(runes[:128])
			}
			switch {
			case item.ModelName == "" || len(item.ModelName) > 191:
				invalid[field(index, "model")] = translate("ai.error.modelIdentifier", "Enter the model identifier")
			case identifiers[item.ModelName]:
				invalid[field(index, "model")] = translate("ai.error.modelDuplicate", "This model is listed twice")
			}
			identifiers[item.ModelName] = true
			if item.Kind != "chat" && item.Kind != "embedding" {
				invalid[field(index, "kind")] = translate("ai.error.modelKind", "Choose chat or embedding")
			} else if err := state.modelKindAllowed(provider, item.Kind); err != nil {
				invalid[field(index, "kind")] = translate("ai.error.kind_unsupported", err.Error())
			}
			if item.ContextWindow < 0 {
				invalid[field(index, "context_window")] = translate("ai.error.modelContextWindow", "Context window cannot be negative")
			} else if item.ContextWindow == 0 {
				item.ContextWindow = DefaultContextWindow
			}
			if item.MaxTokens < 0 {
				invalid[field(index, "max_tokens")] = translate("ai.error.modelMaxTokens", "Max tokens cannot be negative")
			}
			if item.Temperature < 0 || item.Temperature > 2 {
				invalid[field(index, "temperature")] = translate("ai.error.modelTemperature", "Temperature must be between 0 and 2")
			}
			if efforts, ok := sanitizeEfforts(item.ReasoningEfforts); !ok {
				invalid[field(index, "reasoning_efforts")] = translate("ai.error.modelReasoningEfforts", "Reasoning effort tags are too long")
			} else {
				item.ReasoningEfforts = efforts
			}
			if item.InputModalities == nil {
				item.InputModalities = []string{"text"}
			} else if mods, ok := validateModalities(item.InputModalities, allowedInputModalities); !ok {
				invalid[field(index, "input_modalities")] = translate("ai.error.modelModalities", "Choose supported model modalities")
			} else {
				item.InputModalities = mods
			}
			if item.OutputModalities == nil {
				item.OutputModalities = defaultOutputModalities(item.Kind)
			} else if mods, ok := validateModalities(item.OutputModalities, allowedOutputModalities); !ok {
				invalid[field(index, "output_modalities")] = translate("ai.error.modelModalities", "Choose supported model modalities")
			} else {
				item.OutputModalities = mods
			}
			if item.ID == 0 {
				continue
			}
			stored := current[item.ID]
			if stored == nil {
				invalid[field(index, "model")] = translate("ai.error.modelGone", "Model no longer exists; reload the page")
				continue
			}
			kept[item.ID] = true
			// An assistant keeps pointing at the row, so its identifier must not
			// quietly become a different model.
			if usage[item.ID] > 0 && stored.ModelName != item.ModelName {
				invalid[field(index, "model")] = translate("ai.error.modelLocked", "In use by an assistant; identifier cannot change")
			}
		}
		if len(invalid) > 0 {
			return Invalid(invalid)
		}
		for _, stored := range existing {
			if kept[stored.ID] {
				continue
			}
			if usage[stored.ID] > 0 {
				return &Failure{Status: http.StatusConflict, Code: "model_in_use", Message: "an assistant uses " + stored.Name + "; choose another model for it first"}
			}
			if _, err := tx.Use[model.Model]().Where("ID", stored.ID).Delete(ctx); err != nil {
				return err
			}
		}
		for _, item := range items {
			effortsJSON := encodeStringList(item.ReasoningEfforts)
			inputJSON := encodeStringList(item.InputModalities)
			outputJSON := encodeStringList(item.OutputModalities)
			if item.ID == 0 {
				if _, err := tx.Use[model.Model]().Create(ctx, &model.Model{
					ProviderID: providerID, Name: item.Name, ModelName: item.ModelName, Kind: item.Kind,
					ContextWindow: item.ContextWindow, MaxTokens: item.MaxTokens, Temperature: item.Temperature,
					ReasoningEfforts: effortsJSON, InputModalities: inputJSON, OutputModalities: outputJSON,
					Enabled: item.Enabled,
				}); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Use[model.Model]().Where("ID", item.ID).Update(ctx, oro.Map{
				"Name": item.Name, "ModelName": item.ModelName, "Kind": item.Kind,
				"ContextWindow": item.ContextWindow, "MaxTokens": item.MaxTokens, "Temperature": item.Temperature,
				"ReasoningEfforts": effortsJSON, "InputModalities": inputJSON, "OutputModalities": outputJSON,
				"Enabled": item.Enabled,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	providers, err := state.Providers(ctx, false)
	if err != nil {
		return nil, err
	}
	for _, provider := range providers {
		if provider.ID == providerID {
			return provider.Models, nil
		}
	}
	return []ModelView{}, nil
}

// modelKindAllowed reports whether a provider's protocol offers a kind of
// model. Unlike ModelAllowed it does not ask the provider to be enabled: the
// models of a stopped provider can still be arranged.
func (state *Service) modelKindAllowed(provider *model.Provider, kind string) error {
	for _, protocol := range state.Models.Protocols() {
		if protocol.Name == provider.Protocol && (kind == "chat" && protocol.Chat || kind == "embedding" && protocol.Embedding) {
			return nil
		}
	}
	if kind == "embedding" {
		return &Failure{Status: http.StatusUnprocessableEntity, Code: "kind_unsupported", Message: "The selected protocol does not provide embeddings."}
	}
	return &Failure{Status: http.StatusUnprocessableEntity, Code: "kind_unsupported", Message: "The selected protocol does not provide chat models."}
}
