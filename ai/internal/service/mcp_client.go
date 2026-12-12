package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/tool"
)

// ValidateMCPEndpoint verifies that an MCP server URL uses http or https with a valid host.
func ValidateMCPEndpoint(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("enter a valid http or https MCP endpoint")
	}
	return trimmed, nil
}

// EncryptHeaders encodes a header map as JSON for storage.
func (state *Service) EncryptHeaders(headers map[string]string) (string, error) {
	clean := map[string]string{}
	for k, v := range headers {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			clean[k] = v
		}
	}
	if len(clean) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DecryptHeaders decodes stored MCP server headers.
func (state *Service) DecryptHeaders(ciphertext string) (map[string]string, error) {
	if strings.TrimSpace(ciphertext) == "" {
		return map[string]string{}, nil
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(ciphertext), &out); err != nil {
		return nil, err
	}
	return out, nil
}

type mcpRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type mcpRemoteTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func (state *Service) mcpCall(ctx context.Context, server *model.MCPServer, headers map[string]string, sessionID string, reqBody mcpRPCRequest) (json.RawMessage, string, error) {
	timeout := time.Duration(server.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = time.Duration(state.MCPTimeoutSeconds(ctx)) * time.Second
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, sessionID, err
	}
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, server.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, sessionID, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	var client http.Client
	if state.AllowPrivateMCP {
		client = http.Client{Timeout: timeout, Transport: http.DefaultTransport}
	} else {
		client = http.Client{Timeout: timeout, Transport: aula.SafeHTTPTransport()}
	}
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if !state.AllowPrivateMCP {
			if _, err := aula.ValidatePublicURL(next.URL.String()); err != nil {
				return err
			}
		}
		if len(via) > 0 && !sameURLOrigin(via[0].URL.String(), next.URL.String()) {
			for k := range headers {
				next.Header.Del(k)
			}
			aula.StripSensitiveHeaders(next.Header)
			next.Header.Del("Mcp-Session-Id")
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, sessionID, err
	}
	defer resp.Body.Close()

	if nextSession := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); nextSession != "" {
		sessionID = nextSession
	}
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return nil, sessionID, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, sessionID, fmt.Errorf("MCP server returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	var rawJSON []byte
	if strings.Contains(contentType, "text/event-stream") {
		rawJSON, err = readLastSSEData(resp.Body)
		if err != nil {
			return nil, sessionID, err
		}
	} else {
		rawJSON, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return nil, sessionID, err
		}
	}
	if len(bytes.TrimSpace(rawJSON)) == 0 {
		return nil, sessionID, nil
	}
	var rpc mcpRPCResponse
	if err := json.Unmarshal(rawJSON, &rpc); err != nil {
		return nil, sessionID, fmt.Errorf("invalid MCP response: %w", err)
	}
	if rpc.Error != nil {
		return nil, sessionID, fmt.Errorf("MCP error (%d): %s", rpc.Error.Code, rpc.Error.Message)
	}
	return rpc.Result, sessionID, nil
}

func readLastSSEData(r io.Reader) ([]byte, error) {
	scanner := bufio.NewScanner(io.LimitReader(r, 4<<20))
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	var last []byte
	var current []string
	flush := func() {
		if len(current) > 0 {
			joined := strings.TrimSpace(strings.Join(current, "\n"))
			if joined != "" && joined != "[DONE]" {
				last = []byte(joined)
			}
			current = nil
		}
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "data:") {
			current = append(current, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	flush()
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return last, nil
}

func (state *Service) mcpSession(ctx context.Context, server *model.MCPServer, headers map[string]string) (string, error) {
	_, sid, err := state.mcpCall(ctx, server, headers, "", mcpRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params: map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "aula-ai", "version": "1.0.0"},
		},
	})
	if err != nil {
		return "", err
	}
	// Best-effort initialized notification; some lightweight servers omit it.
	_, sid, _ = state.mcpCall(ctx, server, headers, sid, mcpRPCRequest{
		JSONRPC: "2.0",
		Method:  "notifications/initialized",
	})
	return sid, nil
}

