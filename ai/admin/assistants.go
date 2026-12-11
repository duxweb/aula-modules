package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	knowledgeContract "github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/route"
)

var assistantColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type assistantModelInput struct {
	ModelID         uint64 `json:"model_id" required:"true" desc:"Model ID"`
	Weight          int    `json:"weight" desc:"Routing weight for weighted strategy"`
	ReasoningEffort string `json:"reasoning_effort" desc:"Reasoning effort level (e.g. low, medium, high)"`
	Enabled         *bool  `json:"enabled" desc:"Whether this model route is enabled"`
}

type assistantPayload struct {
	Name             string                `json:"name" required:"true" desc:"Assistant display name"`
	Icon             string                `json:"icon" desc:"HugeIcons icon name"`
	Color            string                `json:"color" desc:"Hex theme color (e.g. #3b82f6)"`
	Type             string                `json:"type" desc:"Assistant type: admin or user"`
	Description      string                `json:"description" desc:"Short description of the assistant's role"`
	Instruction      string                `json:"instruction" desc:"Custom system prompt / supplementary instructions"`
	ModelStrategy    string                `json:"model_strategy" desc:"Model routing strategy: failover or weighted"`
	Models           []assistantModelInput `json:"models" desc:"Ordered list of model routes"`
	ModelID          uint64                `json:"model_id" desc:"Primary chat model ID (shorthand when models is omitted)"`
	Tools            *[]string             `json:"tools" desc:"Allowed built-in tool names (empty array on admin assistant follows RBAC permissions)"`
	SkillIDs         []uint64              `json:"skill_ids" desc:"Attached skill IDs"`
	MCPTools         []string              `json:"mcp_tools" desc:"Bound MCP tool identifiers (serverID:toolName)"`
	KnowledgeBaseIDs []uint64              `json:"knowledge_base_ids" desc:"Bound knowledge base IDs"`
	ApprovalMode     string                `json:"approval_mode" desc:"Approval policy for admin write tools: ask or auto"`
	MaxIterations    int                   `json:"max_iterations" desc:"Maximum tool-call iterations per turn"`
	SummaryThreshold int                   `json:"summary_threshold" desc:"Context window percentage threshold to trigger summarization (10-95)"`
	Enabled          *bool                 `json:"enabled" desc:"Whether the assistant is enabled"`
}

type toolListQuery struct {
	Type string `query:"type" desc:"Filter tools by assistant type: admin or user"`
}

type assistantListQuery struct {
	Type    string `query:"type" desc:"Filter by assistant type: admin or user"`
	Enabled string `query:"enabled" desc:"Filter by enabled state: true or false"`
	Search  string `query:"search" desc:"Search by name or description"`
}

type assistantIDInput struct {
	ID uint64 `param:"id" desc:"Assistant ID"`
}

type assistantUpdateInput struct {
	ID uint64 `param:"id" desc:"Assistant ID"`
	assistantPayload
}

type assistantModelView struct {
	ModelID         uint64 `json:"model_id"`
	ModelName       string `json:"model_name,omitempty"`
	Weight          int    `json:"weight"`
	ReasoningEffort string `json:"reasoning_effort"`
	Enabled         bool   `json:"enabled"`
}

type assistantView struct {
	ID               uint64               `json:"id"`
	Name             string               `json:"name"`
	Icon             string               `json:"icon"`
	Color            string               `json:"color"`
	Type             string               `json:"type"`
	Description      string               `json:"description"`
	Instruction      string               `json:"instruction"`
	ModelStrategy    string               `json:"model_strategy"`
	ModelID          uint64               `json:"model_id"`
	ModelName        string               `json:"model_name,omitempty"`
	ModelCount       int                  `json:"model_count"`
	Models           []assistantModelView `json:"models"`
	Tools            []string             `json:"tools"`
	SkillIDs         []uint64             `json:"skill_ids"`
	MCPTools         []string             `json:"mcp_tools"`
	KnowledgeBaseIDs []uint64             `json:"knowledge_base_ids"`
	ApprovalMode     string               `json:"approval_mode"`
	MaxIterations    int                  `json:"max_iterations"`
	SummaryThreshold int                  `json:"summary_threshold"`
	Enabled          bool                 `json:"enabled"`
}

