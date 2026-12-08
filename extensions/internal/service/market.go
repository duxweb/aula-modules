package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/market"
	"go.yaml.in/yaml/v4"
)

const defaultMarketCacheTTL = 60 * time.Second

type marketRefreshKey struct{}

// WithMarketRefresh returns a context that bypasses cached remote market index entries and refreshes them.
func WithMarketRefresh(ctx context.Context) context.Context {
	return context.WithValue(ctx, marketRefreshKey{}, true)
}

func shouldRefreshMarket(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(marketRefreshKey{}).(bool)
	return v
}

const defaultMarketCacheMaxEntries = 256

type marketIndexCache struct {
	jsonCache *aula.Cache[string, []byte]
	ghCache   *aula.Cache[string, []SkillMarketEntry]
}

func newMarketIndexCache(ttl time.Duration) *marketIndexCache {
	if ttl <= 0 {
		ttl = defaultMarketCacheTTL
	}
	return &marketIndexCache{
		jsonCache: aula.NewCache[string, []byte](defaultMarketCacheMaxEntries, ttl),
		ghCache:   aula.NewCache[string, []SkillMarketEntry](defaultMarketCacheMaxEntries, ttl),
	}
}

func (c *marketIndexCache) invalidate() {
	c.jsonCache.Clear()
	c.ghCache.Clear()
}

func marketCacheKey(kind, target, token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return kind + "|" + target + "|" + hex.EncodeToString(sum[:8])
}

func (c *marketIndexCache) getJSON(ctx context.Context, rawURL, token string, bypass bool, loader func(context.Context) ([]byte, error)) ([]byte, error) {
	key := marketCacheKey("json", rawURL, token)
	if bypass {
		c.jsonCache.Delete(key)
	}
	data, err := c.jsonCache.GetOrLoad(ctx, key, func(ctx context.Context) ([]byte, error) {
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		raw, err := loader(fetchCtx)
		if err != nil {
			return nil, err
		}
		return bytes.Clone(raw), nil
	})
	if err != nil {
		return nil, err
	}
	return bytes.Clone(data), nil
}

func (c *marketIndexCache) getGitHubSkills(ctx context.Context, gh githubRepoRef, token string, bypass bool, loader func(context.Context) ([]SkillMarketEntry, error)) ([]SkillMarketEntry, error) {
	target := gh.Owner + "/" + gh.Repo + "@" + gh.Ref + ":" + gh.Subpath
	key := marketCacheKey("gh", target, token)
	if bypass {
		c.ghCache.Delete(key)
	}
	items, err := c.ghCache.GetOrLoad(ctx, key, func(ctx context.Context) ([]SkillMarketEntry, error) {
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		loaded, err := loader(fetchCtx)
		if err != nil {
			return nil, err
		}
		return slices.Clone(loaded), nil
	})
	if err != nil {
		return nil, err
	}
	return slices.Clone(items), nil
}

// InvalidateMarketCache clears all cached remote market index responses.
func (s *Service) InvalidateMarketCache() {
	s.marketCache().invalidate()
}

func (s *Service) fetchJSONCached(ctx context.Context, rawURL, token string) ([]byte, error) {
	return s.marketCache().getJSON(ctx, rawURL, token, shouldRefreshMarket(ctx), func(fetchCtx context.Context) ([]byte, error) {
		return fetchJSON(fetchCtx, rawURL, token)
	})
}

func (s *Service) fetchGitHubSkillsCached(ctx context.Context, gh githubRepoRef, token string) ([]SkillMarketEntry, error) {
	return s.marketCache().getGitHubSkills(ctx, gh, token, shouldRefreshMarket(ctx), func(fetchCtx context.Context) ([]SkillMarketEntry, error) {
		return fetchGitHubSkills(fetchCtx, gh, token)
	})
}

// MarketHTTPClient can be overridden in tests to target httptest servers.
var MarketHTTPClient *http.Client

func safeHTTPClient() *http.Client {
	return SafeHTTPClient(20 * time.Second)
}

