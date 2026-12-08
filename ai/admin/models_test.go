package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
)

const providerKey = "sk-private-provider-key"

type modelsFixture struct {
	t     *testing.T
	app   *aula.App
	db    *oro.DB
	state *service.Service
}

// newModelsFixture boots the module with three callers: "admin" may do
// everything, "viewer" may only open the model page, "guest" holds nothing,
// and a request without a token is unauthenticated.
func newModelsFixture(t *testing.T) *modelsFixture {
	t.Helper()
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "models test encryption key")
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, "", setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "ai.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db).Use(ai.Module{})
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		permissions := map[string][]string{"Bearer admin": {"*"}, "Bearer viewer": {"ai.model.list"}, "Bearer fetcher": {"ai.provider.discover"}, "Bearer creator": {"ai.provider.create", "ai.provider.discover"}, "Bearer guest": {}}
		granted, known := permissions[value.(auth.Context).Request().Header.Get("Authorization")]
		if !known {
			return nil, auth.ErrNoCredentials{}
		}
		return &auth.Info{Data: map[string]any{"id": "1", "permissions": granted}}, nil
	}))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	state := app.Kit().RouteRegistry().Services()["aula.ai"].(*service.Service)
	state.DisableAutoCatalogRefresh = true
	state.HTTPTransport = http.DefaultTransport
	return &modelsFixture{t: t, app: app, db: db, state: state}
}

func (fixture *modelsFixture) request(method, path, body, token string) *httptest.ResponseRecorder {
	fixture.t.Helper()
	request := httptest.NewRequest(method, "/api/admin"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	fixture.app.Kit().RouteRegistry().Handler().ServeHTTP(response, request)
	allowSecret := method == "GET" && path == "/ai/model-overview" && token == "admin"
	if !allowSecret && strings.Contains(response.Body.String(), providerKey) {
		fixture.t.Fatalf("%s %s leaked the provider key: %s", method, path, response.Body)
	}
	return response
}

// provider creates a provider through the API, so its key is stored encrypted.
func (fixture *modelsFixture) provider(name, protocol, baseURL string) uint64 {
	fixture.t.Helper()
	body, _ := json.Marshal(map[string]any{"name": name, "protocol": protocol, "base_url": baseURL, "api_key": providerKey, "enabled": true})
	response := fixture.request("POST", "/ai/providers", string(body), "admin")
	var created struct{ ID uint64 }
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || created.ID == 0 {
		fixture.t.Fatalf("provider create=%d %s", response.Code, response.Body)
	}
	return created.ID
}

func (fixture *modelsFixture) model(providerID uint64, name, kind string) uint64 {
	fixture.t.Helper()
	created, err := fixture.db.Use[model.Model]().Create(context.Background(), &model.Model{ProviderID: providerID, Name: name, ModelName: name, Kind: kind, Enabled: true})
	if err != nil {
		fixture.t.Fatal(err)
	}
	return created.ID
}

func (fixture *modelsFixture) modelCount(providerID uint64) int {
	fixture.t.Helper()
	items, err := fixture.db.Use[model.Model]().Where("ProviderID", providerID).Get(context.Background())
	if err != nil {
		fixture.t.Fatal(err)
	}
	return len(items)
}

type discovered struct {
	Data []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		Added bool   `json:"added"`
	} `json:"data"`
	Code  int    `json:"code"`
	Error string `json:"error"`
}

func decode[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatalf("response %d %s: %v", response.Code, response.Body, err)
	}
	return value
}

func TestDiscoverListsOpenAICompatibleModels(t *testing.T) {
	fixture := newModelsFixture(t)
	var authorization atomic.Value
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		authorization.Store(r.Header.Get("Authorization"))
		fmt.Fprint(w, `{"object":"list","data":[{"id":"text-embedding-3-small"},{"id":"gpt-4o"},{"id":"gpt-4o-mini"},{"id":""}]}`)
	}))
	defer remote.Close()
	id := fixture.provider("OpenAI", "openai", remote.URL+"/v1/")
	fixture.model(id, "gpt-4o", "chat")

	response := fixture.request("POST", fmt.Sprintf("/ai/providers/%d/models/discover", id), "", "admin")
	if response.Code != 200 {
		t.Fatalf("discover=%d %s", response.Code, response.Body)
	}
	if authorization.Load() != "Bearer "+providerKey {
		t.Fatalf("authorization header = %q", authorization.Load())
	}
	result := decode[discovered](t, response)
	if len(result.Data) != 3 {
		t.Fatalf("models = %#v", result.Data)
	}
	want := []struct {
		id, kind string
		added    bool
	}{{"gpt-4o", "chat", true}, {"gpt-4o-mini", "chat", false}, {"text-embedding-3-small", "embedding", false}}
	for index, item := range want {
		got := result.Data[index]
		if got.ID != item.id || got.Kind != item.kind || got.Added != item.added || got.Name == "" {
			t.Fatalf("model %d = %#v, want %#v", index, got, item)
		}
	}
}