func registerAssistants(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := kit.Permissions().Resource("ai.assistant", "Assistants", "ai.assistants"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "ai.assistant.list",
		Path:     "/ai/assistants",
		Module:   "pages/assistants.js",
		Title:    "Assistants",
		TitleKey: "ai.assistants",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("ai.assistant.list").Icon("robotic").Parent("ai.agents").Sort(10)); err != nil {
		return err
	}

	admin := kit.Admin().Group

	admin.Get("/ai/tools", func(ctx *route.Context) error {
		kind := strings.TrimSpace(ctx.Request().URL.Query().Get("type"))
		return ctx.JSON(map[string]any{"data": state.ListTools(kind)})
	}).Name("ai.tool.list").Summary("List registered AI tools").SkipPermission().Schema(route.TypedSchema[toolListQuery, map[string]any]())

	admin.Get("/ai/assistants/meta", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "ai.assistant.list") &&
			!aula.Allowed(kit, ctx, "ai.assistant.create") &&
			!aula.Allowed(kit, ctx, "ai.assistant.edit") {
			return ctx.Error(http.StatusForbidden, "Permission denied")
		}
		return ctx.JSON(map[string]any{"data": state.assistantEditorMeta(ctx.Context())})
	}).Name("ai.assistant.meta").Summary("Load assistant editor options").SkipPermission().Schema(route.TypedSchema[struct{}, map[string]any]())

	admin.Get("/ai/assistants/options", func(ctx *route.Context) error {
		rows, err := state.Kit.DB().Use[model.Assistant]().Select("ID", "Name", "Type").Where("Enabled", true).OrderBy("ID").Get(ctx.Context())
		if err != nil {
			return err
		}
		out := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			if row.Type != "" && row.Type != "admin" {
				continue
			}
			out = append(out, map[string]any{"value": row.ID, "label": row.Name})
		}
		return ctx.JSON(map[string]any{"data": out})
	}).Name("ai.assistant.options").Summary("List enabled admin assistant options").SkipPermission().Schema(route.TypedSchema[struct{}, map[string]any]())

	res := kit.Admin().Resource("/ai/assistants").Name("ai.assistant")

	aula.TypedList(res, func(ctx *route.Context, q *assistantListQuery) (*map[string]any, error) {
		query := state.Kit.DB().Use[model.Assistant]().OrderByDesc("ID")
		if kind := strings.TrimSpace(q.Type); kind == "admin" || kind == "user" {
			query = query.Where("Type", kind)
		}
		if en := strings.TrimSpace(q.Enabled); en == "true" {
			query = query.Where("Enabled", true)
		} else if en == "false" {
			query = query.Where("Enabled", false)
		}
		if search := strings.TrimSpace(q.Search); search != "" {
			query = query.Where(oro.Or(
				oro.Field("Name").ContainsFold(search),
				oro.Field("Description").ContainsFold(search),
			))
		}
		rows, err := query.Get(ctx.Context())
		if err != nil {
			return nil, err
		}
		views, err := state.buildAssistantViews(ctx.Context(), rows)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": views, "meta": map[string]int{"total": len(views)}}
		return &out, nil
	}).Summary("List AI assistants")

	aula.TypedGet(res, "show", "/{id}", func(ctx *route.Context, in *assistantIDInput) (*map[string]any, error) {
		row, err := state.Kit.DB().Use[model.Assistant]().Where("ID", in.ID).First(ctx.Context())
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, ctx.Error(http.StatusNotFound, "Assistant not found")
		}
		views, err := state.buildAssistantViews(ctx.Context(), []*model.Assistant{row})
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": views[0]}
		return &out, nil
	}).Summary("Read an AI assistant")

	aula.TypedPost(res, "create", "", func(ctx *route.Context, input *assistantPayload) (*map[string]any, error) {
		view, err := state.saveAssistant(ctx, 0, *input)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": view}
		return &out, nil
	}).Summary("Create an AI assistant")

	aula.TypedPut(res, "edit", "/{id}", func(ctx *route.Context, input *assistantUpdateInput) (*map[string]any, error) {
		view, err := state.saveAssistant(ctx, input.ID, input.assistantPayload)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"data": view}
		return &out, nil
	}).Summary("Update an AI assistant")

	aula.TypedDelete(res, "delete", "/{id}", func(ctx *route.Context, in *assistantIDInput) (*map[string]any, error) {
		deleted, err := state.Kit.DB().Use[model.Assistant]().Where("ID", in.ID).Delete(ctx.Context())
		if err != nil {
			return nil, err
		}
		if deleted == 0 {
			return nil, ctx.Error(http.StatusNotFound, "Assistant not found")
		}
		_, _ = state.Kit.DB().Use[model.AssistantModel]().Where("AssistantID", in.ID).Delete(ctx.Context())
		state.ResetAssistantRouter(in.ID)
		state.InvalidateAssistantMetaCache()
		out := map[string]any{"deleted": true}
		return &out, nil
	}).Summary("Delete an AI assistant")

	return nil
}

