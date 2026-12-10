package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
)

const (
	defaultDiscoveryTimeout  = 15 * time.Second
	defaultDiscoveryMaxBytes = 4 << 20
)

// DiscoveryOptions bounds one remote model listing. Zero values use the defaults.
type DiscoveryOptions struct {
	Timeout  time.Duration
	MaxBytes int64
}

// Failure is a refused request with a stable code the admin translates.
// It carries its own HTTP status so services stay free of the route layer.
type Failure = aula.HTTPError

// Invalid reports invalid form input against its fields.
func Invalid(fields map[string]string) *Failure {
	failure := &Failure{Status: http.StatusUnprocessableEntity, Code: "validation_error", Message: "the form has invalid fields", Fields: fields}
	for _, name := range sortedKeys(fields) {
		failure.Message = fields[name]
		break
	}
	return failure
}

func sortedKeys(values map[string]string) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// RemoteModel is one model a provider offers, enriched with models.dev defaults.
type RemoteModel struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	ContextWindow    int      `json:"context_window"`
	MaxTokens        int      `json:"max_tokens"`
	ReasoningEfforts []string `json:"reasoning_efforts"`
	InputModalities  []string `json:"input_modalities"`
	OutputModalities []string `json:"output_modalities"`
	Added            bool     `json:"added"`
}

// ProtocolInfo describes a registered protocol to the provider form.
type ProtocolInfo struct {
	Name      string `json:"name"`
	Chat      bool   `json:"chat"`
	Embedding bool   `json:"embedding"`
	BaseURL   string `json:"base_url"`
	Discover  bool   `json:"discover"`
}

// modelListing is how one protocol lists its models.
type modelListing struct {
	baseURL string
	request func(base *url.URL, apiKey string) (*http.Request, error)
	parse   func(body []byte) ([]RemoteModel, error)
}

var modelListings = map[string]modelListing{
	"openai": {
		baseURL: "https://api.openai.com/v1",
		request: bearerModelsRequest,
		parse:   parseModelList,
	},
	"openai-responses": {
		baseURL: "https://api.openai.com/v1",
		request: bearerModelsRequest,
		parse:   parseModelList,
	},
	"anthropic": {
		baseURL: "https://api.anthropic.com",
		request: func(base *url.URL, apiKey string) (*http.Request, error) {
			// The chat driver appends /v1 itself, so a base ending in /v1 is tolerated here.
			target := *base
			target.Path = strings.TrimSuffix(strings.TrimRight(target.Path, "/"), "/v1")
			endpoint := target.JoinPath("v1", "models")
			endpoint.RawQuery = "limit=1000"
			request, err := http.NewRequest(http.MethodGet, endpoint.String(), nil)
			if err == nil {
				request.Header.Set("anthropic-version", "2023-06-01")
				if apiKey != "" {
					request.Header.Set("x-api-key", apiKey)
				}
			}
			return request, err
		},
		parse: parseModelList,
	},
	"gemini": {
		baseURL: "https://generativelanguage.googleapis.com",
		request: func(base *url.URL, apiKey string) (*http.Request, error) {
			target := *base
			target.Path = strings.TrimSuffix(strings.TrimRight(target.Path, "/"), "/v1beta")
			endpoint := target.JoinPath("v1beta", "models")
			endpoint.RawQuery = "pageSize=1000"
			request, err := http.NewRequest(http.MethodGet, endpoint.String(), nil)
			if err == nil && apiKey != "" {
				request.Header.Set("x-goog-api-key", apiKey)
			}
			return request, err
		},
		parse: parseModelList,
	},
	"deepseek": {
		baseURL: "https://api.deepseek.com",
		request: bearerModelsRequest,
		parse:   parseModelList,
	},
	"ark": {
		baseURL: "https://ark.cn-beijing.volces.com/api/v3",
		request: bearerModelsRequest,
		parse:   parseModelList,
	},
	"qwen": {
		baseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		request: bearerModelsRequest,
		parse:   parseModelList,
	},
	"ollama": {
		baseURL: "http://127.0.0.1:11434",
		request: func(base *url.URL, _ string) (*http.Request, error) {
			target := *base
			target.Path = strings.TrimSuffix(strings.TrimRight(target.Path, "/"), "/api/tags")
			return http.NewRequest(http.MethodGet, target.JoinPath("api", "tags").String(), nil)
		},
		parse: parseModelList,
	},
}

