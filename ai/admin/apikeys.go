package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/route"
)

type apiKeyPayload struct {
	Name                 string     `json:"name" required:"true" desc:"API key display name"`
	AssistantIDs         []uint64   `json:"assistant_ids" desc:"Authorized assistant IDs"`
	Scopes               []string   `json:"scopes" required:"true" desc:"Allowed scopes: openai, chat, embeddings"`
	AllowAdminAssistants *bool      `json:"allow_admin_assistants" desc:"Allow calling admin-type assistants"`
	RPMLimit             int        `json:"rpm_limit" desc:"Requests per minute limit (0 for unlimited)"`
	DailyTokenLimit      int64      `json:"daily_token_limit" desc:"Daily token limit (0 for unlimited)"`
	TotalTokenLimit      int64      `json:"total_token_limit" desc:"Total lifetime token limit (0 for unlimited)"`
	ExpiresAt            *time.Time `json:"expires_at" desc:"Optional RFC3339 expiration timestamp"`
	Enabled              *bool      `json:"enabled" desc:"Whether the API key is enabled"`
}

type apiKeyIDInput struct {
	ID uint64 `param:"id" desc:"API key ID"`
}

type apiKeyUpdateInput struct {
	ID uint64 `param:"id" desc:"API key ID"`
	apiKeyPayload
}

type apiKeyView struct {
	ID                   uint64     `json:"id"`
	Name                 string     `json:"name"`
	KeyPrefix            string     `json:"key_prefix"`
	Key                  string     `json:"key,omitempty"`
	AssistantIDs         []uint64   `json:"assistant_ids"`
	Scopes               []string   `json:"scopes"`
	AllowAdminAssistants bool       `json:"allow_admin_assistants"`
	RPMLimit             int        `json:"rpm_limit"`
	DailyTokenLimit      int64      `json:"daily_token_limit"`
	TotalTokenLimit      int64      `json:"total_token_limit"`
	UsedTokens           int64      `json:"used_tokens"`
	LastUsedAt           *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt            *time.Time `json:"expires_at,omitempty"`
	Enabled              bool       `json:"enabled"`
	CreatedAt            time.Time  `json:"created_at"`
}

func (state *controller) apiKeyToView(row *model.APIKey, reveal bool) apiKeyView {
	var aids []uint64
	if row.AssistantIDs != "" {
		_ = json.Unmarshal([]byte(row.AssistantIDs), &aids)
	}
	if aids == nil {
		aids = []uint64{}
	}
	var scopes []string
	if row.Scopes != "" {
		_ = json.Unmarshal([]byte(row.Scopes), &scopes)
	}
	if scopes == nil {
		scopes = []string{}
	}
	view := apiKeyView{
		ID:                   row.ID,
		Name:                 row.Name,
		KeyPrefix:            row.KeyPrefix,
		AssistantIDs:         aids,
		Scopes:               scopes,
		AllowAdminAssistants: row.AllowAdminAssistants,
		RPMLimit:             row.RPMLimit,
		DailyTokenLimit:      row.DailyTokenLimit,
		TotalTokenLimit:      row.TotalTokenLimit,
		UsedTokens:           row.UsedTokens,
		LastUsedAt:           row.LastUsedAt,
		ExpiresAt:            row.ExpiresAt,
		Enabled:              row.Enabled,
		CreatedAt:            row.CreatedAt,
	}
	if reveal && row.KeyCiphertext != "" {
		view.Key = state.DecryptAPIKey(row.KeyCiphertext)
	}
	return view
}

func registerAPIKeys(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := kit.Permissions().Resource("ai.api-key", "API keys", "ai.apiKeys"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "ai.api-key.list",
		Path:     "/ai/api-keys",
		Module:   "pages/api-keys.js",
		Title:    "API keys",
		TitleKey: "ai.apiKeys",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("ai.api-key.list").Icon("key-01").Parent("ai.ops").Sort(30)); err != nil {
		return err
	}

	res := kit.Admin().Resource("/ai/api-keys").Name("ai.api-key")
	aula.TypedList(res, func(ctx *route.Context, _ *struct{}) (*map[string]any, error) {
		reveal := aula.Allowed(kit, ctx, "ai.api-key.edit")
		rows, err := state.Kit.DB().Use[model.APIKey]().SelectHidden("KeyCiphertext").OrderByDesc("ID").Get(ctx.Context())
		if err != nil {
			return nil, err
		}
		out := make([]apiKeyView, 0, len(rows))
		for _, row := range rows {
			out = append(out, state.apiKeyToView(row, reveal))
		}
		resp := map[string]any{"data": out, "meta": map[string]int{"total": len(out)}}
		return &resp, nil
	}).Summary("List external AI API keys")

	aula.TypedPost(res, "create", "", func(ctx *route.Context, input *apiKeyPayload) (*map[string]any, error) {
		view, err := state.saveAPIKey(ctx, 0, *input)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": view}
		return &resp, nil
	}).Status(http.StatusCreated).Summary("Create an external AI API key")

	aula.TypedPut(res, "edit", "/{id}", func(ctx *route.Context, input *apiKeyUpdateInput) (*map[string]any, error) {
		view, err := state.saveAPIKey(ctx, input.ID, input.apiKeyPayload)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": view}
		return &resp, nil
	}).Summary("Update an external AI API key")

	aula.TypedDelete(res, "delete", "/{id}", func(ctx *route.Context, in *apiKeyIDInput) (*map[string]any, error) {
		deleted, err := state.Kit.DB().Use[model.APIKey]().Where("ID", in.ID).Delete(ctx.Context())
		if err != nil {
			return nil, err
		}
		if deleted == 0 {
			return nil, ctx.Error(http.StatusNotFound, "API key not found")
		}
		resp := map[string]any{"deleted": true}
		return &resp, nil
	}).Summary("Delete an external AI API key")

	return nil
}