func (state *controller) assistantEditorMeta(ctx context.Context) map[string]any {
	chatModels, _ := state.Kit.DB().Use[model.Model]().
		Select("ID", "ModelName", "Name", "ProviderID", "ReasoningEfforts").
		Where("Kind", "chat").Where("Enabled", true).OrderBy("ProviderID").OrderBy("ModelName").Get(ctx)
	providers, _ := state.Kit.DB().Use[model.Provider]().Select("ID", "Name", "Enabled").Get(ctx)
	provMap := map[uint64]*model.Provider{}
	for _, p := range providers {
		provMap[p.ID] = p
	}
	modelItems := make([]map[string]any, 0, len(chatModels))
	for _, m := range chatModels {
		p := provMap[m.ProviderID]
		if p == nil || !p.Enabled {
			continue
		}
		var efforts []string
		if m.ReasoningEfforts != "" {
			_ = json.Unmarshal([]byte(m.ReasoningEfforts), &efforts)
		}
		modelItems = append(modelItems, map[string]any{
			"id":                m.ID,
			"model":             m.ModelName,
			"name":              m.Name,
			"provider_id":       m.ProviderID,
			"provider_name":     p.Name,
			"reasoning_efforts": efforts,
		})
	}
	skills, _ := state.Kit.DB().Use[model.Skill]().
		Select("ID", "Slug", "Name", "Icon", "Color", "Description", "InjectMode").
		Where("Enabled", true).OrderBy("Name").Get(ctx)
	skillItems := make([]map[string]any, 0, len(skills))
	for _, sk := range skills {
		skillItems = append(skillItems, map[string]any{
			"id":          sk.ID,
			"slug":        sk.Slug,
			"name":        sk.Name,
			"icon":        sk.Icon,
			"color":       sk.Color,
			"description": sk.Description,
			"inject_mode": sk.InjectMode,
		})
	}
	servers, _ := state.Kit.DB().Use[model.MCPServer]().Select("ID", "Name").Where("Enabled", true).OrderBy("Name").Get(ctx)
	mcpTools, _ := state.Kit.DB().Use[model.MCPTool]().
		Select("ServerID", "Name", "Description", "Risk").
		Where("Enabled", true).OrderBy("Name").Get(ctx)
	toolsByServer := map[uint64][]map[string]any{}
	for _, t := range mcpTools {
		toolsByServer[t.ServerID] = append(toolsByServer[t.ServerID], map[string]any{
			"key":         formatServerToolKey(t.ServerID, t.Name),
			"name":        t.Name,
			"description": t.Description,
			"risk":        t.Risk,
		})
	}
	mcpItems := make([]map[string]any, 0, len(servers))
	for _, s := range servers {
		mcpItems = append(mcpItems, map[string]any{
			"id":    s.ID,
			"name":  s.Name,
			"tools": toolsByServer[s.ID],
		})
	}
	kbItems, err := aula.Request(ctx, state.Kit, knowledgeContract.BasesList, knowledgeContract.BasesListInput{EnabledOnly: true})
	if err != nil {
		kbItems = []knowledgeContract.BaseSummary{}
	}
	return map[string]any{
		"models":          modelItems,
		"skills":          skillItems,
		"mcp_servers":     mcpItems,
		"knowledge_bases": kbItems,
		"tools": map[string]any{
			"admin": state.ListTools("admin"),
			"user":  state.ListTools("user"),
		},
	}
}

func formatServerToolKey(serverID uint64, name string) string {
	return strconv.FormatUint(serverID, 10) + ":" + name
}

