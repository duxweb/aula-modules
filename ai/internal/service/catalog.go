package service

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
)

const (
	// DefaultContextWindow is the fallback context window (200k tokens) when a model is not in the catalog.
	DefaultContextWindow = 200000
	// DefaultCatalogURL is the upstream models.dev catalog endpoint.
	DefaultCatalogURL = "https://models.dev/api.json"

	defaultCatalogTimeout       = 20 * time.Second
	defaultCatalogMaxBytes      = 16 << 20
	defaultCatalogRefreshTTL    = 24 * time.Hour
	defaultCatalogRetryCooldown = 15 * time.Minute
)

//go:embed models_catalog.json.gz
var embeddedCatalogGZ []byte

var (
	allowedInputModalities  = map[string]bool{"text": true, "image": true, "video": true, "audio": true, "pdf": true}
	allowedOutputModalities = map[string]bool{"text": true, "image": true, "video": true, "audio": true}
	dateSuffixPattern       = regexp.MustCompile(`-(?:\d{4}-\d{2}-\d{2}|\d{8}|latest)$`)
	canonicalProviders      = []string{"openai", "anthropic", "google", "deepseek", "xai", "mistral", "cohere", "alibaba", "zhipuai", "moonshotai", "openrouter"}
)

// CatalogEntry holds the compact metadata extracted from models.dev for one model.
type CatalogEntry struct {
	Provider         string   `json:"provider"`
	ID               string   `json:"id"`
	Name             string   `json:"name,omitempty"`
	ContextWindow    int      `json:"context_window,omitempty"`
	MaxOutput        int      `json:"max_output,omitempty"`
	ReasoningEfforts []string `json:"reasoning_efforts,omitempty"`
	InputModalities  []string `json:"input_modalities,omitempty"`
	OutputModalities []string `json:"output_modalities,omitempty"`
}