var allowedAPIKeyScopes = map[string]bool{
	"openai":     true,
	"chat":       true,
	"embeddings": true,
}

func (state *controller) saveAPIKey(ctx *route.Context, id uint64, input apiKeyPayload) (apiKeyView, error) {
	callCtx := ctx.Context()
	translate := state.Kit.Translator(ctx)
	var existing *model.APIKey
	if id != 0 {
		var err error
		existing, err = state.Kit.DB().Use[model.APIKey]().SelectHidden("KeyCiphertext").Where("ID", id).First(callCtx)
		if err != nil {
			return apiKeyView{}, err
		}
		if existing == nil {
			return apiKeyView{}, &service.Failure{Status: http.StatusNotFound, Code: "api_key_not_found", Message: "API key not found"}
		}
		if input.Name == "" && len(input.Scopes) == 0 && input.Enabled != nil {
			if _, err := state.Kit.DB().Use[model.APIKey]().Where("ID", id).Update(callCtx, oro.Map{"Enabled": *input.Enabled}); err != nil {
				return apiKeyView{}, err
			}
			existing.Enabled = *input.Enabled
			return state.apiKeyToView(existing, aula.Allowed(state.Kit, ctx, "ai.api-key.edit")), nil
		}
	}

	invalid := map[string]string{}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		invalid["name"] = translate("ai.error.apiKeyName", "Enter a key name")
	}
	scopes := make([]string, 0, len(input.Scopes))
	seenScope := map[string]bool{}
	for _, s := range input.Scopes {
		s = strings.TrimSpace(s)
		if s == "" || seenScope[s] {
			continue
		}
		if !allowedAPIKeyScopes[s] {
			invalid["scopes"] = translate("ai.error.apiKeyScopes", "Choose valid protocol scopes")
			break
		}
		seenScope[s] = true
		scopes = append(scopes, s)
	}
	if len(scopes) == 0 {
		scopes = []string{"openai", "chat"}
	}
	if input.RPMLimit < 0 || input.DailyTokenLimit < 0 || input.TotalTokenLimit < 0 {
		invalid["rpm_limit"] = translate("ai.error.apiKeyLimit", "Limits cannot be negative")
	}
	if input.ExpiresAt != nil && !input.ExpiresAt.After(time.Now().UTC()) {
		invalid["expires_at"] = translate("ai.error.apiKeyExpiry", "Expiry must be in the future")
	}
	if len(invalid) > 0 {
		return apiKeyView{}, service.Invalid(invalid)
	}

	allowAdmin := false
	if input.AllowAdminAssistants != nil {
		allowAdmin = *input.AllowAdminAssistants
	} else if existing != nil {
		allowAdmin = existing.AllowAdminAssistants
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}
	rpm := input.RPMLimit
	if existing == nil && rpm == 0 {
		rpm = state.DefaultRPMLimit(callCtx)
	}
	aidsJSON, _ := json.Marshal(input.AssistantIDs)
	scopesJSON, _ := json.Marshal(scopes)

	if existing == nil {
		plain, prefix, hash, cipher, err := state.GenerateAPIKey()
		if err != nil {
			return apiKeyView{}, err
		}
		created, err := state.Kit.DB().Use[model.APIKey]().Create(callCtx, &model.APIKey{
			Name:                 name,
			KeyPrefix:            prefix,
			KeyHash:              hash,
			KeyCiphertext:        cipher,
			AssistantIDs:         string(aidsJSON),
			Scopes:               string(scopesJSON),
			AllowAdminAssistants: allowAdmin,
			RPMLimit:             rpm,
			DailyTokenLimit:      input.DailyTokenLimit,
			TotalTokenLimit:      input.TotalTokenLimit,
			ExpiresAt:            input.ExpiresAt,
			Enabled:              enabled,
		})
		if err != nil {
			return apiKeyView{}, err
		}
		view := state.apiKeyToView(created, false)
		view.Key = plain
		return view, nil
	}

	if _, err := state.Kit.DB().Use[model.APIKey]().Where("ID", id).Update(callCtx, oro.Map{
		"Name":                 name,
		"AssistantIDs":         string(aidsJSON),
		"Scopes":               string(scopesJSON),
		"AllowAdminAssistants": allowAdmin,
		"RPMLimit":             rpm,
		"DailyTokenLimit":      input.DailyTokenLimit,
		"TotalTokenLimit":      input.TotalTokenLimit,
		"ExpiresAt":            input.ExpiresAt,
		"Enabled":              enabled,
	}); err != nil {
		return apiKeyView{}, err
	}
	reloaded, err := state.Kit.DB().Use[model.APIKey]().SelectHidden("KeyCiphertext").Where("ID", id).First(callCtx)
	if err != nil {
		return apiKeyView{}, err
	}
	return state.apiKeyToView(reloaded, aula.Allowed(state.Kit, ctx, "ai.api-key.edit")), nil
}