func (state *controller) buildAssistantViews(ctx context.Context, rows []*model.Assistant) ([]assistantView, error) {
	if len(rows) == 0 {
		return []assistantView{}, nil
	}
	assistantIDs := make([]any, 0, len(rows))
	modelIDSet := make(map[uint64]struct{}, len(rows))
	for _, row := range rows {
		assistantIDs = append(assistantIDs, row.ID)
		if row.ModelID != 0 {
			modelIDSet[row.ModelID] = struct{}{}
		}
	}
	routes, err := state.Kit.DB().Use[model.AssistantModel]().
		Select("AssistantID", "ModelID", "Weight", "ReasoningEffort", "Enabled").
		Where(oro.Field("AssistantID").In(assistantIDs...)).
		OrderBy("Sort").OrderBy("ID").Get(ctx)
	if err != nil {
		return nil, err
	}
	routesByAssistant := map[uint64][]*model.AssistantModel{}
	for _, r := range routes {
		routesByAssistant[r.AssistantID] = append(routesByAssistant[r.AssistantID], r)
		if r.ModelID != 0 {
			modelIDSet[r.ModelID] = struct{}{}
		}
	}
	modelNames := map[uint64]string{}
	if len(modelIDSet) > 0 {
		modelIDs := make([]any, 0, len(modelIDSet))
		for id := range modelIDSet {
			modelIDs = append(modelIDs, id)
		}
		models, _ := state.Kit.DB().Use[model.Model]().
			Select("ID", "ModelName").
			Where(oro.Field("ID").In(modelIDs...)).
			Get(ctx)
		for _, m := range models {
			modelNames[m.ID] = m.ModelName
		}
	}

	out := make([]assistantView, 0, len(rows))
	for _, row := range rows {
		kind := row.Type
		if kind == "" {
			kind = "admin"
		}
		strategy := row.ModelStrategy
		if strategy == "" {
			strategy = service.StrategyFailover
		}
		var mViews []assistantModelView
		for _, r := range routesByAssistant[row.ID] {
			mViews = append(mViews, assistantModelView{
				ModelID:         r.ModelID,
				ModelName:       modelNames[r.ModelID],
				Weight:          r.Weight,
				ReasoningEffort: r.ReasoningEffort,
				Enabled:         r.Enabled,
			})
		}
		if len(mViews) == 0 && row.ModelID != 0 {
			mViews = append(mViews, assistantModelView{
				ModelID:   row.ModelID,
				ModelName: modelNames[row.ModelID],
				Weight:    1,
				Enabled:   true,
			})
		}
		primaryID := row.ModelID
		primaryName := modelNames[row.ModelID]
		if len(mViews) > 0 {
			primaryID = mViews[0].ModelID
			primaryName = mViews[0].ModelName
		}
		var tools []string
		if row.Tools != "" {
			_ = json.Unmarshal([]byte(row.Tools), &tools)
		}
		if tools == nil {
			tools = []string{}
		}
		var skillIDs []uint64
		if row.SkillIDs != "" {
			_ = json.Unmarshal([]byte(row.SkillIDs), &skillIDs)
		}
		if skillIDs == nil {
			skillIDs = []uint64{}
		}
		var mcpTools []string
		if row.MCPTools != "" {
			_ = json.Unmarshal([]byte(row.MCPTools), &mcpTools)
		}
		if mcpTools == nil {
			mcpTools = []string{}
		}
		var kbIDs []uint64
		if row.KnowledgeBaseIDs != "" {
			_ = json.Unmarshal([]byte(row.KnowledgeBaseIDs), &kbIDs)
		}
		if kbIDs == nil {
			kbIDs = []uint64{}
		}
		icon := row.Icon
		if icon == "" {
			icon = "robotic"
		}
		summaryThreshold := row.SummaryThreshold
		if summaryThreshold < 10 || summaryThreshold > 95 {
			summaryThreshold = 80
		}
		out = append(out, assistantView{
			ID:               row.ID,
			Name:             row.Name,
			Icon:             icon,
			Color:            row.Color,
			Type:             kind,
			Description:      row.Description,
			Instruction:      row.Instruction,
			ModelStrategy:    strategy,
			ModelID:          primaryID,
			ModelName:        primaryName,
			ModelCount:       len(mViews),
			Models:           mViews,
			Tools:            tools,
			SkillIDs:         skillIDs,
			MCPTools:         mcpTools,
			KnowledgeBaseIDs: kbIDs,
			ApprovalMode:     row.ApprovalMode,
			MaxIterations:    row.MaxIterations,
			SummaryThreshold: summaryThreshold,
			Enabled:          row.Enabled,
		})
	}
	return out, nil
}