// SyncMCPServer connects to a remote MCP server, lists its tools, and upserts ai_mcp_tools.
func (state *Service) SyncMCPServer(ctx context.Context, serverID uint64) ([]model.MCPTool, error) {
	server, err := state.Kit.DB().Use[model.MCPServer]().SelectHidden("HeadersCiphertext").Where("ID", serverID).First(ctx)
	if err != nil {
		return nil, err
	}
	if server == nil {
		return nil, &Failure{Status: http.StatusNotFound, Code: "mcp_not_found", Message: "MCP server not found"}
	}
	headers, err := state.DecryptHeaders(server.HeadersCiphertext)
	if err != nil {
		return nil, err
	}
	sid, err := state.mcpSession(ctx, server, headers)
	if err != nil {
		_, _ = state.Kit.DB().Use[model.MCPServer]().Where("ID", server.ID).Update(ctx, oro.Map{"LastError": truncateString(err.Error(), 500)})
		return nil, &Failure{Status: http.StatusBadGateway, Code: "mcp_sync_failed", Message: err.Error()}
	}
	rawResult, _, err := state.mcpCall(ctx, server, headers, sid, mcpRPCRequest{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/list",
		Params:  map[string]any{},
	})
	if err != nil {
		_, _ = state.Kit.DB().Use[model.MCPServer]().Where("ID", server.ID).Update(ctx, oro.Map{"LastError": truncateString(err.Error(), 500)})
		return nil, &Failure{Status: http.StatusBadGateway, Code: "mcp_sync_failed", Message: err.Error()}
	}
	var payload struct {
		Tools []mcpRemoteTool `json:"tools"`
	}
	if err := json.Unmarshal(rawResult, &payload); err != nil {
		return nil, &Failure{Status: http.StatusBadGateway, Code: "mcp_sync_failed", Message: "Failed to parse MCP tools list"}
	}

	existingRows, err := state.Kit.DB().Use[model.MCPTool]().Where("ServerID", server.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	existing := map[string]*model.MCPTool{}
	for _, row := range existingRows {
		existing[row.Name] = row
	}
	seen := map[string]bool{}
	now := time.Now().UTC()
	for _, remote := range payload.Tools {
		name := strings.TrimSpace(remote.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		schemaStr := string(remote.InputSchema)
		if strings.TrimSpace(schemaStr) == "" || !json.Valid(remote.InputSchema) {
			schemaStr = `{"type":"object","properties":{}}`
		}
		if prev := existing[name]; prev != nil {
			if _, err := state.Kit.DB().Use[model.MCPTool]().Where("ID", prev.ID).Update(ctx, oro.Map{
				"Description": truncateString(remote.Description, 500),
				"InputSchema": schemaStr,
			}); err != nil {
				return nil, err
			}
		} else {
			if _, err := state.Kit.DB().Use[model.MCPTool]().Create(ctx, &model.MCPTool{
				ServerID:    server.ID,
				Name:        name,
				Description: truncateString(remote.Description, 500),
				InputSchema: schemaStr,
				Risk:        "read",
				Enabled:     true,
			}); err != nil {
				return nil, err
			}
		}
	}
	for name, prev := range existing {
		if !seen[name] {
			_, _ = state.Kit.DB().Use[model.MCPTool]().Where("ID", prev.ID).Delete(ctx)
		}
	}
	_, _ = state.Kit.DB().Use[model.MCPServer]().Where("ID", server.ID).Update(ctx, oro.Map{
		"LastSyncedAt": &now,
		"LastError":    "",
	})
	state.InvalidateAssistantMetaCache()

	updated, err := state.Kit.DB().Use[model.MCPTool]().Where("ServerID", server.ID).OrderBy("Name").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.MCPTool, 0, len(updated))
	for _, row := range updated {
		out = append(out, *row)
	}
	return out, nil
}

// InvokeMCPTool executes a single tool on an external MCP server and returns raw JSON output.
func (state *Service) InvokeMCPTool(ctx context.Context, server *model.MCPServer, headers map[string]string, toolName string, input json.RawMessage) (json.RawMessage, error) {
	sid, err := state.mcpSession(ctx, server, headers)
	if err != nil {
		return nil, err
	}
	args := map[string]any{}
	if len(bytes.TrimSpace(input)) > 0 {
		if err := json.Unmarshal(input, &args); err != nil {
			return nil, fmt.Errorf("mcp tool %q invalid JSON arguments: %w", toolName, err)
		}
	}
	result, _, err := state.mcpCall(ctx, server, headers, sid, mcpRPCRequest{
		JSONRPC: "2.0",
		ID:      3,
		Method:  "tools/call",
		Params: map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	})
	if err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return json.RawMessage(`{"ok":true}`), nil
	}
	return result, nil
}