// SafeHTTPClient returns an SSRF-safe HTTP client that blocks non-public IP addresses.
func SafeHTTPClient(timeout time.Duration) *http.Client {
	if MarketHTTPClient != nil {
		return MarketHTTPClient
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return aula.NewSafeHTTPClient(timeout, 5)
}

type ModuleEntry struct {
	Name            string `json:"name"`
	Description     string `json:"description,omitempty"`
	Path            string `json:"path,omitempty"`
	Version         string `json:"version"`
	PluginAvailable bool   `json:"plugin_available"`
	DownloadURL     string `json:"-"`
	Included        bool   `json:"included"`
	Source          string `json:"source,omitempty"`
}

type SkillMarketEntry struct {
	Slug             string   `json:"slug"`
	Name             string   `json:"name"`
	Description      string   `json:"description,omitempty"`
	Version          string   `json:"version,omitempty"`
	URL              string   `json:"url"`
	Token            string   `json:"-"`
	Category         string   `json:"category,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	Source           string   `json:"source,omitempty"`
	Installed        bool     `json:"installed"`
	InstalledVersion string   `json:"installed_version,omitempty"`
}

type MCPMarketEntry struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Transport   string   `json:"transport"`
	Endpoint    string   `json:"endpoint"`
	AuthHint    string   `json:"auth_hint,omitempty"`
	Category    string   `json:"category,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Source      string   `json:"source,omitempty"`
	Installed   bool     `json:"installed"`
}

type SourceError struct {
	Source string `json:"source"`
	Error  string `json:"error"`
}

// FetchModules aggregates module and plugin entries from the built-in official index and all enabled plugin/all sources.
func (s *Service) FetchModules(ctx context.Context) ([]ModuleEntry, []SourceError) {
	var compiled []string
	defaultMarket := ""
	if rt := s.Kit.Plugins(); rt != nil {
		compiled = rt.CompiledModules()
		defaultMarket = rt.DefaultMarket()
	}
	var out []ModuleEntry
	var errs []SourceError
	seen := map[string]bool{}
	addEntry := func(srcName string, item market.Entry) {
		if item.Name == "" || seen[item.Name] {
			return
		}
		seen[item.Name] = true
		dl := item.DownloadURL()
		out = append(out, ModuleEntry{
			Name:            item.Name,
			Description:     item.Description,
			Path:            item.Path,
			Version:         item.Version,
			PluginAvailable: dl != "",
			DownloadURL:     dl,
			Included:        slices.Contains(compiled, item.Name),
			Source:          srcName,
		})
	}

	sources, _ := s.RawSources(ctx)
	for _, src := range sources {
		if !src.Enabled || (src.Kind != "all" && src.Kind != "plugin") {
			continue
		}
		if _, isGH := parseGitHubSource(src.URL); isGH && !strings.HasSuffix(strings.ToLower(src.URL), ".json") {
			continue
		}
		raw, err := s.fetchJSONCached(ctx, src.URL, src.Token)
		if err != nil {
			errs = append(errs, SourceError{Source: src.Name, Error: err.Error()})
			continue
		}
		entries, err := parseModuleIndex(raw)
		if err != nil {
			errs = append(errs, SourceError{Source: src.Name, Error: err.Error()})
			continue
		}
		for _, e := range entries {
			addEntry(src.Name, e)
		}
	}

	// Always include built-in official index as fallback/default entries.
	if official, err := market.Load(ctx, defaultMarket); err == nil {
		for _, e := range official {
			addEntry("Official", e)
		}
	} else {
		errs = append(errs, SourceError{Source: "Official", Error: err.Error()})
	}
	return out, errs
}

// FetchSkills aggregates pure-text skills from all enabled skill/all sources and marks installed status via aula.SkillsListRequest.
func (s *Service) FetchSkills(ctx context.Context) ([]SkillMarketEntry, []SourceError) {
	installedBySlug := map[string]aula.SkillSummary{}
	if s.Kit.HasHandler(aula.SkillsListRequest.Name()) {
		if list, err := aula.Request(ctx, s.Kit, aula.SkillsListRequest, struct{}{}); err == nil {
			for _, item := range list {
				installedBySlug[item.Slug] = item
			}
		}
	}

	var out []SkillMarketEntry
	var errs []SourceError
	seen := map[string]bool{}
	sources, _ := s.RawSources(ctx)
	for _, src := range sources {
		if !src.Enabled || (src.Kind != "all" && src.Kind != "skill") {
			continue
		}
		var entries []SkillMarketEntry
		var err error
		if gh, ok := parseGitHubSource(src.URL); ok && !strings.HasSuffix(strings.ToLower(src.URL), ".json") {
			entries, err = s.fetchGitHubSkillsCached(ctx, gh, src.Token)
		} else {
			var raw []byte
			raw, err = s.fetchJSONCached(ctx, src.URL, src.Token)
			if err == nil {
				entries, err = parseSkillIndex(raw)
			}
		}
		if err != nil {
			errs = append(errs, SourceError{Source: src.Name, Error: err.Error()})
			continue
		}
		for _, item := range entries {
			if item.Slug == "" || item.URL == "" || seen[item.Slug] {
				continue
			}
			seen[item.Slug] = true
			item.Source = src.Name
			item.Token = src.Token
			if inst, ok := installedBySlug[item.Slug]; ok {
				item.Installed = true
				item.InstalledVersion = inst.Version
			}
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, errs
}

// FetchMCP aggregates remote HTTP/SSE MCP server entries from all enabled mcp/all sources and marks installed status.
func (s *Service) FetchMCP(ctx context.Context) ([]MCPMarketEntry, []SourceError) {
	installedByEndpoint := map[string]bool{}
	if s.Kit.HasHandler(aula.MCPListRequest.Name()) {
		if list, err := aula.Request(ctx, s.Kit, aula.MCPListRequest, struct{}{}); err == nil {
			for _, item := range list {
				installedByEndpoint[strings.TrimRight(item.Endpoint, "/")] = true
			}
		}
	}
	var out []MCPMarketEntry
	var errs []SourceError
	seen := map[string]bool{}
	sources, _ := s.RawSources(ctx)
	for _, src := range sources {
		if !src.Enabled || (src.Kind != "all" && src.Kind != "mcp") {
			continue
		}
		if _, isGH := parseGitHubSource(src.URL); isGH && !strings.HasSuffix(strings.ToLower(src.URL), ".json") {
			continue
		}
		raw, err := s.fetchJSONCached(ctx, src.URL, src.Token)
		if err != nil {
			errs = append(errs, SourceError{Source: src.Name, Error: err.Error()})
			continue
		}
		entries, err := parseMCPIndex(raw)
		if err != nil {
			errs = append(errs, SourceError{Source: src.Name, Error: err.Error()})
			continue
		}
		for _, item := range entries {
			key := strings.TrimRight(strings.TrimSpace(item.Endpoint), "/")
			if key == "" || seen[key] || (!strings.HasPrefix(key, "http://") && !strings.HasPrefix(key, "https://")) {
				continue
			}
			seen[key] = true
			if item.Transport == "" {
				item.Transport = "streamable_http"
			}
			item.Source = src.Name
			item.Installed = installedByEndpoint[key]
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, errs
}

func fetchJSON(ctx context.Context, rawURL, token string) ([]byte, error) {
	if MarketHTTPClient == nil {
		if _, err := aula.ValidatePublicURL(rawURL); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Aula-Extensions-Market")
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	resp, err := safeHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 4<<20 {
		return nil, fmt.Errorf("index exceeds 4 MiB")
	}
	return data, nil
}

func parseModuleIndex(raw []byte) ([]market.Entry, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var list []market.Entry
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var obj struct {
		Plugins []market.Entry `json:"plugins"`
		Modules []market.Entry `json:"modules"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return append(obj.Plugins, obj.Modules...), nil
}

func parseSkillIndex(raw []byte) ([]SkillMarketEntry, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var list []SkillMarketEntry
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var obj struct {
		Skills []SkillMarketEntry `json:"skills"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return obj.Skills, nil
}

func parseMCPIndex(raw []byte) ([]MCPMarketEntry, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var list []MCPMarketEntry
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var obj struct {
		MCPServers []MCPMarketEntry `json:"mcp_servers"`
		MCP        []MCPMarketEntry `json:"mcp"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return append(obj.MCPServers, obj.MCP...), nil
}

type githubRepoRef struct {
	Owner   string
	Repo    string
	Ref     string
	Subpath string
}

func parseGitHubSource(raw string) (githubRepoRef, bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.Contains(trimmed, "://") && !strings.HasPrefix(trimmed, "/") {
		parts := strings.Split(strings.Trim(trimmed, "/"), "/")
		if len(parts) >= 2 && !strings.Contains(parts[0], ".") {
			r := githubRepoRef{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git"), Ref: "HEAD"}
			if len(parts) > 2 {
				r.Subpath = strings.Join(parts[2:], "/")
			}
			return r, true
		}
		return githubRepoRef{}, false
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Host != "github.com" && u.Host != "www.github.com") {
		return githubRepoRef{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return githubRepoRef{}, false
	}
	r := githubRepoRef{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git"), Ref: "HEAD"}
	if len(parts) >= 4 && parts[2] == "tree" {
		r.Ref = parts[3]
		if len(parts) > 4 {
			r.Subpath = strings.Join(parts[4:], "/")
		}
	}
	return r, true
}

func fetchGitHubSkills(ctx context.Context, gh githubRepoRef, token string) ([]SkillMarketEntry, error) {
	ref := gh.Ref
	if ref == "" {
		ref = "HEAD"
	}
	treeURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/git/trees/%s?recursive=1", url.PathEscape(gh.Owner), url.PathEscape(gh.Repo), url.PathEscape(ref))
	raw, err := fetchJSON(ctx, treeURL, token)
	if err != nil {
		return nil, err
	}
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	prefix := strings.Trim(gh.Subpath, "/")
	var out []SkillMarketEntry
	for _, node := range tree.Tree {
		if node.Type != "blob" || !strings.EqualFold(path.Base(node.Path), "SKILL.md") {
			continue
		}
		if prefix != "" && !strings.HasPrefix(node.Path, prefix+"/") && node.Path != prefix+"/SKILL.md" {
			continue
		}
		dir := path.Dir(node.Path)
		slug := path.Base(dir)
		if slug == "." || slug == "" {
			slug = gh.Repo
		}
		entry := SkillMarketEntry{
			Slug: strings.ToLower(slug),
			Name: slug,
			URL:  fmt.Sprintf("https://github.com/%s/%s/tree/%s/%s", gh.Owner, gh.Repo, ref, dir),
		}
		if dir == "." {
			entry.URL = fmt.Sprintf("https://github.com/%s/%s", gh.Owner, gh.Repo)
		}
		// Best-effort lightweight frontmatter read from raw GitHub content for name & description (capped at 30 skills).
		if len(out) < 30 {
			rawURL := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", gh.Owner, gh.Repo, ref, node.Path)
			if md, err := fetchJSON(ctx, rawURL, token); err == nil {
				applyFrontmatterMeta(&entry, string(md))
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

func applyFrontmatterMeta(entry *SkillMarketEntry, raw string) {
	text := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if !strings.HasPrefix(text, "---\n") {
		return
	}
	rest := text[4:]
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return
	}
	var meta struct {
		Slug        string `yaml:"slug"`
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Version     string `yaml:"version"`
	}
	if yaml.Unmarshal([]byte(rest[:idx]), &meta) == nil {
		if strings.TrimSpace(meta.Slug) != "" {
			entry.Slug = strings.ToLower(strings.TrimSpace(meta.Slug))
		}
		if strings.TrimSpace(meta.Name) != "" {
			entry.Name = strings.TrimSpace(meta.Name)
		}
		if strings.TrimSpace(meta.Description) != "" {
			entry.Description = strings.TrimSpace(meta.Description)
		}
		if strings.TrimSpace(meta.Version) != "" {
			entry.Version = strings.TrimSpace(meta.Version)
		}
	}
}