func bearerModelsRequest(base *url.URL, apiKey string) (*http.Request, error) {
	request, err := http.NewRequest(http.MethodGet, base.JoinPath("models").String(), nil)
	if err == nil && apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+apiKey)
	}
	return request, err
}

// ProtocolInfos lists the registered protocols with their default base URL
// and whether their models can be fetched.
func (state *Service) ProtocolInfos() []ProtocolInfo {
	protocols := state.Models.Protocols()
	result := make([]ProtocolInfo, 0, len(protocols))
	for _, protocol := range protocols {
		listing, ok := modelListings[protocol.Name]
		result = append(result, ProtocolInfo{Name: protocol.Name, Chat: protocol.Chat, Embedding: protocol.Embedding, BaseURL: listing.baseURL, Discover: ok})
	}
	return result
}

// GuessModelKind reads the kind from a model identifier.
func GuessModelKind(id string) string {
	if strings.Contains(strings.ToLower(id), "embed") {
		return "embedding"
	}
	return "chat"
}

// DiscoveryDraft is the provider form as it stands, unsaved. A nil field, or
// an empty API key, keeps the stored value.
type DiscoveryDraft struct {
	Protocol *string `json:"protocol"`
	BaseURL  *string `json:"base_url"`
	APIKey   string  `json:"api_key"`
}

// DiscoverModels asks a provider which models it offers, using its stored
// settings with any unsaved draft laid over them, so the form can fetch before
// it is saved. Neither the credential nor the remote answer's text is returned.
// NormalizedProviderOrigin returns lowercase scheme://host for a provider URL
// or its protocol default, used to detect host changes cleanly.
func NormalizedProviderOrigin(protocol, raw string) string {
	address := strings.TrimSpace(raw)
	if address == "" {
		if listing, ok := modelListings[protocol]; ok {
			address = listing.baseURL
		}
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host)
}

// DiscoverDraftModels lists models for an unsaved provider draft without reading from the database.
func (state *Service) DiscoverDraftModels(ctx context.Context, draft DiscoveryDraft) ([]RemoteModel, error) {
	protocol := ""
	if draft.Protocol != nil {
		protocol = strings.ToLower(strings.TrimSpace(*draft.Protocol))
	}
	baseURL := ""
	if draft.BaseURL != nil {
		baseURL = *draft.BaseURL
	}
	return state.discoverRemote(ctx, protocol, baseURL, strings.TrimSpace(draft.APIKey))
}

func (state *Service) DiscoverModels(ctx context.Context, providerID uint64, draft DiscoveryDraft) ([]RemoteModel, error) {
	provider, err := state.Kit.DB().Use[model.Provider]().SelectHidden("APIKeyCiphertext").Where("ID", providerID).First(ctx)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, &Failure{Status: http.StatusNotFound, Code: "provider_not_found", Message: "provider not found"}
	}
	storedOrigin := NormalizedProviderOrigin(provider.Protocol, provider.BaseURL)
	if draft.Protocol != nil {
		provider.Protocol = strings.ToLower(strings.TrimSpace(*draft.Protocol))
	}
	if draft.BaseURL != nil {
		provider.BaseURL = *draft.BaseURL
	}
	listing, ok := modelListings[provider.Protocol]
	if !ok {
		return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "discovery_unsupported", Message: "this protocol cannot list models; add the model manually"}
	}
	address := strings.TrimSpace(provider.BaseURL)
	if address == "" {
		address = listing.baseURL
	}
	base, err := url.Parse(address)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil {
		return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "discovery_invalid_url", Message: "the provider base URL must be an http or https address"}
	}
	apiKey := strings.TrimSpace(draft.APIKey)
	if apiKey == "" {
		effectiveOrigin := strings.ToLower(base.Scheme) + "://" + strings.ToLower(base.Host)
		if provider.APIKeyCiphertext != "" && effectiveOrigin != storedOrigin {
			return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "discovery_key_required", Message: "enter an API key when changing the provider host"}
		}
		apiKey = strings.TrimSpace(provider.APIKeyCiphertext)
	}
	remote, err := state.discoverRemote(ctx, provider.Protocol, provider.BaseURL, apiKey)
	if err != nil {
		return nil, err
	}
	existing, err := state.Kit.DB().Use[model.Model]().Where("ProviderID", provider.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	added := make(map[string]bool, len(existing))
	for _, item := range existing {
		added[item.ModelName] = true
	}
	for index := range remote {
		remote[index].Added = added[remote[index].ID]
	}
	return remote, nil
}