// The edit form fetches with what it holds: an unsaved address and key are
// used, a blank key keeps the stored one, and only an editor may redirect it.
func TestDiscoverUsesTheUnsavedForm(t *testing.T) {
	fixture := newModelsFixture(t)
	keys := make(chan string, 4)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys <- r.Header.Get("Authorization")
		fmt.Fprint(w, `{"data":[{"id":"gpt-4o"}]}`)
	}))
	defer remote.Close()
	id := fixture.provider("Draft", "openai", "http://127.0.0.1:1/v1")
	path := fmt.Sprintf("/ai/providers/%d/models/discover", id)

	if response := fixture.request("POST", path, "", "admin"); response.Code != http.StatusBadGateway {
		t.Fatalf("stored address=%d %s", response.Code, response.Body)
	}
	// Changing host with a blank key must refuse to send the stored key elsewhere.
	crossHostBlank := fmt.Sprintf(`{"protocol":"openai","base_url":%q,"api_key":""}`, remote.URL+"/v1")
	if response := fixture.request("POST", path, crossHostBlank, "admin"); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("cross-host blank key=%d %s", response.Code, response.Body)
	}
	if len(keys) != 0 {
		t.Fatal("stored key was sent to an unsaved different host")
	}
	// Changing path on the same origin keeps the stored key.
	sameHostDraft := fmt.Sprintf(`{"protocol":"openai","base_url":%q,"api_key":""}`, remote.URL+"/v2")
	sameID := fixture.provider("SameHost", "openai", remote.URL+"/v1")
	if response := fixture.request("POST", fmt.Sprintf("/ai/providers/%d/models/discover", sameID), sameHostDraft, "admin"); response.Code != 200 {
		t.Fatalf("same-host draft=%d %s", response.Code, response.Body)
	}
	if key := <-keys; key != "Bearer "+providerKey {
		t.Fatalf("same-host blank key sent %q", key)
	}
	// Saving a different host without a new API key must also be rejected.
	if response := fixture.request("PUT", fmt.Sprintf("/ai/providers/%d", sameID), `{"name":"SameHost","protocol":"openai","base_url":"http://127.0.0.1:1/v1","api_key":"","enabled":true}`, "admin"); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("host change without api_key=%d %s", response.Code, response.Body)
	}
	typed := fmt.Sprintf(`{"base_url":%q,"api_key":"typed-key"}`, remote.URL+"/v1")
	if response := fixture.request("POST", path, typed, "admin"); response.Code != 200 {
		t.Fatalf("typed key=%d %s", response.Code, response.Body)
	}
	if key := <-keys; key != "Bearer typed-key" {
		t.Fatalf("typed key sent %q", key)
	}
	if response := fixture.request("POST", path, typed, "fetcher"); response.Code != http.StatusForbidden {
		t.Fatalf("non-editor draft=%d %s", response.Code, response.Body)
	}
	if len(keys) != 0 {
		t.Fatal("a refused draft reached the remote address")
	}
}

func TestDiscoverListsAnthropicModels(t *testing.T) {
	fixture := newModelsFixture(t)
	headers := make(chan http.Header, 1)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		headers <- r.Header.Clone()
		fmt.Fprint(w, `{"data":[{"type":"model","id":"claude-sonnet-4-5","display_name":"Claude Sonnet 4.5"}],"has_more":false}`)
	}))
	defer remote.Close()
	id := fixture.provider("Anthropic", "anthropic", remote.URL)

	response := fixture.request("POST", fmt.Sprintf("/ai/providers/%d/models/discover", id), "", "admin")
	if response.Code != 200 {
		t.Fatalf("discover=%d %s", response.Code, response.Body)
	}
	sent := <-headers
	if sent.Get("x-api-key") != providerKey || sent.Get("anthropic-version") == "" || sent.Get("Authorization") != "" {
		t.Fatalf("anthropic headers = %#v", sent)
	}
	result := decode[discovered](t, response)
	if len(result.Data) != 1 || result.Data[0].ID != "claude-sonnet-4-5" || result.Data[0].Name != "Claude Sonnet 4.5" || result.Data[0].Kind != "chat" || result.Data[0].Added {
		t.Fatalf("models = %#v", result.Data)
	}
}

func TestDiscoverReportsRemoteFailuresByCode(t *testing.T) {
	fixture := newModelsFixture(t)
	var redirected atomic.Bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected.Store(true) }))
	defer elsewhere.Close()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/denied/"):
			w.WriteHeader(http.StatusUnauthorized)
			// A provider may echo the credential in its error; it must not travel on.
			fmt.Fprintf(w, `{"error":{"message":"Incorrect API key provided: %s"}}`, providerKey)
		case strings.HasPrefix(r.URL.Path, "/broken/"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.HasPrefix(r.URL.Path, "/large/"):
			fmt.Fprintf(w, `{"data":[{"id":"%s"}]}`, strings.Repeat("m", 4096))
		case strings.HasPrefix(r.URL.Path, "/garbled/"):
			fmt.Fprint(w, `<html>not a model list</html>`)
		case strings.HasPrefix(r.URL.Path, "/moved/"):
			http.Redirect(w, r, elsewhere.URL+"/models", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/slow/"):
			select {
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
		}
	}))
	defer remote.Close()
	fixture.state.Discovery = service.DiscoveryOptions{Timeout: 200 * time.Millisecond, MaxBytes: 1024}

	unknown, err := fixture.db.Use[model.Provider]().Create(context.Background(), &model.Provider{Name: "Custom", Protocol: "custom", BaseURL: remote.URL, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	local, err := fixture.db.Use[model.Provider]().Create(context.Background(), &model.Provider{Name: "Local file", Protocol: "openai", BaseURL: "file:///etc/passwd", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		id     uint64
		status int
		code   string
	}{
		{"rejected key", fixture.provider("Denied", "openai", remote.URL+"/denied"), http.StatusBadGateway, "discovery_unauthorized"},
		{"server error", fixture.provider("Broken", "openai", remote.URL+"/broken"), http.StatusBadGateway, "discovery_failed"},
		{"oversized", fixture.provider("Large", "openai", remote.URL+"/large"), http.StatusBadGateway, "discovery_too_large"},
		{"not json", fixture.provider("Garbled", "openai", remote.URL+"/garbled"), http.StatusBadGateway, "discovery_invalid_response"},
		{"redirect", fixture.provider("Moved", "openai", remote.URL+"/moved"), http.StatusBadGateway, "discovery_failed"},
		{"timeout", fixture.provider("Slow", "openai", remote.URL+"/slow"), http.StatusGatewayTimeout, "discovery_timeout"},
		{"unreachable", fixture.provider("Gone", "openai", "http://127.0.0.1:1/v1"), http.StatusBadGateway, "discovery_unreachable"},
		{"unsupported protocol", unknown.ID, http.StatusUnprocessableEntity, "discovery_unsupported"},
		{"invalid scheme", local.ID, http.StatusUnprocessableEntity, "discovery_invalid_url"},
		{"missing provider", 999999, http.StatusNotFound, "provider_not_found"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			response := fixture.request("POST", fmt.Sprintf("/ai/providers/%d/models/discover", item.id), "", "admin")
			result := decode[discovered](t, response)
			if response.Code != item.status || result.Code != item.status || result.Error != item.code || len(result.Data) != 0 {
				t.Fatalf("discover=%d %s, want %d %s", response.Code, response.Body, item.status, item.code)
			}
		})
	}
	if redirected.Load() {
		t.Fatal("discovery followed a redirect to another address")
	}
	if response := fixture.request("POST", "/ai/providers", `{"name":"FTP","protocol":"openai","base_url":"ftp://models.example"}`, "admin"); response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), `"path":"base_url"`) {
		t.Fatalf("invalid base URL accepted: %d %s", response.Code, response.Body)
	}
}

