package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	aisearch "github.com/duxweb/runa/ai/search"
)

// WebSearchInput is the tool schema exposed to AI agents for web search.
type WebSearchInput struct {
	Query      string `json:"query" jsonschema:"required,description=Search query string"`
	Engine     string `json:"engine,omitempty" jsonschema:"description=Optional search engine ID, name, or driver key (omit to use default priority order with failover)"`
	MaxResults int    `json:"max_results,omitempty" jsonschema:"description=Maximum number of results to return (1-20)"`
	Language   string `json:"language,omitempty" jsonschema:"description=Optional language hint such as zh or en"`
	Topic      string `json:"topic,omitempty" jsonschema:"description=Optional topic hint such as general or news"`
	TimeRange  string `json:"time_range,omitempty" jsonschema:"description=Optional recency filter such as day, week, month, or year"`
}

// SearchEnginePayload describes create/update input for a configured search engine.
type SearchEnginePayload struct {
	Name       string `json:"name" desc:"Display name for this search engine"`
	Driver     string `json:"driver" desc:"Registered search driver key (e.g. duckduckgo, wikipedia, searxng, bing, exa, tavily, bocha, brave, serper)"`
	BaseURL    string `json:"base_url" desc:"Optional endpoint URL override (required for self-hosted drivers like searxng)"`
	APIKey     string `json:"api_key" desc:"API key or token (encrypted at rest; leave blank on update to keep existing key)"`
	Priority   *int   `json:"priority" desc:"Failover priority (smaller runs first; default 100)"`
	MaxResults *int   `json:"max_results" desc:"Default max results per query (1-20; default 5)"`
	TimeoutSec *int   `json:"timeout_sec" desc:"Request timeout in seconds (3-60; default 15)"`
	Options    string `json:"options" desc:"Optional JSON object of driver-specific parameters"`
	Enabled    *bool  `json:"enabled" desc:"Whether this engine is enabled"`
	IsDefault  *bool  `json:"is_default" desc:"Whether this engine is preferred first"`
}