func (state *controller) saveAssistant(ctx *route.Context, id uint64, input assistantPayload) (assistantView, error) {
	callCtx := ctx.Context()
	translate := state.Kit.Translator(ctx)
	var existing *model.Assistant
	if id != 0 {
		var err error
		existing, err = state.Kit.DB().Use[model.Assistant]().Where("ID", id).First(callCtx)
		if err != nil {
			return assistantView{}, err
		}
		if existing == nil {
			return assistantView{}, &service.Failure{Status: http.StatusNotFound, Code: "assistant_not_found", Message: "Assistant not found"}
		}
		// Partial toggle support (e.g. switch in list view sending only `{"enabled": false}`).
		if input.Name == "" && input.Instruction == "" && len(input.Models) == 0 && input.ModelID == 0 && input.Enabled != nil {
			if _, err := state.Kit.DB().Use[model.Assistant]().Where("ID", id).Update(callCtx, oro.Map{"Enabled": *input.Enabled}); err != nil {
				return assistantView{}, err
			}
			state.InvalidateAssistantMetaCache()
			existing.Enabled = *input.Enabled
			views, err := state.buildAssistantViews(callCtx, []*model.Assistant{existing})
			if err != nil {
				return assistantView{}, err
			}
			return views[0], nil
		}
	}

	invalid := map[string]string{}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		invalid["name"] = translate("ai.error.assistantName", "Enter a name")
	}
	icon := strings.TrimSpace(input.Icon)
	if icon == "" {
		icon = "robotic"
	} else if len(icon) > 64 {
		invalid["icon"] = translate("ai.error.assistantIcon", "Choose a valid icon")
	}
	color := strings.TrimSpace(input.Color)
	if color != "" {
		if !assistantColorPattern.MatchString(color) {
			invalid["color"] = translate("ai.error.assistantColor", "Choose a valid hex color")
		} else {
			color = strings.ToLower(color)
		}
	}
	kind := strings.TrimSpace(input.Type)
	if kind == "" {
		kind = "admin"
	}
	if kind != "admin" && kind != "user" {
		invalid["type"] = translate("ai.error.assistantType", "Choose admin or user")
	}
	instruction := strings.TrimSpace(input.Instruction)
	strategy := strings.TrimSpace(input.ModelStrategy)
	if strategy == "" {
		strategy = service.StrategyFailover
	}
	if !service.ValidModelStrategy(strategy) {
		invalid["model_strategy"] = translate("ai.error.modelStrategy", "Choose a valid model strategy")
	}

	approvalMode := strings.TrimSpace(input.ApprovalMode)
	if kind == "user" {
		approvalMode = "auto"
	} else {
		if approvalMode == "" {
			approvalMode = "ask"
		}
		if approvalMode != "ask" && approvalMode != "auto" {
			invalid["approval_mode"] = translate("ai.error.assistantApproval", "Choose an approval mode")
		}
	}

	maxIter := input.MaxIterations
	if maxIter == 0 {
		maxIter = state.DefaultMaxIterations(callCtx)
	}
	if maxIter < 1 || maxIter > 100 {
		invalid["max_iterations"] = translate("ai.error.assistantIterations", "Enter a number from 1 to 100")
	}
	summaryThreshold := input.SummaryThreshold
	if summaryThreshold == 0 {
		summaryThreshold = state.DefaultSummaryThreshold(callCtx)
	}
	if summaryThreshold < 10 || summaryThreshold > 95 {
		invalid["summary_threshold"] = translate("ai.error.summaryThreshold", "Enter a percentage from 10 to 95")
	}

	// Normalize model routes (accept either `models` array or single `model_id`).
	rawRoutes := input.Models
	if len(rawRoutes) == 0 && input.ModelID != 0 {
		t := true
		rawRoutes = append(rawRoutes, assistantModelInput{ModelID: input.ModelID, Weight: 1, Enabled: &t})
	}
	if len(rawRoutes) == 0 {
		invalid["models"] = translate("ai.error.assistantModel", "Choose at least one enabled chat model")
	}
	seenModels := map[uint64]bool{}
	validRoutes := make([]model.AssistantModel, 0, len(rawRoutes))
	enabledRoutes := 0
	for i, item := range rawRoutes {
		if item.ModelID == 0 || seenModels[item.ModelID] {
			continue
		}
		seenModels[item.ModelID] = true
		selected, err := state.Kit.DB().Use[model.Model]().Where("ID", item.ModelID).First(callCtx)
		if err != nil {
			return assistantView{}, err
		}
		if selected == nil || !selected.Enabled || selected.Kind != "chat" {
			invalid["models"] = translate("ai.error.assistantModel", "Choose an enabled chat model")
			break
		}
		en := true
		if item.Enabled != nil {
			en = *item.Enabled
		}
		if en {
			enabledRoutes++
		}
		w := item.Weight
		if w <= 0 {
			w = 1
		}
		validRoutes = append(validRoutes, model.AssistantModel{
			ModelID:         item.ModelID,
			Sort:            i,
			Weight:          w,
			ReasoningEffort: strings.TrimSpace(item.ReasoningEffort),
			Enabled:         en,
		})
	}
	if len(validRoutes) > 0 && enabledRoutes == 0 {
		invalid["models"] = translate("ai.error.assistantModel", "Enable at least one chat model")
	}

	// Filter & validate built-in tools against assistant type audience.
	var cleanTools []string
	if input.Tools != nil {
		for _, toolName := range *input.Tools {
			toolName = strings.TrimSpace(toolName)
			if toolName == "" {
				continue
			}
			meta := state.Kit.ToolMeta(toolName)
			if !meta.Audience.Matches(kind) {
				invalid["tools"] = translate("ai.error.toolAudience", "One or more selected tools are not available for this assistant type")
				break
			}
			cleanTools = append(cleanTools, toolName)
		}
	}

	if len(invalid) > 0 {
		return assistantView{}, service.Invalid(invalid)
	}

	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	toolsJSON := ""
	if input.Tools != nil {
		b, _ := json.Marshal(cleanTools)
		toolsJSON = string(b)
	} else if existing != nil {
		toolsJSON = existing.Tools
	}
	skillsJSON, _ := json.Marshal(input.SkillIDs)
	mcpJSON, _ := json.Marshal(input.MCPTools)
	kbJSON, _ := json.Marshal(input.KnowledgeBaseIDs)
	primaryModelID := validRoutes[0].ModelID

	var saved *model.Assistant
	err := state.Kit.DB().Transaction(callCtx, func(tx *oro.DB) error {
		if existing == nil {
			record := &model.Assistant{
				Name:             name,
				Icon:             icon,
				Color:            color,
				Type:             kind,
				Description:      strings.TrimSpace(input.Description),
				Instruction:      instruction,
				ModelStrategy:    strategy,
				ModelID:          primaryModelID,
				Tools:            toolsJSON,
				SkillIDs:         string(skillsJSON),
				MCPTools:         string(mcpJSON),
				KnowledgeBaseIDs: string(kbJSON),
				ApprovalMode:     approvalMode,
				MaxIterations:    maxIter,
				SummaryThreshold: summaryThreshold,
				Enabled:          enabled,
			}
			created, err := tx.Use[model.Assistant]().Create(callCtx, record)
			if err != nil {
				return err
			}
			saved = created
		} else {
			if _, err := tx.Use[model.Assistant]().Where("ID", existing.ID).Update(callCtx, oro.Map{
				"Name":             name,
				"Icon":             icon,
				"Color":            color,
				"Type":             kind,
				"Description":      strings.TrimSpace(input.Description),
				"Instruction":      instruction,
				"ModelStrategy":    strategy,
				"ModelID":          primaryModelID,
				"Tools":            toolsJSON,
				"SkillIDs":         string(skillsJSON),
				"MCPTools":         string(mcpJSON),
				"KnowledgeBaseIDs": string(kbJSON),
				"ApprovalMode":     approvalMode,
				"MaxIterations":    maxIter,
				"SummaryThreshold": summaryThreshold,
				"Enabled":          enabled,
			}); err != nil {
				return err
			}
			reloaded, err := tx.Use[model.Assistant]().Where("ID", existing.ID).First(callCtx)
			if err != nil {
				return err
			}
			saved = reloaded
			if _, err := tx.Use[model.AssistantModel]().Where("AssistantID", existing.ID).Delete(callCtx); err != nil {
				return err
			}
		}
		for _, r := range validRoutes {
			r.AssistantID = saved.ID
			if _, err := tx.Use[model.AssistantModel]().Create(callCtx, &r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return assistantView{}, err
	}
	state.ResetAssistantRouter(saved.ID)
	state.InvalidateAssistantMetaCache()
	views, err := state.buildAssistantViews(callCtx, []*model.Assistant{saved})
	if err != nil {
		return assistantView{}, err
	}
	return views[0], nil
}