func TestImportAddsSelectedModelsOnce(t *testing.T) {
	fixture := newModelsFixture(t)
	id := fixture.provider("OpenAI", "openai", "")
	path := fmt.Sprintf("/ai/providers/%d/models/import", id)
	type imported struct {
		Data struct {
			Created []struct {
				ID         uint64 `json:"id"`
				ProviderID uint64 `json:"provider_id"`
				Name       string `json:"name"`
				Model      string `json:"model"`
				Kind       string `json:"kind"`
				Enabled    bool   `json:"enabled"`
			} `json:"created"`
			Skipped []string `json:"skipped"`
		} `json:"data"`
		Code  int    `json:"code"`
		Error string `json:"error"`
	}

	response := fixture.request("POST", path, `{"models":[{"id":"gpt-4o"},{"id":"text-embedding-3-small"},{"id":"o3","name":"Reasoning","kind":"chat"},{"id":"gpt-4o"}]}`, "admin")
	first := decode[imported](t, response)
	if response.Code != 200 || len(first.Data.Created) != 3 || len(first.Data.Skipped) != 1 || first.Data.Skipped[0] != "gpt-4o" {
		t.Fatalf("import=%d %s", response.Code, response.Body)
	}
	for index, want := range []struct{ name, model, kind string }{{"gpt-4o", "gpt-4o", "chat"}, {"text-embedding-3-small", "text-embedding-3-small", "embedding"}, {"Reasoning", "o3", "chat"}} {
		got := first.Data.Created[index]
		if got.ID == 0 || got.ProviderID != id || got.Name != want.name || got.Model != want.model || got.Kind != want.kind || !got.Enabled {
			t.Fatalf("created %d = %#v, want %#v", index, got, want)
		}
	}
	again := decode[imported](t, fixture.request("POST", path, `{"models":[{"id":"gpt-4o"},{"id":"o3"}]}`, "admin"))
	if len(again.Data.Created) != 0 || len(again.Data.Skipped) != 2 || fixture.modelCount(id) != 3 {
		t.Fatalf("repeat import = %#v, models = %d", again.Data, fixture.modelCount(id))
	}

	// Anthropic serves no embeddings: the whole selection is refused, not half of it.
	claude := fixture.provider("Anthropic", "anthropic", "")
	refused := fixture.request("POST", fmt.Sprintf("/ai/providers/%d/models/import", claude), `{"models":[{"id":"claude-sonnet-4-5"},{"id":"embed-english"}]}`, "admin")
	if result := decode[imported](t, refused); refused.Code != http.StatusUnprocessableEntity || result.Code != http.StatusUnprocessableEntity || result.Error != "kind_unsupported" || fixture.modelCount(claude) != 0 {
		t.Fatalf("unsupported kind import=%d %s, models = %d", refused.Code, refused.Body, fixture.modelCount(claude))
	}
	for name, body := range map[string]string{"empty": `{"models":[]}`, "blank identifier": `{"models":[{"id":" "}]}`, "unknown kind": `{"models":[{"id":"x","kind":"image"}]}`} {
		if response := fixture.request("POST", path, body, "admin"); response.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s import=%d %s", name, response.Code, response.Body)
		}
	}
	if response := fixture.request("POST", "/ai/providers/999999/models/import", `{"models":[{"id":"x"}]}`, "admin"); response.Code != http.StatusNotFound {
		t.Fatalf("missing provider import=%d %s", response.Code, response.Body)
	}
	if fixture.modelCount(id) != 3 {
		t.Fatalf("refused imports left models behind: %d", fixture.modelCount(id))
	}
}