func (state *Service) discoverRemote(ctx context.Context, protocol, rawBaseURL, apiKey string) ([]RemoteModel, error) {
	listing, ok := modelListings[protocol]
	if !ok {
		return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "discovery_unsupported", Message: "this protocol cannot list models; add the model manually"}
	}
	address := strings.TrimSpace(rawBaseURL)
	if address == "" {
		address = listing.baseURL
	}
	base, err := url.Parse(address)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" || base.User != nil {
		return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "discovery_invalid_url", Message: "the provider base URL must be an http or https address"}
	}
	if state.HTTPTransport == nil {
		if _, err := aula.ValidatePublicURL(address); err != nil {
			return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "discovery_invalid_url", Message: "the provider base URL must be a public http or https address"}
		}
	}
	base.RawQuery, base.Fragment = "", ""
	request, err := listing.request(base, apiKey)
	if err != nil {
		return nil, &Failure{Status: http.StatusUnprocessableEntity, Code: "discovery_invalid_url", Message: "the provider base URL must be an http or https address"}
	}
	request.Header.Set("Accept", "application/json")
	body, err := state.fetchModelList(ctx, request)
	if err != nil {
		return nil, err
	}
	remote, err := listing.parse(body)
	if err != nil {
		return nil, &Failure{Status: http.StatusBadGateway, Code: "discovery_invalid_response", Message: "the provider returned an unreadable model list"}
	}
	for index := range remote {
		defaults := state.LookupCatalog(ctx, protocol, remote[index].ID, remote[index].Kind)
		if remote[index].Name == "" || remote[index].Name == remote[index].ID {
			if defaults.Name != "" {
				remote[index].Name = defaults.Name
			}
		}
		if remote[index].ContextWindow <= 0 {
			remote[index].ContextWindow = defaults.ContextWindow
		}
		if remote[index].MaxTokens <= 0 {
			remote[index].MaxTokens = defaults.MaxOutput
		}
		if len(remote[index].ReasoningEfforts) == 0 {
			remote[index].ReasoningEfforts = defaults.ReasoningEfforts
		}
		remote[index].InputModalities = defaults.InputModalities
		remote[index].OutputModalities = defaults.OutputModalities
	}
	sort.SliceStable(remote, func(i, j int) bool { return remote[i].ID < remote[j].ID })
	return remote, nil
}

