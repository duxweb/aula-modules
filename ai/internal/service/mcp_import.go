package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

// MCPImportSkipped records an entry skipped during JSON import (e.g. local desktop stdio command).
type MCPImportSkipped struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// ParsedMCPConfig holds validated HTTP/SSE MCP server definitions extracted from a JSON config.
type ParsedMCPConfig struct {
	Servers []aula.MCPServerInstallInput `json:"servers"`
	Skipped []MCPImportSkipped           `json:"skipped,omitempty"`
}

type rawMCPEntry struct {
	Name       string            `json:"name"`
	URL        string            `json:"url"`
	Endpoint   string            `json:"endpoint"`
	ServerURL  string            `json:"serverUrl"`
	Transport  string            `json:"transport"`
	Type       string            `json:"type"`
	Command    string            `json:"command"`
	Headers    map[string]string `json:"headers"`
	TimeoutSec int               `json:"timeout_sec"`
}

// ParseMCPConfigJSON parses either {"mcpServers": {...}} or a single remote MCP server JSON object.
// Local stdio/command desktop entries are skipped with a clear reason since web servers connect only via HTTP/SSE.
func ParseMCPConfigJSON(raw string) (ParsedMCPConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedMCPConfig{}, errors.New("paste MCP JSON configuration")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return ParsedMCPConfig{}, errors.New("invalid JSON format")
	}
	out := ParsedMCPConfig{}
	parseEntry := func(name string, item rawMCPEntry) {
		if name == "" {
			name = strings.TrimSpace(item.Name)
		}
		if name == "" {
			name = "MCP Server"
		}
		endpoint := strings.TrimSpace(item.URL)
		if endpoint == "" {
			endpoint = strings.TrimSpace(item.Endpoint)
		}
		if endpoint == "" {
			endpoint = strings.TrimSpace(item.ServerURL)
		}
		if endpoint == "" && strings.TrimSpace(item.Command) != "" {
			out.Skipped = append(out.Skipped, MCPImportSkipped{Name: name, Reason: "local stdio command is not supported on web servers"})
			return
		}
		cleanEndpoint, err := ValidateMCPEndpoint(endpoint)
		if err != nil {
			out.Skipped = append(out.Skipped, MCPImportSkipped{Name: name, Reason: err.Error()})
			return
		}
		transport := strings.ToLower(strings.TrimSpace(item.Transport))
		if transport == "" {
			transport = strings.ToLower(strings.TrimSpace(item.Type))
		}
		switch transport {
		case "sse":
			transport = "sse"
		case "", "http", "streamable_http", "streamable-http", "streamablehttp":
			transport = "streamable_http"
		default:
			out.Skipped = append(out.Skipped, MCPImportSkipped{Name: name, Reason: "unsupported transport " + transport})
			return
		}
		timeout := item.TimeoutSec
		if timeout <= 0 {
			timeout = 30
		}
		out.Servers = append(out.Servers, aula.MCPServerInstallInput{
			Name:       name,
			Transport:  transport,
			Endpoint:   cleanEndpoint,
			Headers:    item.Headers,
			TimeoutSec: timeout,
			Sync:       true,
		})
	}

	if serversRaw, ok := root["mcpServers"]; ok {
		var mapping map[string]rawMCPEntry
		if err := json.Unmarshal(serversRaw, &mapping); err != nil {
			return ParsedMCPConfig{}, errors.New("invalid mcpServers object")
		}
		names := make([]string, 0, len(mapping))
		for k := range mapping {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			parseEntry(k, mapping[k])
		}
	} else {
		var single rawMCPEntry
		if err := json.Unmarshal([]byte(trimmed), &single); err != nil {
			return ParsedMCPConfig{}, errors.New("invalid MCP server JSON")
		}
		parseEntry(single.Name, single)
	}
	if len(out.Servers) == 0 && len(out.Skipped) == 0 {
		return out, errors.New("no MCP servers found in JSON")
	}
	return out, nil
}

