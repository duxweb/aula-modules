package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	knowledgeContract "github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/runa/ai/tool"
)

// ToolOption describes a registered tool for the assistant tool tree selector.
type ToolOption struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	LabelKey    string `json:"label_key,omitempty"`
	Description string `json:"description"`
	Group       string `json:"group"`
	Audience    string `json:"audience"`
	Risk        string `json:"risk"`
	Permission  string `json:"permission"`
}

// ListTools returns registered tools visible to the given assistant type ("admin" or "user").
// When assistantType is empty, returns all registered tools.
func (state *Service) ListTools(assistantType string) []ToolOption {
	registered := state.Kit.Tools().List()
	items := make([]ToolOption, 0, len(registered))
	for _, info := range registered {
		meta := state.Kit.ToolMeta(info.Name)
		if meta.System {
			continue
		}
		if assistantType != "" && !meta.Audience.Matches(assistantType) {
			continue
		}
		label := meta.Label
		if label == "" {
			label = info.Name
		}
		items = append(items, ToolOption{
			Name:        info.Name,
			Label:       label,
			LabelKey:    meta.LabelKey,
			Description: info.Description,
			Group:       meta.Group,
			Audience:    string(meta.Audience),
			Risk:        string(info.Risk),
			Permission:  info.Permission,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Group != items[j].Group {
			return items[i].Group < items[j].Group
		}
		return items[i].Name < items[j].Name
	})
	return items
}

// BuildToolRegistry assembles a fresh per-turn tool.Registry containing only:
// 1. Built-in tools explicitly allowed on the assistant (plus skill prerequisites) whose Audience matches assistant.Type;
// 2. The built-in skill.load tool when on-demand skills are attached;
// 3. Enabled MCP tools bound to the assistant.
// Every invoked tool receives aula.WithCaller(ctx, caller).
func (state *Service) BuildToolRegistry(ctx context.Context, assistant *model.Assistant, skills []model.Skill, caller aula.Caller) (*tool.Registry, error) {
	registry := tool.NewRegistry()
	assistantType := assistant.Type
	if assistantType == "" {
		assistantType = "admin"
	}

	explicitTools := decodeStringList(assistant.Tools)
	allowed := map[string]bool{}
	for _, name := range explicitTools {
		allowed[name] = true
	}
	baseIDs := decodeUint64List(assistant.KnowledgeBaseIDs)
	if len(baseIDs) > 0 {
		allowed["knowledge.search"] = true
		allowed["knowledge.toc"] = true
		allowed["knowledge.read"] = true
	}

	// Legacy compatibility: admin assistants created before tool whitelists existed
	// with empty Tools field (`""`) keep access to all admin-audience tools.
	legacyAllAdmin := assistantType == "admin" && strings.TrimSpace(assistant.Tools) == ""

	for _, info := range state.Kit.Tools().List() {
		meta := state.Kit.ToolMeta(info.Name)
		if !meta.Audience.Matches(assistantType) {
			continue
		}
		// Platform-managed system capabilities (such as admin.api.*) are always injected
		// for matching assistant types and governed by caller RBAC + approval policy.
		if !meta.System && !legacyAllAdmin && !allowed[info.Name] {
			continue
		}
		target := info
		if err := registry.Register(tool.Remote{
			Info: target,
			Handler: func(callCtx context.Context, input json.RawMessage) (json.RawMessage, error) {
				if len(baseIDs) > 0 && strings.HasPrefix(target.Name, "knowledge.") {
					callCtx = knowledgeContract.WithBaseSelection(callCtx, baseIDs)
				}
				return target.Invoke(aula.WithCaller(callCtx, caller), input)
			},
		}); err != nil {
			return nil, err
		}
	}

	// Attach pure-text skill reader tools (skill.load / skill.read_file) for bound skills.
	if err := state.registerSkillLoader(ctx, registry, skills); err != nil {
		return nil, err
	}

	// Attach bound MCP tools from enabled servers.
	if err := state.registerBoundMCPTools(ctx, registry, decodeStringList(assistant.MCPTools)); err != nil {
		return nil, err
	}
	return registry, nil
}

func decodeUint64List(raw string) []uint64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []uint64
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	seen := map[uint64]bool{}
	clean := make([]uint64, 0, len(out))
	for _, id := range out {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		clean = append(clean, id)
	}
	return clean
}