func (state *Service) fetchModelList(ctx context.Context, request *http.Request) ([]byte, error) {
	timeout, limit := state.Discovery.Timeout, state.Discovery.MaxBytes
	if timeout <= 0 {
		timeout = defaultDiscoveryTimeout
	}
	if limit <= 0 {
		limit = defaultDiscoveryMaxBytes
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// A redirect would carry the credential headers to another address.
	transport := state.HTTPTransport
	if transport == nil {
		transport = aula.SafeHTTPTransport()
	}
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request.WithContext(ctx))
	if err != nil {
		return nil, discoveryTransportFailure(ctx, err)
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return nil, &Failure{Status: http.StatusBadGateway, Code: "discovery_unauthorized", Message: "the provider rejected the API key"}
	case response.StatusCode < 200 || response.StatusCode > 299:
		return nil, &Failure{Status: http.StatusBadGateway, Code: "discovery_failed", Message: "the provider answered with HTTP " + http.StatusText(response.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, discoveryTransportFailure(ctx, err)
	}
	if int64(len(body)) > limit {
		return nil, &Failure{Status: http.StatusBadGateway, Code: "discovery_too_large", Message: "the provider's model list is too large"}
	}
	return body, nil
}

// The transport error names the address but is still withheld: the client
// gets a code it can translate.
func discoveryTransportFailure(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Failure{Status: http.StatusGatewayTimeout, Code: "discovery_timeout", Message: "the provider did not answer in time"}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return &Failure{Status: http.StatusBadGateway, Code: "discovery_unreachable", Message: "the provider could not be reached"}
}

// parseModelList reads the listing shapes in use: OpenAI and Anthropic
// {"data":[{"id"}]}, Gemini and Ollama {"models":[{"name"}]}, or a bare array.
func parseModelList(body []byte) ([]RemoteModel, error) {
	type reasoningOpt struct {
		Type   string   `json:"type"`
		Values []string `json:"values"`
	}
	type entry struct {
		ID                       string         `json:"id"`
		Name                     string         `json:"name"`
		DisplayName              string         `json:"display_name"`
		Title                    string         `json:"displayName"`
		Methods                  []string       `json:"supportedGenerationMethods"`
		ContextWindow            int            `json:"context_window"`
		ContextLength            int            `json:"context_length"`
		MaxOutputTokens          int            `json:"max_output_tokens"`
		MaxTokens                int            `json:"max_tokens"`
		ReasoningEfforts         []string       `json:"reasoning_efforts"`
		SupportedReasoningLevels []string       `json:"supported_reasoning_levels"`
		ReasoningOptions         []reasoningOpt `json:"reasoning_options"`
	}
	var envelope struct {
		Data   []entry `json:"data"`
		Models []entry `json:"models"`
	}
	var entries []entry
	if err := json.Unmarshal(body, &envelope); err == nil {
		entries = append(envelope.Data, envelope.Models...)
		if envelope.Data == nil && envelope.Models == nil {
			return nil, errors.New("model list is missing")
		}
	} else if err := json.Unmarshal(body, &entries); err != nil {
		return nil, err
	}
	result := make([]RemoteModel, 0, len(entries))
	seen := map[string]bool{}
	for _, item := range entries {
		id := item.ID
		if id == "" {
			id = item.Name
		}
		id = strings.TrimPrefix(strings.TrimSpace(id), "models/")
		if id == "" || len(id) > 191 || seen[id] {
			continue
		}
		seen[id] = true
		name := item.DisplayName
		if name == "" {
			name = item.Title
		}
		if name == "" || len(name) > 128 {
			name = id
		}
		kind := GuessModelKind(id)
		if len(item.Methods) > 0 {
			embeds, generates := false, false
			for _, method := range item.Methods {
				embeds = embeds || strings.Contains(strings.ToLower(method), "embed")
				generates = generates || strings.HasPrefix(method, "generate")
			}
			if embeds && !generates {
				kind = "embedding"
			} else if generates {
				kind = "chat"
			}
		}
		ctxWin := item.ContextWindow
		if ctxWin <= 0 {
			ctxWin = item.ContextLength
		}
		maxOut := item.MaxOutputTokens
		if maxOut <= 0 {
			maxOut = item.MaxTokens
		}
		var rawEfforts []string
		rawEfforts = append(rawEfforts, item.ReasoningEfforts...)
		rawEfforts = append(rawEfforts, item.SupportedReasoningLevels...)
		for _, opt := range item.ReasoningOptions {
			if opt.Type == "" || strings.EqualFold(opt.Type, "effort") {
				rawEfforts = append(rawEfforts, opt.Values...)
			}
		}
		efforts := make([]string, 0, len(rawEfforts))
		seenEff := map[string]bool{}
		for _, raw := range rawEfforts {
			s := strings.ToLower(strings.TrimSpace(raw))
			if s == "" || len(s) > 32 || seenEff[s] {
				continue
			}
			seenEff[s] = true
			efforts = append(efforts, s)
		}
		result = append(result, RemoteModel{
			ID:               id,
			Name:             name,
			Kind:             kind,
			ContextWindow:    ctxWin,
			MaxTokens:        maxOut,
			ReasoningEfforts: efforts,
		})
	}
	return result, nil
}
