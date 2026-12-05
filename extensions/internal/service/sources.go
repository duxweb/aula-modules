package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"

	"github.com/duxweb/aula"
)

const sourcesSettingKey = "extensions.sources"
const maskedTokenValue = "••••••••"

// Source defines one configured software source (plugin/module index, skill index/GitHub repo, or MCP index).
type Source struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"` // all | plugin | skill | mcp
	URL     string `json:"url"`
	Token   string `json:"token,omitempty"`
	Enabled bool   `json:"enabled"`
}

// Service manages software sources and multi-source aggregation for the Extension Center.
type Service struct {
	Kit       *aula.Kit
	cacheOnce sync.Once
	cache     *marketIndexCache
}

func New(kit *aula.Kit) *Service {
	return &Service{
		Kit:   kit,
		cache: newMarketIndexCache(defaultMarketCacheTTL),
	}
}

func (s *Service) marketCache() *marketIndexCache {
	if s.cache != nil {
		return s.cache
	}
	s.cacheOnce.Do(func() {
		if s.cache == nil {
			s.cache = newMarketIndexCache(defaultMarketCacheTTL)
		}
	})
	return s.cache
}

// RawSources loads persisted software sources with unmasked tokens for server-side fetching.
func (s *Service) RawSources(ctx context.Context) ([]Source, error) {
	if s.Kit == nil || !s.Kit.HasHandler(aula.SettingsGet.Name()) {
		return nil, nil
	}
	values, err := aula.Request(ctx, s.Kit, aula.SettingsGet, aula.SettingValuesInput{Keys: []string{sourcesSettingKey}})
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(values[sourcesSettingKey])
	if raw == "" {
		return nil, nil
	}
	var list []Source
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, err
	}
	return list, nil
}

// MaskedSources returns configured sources with non-empty tokens replaced by a placeholder for safe UI editing.
func (s *Service) MaskedSources(ctx context.Context) ([]Source, error) {
	list, err := s.RawSources(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Source, len(list))
	for i, item := range list {
		out[i] = item
		if strings.TrimSpace(item.Token) != "" {
			out[i].Token = maskedTokenValue
		}
	}
	return out, nil
}

// SaveSources validates and persists configured software sources while preserving masked tokens.
func (s *Service) SaveSources(ctx context.Context, incoming []Source) ([]Source, error) {
	existing, err := s.RawSources(ctx)
	if err != nil {
		return nil, err
	}
	byURL := map[string]string{}
	for _, item := range existing {
		if item.URL != "" && item.Token != "" {
			byURL[item.URL] = item.Token
		}
	}
	clean := make([]Source, 0, len(incoming))
	for _, item := range incoming {
		rawURL := strings.TrimSpace(item.URL)
		if rawURL == "" {
			continue
		}
		if err := validateSourceURL(rawURL); err != nil {
			return nil, err
		}
		kind := strings.ToLower(strings.TrimSpace(item.Kind))
		switch kind {
		case "", "all", "plugin", "skill", "mcp":
			if kind == "" {
				kind = "all"
			}
		default:
			return nil, errors.New("unsupported source kind: " + kind)
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = rawURL
		}
		token := strings.TrimSpace(item.Token)
		if token == maskedTokenValue {
			token = byURL[rawURL]
		}
		clean = append(clean, Source{
			Name:    name,
			Kind:    kind,
			URL:     rawURL,
			Token:   token,
			Enabled: item.Enabled,
		})
	}
	encoded, err := json.Marshal(clean)
	if err != nil {
		return nil, err
	}
	if s.Kit == nil || !s.Kit.HasHandler(aula.SettingsSave.Name()) {
		return nil, errors.New("settings storage is unavailable")
	}
	if _, err := aula.Request(ctx, s.Kit, aula.SettingsSave, map[string]string{sourcesSettingKey: string(encoded)}); err != nil {
		return nil, err
	}
	s.InvalidateMarketCache()
	return s.MaskedSources(ctx)
}

func validateSourceURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("source URL is required")
	}
	// Allow GitHub shorthand owner/repo[/subpath]
	if !strings.Contains(trimmed, "://") && !strings.HasPrefix(trimmed, "/") {
		parts := strings.Split(strings.Trim(trimmed, "/"), "/")
		if len(parts) >= 2 && !strings.Contains(parts[0], ".") {
			return nil
		}
		return errors.New("enter an HTTP(S) URL or GitHub owner/repo path")
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("enter a valid HTTP(S) URL or GitHub owner/repo path")
	}
	return nil
}