func TestProviderInUseCannotBeDeletedAndOthersTakeTheirModels(t *testing.T) {
	fixture := newModelsFixture(t)
	ctx := context.Background()
	id := fixture.provider("OpenAI", "openai", "")
	primary := fixture.model(id, "gpt-4o", "chat")
	fallback := fixture.model(id, "gpt-4o-mini", "chat")
	fixture.model(id, "text-embedding-3-small", "embedding")
	other := fixture.provider("Other", "openai", "")
	kept := fixture.model(other, "kept", "chat")
	assistant, err := fixture.db.Use[model.Assistant]().Create(ctx, &model.Assistant{Name: "Helper", Instruction: "Help", ModelID: kept, ApprovalMode: "ask", MaxIterations: 10, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.AssistantModel]().Create(ctx, &model.AssistantModel{AssistantID: assistant.ID, ModelID: kept, Sort: 0, Weight: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.AssistantModel]().Create(ctx, &model.AssistantModel{AssistantID: assistant.ID, ModelID: fallback, Sort: 1, Weight: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	type failure struct {
		Code  int    `json:"code"`
		Error string `json:"error"`
	}

	// A fallback counts as use, for the provider and for the model itself.
	if response := fixture.request("DELETE", fmt.Sprintf("/ai/providers/%d", id), "", "admin"); response.Code != http.StatusConflict || decode[failure](t, response).Error != "provider_in_use" {
		t.Fatalf("delete of a provider in use=%d %s", response.Code, response.Body)
	}
	if response := fixture.request("DELETE", fmt.Sprintf("/ai/models/%d", fallback), "", "admin"); response.Code != http.StatusConflict || decode[failure](t, response).Error != "model_in_use" {
		t.Fatalf("delete of a model in use=%d %s", response.Code, response.Body)
	}
	if provider, err := fixture.db.Use[model.Provider]().Where("ID", id).First(ctx); err != nil || provider == nil || fixture.modelCount(id) != 3 {
		t.Fatalf("refused delete changed data: provider=%v models=%d err=%v", provider, fixture.modelCount(id), err)
	}
	if response := fixture.request("DELETE", fmt.Sprintf("/ai/models/%d", primary), "", "admin"); response.Code != 200 || fixture.modelCount(id) != 2 {
		t.Fatalf("delete of an unused model=%d %s", response.Code, response.Body)
	}

	if _, err := fixture.db.Use[model.AssistantModel]().Where("AssistantID", assistant.ID).Where("ModelID", fallback).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if response := fixture.request("DELETE", fmt.Sprintf("/ai/providers/%d", id), "", "admin"); response.Code != 200 {
		t.Fatalf("delete of an unused provider=%d %s", response.Code, response.Body)
	}
	if provider, err := fixture.db.Use[model.Provider]().Where("ID", id).First(ctx); err != nil || provider != nil || fixture.modelCount(id) != 0 {
		t.Fatalf("provider or its models survived: provider=%v models=%d err=%v", provider, fixture.modelCount(id), err)
	}
	if fixture.modelCount(other) != 1 {
		t.Fatal("another provider's models were deleted")
	}
}

func TestModelOverviewGroupsModelsUnderProviders(t *testing.T) {
	fixture := newModelsFixture(t)
	id := fixture.provider("OpenAI", "openai", "https://llm.example/v1")
	used := fixture.model(id, "gpt-4o", "chat")
	fixture.model(id, "text-embedding-3-small", "embedding")
	bare, err := fixture.db.Use[model.Provider]().Create(context.Background(), &model.Provider{Name: "No key", Protocol: "gemini", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Use[model.Assistant]().Create(context.Background(), &model.Assistant{Name: "Helper", Instruction: "Help", ModelID: used, ApprovalMode: "ask", MaxIterations: 10, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	response := fixture.request("GET", "/ai/model-overview", "", "viewer")
	if response.Code != 200 || strings.Contains(response.Body.String(), "api_key") || strings.Contains(response.Body.String(), "Ciphertext") {
		t.Fatalf("overview=%d %s", response.Code, response.Body)
	}
	result := decode[struct {
		Data struct {
			Providers []struct {
				ID      uint64 `json:"id"`
				Name    string `json:"name"`
				BaseURL string `json:"base_url"`
				Enabled bool   `json:"enabled"`
				HasKey  bool   `json:"has_key"`
				Models  []struct {
					Model      string `json:"model"`
					Kind       string `json:"kind"`
					Assistants int    `json:"assistants"`
				} `json:"models"`
			} `json:"providers"`
			Protocols []service.ProtocolInfo `json:"protocols"`
		} `json:"data"`
	}](t, response)
	providers := result.Data.Providers
	if len(providers) != 2 || providers[0].ID != id || !providers[0].HasKey || !providers[0].Enabled || providers[0].BaseURL != "https://llm.example/v1" || len(providers[0].Models) != 2 {
		t.Fatalf("providers = %#v", providers)
	}
	if providers[0].Models[0].Model != "gpt-4o" || providers[0].Models[0].Assistants != 1 || providers[0].Models[1].Kind != "embedding" || providers[0].Models[1].Assistants != 0 {
		t.Fatalf("models = %#v", providers[0].Models)
	}
	if providers[1].ID != bare.ID || providers[1].HasKey || providers[1].Enabled || providers[1].Models == nil || len(providers[1].Models) != 0 {
		t.Fatalf("provider without key or models = %#v", providers[1])
	}
	protocols := map[string]service.ProtocolInfo{}
	for _, protocol := range result.Data.Protocols {
		protocols[protocol.Name] = protocol
	}
	if openai := protocols["openai"]; !openai.Chat || !openai.Embedding || !openai.Discover || openai.BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("openai protocol = %#v", openai)
	}
	if anthropic := protocols["anthropic"]; !anthropic.Chat || anthropic.Embedding || !anthropic.Discover || anthropic.BaseURL == "" {
		t.Fatalf("anthropic protocol = %#v", anthropic)
	}
	// Editors receive the decrypted API key so the edit drawer can display it masked with an eye toggle.
	editorResponse := fixture.request("GET", "/ai/model-overview", "", "admin")
	if editorResponse.Code != 200 || strings.Contains(editorResponse.Body.String(), "Ciphertext") {
		t.Fatalf("editor overview=%d %s", editorResponse.Code, editorResponse.Body)
	}
	editorResult := decode[struct {
		Data struct {
			Providers []struct {
				ID     uint64 `json:"id"`
				APIKey string `json:"api_key"`
			} `json:"providers"`
		} `json:"data"`
	}](t, editorResponse)
	if len(editorResult.Data.Providers) != 2 || editorResult.Data.Providers[0].APIKey != providerKey || editorResult.Data.Providers[1].APIKey != "" {
		t.Fatalf("editor providers = %#v", editorResult.Data.Providers)
	}
}

func TestDiscoverDraftBeforeCreate(t *testing.T) {
	fixture := newModelsFixture(t)
	var authorization atomic.Value
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization.Store(r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer "+providerKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"gpt-4o-mini"},{"id":"gpt-4o"}]}`)
	}))
	defer remote.Close()
	draft := fmt.Sprintf(`{"protocol":"openai","base_url":%q,"api_key":%q}`, remote.URL+"/v1", providerKey)

	for _, tc := range []struct {
		token string
		code  int
	}{
		{"", http.StatusUnauthorized},
		{"guest", http.StatusForbidden},
		{"viewer", http.StatusForbidden},
		{"fetcher", http.StatusForbidden},
	} {
		if response := fixture.request("POST", "/ai/providers/models/discover", draft, tc.token); response.Code != tc.code {
			t.Fatalf("token %q draft discover=%d, want %d: %s", tc.token, response.Code, tc.code, response.Body)
		}
	}

	// A creator with create + discover permissions can fetch before saving a provider.
	response := fixture.request("POST", "/ai/providers/models/discover", draft, "creator")
	if response.Code != http.StatusOK {
		t.Fatalf("creator draft discover=%d %s", response.Code, response.Body)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache-control = %q", response.Header().Get("Cache-Control"))
	}
	if authorization.Load() != "Bearer "+providerKey {
		t.Fatalf("authorization = %q", authorization.Load())
	}
	result := decode[discovered](t, response)
	if len(result.Data) != 2 || result.Data[0].ID != "gpt-4o" || result.Data[1].ID != "gpt-4o-mini" {
		t.Fatalf("draft models = %#v", result.Data)
	}

	badKey := fmt.Sprintf(`{"protocol":"openai","base_url":%q,"api_key":"wrong"}`, remote.URL+"/v1")
	if failed := fixture.request("POST", "/ai/providers/models/discover", badKey, "admin"); failed.Code != http.StatusBadGateway || decode[discovered](t, failed).Error != "discovery_unauthorized" {
		t.Fatalf("bad key=%d %s", failed.Code, failed.Body)
	}
	if badURL := fixture.request("POST", "/ai/providers/models/discover", `{"protocol":"openai","base_url":"ftp://example.com","api_key":"k"}`, "admin"); badURL.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad url=%d %s", badURL.Code, badURL.Body)
	}
	if badProto := fixture.request("POST", "/ai/providers/models/discover", `{"protocol":"unknown","base_url":"https://example.com","api_key":"k"}`, "admin"); badProto.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad protocol=%d %s", badProto.Code, badProto.Body)
	}
	if fixture.app.Kit().Permissions().Names()["ai.provider.discoverDraft"] {
		t.Fatal("draft discover helper route should not be exposed as an extra RBAC permission")
	}
}

func TestModelRoutesRequireTheirPermissions(t *testing.T) {
	fixture := newModelsFixture(t)
	var calls atomic.Int64
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer remote.Close()
	id := fixture.provider("OpenAI", "openai", remote.URL)
	routes := []struct{ method, path, body string }{
		{"GET", "/ai/model-overview", ""},
		{"POST", fmt.Sprintf("/ai/providers/%d/models/discover", id), ""},
		{"POST", fmt.Sprintf("/ai/providers/%d/models/import", id), `{"models":[{"id":"gpt-4o"}]}`},
		{"DELETE", fmt.Sprintf("/ai/providers/%d", id), ""},
	}
	for _, route := range routes {
		if response := fixture.request(route.method, route.path, route.body, ""); response.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s=%d %s", route.method, route.path, response.Code, response.Body)
		}
		if response := fixture.request(route.method, route.path, route.body, "guest"); response.Code != http.StatusForbidden {
			t.Fatalf("guest %s %s=%d %s", route.method, route.path, response.Code, response.Body)
		}
	}
	// The page's own grant opens the overview and nothing that writes or calls out.
	if response := fixture.request("GET", "/ai/model-overview", "", "viewer"); response.Code != 200 {
		t.Fatalf("viewer overview=%d %s", response.Code, response.Body)
	}
	for _, route := range routes[1:] {
		if response := fixture.request(route.method, route.path, route.body, "viewer"); response.Code != http.StatusForbidden {
			t.Fatalf("viewer %s %s=%d %s", route.method, route.path, response.Code, response.Body)
		}
	}
	if calls.Load() != 0 || fixture.modelCount(id) != 0 {
		t.Fatalf("a refused request reached the provider %d times or added %d models", calls.Load(), fixture.modelCount(id))
	}
	if response := fixture.request("POST", routes[1].path, "", "admin"); response.Code != 200 || calls.Load() != 1 {
		t.Fatalf("admin discover=%d %s calls=%d", response.Code, response.Body, calls.Load())
	}
	permissions := fixture.app.Kit().Permissions().Names()
	for _, name := range []string{"ai.provider.discover", "ai.model.import", "ai.model.list", "ai.provider.delete"} {
		if !permissions[name] {
			t.Fatalf("permission %s is not offered to roles", name)
		}
	}
	if permissions["ai.model.overview"] || permissions["ai.provider.protocols"] {
		t.Fatal("a route that only serves the page is offered as a permission")
	}
}

func TestModelManagementIsOnePageAndOneMenu(t *testing.T) {
	fixture := newModelsFixture(t)
	kit := fixture.app.Kit()
	manifest, err := kit.Manifest(aula.FrontendConfig{ID: "test"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(manifest)
	var document struct {
		Routes []struct {
			Name string `json:"name"`
			Path string `json:"path"`
			Page struct {
				Src    string `json:"src"`
				Module string `json:"module"`
			} `json:"page"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	pages := 0
	for _, route := range document.Routes {
		if strings.Contains(route.Name, "provider") || strings.Contains(route.Path, "provider") {
			t.Fatalf("a provider page route remains: %#v", route)
		}
		if route.Path == "/ai/models" {
			pages++
			if route.Name != "ai.model.list" || route.Page.Module != "/admin/assets/ai/pages/models.js" || route.Page.Src != "" {
				t.Fatalf("model page route = %#v", route)
			}
		}
	}
	if pages != 1 {
		t.Fatalf("model page routes = %d", pages)
	}
	if _, registered := kit.PageRegistry().Get("ai.provider.list"); registered {
		t.Fatal("the provider list page is still registered")
	}
	var group *menu.Item
	var find func([]*menu.Item)
	find = func(items []*menu.Item) {
		for _, item := range items {
			if item.Alias == "ai.setup" {
				group = item
			}
			find(item.ChildItems)
		}
	}
	find(kit.MenuRegistry().Items())
	if group == nil {
		t.Fatal("the model group is missing from the preset menu")
	}
	if len(group.ChildItems) != 1 || group.ChildItems[0].Kind == menu.Directory || group.ChildItems[0].Alias != "ai.model.list" {
		t.Fatalf("model group menus = %#v", group.ChildItems)
	}
	if strings.Contains(string(data), "ai.provider.list") {
		t.Fatal("the manifest still names the provider list")
	}
	for _, name := range []string{"providers.json", "providers-create.json", "providers-edit.json", "models.json", "models-create.json", "models-edit.json"} {
		if _, err := os.Stat(filepath.Join("..", "pages", name)); err == nil {
			t.Fatalf("pages/%s was replaced by pages/models.js and must be removed", name)
		}
	}
}

// JSON pages are checked by aulatest; a JavaScript page names its text the same way.
func TestModelPageTextIsTranslated(t *testing.T) {
	assets := os.DirFS("..")
	source, err := fs.ReadFile(assets, "pages/models.js")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, match := range regexp.MustCompile(`\bt\('([A-Za-z0-9_.]+)'`).FindAllStringSubmatch(string(source), -1) {
		if !strings.HasSuffix(match[1], ".") {
			keys[match[1]] = true
		}
	}
	if len(keys) < 40 {
		t.Fatalf("found only %d text keys in the page", len(keys))
	}
	// Codes and protocols are joined to a prefix at run time.
	for _, code := range []string{"unknown", "validation_error", "provider_not_found", "provider_disabled", "provider_in_use", "model_in_use", "kind_unsupported", "import_size", "import_invalid", "discovery_unsupported", "discovery_invalid_url", "discovery_credential", "discovery_key_required", "discovery_unauthorized", "discovery_failed", "discovery_timeout", "discovery_too_large", "discovery_invalid_response", "discovery_unreachable", "catalog_refresh_failed"} {
		keys["ai.error."+code] = true
	}
	for _, protocol := range []string{"openai", "openai-responses", "anthropic", "gemini", "deepseek", "ark", "qwen", "ollama"} {
		keys["ai.protocol."+protocol] = true
	}
	for _, locale := range []string{"en-US", "zh-CN"} {
		data, err := fs.ReadFile(assets, "locales/"+locale+".json")
		if err != nil {
			t.Fatal(err)
		}
		var table map[string]string
		if err := json.Unmarshal(data, &table); err != nil {
			t.Fatal(err)
		}
		for key := range keys {
			if !strings.HasPrefix(key, "ai.") {
				t.Errorf("text key %s must start with ai.", key)
			}
			if table[key] == "" {
				t.Errorf("missing %s in %s", key, locale)
			}
		}
	}
}

func TestProviderFormSavesItsModelListAsAWhole(t *testing.T) {
	fixture := newModelsFixture(t)
	ctx := context.Background()
	id := fixture.provider("OpenAI", "openai", "")
	kept, dropped, used := fixture.model(id, "gpt-4o", "chat"), fixture.model(id, "gpt-3.5", "chat"), fixture.model(id, "o3", "chat")
	if _, err := fixture.db.Use[model.Assistant]().Create(ctx, &model.Assistant{Name: "Helper", ModelID: used, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/ai/providers/%d/models", id)
	type saved struct {
		Data []struct {
			ID         uint64 `json:"id"`
			Name       string `json:"name"`
			Model      string `json:"model"`
			Kind       string `json:"kind"`
			MaxTokens  int    `json:"max_tokens"`
			Enabled    bool   `json:"enabled"`
			Assistants int    `json:"assistants"`
		} `json:"data"`
		Code   int    `json:"code"`
		Error  string `json:"error"`
		Errors []struct {
			Path string `json:"path"`
		} `json:"errors"`
	}
	row := func(id uint64, model, name, kind string) string {
		return fmt.Sprintf(`{"id":%d,"model":%q,"name":%q,"kind":%q,"max_tokens":0,"temperature":0,"enabled":true}`, id, model, name, kind)
	}

	// One row updated, one left out, one added: the list is saved as submitted.
	body := fmt.Sprintf(`{"models":[{"id":%d,"model":"gpt-4o","name":"GPT-4o","kind":"chat","max_tokens":4096,"temperature":0.2,"enabled":false},%s,%s]}`,
		kept, row(used, "o3", "o3", "chat"), row(0, "text-embedding-3-small", "", "embedding"))
	response := fixture.request("PUT", path, body, "admin")
	result := decode[saved](t, response)
	if response.Code != 200 || len(result.Data) != 3 {
		t.Fatalf("save=%d %s", response.Code, response.Body)
	}
	byModel := map[string]int{}
	for index, item := range result.Data {
		byModel[item.Model] = index
	}
	first, added := result.Data[byModel["gpt-4o"]], result.Data[byModel["text-embedding-3-small"]]
	if first.ID != kept || first.Name != "GPT-4o" || first.MaxTokens != 4096 || first.Enabled {
		t.Fatalf("updated row = %#v", first)
	}
	// A new row without a name is named after its identifier.
	if added.ID == 0 || added.Name != "text-embedding-3-small" || added.Kind != "embedding" || result.Data[byModel["o3"]].Assistants != 1 {
		t.Fatalf("rows = %#v", result.Data)
	}
	if count, err := fixture.db.Use[model.Model]().Where("ID", dropped).Count(ctx); err != nil || count != 0 {
		t.Fatalf("a row left out of the list remains: %d, %v", count, err)
	}

	// An invalid row names itself, and nothing of that submission is saved.
	for name, item := range map[string]struct {
		body  string
		field string
	}{
		"no identifier":       {fmt.Sprintf(`{"models":[%s,%s,%s]}`, row(kept, "gpt-4o", "", "chat"), row(used, "o3", "", "chat"), row(0, " ", "", "chat")), "models.2.model"},
		"listed twice":        {fmt.Sprintf(`{"models":[%s,%s,%s]}`, row(kept, "gpt-4o", "", "chat"), row(used, "o3", "", "chat"), row(0, "o3", "", "chat")), "models.2.model"},
		"unknown kind":        {fmt.Sprintf(`{"models":[%s,%s]}`, row(kept, "gpt-4o", "", "image"), row(used, "o3", "", "chat")), "models.0.kind"},
		"renamed while used":  {fmt.Sprintf(`{"models":[%s,%s]}`, row(kept, "gpt-4o", "", "chat"), row(used, "o4", "", "chat")), "models.1.model"},
		"row of another list": {fmt.Sprintf(`{"models":[%s,%s]}`, row(used, "o3", "", "chat"), row(99999, "ghost", "", "chat")), "models.1.model"},
	} {
		response := fixture.request("PUT", path, item.body, "admin")
		failure := decode[saved](t, response)
		if response.Code != 422 || len(failure.Errors) == 0 || failure.Errors[0].Path != item.field {
			t.Errorf("%s: %d %s", name, response.Code, response.Body)
		}
	}
	// A model an assistant uses cannot be dropped by leaving it out.
	response = fixture.request("PUT", path, fmt.Sprintf(`{"models":[%s]}`, row(kept, "gpt-4o", "", "chat")), "admin")
	if failure := decode[saved](t, response); response.Code != 409 || failure.Code != 409 || failure.Error != "model_in_use" {
		t.Fatalf("dropping a used model: %d %s", response.Code, response.Body)
	}
	if fixture.modelCount(id) != 3 {
		t.Fatalf("a refused submission changed the list: %d models", fixture.modelCount(id))
	}
	if response := fixture.request("PUT", "/ai/providers/99999/models", `{"models":[]}`, "admin"); response.Code != 404 {
		t.Fatalf("unknown provider: %d %s", response.Code, response.Body)
	}
	for _, token := range []string{"", "limited"} {
		if response := fixture.request("PUT", path, `{"models":[]}`, token); response.Code != 401 && response.Code != 403 {
			t.Fatalf("token %q saved the list: %d", token, response.Code)
		}
	}
}

func TestModelCatalogEnrichmentRefreshAndCapabilities(t *testing.T) {
	fixture := newModelsFixture(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"gpt-4o"},{"id":"custom-unknown-model-xyz"}]}`)
	}))
	defer remote.Close()

	// Embedded models.dev snapshot enriches known models and defaults unknown models to 200k context.
	draft := fmt.Sprintf(`{"protocol":"openai","base_url":%q,"api_key":%q}`, remote.URL+"/v1", providerKey)
	resp := fixture.request("POST", "/ai/providers/models/discover", draft, "admin")
	if resp.Code != http.StatusOK {
		t.Fatalf("discover=%d %s", resp.Code, resp.Body)
	}
	type discRow struct {
		ID               string   `json:"id"`
		ContextWindow    int      `json:"context_window"`
		MaxTokens        int      `json:"max_tokens"`
		ReasoningEfforts []string `json:"reasoning_efforts"`
		InputModalities  []string `json:"input_modalities"`
		OutputModalities []string `json:"output_modalities"`
	}
	disc := decode[struct {
		Data []discRow `json:"data"`
	}](t, resp)
	byID := map[string]discRow{}
	for _, row := range disc.Data {
		byID[row.ID] = row
	}
	if got := byID["gpt-4o"]; got.ContextWindow <= 0 || len(got.InputModalities) < 2 {
		t.Fatalf("gpt-4o should be enriched from embedded models.dev catalog: %#v", got)
	}
	if got := byID["custom-unknown-model-xyz"]; got.ContextWindow != service.DefaultContextWindow || len(got.InputModalities) != 1 || got.InputModalities[0] != "text" {
		t.Fatalf("unknown model should default to 200k context and text input: %#v", got)
	}

	// Refreshing catalog from a mock models.dev server updates metadata and persists in DB.
	mockCatalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"openai":{"models":{"custom-unknown-model-xyz":{"id":"custom-unknown-model-xyz","name":"Custom Model","reasoning_options":[{"type":"effort","values":["low","high","xhigh"]}],"modalities":{"input":["text","image","pdf"],"output":["text","image"]},"limit":{"context":512000,"output":32768}}}}}`)
	}))
	defer mockCatalog.Close()
	fixture.state.CatalogURL = mockCatalog.URL

	if denied := fixture.request("POST", "/ai/models/catalog/refresh", "", "viewer"); denied.Code != http.StatusForbidden {
		t.Fatalf("viewer catalog refresh=%d %s", denied.Code, denied.Body)
	}
	refreshed := fixture.request("POST", "/ai/models/catalog/refresh", "", "admin")
	if refreshed.Code != http.StatusOK {
		t.Fatalf("catalog refresh=%d %s", refreshed.Code, refreshed.Body)
	}
	if fixture.app.Kit().Permissions().Names()["ai.model.catalogRefresh"] {
		t.Fatal("catalog refresh helper route should not be exposed as an extra RBAC permission")
	}
	resp2 := fixture.request("POST", "/ai/providers/models/discover", draft, "admin")
	disc2 := decode[struct {
		Data []discRow `json:"data"`
	}](t, resp2)
	for _, row := range disc2.Data {
		if row.ID == "custom-unknown-model-xyz" {
			if row.ContextWindow != 512000 || row.MaxTokens != 32768 || len(row.ReasoningEfforts) != 3 || len(row.InputModalities) != 3 || len(row.OutputModalities) != 2 {
				t.Fatalf("refreshed catalog did not enrich model: %#v", row)
			}
		}
	}

	// SaveModels persists context_window, reasoning_efforts, input_modalities, and output_modalities.
	id := fixture.provider("Capabilities", "openai", remote.URL+"/v1")
	savePath := fmt.Sprintf("/ai/providers/%d/models", id)
	saveBody := `{"models":[{"id":0,"model":"custom-unknown-model-xyz","name":"Custom","kind":"chat","context_window":512000,"max_tokens":32768,"temperature":0.5,"reasoning_efforts":["low"," high ","low"],"input_modalities":["text","image","pdf"],"output_modalities":["text","image"],"enabled":true}]}`
	savedResp := fixture.request("PUT", savePath, saveBody, "admin")
	if savedResp.Code != http.StatusOK {
		t.Fatalf("save capabilities=%d %s", savedResp.Code, savedResp.Body)
	}
	savedList := decode[struct {
		Data []service.ModelView `json:"data"`
	}](t, savedResp)
	if len(savedList.Data) != 1 || savedList.Data[0].ContextWindow != 512000 || savedList.Data[0].MaxTokens != 32768 || len(savedList.Data[0].ReasoningEfforts) != 2 || len(savedList.Data[0].InputModalities) != 3 || len(savedList.Data[0].OutputModalities) != 2 {
		t.Fatalf("saved capabilities = %#v", savedList.Data)
	}
	// Reject negative context_window and unknown modality.
	if badCtx := fixture.request("PUT", savePath, `{"models":[{"id":0,"model":"m1","kind":"chat","context_window":-1,"enabled":true}]}`, "admin"); badCtx.Code != http.StatusUnprocessableEntity {
		t.Fatalf("negative context_window=%d %s", badCtx.Code, badCtx.Body)
	}
	if badMod := fixture.request("PUT", savePath, `{"models":[{"id":0,"model":"m1","kind":"chat","input_modalities":["hologram"],"enabled":true}]}`, "admin"); badMod.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid modality=%d %s", badMod.Code, badMod.Body)
	}
}

func TestModelCatalogAutoRefreshOnOverview(t *testing.T) {
	fixture := newModelsFixture(t)
	var hits atomic.Int32
	mockCatalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, `{"openai":{"models":{"auto-refreshed-model":{"id":"auto-refreshed-model","name":"Auto Model","limit":{"context":256000,"output":16384}}}}}`)
	}))
	defer mockCatalog.Close()

	fixture.state.CatalogURL = mockCatalog.URL
	fixture.state.CatalogRefreshTTL = time.Hour
	fixture.state.DisableAutoCatalogRefresh = false

	resp := fixture.request("GET", "/ai/model-overview", "", "viewer")
	if resp.Code != http.StatusOK {
		t.Fatalf("overview=%d %s", resp.Code, resp.Body)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if meta := fixture.state.CatalogMeta(context.Background()); meta.UpdatedAt != nil && hits.Load() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if meta := fixture.state.CatalogMeta(context.Background()); meta.UpdatedAt == nil || hits.Load() != 1 {
		t.Fatalf("expected background catalog refresh once, hits=%d updated=%v", hits.Load(), meta.UpdatedAt)
	}
	// Second overview while fresh should not trigger another refresh.
	if resp2 := fixture.request("GET", "/ai/model-overview", "", "viewer"); resp2.Code != http.StatusOK {
		t.Fatalf("second overview=%d %s", resp2.Code, resp2.Body)
	}
	time.Sleep(50 * time.Millisecond)
	if hits.Load() != 1 {
		t.Fatalf("fresh catalog should not auto-refresh again, hits=%d", hits.Load())
	}
}

func TestAssistantMetaAndUsageLogsPermissionGating(t *testing.T) {
	fixture := newModelsFixture(t)

	// Unprivileged callers must not access assistant editor metadata.
	if resp := fixture.request("GET", "/ai/assistants/meta", "", "guest"); resp.Code != http.StatusForbidden {
		t.Fatalf("guest /ai/assistants/meta = %d %s, want 403", resp.Code, resp.Body)
	}
	if resp := fixture.request("GET", "/ai/assistants/meta", "", "viewer"); resp.Code != http.StatusForbidden {
		t.Fatalf("viewer /ai/assistants/meta = %d %s, want 403", resp.Code, resp.Body)
	}
	if resp := fixture.request("GET", "/ai/assistants/meta", "", "admin"); resp.Code != http.StatusOK {
		t.Fatalf("admin /ai/assistants/meta = %d %s, want 200", resp.Code, resp.Body)
	}

	// ai.usage.logs must be hidden from manifest routes when caller lacks ai.usage.list.
	hasRoute := func(manifest map[string]any, name string) bool {
		routes, _ := manifest["routes"].([]map[string]any)
		for _, r := range routes {
			if r["name"] == name {
				return true
			}
		}
		return false
	}
	deniedManifest, err := fixture.app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if hasRoute(deniedManifest, "ai.usage.logs") {
		t.Fatalf("expected ai.usage.logs to be hidden when ai.usage.list is denied")
	}
	allowedManifest, err := fixture.app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(perm string) bool { return perm == "ai.usage.list" })
	if err != nil {
		t.Fatal(err)
	}
	if !hasRoute(allowedManifest, "ai.usage.logs") {
		t.Fatalf("expected ai.usage.logs to be visible when ai.usage.list is granted")
	}
}

func TestDiscoveryAndCatalogSSRFBlockedByDefault(t *testing.T) {
	fixture := newModelsFixture(t)
	// Restore production SSRF-hardened default transport.
	fixture.state.HTTPTransport = nil

	var hit atomic.Int32
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer localSrv.Close()

	for _, rawURL := range []string{localSrv.URL, "http://169.254.169.254/latest/meta-data/", "http://localhost:11434"} {
		proto := "openai"
		u := rawURL
		if _, err := fixture.state.DiscoverDraftModels(context.Background(), service.DiscoveryDraft{
			Protocol: &proto,
			BaseURL:  &u,
		}); err == nil {
			t.Fatalf("DiscoverDraftModels unexpectedly allowed private/local URL %q", rawURL)
		}
	}

	fixture.state.CatalogURL = localSrv.URL
	if _, err := fixture.state.RefreshCatalog(context.Background()); err == nil {
		t.Fatalf("RefreshCatalog unexpectedly allowed loopback URL %q", localSrv.URL)
	}
	if hit.Load() != 0 {
		t.Fatalf("SSRF guard failed: local server received %d requests", hit.Load())
	}
}
