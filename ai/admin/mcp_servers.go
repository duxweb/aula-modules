package admin

import (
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

type mcpServerPayload struct {
	Name       string            `json:"name" required:"true" desc:"MCP server display name"`
	Transport  string            `json:"transport" required:"true" desc:"Transport type: streamable_http or sse"`
	Endpoint   string            `json:"endpoint" required:"true" desc:"MCP server HTTP/HTTPS endpoint URL"`
	Headers    map[string]string `json:"headers" desc:"Optional HTTP headers (encrypted at rest)"`
	TimeoutSec int               `json:"timeout_sec" desc:"Request timeout in seconds"`
	Enabled    *bool             `json:"enabled" desc:"Whether the MCP server is enabled"`
}

type mcpServerIDInput struct {
	ID uint64 `param:"id" desc:"MCP server ID"`
}

type mcpServerUpdateInput struct {
	ID uint64 `param:"id" desc:"MCP server ID"`
	mcpServerPayload
}

type mcpToolToggleInput struct {
	ID      uint64 `json:"id" required:"true" desc:"Synced MCP tool ID"`
	Risk    string `json:"risk" desc:"Tool risk level: read or write"`
	Enabled bool   `json:"enabled" desc:"Whether the synced tool is enabled"`
}

type mcpToolsUpdateInput struct {
	ID    uint64               `param:"id" desc:"MCP server ID"`
	Tools []mcpToolToggleInput `json:"tools" required:"true" desc:"List of tool settings to update"`
}

type mcpServerView struct {
	ID           uint64            `json:"id"`
	Name         string            `json:"name"`
	Transport    string            `json:"transport"`
	Endpoint     string            `json:"endpoint"`
	Headers      map[string]string `json:"headers,omitempty"`
	HasHeaders   bool              `json:"has_headers"`
	TimeoutSec   int               `json:"timeout_sec"`
	Enabled      bool              `json:"enabled"`
	LastSyncedAt *time.Time        `json:"last_synced_at,omitempty"`
	LastError    string            `json:"last_error,omitempty"`
	Tools        []model.MCPTool   `json:"tools"`
}

func registerMCPServers(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := kit.Permissions().Resource("ai.mcp-server", "MCP servers", "ai.mcpServers"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "ai.mcp-server.list",
		Path:     "/ai/mcp-servers",
		Module:   "pages/mcp-servers.js",
		Title:    "MCP servers",
		TitleKey: "ai.mcpServers",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("ai.mcp-server.list").Icon("plug-socket").Parent("ai.agents").Sort(30)); err != nil {
		return err
	}

	res := kit.Admin().Resource("/ai/mcp-servers").Name("ai.mcp-server")
	aula.TypedList(res, func(ctx *route.Context, _ *struct{}) (*map[string]any, error) {
		reveal := aula.Allowed(kit, ctx, "ai.mcp-server.edit")
		rows, err := state.Kit.DB().Use[model.MCPServer]().SelectHidden("HeadersCiphertext").OrderByDesc("ID").Get(ctx.Context())
		if err != nil {
			return nil, err
		}
		tools, err := state.Kit.DB().Use[model.MCPTool]().OrderBy("Name").Get(ctx.Context())
		if err != nil {
			return nil, err
		}
		byServer := map[uint64][]model.MCPTool{}
		for _, t := range tools {
			byServer[t.ServerID] = append(byServer[t.ServerID], *t)
		}
		out := make([]mcpServerView, 0, len(rows))
		for _, row := range rows {
			item := mcpServerView{
				ID:           row.ID,
				Name:         row.Name,
				Transport:    row.Transport,
				Endpoint:     row.Endpoint,
				HasHeaders:   row.HeadersCiphertext != "",
				TimeoutSec:   row.TimeoutSec,
				Enabled:      row.Enabled,
				LastSyncedAt: row.LastSyncedAt,
				LastError:    row.LastError,
				Tools:        byServer[row.ID],
			}
			if item.Tools == nil {
				item.Tools = []model.MCPTool{}
			}
			if reveal && row.HeadersCiphertext != "" {
				if decrypted, err := state.DecryptHeaders(row.HeadersCiphertext); err == nil {
					item.Headers = decrypted
				}
			}
			out = append(out, item)
		}
		resp := map[string]any{"data": out, "meta": map[string]int{"total": len(out)}}
		return &resp, nil
	}).Summary("List external MCP servers")

	aula.TypedPost(res, "create", "", func(ctx *route.Context, input *mcpServerPayload) (*map[string]any, error) {
		view, err := state.saveMCPServer(ctx, 0, *input)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": view}
		return &resp, nil
	}).Summary("Create an external MCP server")

	aula.TypedPost(res, "import_json", "/import-json", func(ctx *route.Context, input *struct {
		JSON string `json:"json" required:"true" desc:"Standard mcpServers JSON configuration"`
		Sync bool   `json:"sync" desc:"Sync remote tools immediately after import"`
	}) (*map[string]any, error) {
		parsed, err := service.ParseMCPConfigJSON(input.JSON)
		if err != nil {
			return nil, ctx.Error(http.StatusBadRequest, err)
		}
		imported := make([]aula.MCPServerInstallResult, 0, len(parsed.Servers))
		for _, srv := range parsed.Servers {
			srv.Sync = input.Sync
			item, err := state.UpsertMCPServer(ctx.Context(), srv)
			if err != nil {
				parsed.Skipped = append(parsed.Skipped, service.MCPImportSkipped{Name: srv.Name, Reason: err.Error()})
				continue
			}
			imported = append(imported, item)
		}
		resp := map[string]any{"data": map[string]any{"imported": imported, "skipped": parsed.Skipped}}
		return &resp, nil
	}).Meta("labelKey", "ai.action.importMCPJSON").Summary("Import remote HTTP/SSE MCP servers from JSON")

	aula.TypedPut(res, "edit", "/{id}", func(ctx *route.Context, input *mcpServerUpdateInput) (*map[string]any, error) {
		view, err := state.saveMCPServer(ctx, input.ID, input.mcpServerPayload)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": view}
		return &resp, nil
	}).Summary("Update an external MCP server")

	aula.TypedPost(res, "sync", "/{id}/sync", func(ctx *route.Context, in *mcpServerIDInput) (*map[string]any, error) {
		tools, err := state.SyncMCPServer(ctx.Context(), in.ID)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": tools, "count": len(tools)}
		return &resp, nil
	}).Meta("labelKey", "ai.action.syncMCP").Summary("Sync tools from an external MCP server")

	aula.TypedPut(res, "tools", "/{id}/tools", func(ctx *route.Context, input *mcpToolsUpdateInput) (*map[string]any, error) {
		serverID := input.ID
		server, err := state.Kit.DB().Use[model.MCPServer]().Where("ID", serverID).First(ctx.Context())
		if err != nil {
			return nil, err
		}
		if server == nil {
			return nil, ctx.Error(http.StatusNotFound, "MCP server not found")
		}
		for _, item := range input.Tools {
			risk := "read"
			switch item.Risk {
			case "write", "destructive":
				risk = item.Risk
			}
			_, err := state.Kit.DB().Use[model.MCPTool]().Where("ID", item.ID).Where("ServerID", serverID).Update(ctx.Context(), oro.Map{
				"Risk":    risk,
				"Enabled": item.Enabled,
			})
			if err != nil {
				return nil, err
			}
		}
		state.InvalidateAssistantMetaCache()
		rows, err := state.Kit.DB().Use[model.MCPTool]().Where("ServerID", serverID).OrderBy("Name").Get(ctx.Context())
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": rows}
		return &resp, nil
	}).Meta("labelKey", "ai.action.mcpTools").Summary("Update synced MCP tool settings")

	aula.TypedDelete(res, "delete", "/{id}", func(ctx *route.Context, in *mcpServerIDInput) (*map[string]any, error) {
		deleted, err := state.Kit.DB().Use[model.MCPServer]().Where("ID", in.ID).Delete(ctx.Context())
		if err != nil {
			return nil, err
		}
		if deleted == 0 {
			return nil, ctx.Error(http.StatusNotFound, "MCP server not found")
		}
		if _, err := state.Kit.DB().Use[model.MCPTool]().Where("ServerID", in.ID).Delete(ctx.Context()); err != nil {
			return nil, err
		}
		state.InvalidateAssistantMetaCache()
		resp := map[string]any{"deleted": true}
		return &resp, nil
	}).Summary("Delete an external MCP server")

	return nil
}

func (state *controller) saveMCPServer(ctx *route.Context, id uint64, input mcpServerPayload) (mcpServerView, error) {
	callCtx := ctx.Context()
	translate := state.Kit.Translator(ctx)
	var existing *model.MCPServer
	if id != 0 {
		var err error
		existing, err = state.Kit.DB().Use[model.MCPServer]().SelectHidden("HeadersCiphertext").Where("ID", id).First(callCtx)
		if err != nil {
			return mcpServerView{}, err
		}
		if existing == nil {
			return mcpServerView{}, &service.Failure{Status: http.StatusNotFound, Code: "mcp_not_found", Message: "MCP server not found"}
		}
		if input.Name == "" && input.Endpoint == "" && input.Enabled != nil {
			if _, err := state.Kit.DB().Use[model.MCPServer]().Where("ID", id).Update(callCtx, oro.Map{"Enabled": *input.Enabled}); err != nil {
				return mcpServerView{}, err
			}
			state.InvalidateAssistantMetaCache()
			existing.Enabled = *input.Enabled
			tools, _ := state.Kit.DB().Use[model.MCPTool]().Where("ServerID", id).OrderBy("Name").Get(callCtx)
			viewTools := make([]model.MCPTool, 0, len(tools))
			for _, t := range tools {
				viewTools = append(viewTools, *t)
			}
			return mcpServerView{ID: existing.ID, Name: existing.Name, Transport: existing.Transport, Endpoint: existing.Endpoint, HasHeaders: existing.HeadersCiphertext != "", TimeoutSec: existing.TimeoutSec, Enabled: existing.Enabled, LastSyncedAt: existing.LastSyncedAt, LastError: existing.LastError, Tools: viewTools}, nil
		}
	}

	invalid := map[string]string{}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		invalid["name"] = translate("ai.error.mcpName", "Enter a server name")
	}
	transport := strings.TrimSpace(input.Transport)
	if transport == "" {
		transport = "streamable_http"
	}
	if transport != "streamable_http" && transport != "sse" {
		invalid["transport"] = translate("ai.error.mcpTransport", "Choose streamable_http or sse")
	}
	endpoint, err := service.ValidateMCPEndpoint(input.Endpoint)
	if err != nil {
		invalid["endpoint"] = translate("ai.error.mcpEndpoint", "Enter a valid http or https MCP endpoint")
	}
	timeoutSec := input.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = state.MCPTimeoutSeconds(callCtx)
	}
	if timeoutSec < 3 || timeoutSec > 180 {
		invalid["timeout_sec"] = translate("ai.error.mcpTimeout", "Timeout must be between 3 and 180 seconds")
	}
	if len(invalid) > 0 {
		return mcpServerView{}, service.Invalid(invalid)
	}

	ciphertext := ""
	if existing != nil {
		ciphertext = existing.HeadersCiphertext
	}
	if input.Headers != nil {
		encrypted, err := state.EncryptHeaders(input.Headers)
		if err != nil {
			return mcpServerView{}, err
		}
		ciphertext = encrypted
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}

	if existing == nil {
		created, err := state.Kit.DB().Use[model.MCPServer]().Create(callCtx, &model.MCPServer{
			Name:              name,
			Transport:         transport,
			Endpoint:          endpoint,
			HeadersCiphertext: ciphertext,
			TimeoutSec:        timeoutSec,
			Enabled:           enabled,
		})
		if err != nil {
			return mcpServerView{}, err
		}
		state.InvalidateAssistantMetaCache()
		return mcpServerView{
			ID:         created.ID,
			Name:       created.Name,
			Transport:  created.Transport,
			Endpoint:   created.Endpoint,
			HasHeaders: ciphertext != "",
			TimeoutSec: created.TimeoutSec,
			Enabled:    created.Enabled,
			Tools:      []model.MCPTool{},
		}, nil
	}

	if _, err := state.Kit.DB().Use[model.MCPServer]().Where("ID", id).Update(callCtx, oro.Map{
		"Name":              name,
		"Transport":         transport,
		"Endpoint":          endpoint,
		"HeadersCiphertext": ciphertext,
		"TimeoutSec":        timeoutSec,
		"Enabled":           enabled,
	}); err != nil {
		return mcpServerView{}, err
	}
	state.InvalidateAssistantMetaCache()
	tools, _ := state.Kit.DB().Use[model.MCPTool]().Where("ServerID", id).OrderBy("Name").Get(callCtx)
	viewTools := make([]model.MCPTool, 0, len(tools))
	for _, t := range tools {
		viewTools = append(viewTools, *t)
	}
	return mcpServerView{
		ID:           id,
		Name:         name,
		Transport:    transport,
		Endpoint:     endpoint,
		HasHeaders:   ciphertext != "",
		TimeoutSec:   timeoutSec,
		Enabled:      enabled,
		LastSyncedAt: existing.LastSyncedAt,
		LastError:    existing.LastError,
		Tools:        viewTools,
	}, nil
}