// SearchEngineView is the API representation of a search engine (never exposes plaintext secrets).
type SearchEngineView struct {
	ID         uint64 `json:"id"`
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	DriverName string `json:"driver_label"`
	Free       bool   `json:"free"`
	BaseURL    string `json:"base_url,omitempty"`
	HasAPIKey  bool   `json:"has_api_key"`
	Priority   int    `json:"priority"`
	MaxResults int    `json:"max_results"`
	TimeoutSec int    `json:"timeout_sec"`
	Options    string `json:"options,omitempty"`
	Enabled    bool   `json:"enabled"`
	IsDefault  bool   `json:"is_default"`
	CreatedAt  string `json:"created_at,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// SearchTestResult reports live connectivity and sample hits from a search test.
type SearchTestResult struct {
	Provider   string            `json:"provider"`
	Engine     string            `json:"engine"`
	Query      string            `json:"query"`
	DurationMs int64             `json:"duration_ms"`
	Answer     string            `json:"answer,omitempty"`
	Results    []aisearch.Result `json:"results"`
}

// ListSearchDrivers returns metadata for all registered search drivers.
func (state *Service) ListSearchDrivers() []aisearch.DriverMeta {
	return state.Search.Metas()
}

func (state *Service) driverMetaMap() map[string]aisearch.DriverMeta {
	metas := state.Search.Metas()
	out := make(map[string]aisearch.DriverMeta, len(metas))
	for _, m := range metas {
		out[m.Name] = m
	}
	return out
}

func (state *Service) toSearchEngineView(row *model.SearchEngine, metas map[string]aisearch.DriverMeta) SearchEngineView {
	meta, ok := metas[row.Driver]
	label := row.Driver
	if ok && meta.Label != "" {
		label = meta.Label
	}
	view := SearchEngineView{
		ID:         row.ID,
		Name:       row.Name,
		Driver:     row.Driver,
		DriverName: label,
		Free:       meta.Free,
		BaseURL:    row.BaseURL,
		HasAPIKey:  strings.TrimSpace(row.APIKeyCiphertext) != "",
		Priority:   row.Priority,
		MaxResults: row.MaxResults,
		TimeoutSec: row.TimeoutSec,
		Options:    row.Options,
		Enabled:    row.Enabled,
		IsDefault:  row.IsDefault,
	}
	if !row.CreatedAt.IsZero() {
		view.CreatedAt = row.CreatedAt.UTC().Format(time.RFC3339)
	}
	if !row.UpdatedAt.IsZero() {
		view.UpdatedAt = row.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return view
}

func sameURLOrigin(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	if !strings.EqualFold(ua.Scheme, ub.Scheme) {
		return false
	}
	if !strings.EqualFold(ua.Hostname(), ub.Hostname()) {
		return false
	}
	defaultPort := func(scheme string) string {
		switch strings.ToLower(scheme) {
		case "http":
			return "80"
		case "https":
			return "443"
		default:
			return ""
		}
	}
	pa := ua.Port()
	if pa == "" {
		pa = defaultPort(ua.Scheme)
	}
	pb := ub.Port()
	if pb == "" {
		pb = defaultPort(ub.Scheme)
	}
	return pa == pb
}

// ListSearchEngines returns all configured search engines ordered by default, priority, and ID.
func (state *Service) ListSearchEngines(ctx context.Context) ([]SearchEngineView, error) {
	rows, err := state.Kit.DB().Use[model.SearchEngine]().SelectHidden("APIKeyCiphertext").Get(ctx)
	if err != nil {
		return nil, err
	}
	sortSearchEngines(rows)
	metas := state.driverMetaMap()
	views := make([]SearchEngineView, 0, len(rows))
	for _, row := range rows {
		views = append(views, state.toSearchEngineView(row, metas))
	}
	return views, nil
}

// GetSearchEngine loads one search engine by ID.
func (state *Service) GetSearchEngine(ctx context.Context, id uint64) (*SearchEngineView, error) {
	row, err := state.Kit.DB().Use[model.SearchEngine]().SelectHidden("APIKeyCiphertext").Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, inputError(http.StatusNotFound, "Search engine not found")
	}
	view := state.toSearchEngineView(row, state.driverMetaMap())
	return &view, nil
}

func (state *Service) validateSearchEnginePayload(payload SearchEnginePayload, existing *model.SearchEngine) (model.SearchEngine, error) {
	name := strings.TrimSpace(payload.Name)
	driverKey := strings.ToLower(strings.TrimSpace(payload.Driver))
	if driverKey == "" {
		return model.SearchEngine{}, inputError(http.StatusUnprocessableEntity, "Driver is required")
	}
	if _, ok := state.Search.Get(driverKey); !ok {
		return model.SearchEngine{}, inputError(http.StatusUnprocessableEntity, fmt.Sprintf("Unknown search driver: %s", driverKey))
	}
	meta := state.driverMetaMap()[driverKey]
	if name == "" {
		name = meta.Label
		if name == "" {
			name = driverKey
		}
	}
	baseURL := strings.TrimSpace(payload.BaseURL)
	if meta.RequiresBaseURL && baseURL == "" {
		return model.SearchEngine{}, inputError(http.StatusUnprocessableEntity, "Base URL is required for this driver")
	}
	rawKey := strings.TrimSpace(payload.APIKey)
	ciphertext := ""
	if existing != nil {
		ciphertext = existing.APIKeyCiphertext
	}
	if rawKey != "" {
		enc, err := state.Secrets.Encrypt(rawKey)
		if err != nil {
			return model.SearchEngine{}, err
		}
		ciphertext = enc
	}
	if meta.RequiresKey && ciphertext == "" {
		return model.SearchEngine{}, inputError(http.StatusUnprocessableEntity, "API key is required for this driver")
	}
	priority := 100
	if existing != nil && existing.Priority > 0 {
		priority = existing.Priority
	}
	if payload.Priority != nil {
		priority = *payload.Priority
	}
	if priority < 0 {
		priority = 0
	}
	maxResults := 5
	if existing != nil && existing.MaxResults > 0 {
		maxResults = existing.MaxResults
	}
	if payload.MaxResults != nil {
		maxResults = *payload.MaxResults
	}
	if maxResults < 1 {
		maxResults = 1
	}
	if maxResults > 20 {
		maxResults = 20
	}
	timeoutSec := 15
	if existing != nil && existing.TimeoutSec > 0 {
		timeoutSec = existing.TimeoutSec
	}
	if payload.TimeoutSec != nil {
		timeoutSec = *payload.TimeoutSec
	}
	if timeoutSec < 3 {
		timeoutSec = 3
	}
	if timeoutSec > 60 {
		timeoutSec = 60
	}
	optsRaw := strings.TrimSpace(payload.Options)
	if optsRaw != "" {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(optsRaw), &parsed); err != nil {
			return model.SearchEngine{}, inputError(http.StatusUnprocessableEntity, "Options must be a valid JSON object")
		}
	}
	enabled := true
	if existing != nil {
		enabled = existing.Enabled
	}
	if payload.Enabled != nil {
		enabled = *payload.Enabled
	}
	isDefault := false
	if existing != nil {
		isDefault = existing.IsDefault
	}
	if payload.IsDefault != nil {
		isDefault = *payload.IsDefault
	}
	return model.SearchEngine{
		Name:             name,
		Driver:           driverKey,
		BaseURL:          baseURL,
		APIKeyCiphertext: ciphertext,
		Priority:         priority,
		MaxResults:       maxResults,
		TimeoutSec:       timeoutSec,
		Options:          optsRaw,
		Enabled:          enabled,
		IsDefault:        isDefault,
	}, nil
}

// CreateSearchEngine creates a new search engine configuration.
func (state *Service) CreateSearchEngine(ctx context.Context, payload SearchEnginePayload) (*SearchEngineView, error) {
	item, err := state.validateSearchEnginePayload(payload, nil)
	if err != nil {
		return nil, err
	}
	if item.IsDefault {
		_, _ = state.Kit.DB().Use[model.SearchEngine]().Where("IsDefault", true).Update(ctx, oro.Map{"IsDefault": false})
	}
	created, err := state.Kit.DB().Use[model.SearchEngine]().Create(ctx, &item)
	if err != nil {
		return nil, err
	}
	view := state.toSearchEngineView(created, state.driverMetaMap())
	return &view, nil
}

// UpdateSearchEngine updates an existing search engine configuration.
func (state *Service) UpdateSearchEngine(ctx context.Context, id uint64, payload SearchEnginePayload) (*SearchEngineView, error) {
	existing, err := state.Kit.DB().Use[model.SearchEngine]().SelectHidden("APIKeyCiphertext").Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, inputError(http.StatusNotFound, "Search engine not found")
	}
	item, err := state.validateSearchEnginePayload(payload, existing)
	if err != nil {
		return nil, err
	}
	if item.IsDefault {
		_, _ = state.Kit.DB().Use[model.SearchEngine]().Where("ID", "!=", id).Where("IsDefault", true).Update(ctx, oro.Map{"IsDefault": false})
	}
	if _, err := state.Kit.DB().Use[model.SearchEngine]().Where("ID", id).Update(ctx, oro.Map{
		"Name":             item.Name,
		"Driver":           item.Driver,
		"BaseURL":          item.BaseURL,
		"APIKeyCiphertext": item.APIKeyCiphertext,
		"Priority":         item.Priority,
		"MaxResults":       item.MaxResults,
		"TimeoutSec":       item.TimeoutSec,
		"Options":          item.Options,
		"Enabled":          item.Enabled,
		"IsDefault":        item.IsDefault,
	}); err != nil {
		return nil, err
	}
	return state.GetSearchEngine(ctx, id)
}

// DeleteSearchEngine deletes a search engine by ID.
func (state *Service) DeleteSearchEngine(ctx context.Context, id uint64) error {
	existing, err := state.Kit.DB().Use[model.SearchEngine]().Where("ID", id).First(ctx)
	if err != nil {
		return err
	}
	if existing == nil {
		return inputError(http.StatusNotFound, "Search engine not found")
	}
	_, err = state.Kit.DB().Use[model.SearchEngine]().Where("ID", id).Delete(ctx)
	return err
}

func (state *Service) runSearchEngine(ctx context.Context, row *model.SearchEngine, req aisearch.Request) (*aisearch.Response, error) {
	apiKey := ""
	if strings.TrimSpace(row.APIKeyCiphertext) != "" {
		plain, err := state.Secrets.Decrypt(row.APIKeyCiphertext)
		if err != nil {
			return nil, fmt.Errorf("search engine %s secret decrypt failed: %w", row.Name, err)
		}
		apiKey = plain
	}
	var opts map[string]any
	if strings.TrimSpace(row.Options) != "" {
		_ = json.Unmarshal([]byte(row.Options), &opts)
	}
	if req.MaxResults <= 0 {
		req.MaxResults = row.MaxResults
	}
	if req.MaxResults <= 0 {
		req.MaxResults = 5
	}
	timeout := time.Duration(row.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return state.Search.Search(ctx, aisearch.Config{
		Driver:  row.Driver,
		APIKey:  apiKey,
		BaseURL: row.BaseURL,
		Timeout: timeout,
		Options: opts,
	}, req)
}

// TestSearchEngine executes a live search query against a saved search engine.
func (state *Service) TestSearchEngine(ctx context.Context, id uint64, query string) (*SearchTestResult, error) {
	row, err := state.Kit.DB().Use[model.SearchEngine]().SelectHidden("APIKeyCiphertext").Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, inputError(http.StatusNotFound, "Search engine not found")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		query = "Go programming language"
	}
	started := time.Now()
	resp, err := state.runSearchEngine(ctx, row, aisearch.Request{Query: query, MaxResults: min(row.MaxResults, 5)})
	if err != nil {
		return nil, err
	}
	return &SearchTestResult{
		Provider:   resp.Provider,
		Engine:     row.Name,
		Query:      resp.Query,
		DurationMs: time.Since(started).Milliseconds(),
		Answer:     resp.Answer,
		Results:    resp.Results,
	}, nil
}

// TestSearchEngineDraft tests an unsaved search engine payload (optionally reusing stored key by id).
func (state *Service) TestSearchEngineDraft(ctx context.Context, id uint64, payload SearchEnginePayload, query string) (*SearchTestResult, error) {
	var existing *model.SearchEngine
	if id != 0 {
		found, err := state.Kit.DB().Use[model.SearchEngine]().SelectHidden("APIKeyCiphertext").Where("ID", id).First(ctx)
		if err != nil {
			return nil, err
		}
		existing = found
	}
	if existing != nil && strings.TrimSpace(payload.APIKey) == "" && strings.TrimSpace(existing.APIKeyCiphertext) != "" {
		nextURL := strings.TrimSpace(payload.BaseURL)
		prevURL := strings.TrimSpace(existing.BaseURL)
		if nextURL != prevURL && !sameURLOrigin(prevURL, nextURL) {
			return nil, inputError(http.StatusBadRequest, "API key must be re-entered when changing base URL origin")
		}
	}
	item, err := state.validateSearchEnginePayload(payload, existing)
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		query = "Go programming language"
	}
	started := time.Now()
	resp, err := state.runSearchEngine(ctx, &item, aisearch.Request{Query: query, MaxResults: min(item.MaxResults, 5)})
	if err != nil {
		return nil, err
	}
	return &SearchTestResult{
		Provider:   resp.Provider,
		Engine:     item.Name,
		Query:      resp.Query,
		DurationMs: time.Since(started).Milliseconds(),
		Answer:     resp.Answer,
		Results:    resp.Results,
	}, nil
}

// WebSearch runs a search across enabled search engines with automatic failover.
func (state *Service) WebSearch(ctx context.Context, input WebSearchInput) (*aisearch.Response, error) {
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, errors.New("web.search: query is required")
	}
	rows, err := state.Kit.DB().Use[model.SearchEngine]().SelectHidden("APIKeyCiphertext").Where("Enabled", true).Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("no search engine is configured or enabled; add one under AI -> Search engines (free options like DuckDuckGo or Wikipedia require no API key)")
	}
	sortSearchEngines(rows)
	if target := strings.TrimSpace(input.Engine); target != "" {
		rows = prioritizeSearchEngine(rows, target)
	}
	req := aisearch.Request{
		Query:      query,
		MaxResults: input.MaxResults,
		Language:   strings.TrimSpace(input.Language),
		Topic:      strings.TrimSpace(input.Topic),
		TimeRange:  strings.TrimSpace(input.TimeRange),
	}
	var errs []string
	for _, row := range rows {
		resp, err := state.runSearchEngine(ctx, row, req)
		if err == nil {
			return resp, nil
		}
		errs = append(errs, fmt.Sprintf("%s (%s): %v", row.Name, row.Driver, err))
	}
	return nil, fmt.Errorf("all enabled search engines failed: %s", strings.Join(errs, "; "))
}

// WebSearchTool is the typed agent tool handler for `web.search`.
func (state *Service) WebSearchTool(ctx context.Context, input WebSearchInput) (*aisearch.Response, error) {
	return state.WebSearch(ctx, input)
}

func sortSearchEngines(rows []*model.SearchEngine) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].IsDefault != rows[j].IsDefault {
			return rows[i].IsDefault
		}
		if rows[i].Priority != rows[j].Priority {
			return rows[i].Priority < rows[j].Priority
		}
		return rows[i].ID < rows[j].ID
	})
}

func prioritizeSearchEngine(rows []*model.SearchEngine, target string) []*model.SearchEngine {
	lower := strings.ToLower(target)
	targetID, _ := strconv.ParseUint(target, 10, 64)
	matched := make([]*model.SearchEngine, 0, len(rows))
	rest := make([]*model.SearchEngine, 0, len(rows))
	for _, row := range rows {
		if (targetID != 0 && row.ID == targetID) || strings.EqualFold(row.Name, target) || strings.ToLower(row.Driver) == lower {
			matched = append(matched, row)
		} else {
			rest = append(rest, row)
		}
	}
	return append(matched, rest...)
}
