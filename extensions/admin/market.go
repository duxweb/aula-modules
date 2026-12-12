package admin

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/extensions/internal/service"
	"github.com/duxweb/runa/route"
)

type moduleInstallInput struct {
	Name    string `json:"name" required:"true"`
	Version string `json:"version" required:"true"`
}

type skillMarketInstallInput struct {
	Slug      string `json:"slug"`
	URL       string `json:"url" required:"true"`
	Overwrite bool   `json:"overwrite"`
}

type mcpMarketInstallInput struct {
	Name       string            `json:"name" required:"true"`
	Transport  string            `json:"transport"`
	Endpoint   string            `json:"endpoint" required:"true"`
	Headers    map[string]string `json:"headers"`
	TimeoutSec int               `json:"timeout_sec"`
}

func (c controller) registerMarket() {
	g := c.kit.Admin().Resource("/extensions/market").Name("extensions.market")

	g.Get("list", "/modules", func(r *route.Context) error {
		ctx := r.Context()
		if q := r.Request().URL.Query().Get("refresh"); q == "1" || q == "true" {
			ctx = service.WithMarketRefresh(ctx)
		}
		items, errs := c.s.FetchModules(ctx)
		return r.JSON(map[string]any{"data": items, "meta": map[string]any{"total": len(items), "source_errors": errs}})
	}).Summary("List modules and plugins from configured sources").Schema(route.TypedSchema[empty, map[string]any]())

	g.Post("market_install", "/modules/install", func(r *route.Context) error {
		rt := c.kit.Plugins()
		if rt == nil {
			return r.Error(http.StatusBadRequest, "Process plugins are not enabled")
		}
		var req struct {
			Body moduleInstallInput `body:"json"`
		}
		if err := r.Bind(&req); err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		items, _ := c.s.FetchModules(r.Context())
		downloadURL := ""
		for _, item := range items {
			if item.Name == req.Body.Name && item.Version == req.Body.Version {
				downloadURL = item.DownloadURL
				break
			}
		}
		if downloadURL == "" {
			return r.Error(http.StatusBadRequest, "No plugin package is available for this version and platform")
		}
		if !strings.HasPrefix(downloadURL, "http://") && !strings.HasPrefix(downloadURL, "https://") {
			return r.Error(http.StatusBadRequest, "Plugin downloads require an HTTP or HTTPS URL")
		}
		httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, downloadURL, nil)
		if err != nil {
			return err
		}
		resp, err := service.SafeHTTPClient(2 * time.Minute).Do(httpReq)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("plugin download returned HTTP %d", resp.StatusCode)
		}
		res, err := rt.InstallExpected(r.Context(), io.LimitReader(resp.Body, 256<<20), req.Body.Name, req.Body.Version)
		if err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		return r.JSON(map[string]any{"data": res})
	}).Meta("labelKey", "extensions.action.marketInstall").Summary("Install a signed plugin from configured sources").Schema(route.TypedSchema[moduleInstallInput, map[string]any]())

	g.Get("skills", "/skills", func(r *route.Context) error {
		if !aula.Allowed(c.kit, r, "extensions.market.list") {
			return r.Error(http.StatusForbidden, "Permission denied")
		}
		if !c.kit.HasHandler(aula.SkillsInstallRequest.Name()) {
			return r.JSON(map[string]any{"data": []any{}, "meta": map[string]any{"available": false}})
		}
		ctx := r.Context()
		if q := r.Request().URL.Query().Get("refresh"); q == "1" || q == "true" {
			ctx = service.WithMarketRefresh(ctx)
		}
		items, errs := c.s.FetchSkills(ctx)
		return r.JSON(map[string]any{"data": items, "meta": map[string]any{"available": true, "total": len(items), "source_errors": errs}})
	}).SkipPermission().Summary("List pure-text skills from configured sources").Schema(route.TypedSchema[empty, map[string]any]())

	g.Post("skill_install", "/skills/install", func(r *route.Context) error {
		if !c.kit.HasHandler(aula.SkillsImportURLRequest.Name()) {
			return r.Error(http.StatusBadRequest, "AI module is not installed")
		}
		var req struct {
			Body skillMarketInstallInput `body:"json"`
		}
		if err := r.Bind(&req); err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		// Only attach a stored private token when the exact target URL matches a configured skill entry.
		token := ""
		targetURL := strings.TrimRight(strings.TrimSpace(req.Body.URL), "/")
		if targetURL != "" {
			if entries, _ := c.s.FetchSkills(r.Context()); len(entries) > 0 {
				for _, item := range entries {
					if strings.TrimRight(strings.TrimSpace(item.URL), "/") == targetURL {
						token = item.Token
						break
					}
				}
			}
		}
		slug := strings.ToLower(strings.TrimSpace(req.Body.Slug))
		if req.Body.Overwrite && slug == "" {
			return r.Error(http.StatusBadRequest, "A skill slug is required for updates")
		}
		res, err := aula.Request(r.Context(), c.kit, aula.SkillsImportURLRequest, aula.SkillURLImportInput{
			ExpectedSlug: slug,
			URL:          req.Body.URL,
			Token:        token,
			Overwrite:    req.Body.Overwrite,
		})
		if err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		return r.JSON(map[string]any{"data": res})
	}).Meta("labelKey", "extensions.action.skillInstall").Summary("Install a pure-text skill via the AI module").Schema(route.TypedSchema[skillMarketInstallInput, map[string]any]())

	g.Get("mcp", "/mcp", func(r *route.Context) error {
		if !aula.Allowed(c.kit, r, "extensions.market.list") {
			return r.Error(http.StatusForbidden, "Permission denied")
		}
		if !c.kit.HasHandler(aula.MCPInstallRequest.Name()) {
			return r.JSON(map[string]any{"data": []any{}, "meta": map[string]any{"available": false}})
		}
		ctx := r.Context()
		if q := r.Request().URL.Query().Get("refresh"); q == "1" || q == "true" {
			ctx = service.WithMarketRefresh(ctx)
		}
		items, errs := c.s.FetchMCP(ctx)
		return r.JSON(map[string]any{"data": items, "meta": map[string]any{"available": true, "total": len(items), "source_errors": errs}})
	}).SkipPermission().Summary("List remote HTTP/SSE MCP servers from configured sources").Schema(route.TypedSchema[empty, map[string]any]())

	g.Post("mcp_install", "/mcp/install", func(r *route.Context) error {
		if !c.kit.HasHandler(aula.MCPInstallRequest.Name()) {
			return r.Error(http.StatusBadRequest, "AI module is not installed")
		}
		var req struct {
			Body mcpMarketInstallInput `body:"json"`
		}
		if err := r.Bind(&req); err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		res, err := aula.Request(r.Context(), c.kit, aula.MCPInstallRequest, aula.MCPServerInstallInput{
			Name:       req.Body.Name,
			Transport:  req.Body.Transport,
			Endpoint:   req.Body.Endpoint,
			Headers:    req.Body.Headers,
			TimeoutSec: req.Body.TimeoutSec,
			Sync:       true,
		})
		if err != nil {
			return r.Error(http.StatusBadRequest, err)
		}
		return r.JSON(map[string]any{"data": res})
	}).Meta("labelKey", "extensions.action.mcpInstall").Summary("Connect a remote MCP server via the AI module").Schema(route.TypedSchema[mcpMarketInstallInput, map[string]any]())
}