// UpsertMCPServer creates or updates a remote MCP server by endpoint (or name) and optionally syncs its tools.
func (state *Service) UpsertMCPServer(ctx context.Context, in aula.MCPServerInstallInput) (aula.MCPServerInstallResult, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return aula.MCPServerInstallResult{}, errors.New("MCP server name is required")
	}
	endpoint, err := ValidateMCPEndpoint(in.Endpoint)
	if err != nil {
		return aula.MCPServerInstallResult{}, err
	}
	transport := strings.TrimSpace(in.Transport)
	if transport == "" {
		transport = "streamable_http"
	}
	if transport != "streamable_http" && transport != "sse" {
		return aula.MCPServerInstallResult{}, errors.New("transport must be streamable_http or sse")
	}
	timeout := in.TimeoutSec
	if timeout <= 0 {
		timeout = 30
	}
	if timeout > 300 {
		timeout = 300
	}
	cipher, err := state.EncryptHeaders(in.Headers)
	if err != nil {
		return aula.MCPServerInstallResult{}, err
	}
	endpoint = strings.TrimRight(endpoint, "/")
	existing, err := state.Kit.DB().Use[model.MCPServer]().Where("Endpoint", endpoint).First(ctx)
	if err != nil {
		return aula.MCPServerInstallResult{}, err
	}
	var server *model.MCPServer
	if existing == nil {
		created, err := state.Kit.DB().Use[model.MCPServer]().Create(ctx, &model.MCPServer{
			Name:              name,
			Transport:         transport,
			Endpoint:          endpoint,
			HeadersCiphertext: cipher,
			TimeoutSec:        timeout,
			Enabled:           true,
		})
		if err != nil {
			return aula.MCPServerInstallResult{}, err
		}
		server = created
	} else {
		updates := oro.Map{
			"Name":       name,
			"Transport":  transport,
			"TimeoutSec": timeout,
			"Enabled":    true,
		}
		if cipher != "" {
			updates["HeadersCiphertext"] = cipher
		}
		if _, err := state.Kit.DB().Use[model.MCPServer]().Where("ID", existing.ID).Update(ctx, updates); err != nil {
			return aula.MCPServerInstallResult{}, err
		}
		server, err = state.Kit.DB().Use[model.MCPServer]().Where("ID", existing.ID).First(ctx)
		if err != nil {
			return aula.MCPServerInstallResult{}, err
		}
	}
	if server == nil {
		return aula.MCPServerInstallResult{}, errors.New("MCP server record unavailable after upsert")
	}
	state.InvalidateAssistantMetaCache()
	result := aula.MCPServerInstallResult{ID: server.ID, Name: server.Name, Endpoint: server.Endpoint}
	if in.Sync {
		tools, syncErr := state.SyncMCPServer(ctx, server.ID)
		if syncErr != nil {
			result.SyncError = syncErr.Error()
		} else {
			result.ToolCount = len(tools)
		}
	}
	return result, nil
}

// RegisterExtensionContracts exposes optional skill and MCP install/list contracts so
// pluggable modules such as aula-modules/extensions can integrate without importing ai.
func (state *Service) RegisterExtensionContracts(kit *aula.Kit) error {
	if err := aula.Handle(kit, aula.SkillsListRequest, func(ctx context.Context, _ struct{}) ([]aula.SkillSummary, error) {
		rows, err := state.Kit.DB().Use[model.Skill]().
			Select("ID", "Slug", "Name", "Description", "Version", "SourceType", "SourceURL", "SourceRef", "Enabled").
			OrderByDesc("ID").Get(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]aula.SkillSummary, 0, len(rows))
		for _, row := range rows {
			out = append(out, aula.SkillSummary{
				ID:          row.ID,
				Slug:        row.Slug,
				Name:        row.Name,
				Description: row.Description,
				Version:     row.Version,
				SourceType:  row.SourceType,
				SourceURL:   row.SourceURL,
				SourceRef:   row.SourceRef,
				Enabled:     row.Enabled,
			})
		}
		return out, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.SkillsInstallRequest, func(ctx context.Context, in aula.SkillInstallInput) (aula.SkillInstallResult, error) {
		return state.SaveSkillPackage(ctx, in)
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.SkillsImportURLRequest, func(ctx context.Context, in aula.SkillURLImportInput) (aula.SkillInstallResult, error) {
		parsed, err := ImportSkillFromURL(ctx, in.URL, in.Token)
		if err != nil {
			return aula.SkillInstallResult{}, err
		}
		files := make([]aula.SkillFileInput, 0, len(parsed.Files))
		for _, f := range parsed.Files {
			files = append(files, aula.SkillFileInput{Path: f.Path, Content: f.Content})
		}
		res, err := state.SaveSkillPackage(ctx, aula.SkillInstallInput{
			Slug:        parsed.Slug,
			Name:        parsed.Name,
			Description: parsed.Description,
			Content:     parsed.Content,
			InjectMode:  parsed.InjectMode,
			Icon:        parsed.Icon,
			Color:       parsed.Color,
			SourceType:  "market",
			SourceURL:   parsed.SourceURL,
			SourceRef:   parsed.SourceRef,
			Version:     parsed.Version,
			Files:       files,
			Overwrite:   in.Overwrite,
		})
		if err != nil {
			return aula.SkillInstallResult{}, err
		}
		res.SkippedScripts = append(parsed.SkippedScripts, res.SkippedScripts...)
		return res, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.MCPListRequest, func(ctx context.Context, _ struct{}) ([]aula.MCPServerSummary, error) {
		rows, err := state.Kit.DB().Use[model.MCPServer]().OrderByDesc("ID").Get(ctx)
		if err != nil {
			return nil, err
		}
		tools, err := state.Kit.DB().Use[model.MCPTool]().Select("ServerID").Get(ctx)
		if err != nil {
			return nil, err
		}
		counts := map[uint64]int{}
		for _, t := range tools {
			counts[t.ServerID]++
		}
		out := make([]aula.MCPServerSummary, 0, len(rows))
		for _, row := range rows {
			out = append(out, aula.MCPServerSummary{
				ID:        row.ID,
				Name:      row.Name,
				Transport: row.Transport,
				Endpoint:  row.Endpoint,
				Enabled:   row.Enabled,
				ToolCount: counts[row.ID],
			})
		}
		return out, nil
	}); err != nil {
		return err
	}
	return aula.Handle(kit, aula.MCPInstallRequest, func(ctx context.Context, in aula.MCPServerInstallInput) (aula.MCPServerInstallResult, error) {
		return state.UpsertMCPServer(ctx, in)
	})
}