// registerBoundMCPTools mounts selected `"<serverID>:<toolName>"` MCP tools into a per-turn registry.
func (state *Service) registerBoundMCPTools(ctx context.Context, registry *tool.Registry, bound []string) error {
	resolved, err := state.loadBoundMCPToolsCached(ctx, bound)
	if err != nil || len(resolved) == 0 {
		return err
	}
	for _, item := range resolved {
		var schema tool.Schema
		if err := json.Unmarshal([]byte(item.inputSchema), &schema); err != nil {
			_ = json.Unmarshal([]byte(`{"type":"object","properties":{}}`), &schema)
		}
		risk := tool.Read
		switch item.risk {
		case string(tool.Write):
			risk = tool.Write
		case string(tool.Destructive):
			risk = tool.Destructive
		}
		server := item.server
		headers := item.headers
		remoteName := item.remoteName
		if err := registry.Register(tool.Remote{
			Info: tool.Info{
				Name:        item.registeredName,
				Description: item.description,
				Permission:  "ai.mcp.invoke",
				Risk:        risk,
				InputSchema: &schema,
			},
			Handler: func(callCtx context.Context, input json.RawMessage) (json.RawMessage, error) {
				return state.InvokeMCPTool(callCtx, server, headers, remoteName, input)
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

func (state *Service) loadBoundMCPToolsCached(ctx context.Context, bound []string) ([]resolvedMCPTool, error) {
	if len(bound) == 0 {
		return nil, nil
	}
	key := strings.Join(bound, "\x00")
	tools, err := state.assistantMeta().mcp.GetOrLoad(ctx, key, func(ctx context.Context) ([]resolvedMCPTool, error) {
		ctx, cancel := context.WithTimeout(ctx, assistantMetaLoadTimeout)
		defer cancel()
		wanted := map[uint64]map[string]bool{}
		serverIDs := make([]any, 0)
		seenServer := map[uint64]bool{}
		for _, item := range bound {
			sidStr, toolName, ok := strings.Cut(item, ":")
			if !ok || toolName == "" {
				continue
			}
			sid, err := strconv.ParseUint(sidStr, 10, 64)
			if err != nil || sid == 0 {
				continue
			}
			if wanted[sid] == nil {
				wanted[sid] = map[string]bool{}
			}
			wanted[sid][toolName] = true
			if !seenServer[sid] {
				seenServer[sid] = true
				serverIDs = append(serverIDs, sid)
			}
		}
		if len(serverIDs) == 0 {
			return nil, nil
		}
		servers, err := state.Kit.DB().Use[model.MCPServer]().SelectHidden("HeadersCiphertext").Where("Enabled", true).Where(oro.Field("ID").In(serverIDs...)).Get(ctx)
		if err != nil {
			return nil, err
		}
		serverMap := map[uint64]*model.MCPServer{}
		headerMap := map[uint64]map[string]string{}
		for _, s := range servers {
			serverMap[s.ID] = s
			h, _ := state.DecryptHeaders(s.HeadersCiphertext)
			headerMap[s.ID] = h
		}
		if len(serverMap) == 0 {
			return nil, nil
		}
		mcpTools, err := state.Kit.DB().Use[model.MCPTool]().Where("Enabled", true).Where(oro.Field("ServerID").In(serverIDs...)).Get(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]resolvedMCPTool, 0, len(mcpTools))
		usedNames := map[string]int{}
		for _, item := range mcpTools {
			server := serverMap[item.ServerID]
			if server == nil || !wanted[item.ServerID][item.Name] {
				continue
			}
			desc := item.Description
			if desc == "" {
				desc = fmt.Sprintf("MCP tool %s on %s", item.Name, server.Name)
			}
			baseName := fmt.Sprintf("mcp_%d_%s", server.ID, sanitizeMCPToolName(item.Name))
			regName := baseName
			if n := usedNames[baseName]; n > 0 {
				regName = fmt.Sprintf("%s_%d", baseName, n+1)
			}
			usedNames[baseName]++
			out = append(out, resolvedMCPTool{
				server:         server,
				headers:        headerMap[server.ID],
				registeredName: regName,
				remoteName:     item.Name,
				description:    desc,
				risk:           item.Risk,
				inputSchema:    item.InputSchema,
			})
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return append([]resolvedMCPTool(nil), tools...), nil
}

func sanitizeMCPToolName(name string) string {
	var b strings.Builder
	prevSep := false
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevSep = false
		case r == '_' || r == '-' || r == '.':
			if b.Len() > 0 && !prevSep {
				b.WriteRune(r)
				prevSep = true
			}
		default:
			if b.Len() > 0 && !prevSep {
				b.WriteByte('_')
				prevSep = true
			}
		}
	}
	out := strings.Trim(b.String(), "_-.")
	if len(out) > 48 {
		out = strings.TrimRight(out[:48], "_-.")
	}
	if out == "" {
		return "tool"
	}
	return out
}

func truncateString(s string, max int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max])
}