// CatalogInfo summarizes the active model catalog for the admin UI.
type CatalogInfo struct {
	Count     int        `json:"count"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// ModelDefaults is the resolved metadata applied to a model when discovered or created.
type ModelDefaults struct {
	Name             string
	ContextWindow    int
	MaxOutput        int
	ReasoningEfforts []string
	InputModalities  []string
	OutputModalities []string
}

type catalogCache struct {
	mu            sync.RWMutex
	loaded        bool
	byFull        map[string]CatalogEntry
	byBare        map[string]CatalogEntry
	count         int
	updatedAt     *time.Time
	refreshDone   chan struct{}
	cancelRefresh context.CancelFunc
	closed        bool
	lastAttempt   time.Time
}

func (cache *catalogCache) replace(entries []CatalogEntry, updatedAt *time.Time) {
	byFull := make(map[string]CatalogEntry, len(entries))
	byBare := make(map[string]CatalogEntry, len(entries))
	for _, entry := range entries {
		id := strings.ToLower(strings.TrimSpace(entry.ID))
		if id == "" {
			continue
		}
		prov := strings.ToLower(strings.TrimSpace(entry.Provider))
		if prov != "" {
			full := prov + "/" + id
			if _, exists := byFull[full]; !exists {
				byFull[full] = entry
			}
		}
		if _, exists := byBare[id]; !exists {
			byBare[id] = entry
		}
	}
	cache.mu.Lock()
	cache.byFull = byFull
	cache.byBare = byBare
	cache.count = len(entries)
	cache.updatedAt = updatedAt
	cache.loaded = true
	cache.mu.Unlock()
}

func decodeEmbeddedCatalog() ([]CatalogEntry, error) {
	reader, err := gzip.NewReader(bytes.NewReader(embeddedCatalogGZ))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	var entries []CatalogEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func (state *Service) ensureCatalog(ctx context.Context) {
	state.catalog.mu.RLock()
	loaded := state.catalog.loaded
	state.catalog.mu.RUnlock()
	if loaded {
		return
	}
	if state.Kit != nil && state.Kit.DB() != nil {
		if row, err := state.Kit.DB().Use[model.ModelCatalog]().OrderByDesc("ID").First(ctx); err == nil && row != nil && row.Data != "" {
			var entries []CatalogEntry
			if json.Unmarshal([]byte(row.Data), &entries) == nil && len(entries) > 0 {
				state.catalog.replace(entries, row.SyncedAt)
				return
			}
		}
	}
	if entries, err := decodeEmbeddedCatalog(); err == nil {
		state.catalog.replace(entries, nil)
		return
	}
	state.catalog.replace(nil, nil)
}

// CatalogMeta returns the active catalog model count and last sync timestamp.
func (state *Service) CatalogMeta(ctx context.Context) CatalogInfo {
	state.ensureCatalog(ctx)
	state.catalog.mu.RLock()
	defer state.catalog.mu.RUnlock()
	return CatalogInfo{Count: state.catalog.count, UpdatedAt: state.catalog.updatedAt}
}

// MaybeRefreshCatalog checks the last sync timestamp and triggers a non-blocking,
// single-flight background refresh when the catalog has never been synced or is older than TTL.
func (state *Service) MaybeRefreshCatalog(ctx context.Context) bool {
	if state.DisableAutoCatalogRefresh || ctx.Err() != nil {
		return false
	}
	state.ensureCatalog(ctx)
	ttl := state.CatalogRefreshTTL
	if ttl <= 0 {
		ttl = defaultCatalogRefreshTTL
	}
	now := time.Now().UTC()
	state.catalog.mu.Lock()
	if state.catalog.closed || state.catalog.refreshDone != nil {
		state.catalog.mu.Unlock()
		return false
	}
	if state.catalog.updatedAt != nil && now.Sub(*state.catalog.updatedAt) < ttl {
		state.catalog.mu.Unlock()
		return false
	}
	if !state.catalog.lastAttempt.IsZero() && now.Sub(state.catalog.lastAttempt) < defaultCatalogRetryCooldown {
		state.catalog.mu.Unlock()
		return false
	}
	bgCtx, cancel := context.WithTimeout(context.Background(), defaultCatalogTimeout+5*time.Second)
	done := make(chan struct{})
	state.catalog.refreshDone = done
	state.catalog.cancelRefresh = cancel
	state.catalog.lastAttempt = now
	state.catalog.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			state.catalog.mu.Lock()
			state.catalog.refreshDone = nil
			state.catalog.cancelRefresh = nil
			close(done)
			state.catalog.mu.Unlock()
		}()
		_, _ = state.RefreshCatalog(bgCtx)
	}()
	return true
}

// StopCatalogRefresh stops background work before the module releases the database.
func (state *Service) StopCatalogRefresh(ctx context.Context) error {
	state.catalog.mu.Lock()
	state.catalog.closed = true
	done, cancel := state.catalog.refreshDone, state.catalog.cancelRefresh
	state.catalog.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// LookupCatalog resolves context window, output limit, reasoning efforts, and
// modalities for a model identifier from the active models.dev catalog.
func (state *Service) LookupCatalog(ctx context.Context, protocol, modelID, kind string) ModelDefaults {
	state.ensureCatalog(ctx)
	defaults := ModelDefaults{
		ContextWindow:    DefaultContextWindow,
		ReasoningEfforts: []string{},
		InputModalities:  []string{"text"},
		OutputModalities: defaultOutputModalities(kind),
	}
	id := strings.ToLower(strings.TrimSpace(modelID))
	if id == "" {
		return defaults
	}
	entry, ok := state.matchCatalogEntry(protocol, id)
	if !ok {
		return defaults
	}
	defaults.Name = entry.Name
	if entry.ContextWindow > 0 {
		defaults.ContextWindow = entry.ContextWindow
	}
	if entry.MaxOutput > 0 {
		defaults.MaxOutput = entry.MaxOutput
	}
	if len(entry.ReasoningEfforts) > 0 {
		defaults.ReasoningEfforts = append([]string(nil), entry.ReasoningEfforts...)
	}
	if len(entry.InputModalities) > 0 {
		defaults.InputModalities = append([]string(nil), entry.InputModalities...)
	}
	if len(entry.OutputModalities) > 0 && kind != "embedding" {
		defaults.OutputModalities = append([]string(nil), entry.OutputModalities...)
	}
	return defaults
}

func (state *Service) matchCatalogEntry(protocol, id string) (CatalogEntry, bool) {
	state.catalog.mu.RLock()
	defer state.catalog.mu.RUnlock()
	prov := catalogProviderForProtocol(protocol)
	candidates := []string{id}
	if idx := strings.LastIndex(id, "/"); idx > 0 && idx+1 < len(id) {
		candidates = append(candidates, id[idx+1:])
	}
	if trimmed := dateSuffixPattern.ReplaceAllString(id, ""); trimmed != "" && trimmed != id {
		candidates = append(candidates, trimmed)
		if idx := strings.LastIndex(trimmed, "/"); idx > 0 && idx+1 < len(trimmed) {
			candidates = append(candidates, trimmed[idx+1:])
		}
	}
	for _, candidate := range candidates {
		if prov != "" {
			if entry, ok := state.catalog.byFull[prov+"/"+candidate]; ok {
				return entry, true
			}
		}
		if entry, ok := state.catalog.byBare[candidate]; ok {
			return entry, true
		}
	}
	return CatalogEntry{}, false
}

func catalogProviderForProtocol(protocol string) string {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "gemini":
		return "google"
	case "openai-responses":
		return "openai"
	case "qwen":
		return "alibaba"
	case "openai", "anthropic", "deepseek":
		return strings.ToLower(strings.TrimSpace(protocol))
	default:
		return strings.ToLower(strings.TrimSpace(protocol))
	}
}

func defaultOutputModalities(kind string) []string {
	if kind == "embedding" {
		return []string{}
	}
	return []string{"text"}
}

// RefreshCatalog fetches the latest models.dev JSON, compacts it, persists it
// in the database, and swaps the active in-memory catalog.
func (state *Service) RefreshCatalog(ctx context.Context) (CatalogInfo, error) {
	endpoint := strings.TrimSpace(state.CatalogURL)
	if endpoint == "" {
		endpoint = DefaultCatalogURL
	}
	if state.HTTPTransport == nil {
		if _, err := aula.ValidatePublicURL(endpoint); err != nil {
			return CatalogInfo{}, &Failure{Status: http.StatusBadGateway, Code: "catalog_refresh_failed", Message: "model catalog URL must be a public http or https address"}
		}
	}
	reqCtx, cancel := context.WithTimeout(ctx, defaultCatalogTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return CatalogInfo{}, &Failure{Status: http.StatusBadGateway, Code: "catalog_refresh_failed", Message: "failed to request model catalog"}
	}
	request.Header.Set("Accept", "application/json")
	var client *http.Client
	if state.HTTPTransport != nil {
		client = &http.Client{Transport: state.HTTPTransport}
	} else {
		client = aula.NewSafeHTTPClient(defaultCatalogTimeout, 5)
	}
	response, err := client.Do(request)
	if err != nil {
		return CatalogInfo{}, &Failure{Status: http.StatusBadGateway, Code: "catalog_refresh_failed", Message: "model catalog could not be reached"}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return CatalogInfo{}, &Failure{Status: http.StatusBadGateway, Code: "catalog_refresh_failed", Message: "model catalog returned HTTP " + http.StatusText(response.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, defaultCatalogMaxBytes+1))
	if err != nil || int64(len(body)) > defaultCatalogMaxBytes {
		return CatalogInfo{}, &Failure{Status: http.StatusBadGateway, Code: "catalog_refresh_failed", Message: "model catalog response could not be read"}
	}
	entries, err := ParseModelsDevCatalog(body)
	if err != nil || len(entries) == 0 {
		return CatalogInfo{}, &Failure{Status: http.StatusBadGateway, Code: "catalog_refresh_failed", Message: "model catalog response is invalid"}
	}
	compact, err := json.Marshal(entries)
	if err != nil {
		return CatalogInfo{}, err
	}
	now := time.Now().UTC()
	if state.Kit != nil && state.Kit.DB() != nil {
		db := state.Kit.DB()
		existing, err := db.Use[model.ModelCatalog]().Select("ID").OrderByDesc("ID").First(ctx)
		if err != nil {
			return CatalogInfo{}, err
		}
		if existing == nil {
			if _, err := db.Use[model.ModelCatalog]().Create(ctx, &model.ModelCatalog{
				Source: endpoint, Count: len(entries), Data: string(compact), SyncedAt: &now,
			}); err != nil {
				return CatalogInfo{}, err
			}
		} else {
			if _, err := db.Use[model.ModelCatalog]().Where("ID", existing.ID).Update(ctx, map[string]any{
				"Source": endpoint, "Count": len(entries), "Data": string(compact), "SyncedAt": &now,
			}); err != nil {
				return CatalogInfo{}, err
			}
		}
	}
	state.catalog.replace(entries, &now)
	return CatalogInfo{Count: len(entries), UpdatedAt: &now}, nil
}

// ParseModelsDevCatalog parses the models.dev /api.json format into a compact,
// deduplicated list of model entries ordered by canonical provider priority.
func ParseModelsDevCatalog(raw []byte) ([]CatalogEntry, error) {
	type reasoningOption struct {
		Type   string   `json:"type"`
		Values []string `json:"values"`
	}
	type rawModel struct {
		ID               string            `json:"id"`
		Name             string            `json:"name"`
		ReasoningOptions []reasoningOption `json:"reasoning_options"`
		Modalities       struct {
			Input  []string `json:"input"`
			Output []string `json:"output"`
		} `json:"modalities"`
		Limit struct {
			Context int `json:"context"`
			Output  int `json:"output"`
		} `json:"limit"`
	}
	type rawProvider struct {
		Models map[string]rawModel `json:"models"`
	}
	var payload map[string]rawProvider
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if len(payload) == 0 {
		return nil, errors.New("empty catalog")
	}
	priorityRank := make(map[string]int, len(canonicalProviders))
	for i, name := range canonicalProviders {
		priorityRank[name] = i
	}
	rankOf := func(name string) int {
		if r, ok := priorityRank[name]; ok {
			return r
		}
		return len(canonicalProviders) + 1
	}
	providers := make([]string, 0, len(payload))
	for name := range payload {
		providers = append(providers, name)
	}
	sort.Slice(providers, func(i, j int) bool {
		ri, rj := rankOf(providers[i]), rankOf(providers[j])
		if ri != rj {
			return ri < rj
		}
		return providers[i] < providers[j]
	})

	entries := make([]CatalogEntry, 0, 512)
	seenFull := make(map[string]bool)
	seenBare := make(map[string]bool)
	for _, prov := range providers {
		models := payload[prov].Models
		keys := make([]string, 0, len(models))
		for k := range models {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		isPriority := rankOf(prov) < len(canonicalProviders)
		for _, k := range keys {
			m := models[k]
			id := strings.TrimSpace(m.ID)
			if id == "" {
				id = strings.TrimSpace(k)
			}
			if id == "" {
				continue
			}
			bare := strings.ToLower(id)
			full := strings.ToLower(prov) + "/" + bare
			if seenFull[full] || (!isPriority && seenBare[bare]) {
				continue
			}
			seenFull[full] = true
			seenBare[bare] = true
			efforts := make([]string, 0)
			seenEffort := map[string]bool{}
			for _, opt := range m.ReasoningOptions {
				if opt.Type != "effort" {
					continue
				}
				for _, v := range opt.Values {
					s := strings.TrimSpace(v)
					if s != "" && !seenEffort[s] {
						seenEffort[s] = true
						efforts = append(efforts, s)
					}
				}
			}
			inMods := filterModalities(m.Modalities.Input, allowedInputModalities)
			outMods := filterModalities(m.Modalities.Output, allowedOutputModalities)
			name := strings.TrimSpace(m.Name)
			if name == id {
				name = ""
			}
			entries = append(entries, CatalogEntry{
				Provider:         prov,
				ID:               id,
				Name:             name,
				ContextWindow:    m.Limit.Context,
				MaxOutput:        m.Limit.Output,
				ReasoningEfforts: efforts,
				InputModalities:  inMods,
				OutputModalities: outMods,
			})
		}
	}
	return entries, nil
}

func filterModalities(values []string, allowed map[string]bool) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, v := range values {
		s := strings.ToLower(strings.TrimSpace(v))
		if allowed[s] && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func encodeStringList(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeStringList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil
	}
	return values
}

func sanitizeEfforts(values []string) ([]string, bool) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, v := range values {
		s := strings.TrimSpace(v)
		if s == "" {
			continue
		}
		if len([]rune(s)) > 32 {
			return nil, false
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, true
}

func validateModalities(values []string, allowed map[string]bool) ([]string, bool) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, v := range values {
		s := strings.ToLower(strings.TrimSpace(v))
		if s == "" {
			continue
		}
		if !allowed[s] {
			return nil, false
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, true
}
