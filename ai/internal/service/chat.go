package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/summarization"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/ai/internal/model"
	knowledgeContract "github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/oro"
	aiagent "github.com/duxweb/runa/ai/agent"
	"github.com/duxweb/runa/ai/session"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/lock"
	einoschema "github.com/eino-contrib/jsonschema"
)

const (
	defaultAssistantMetaCacheTTL        = 15 * time.Second
	assistantMetaLoadTimeout            = 10 * time.Second
	defaultAssistantMetaCacheMaxEntries = 256
)

type resolvedMCPTool struct {
	server         *model.MCPServer
	headers        map[string]string
	registeredName string
	remoteName     string
	description    string
	risk           string
	inputSchema    string
}

type assistantMetaCache struct {
	skills  *aula.Cache[string, []model.Skill]
	kbBases *aula.Cache[string, []knowledgeContract.BaseSummary]
	mcp     *aula.Cache[string, []resolvedMCPTool]
}

func newAssistantMetaCache(ttl time.Duration) *assistantMetaCache {
	if ttl <= 0 {
		ttl = defaultAssistantMetaCacheTTL
	}
	return &assistantMetaCache{
		skills:  aula.NewCache[string, []model.Skill](defaultAssistantMetaCacheMaxEntries, ttl),
		kbBases: aula.NewCache[string, []knowledgeContract.BaseSummary](defaultAssistantMetaCacheMaxEntries, ttl),
		mcp:     aula.NewCache[string, []resolvedMCPTool](defaultAssistantMetaCacheMaxEntries, ttl),
	}
}

func (c *assistantMetaCache) invalidate() {
	c.skills.Clear()
	c.kbBases.Clear()
	c.mcp.Clear()
}

func (state *Service) assistantMeta() *assistantMetaCache {
	if c := state.metaCache.Load(); c != nil {
		return c
	}
	state.metaCacheOnce.Do(func() {
		if state.metaCache.Load() == nil {
			state.metaCache.Store(newAssistantMetaCache(defaultAssistantMetaCacheTTL))
		}
	})
	return state.metaCache.Load()
}

// InvalidateAssistantMetaCache synchronously clears the short-TTL assistant KB/Skill/MCP metadata cache.
func (state *Service) InvalidateAssistantMetaCache() {
	if state == nil {
		return
	}
	if c := state.metaCache.Load(); c != nil {
		c.invalidate()
	}
}

func (state *Service) loadAssistantSkillsCached(ctx context.Context, assistant *model.Assistant) ([]model.Skill, error) {
	if assistant == nil {
		return nil, nil
	}
	key := strings.TrimSpace(assistant.SkillIDs)
	if key == "" || key == "[]" {
		return nil, nil
	}
	skills, err := state.assistantMeta().skills.GetOrLoad(ctx, key, func(ctx context.Context) ([]model.Skill, error) {
		ctx, cancel := context.WithTimeout(ctx, assistantMetaLoadTimeout)
		defer cancel()
		loaded, err := state.LoadAssistantSkills(ctx, assistant)
		if err != nil {
			return nil, err
		}
		return slices.Clone(loaded), nil
	})
	if err != nil {
		return nil, err
	}
	return slices.Clone(skills), nil
}

func (state *Service) loadAssistantKnowledgeBasesCached(ctx context.Context, kbIDs []uint64) ([]knowledgeContract.BaseSummary, error) {
	if len(kbIDs) == 0 {
		return nil, nil
	}
	var b strings.Builder
	for i, id := range kbIDs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatUint(id, 10))
	}
	bases, err := state.assistantMeta().kbBases.GetOrLoad(ctx, b.String(), func(ctx context.Context) ([]knowledgeContract.BaseSummary, error) {
		ctx, cancel := context.WithTimeout(ctx, assistantMetaLoadTimeout)
		defer cancel()
		loaded, err := aula.Request(ctx, state.Kit, knowledgeContract.BasesList, knowledgeContract.BasesListInput{IDs: kbIDs, EnabledOnly: true})
		if err != nil {
			return nil, err
		}
		return slices.Clone(loaded), nil
	})
	if err != nil {
		return nil, err
	}
	return slices.Clone(bases), nil
}

var sessionIDPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var clientToolPattern = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$")

type ChatInput struct {
	ID           string            `json:"id"`
	SessionID    string            `json:"sessionId"`
	MessageID    string            `json:"messageId"`
	AssistantID  uint64            `json:"assistantId"`
	ModelID      uint64            `json:"modelId"`
	Message      string            `json:"message"`
	Messages     []clientMessage   `json:"messages"`
	Trigger      string            `json:"trigger"`
	Approval     *approvalInput    `json:"approval"`
	ApprovalMode string            `json:"approvalMode"`
	ToolResults  []json.RawMessage `json:"toolResults"`
	ClientTools  []clientToolInput `json:"clientTools"`
	UI           json.RawMessage   `json:"ui"`
}

type clientMessage struct {
	ID      string            `json:"id"`
	Role    string            `json:"role"`
	Content string            `json:"content"`
	Parts   []json.RawMessage `json:"parts"`
}

type clientToolInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type approvalInput struct {
	ApprovalID string `json:"approvalId"`
	Approved   bool   `json:"approved"`
}

func (input ChatInput) latest() clientMessage {
	if len(input.Messages) == 0 {
		return clientMessage{}
	}
	return input.Messages[len(input.Messages)-1]
}

func (input ChatInput) newUserMessage() (*schema.Message, error) {
	content := strings.TrimSpace(input.Message)
	latest := input.latest()
	var contextItems []map[string]any
	if content == "" {
		if latest.Role != "user" {
			return nil, errors.New("the latest message must be a new user message")
		}
		content = strings.TrimSpace(latest.Content)
		for _, raw := range latest.Parts {
			var part struct {
				Type  string `json:"type"`
				Text  string `json:"text"`
				Items []struct {
					ID          string `json:"id"`
					Label       string `json:"label"`
					Kind        string `json:"kind"`
					Description string `json:"description"`
					Icon        string `json:"icon"`
				} `json:"items"`
			}
			if json.Unmarshal(raw, &part) != nil {
				continue
			}
			if part.Type == "text" && content == "" {
				content += part.Text
			}
			if part.Type == "context" {
				for _, item := range part.Items {
					if len(contextItems) >= 20 {
						break
					}
					id := strings.TrimSpace(item.ID)
					label := strings.TrimSpace(item.Label)
					if id == "" || label == "" {
						continue
					}
					entry := map[string]any{"id": id, "label": label}
					if kind := strings.TrimSpace(item.Kind); kind != "" {
						entry["kind"] = kind
					}
					if desc := strings.TrimSpace(item.Description); desc != "" {
						entry["description"] = desc
					}
					if icon := strings.TrimSpace(item.Icon); icon != "" {
						entry["icon"] = icon
					}
					contextItems = append(contextItems, entry)
				}
			}
		}
	}
	if strings.TrimSpace(content) == "" {
		return nil, errors.New("a new user message is required")
	}
	message := schema.UserMessage(content)
	message.Extra = map[string]any{}
	if sessionIDPattern.MatchString(latest.ID) {
		message.Extra["id"] = latest.ID
	}
	if len(contextItems) > 0 {
		message.Extra["parts"] = []map[string]any{{"type": "context", "items": contextItems}}
	}
	return message, nil
}

// ChatOptions configures caller identity, access checks, and source tagging for a chat turn.
type ChatOptions struct {
	Caller           aula.Caller
	Source           string
	Can              func(string) bool
	SkipEnabledCheck bool
	AllowedAssistant func(*model.Assistant) bool
	OnUsage          func(totalTokens int64)
}

// CheckExternalQuota delegates pre-call quota enforcement to an optional billing/user-center handler.
func (state *Service) CheckExternalQuota(ctx context.Context, caller aula.Caller, assistantID, modelID uint64, source string) error {
	out, err := aula.Request(ctx, state.Kit, aiContract.CheckQuota, aiContract.CheckQuotaInput{
		Caller:      caller,
		AssistantID: assistantID,
		ModelID:     modelID,
		Source:      source,
	})
	if err != nil {
		if errors.Is(err, aula.ErrNoHandler) {
			return nil
		}
		return err
	}
	if !out.Allowed {
		code := out.Code
		if code == "" {
			code = "quota_exceeded"
		}
		msg := out.Message
		if msg == "" {
			msg = "Usage quota exceeded"
		}
		return &InputError{Status: http.StatusTooManyRequests, Code: code, Message: msg}
	}
	return nil
}

func (state *Service) chatTurn(ctx context.Context, owner string, input ChatInput, opts ChatOptions, write StreamWriter) error {
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	ctx = runCtx
	conversation, err := state.Sessions.Get(ctx, owner, input.SessionID)
	fresh := errors.Is(err, session.ErrNotFound)
	if err != nil && !fresh {
		return err
	}
	if fresh && (input.Approval != nil || input.Trigger == "approval-response" || input.Trigger == "tool-output") {
		return inputError(http.StatusNotFound, "Conversation not found")
	}
	assistantID := input.AssistantID
	if !fresh && assistantID == 0 {
		assistantID, _ = strconv.ParseUint(conversation.AssistantID, 10, 64)
	}
	if fresh && assistantID == 0 {
		assistantID = state.DefaultAssistant(ctx)
	}
	assistant, err := state.Assistant(ctx, assistantID)
	if err != nil {
		return err
	}
	if opts.AllowedAssistant != nil && !opts.AllowedAssistant(assistant) {
		return &InputError{Status: http.StatusForbidden, Code: "assistant_forbidden", Message: "Access to this agent is not allowed"}
	}
	if !fresh && conversation.AssistantID != fmt.Sprint(assistant.ID) {
		return inputError(http.StatusConflict, "The assistant cannot be changed within a conversation")
	}
	approvals, err := state.Kit.DB().Use[model.Approval]().Where("OwnerID", owner).Where("SessionID", input.SessionID).Where("Finished", false).Get(ctx)
	if err != nil {
		return err
	}
	pending, err := state.Kit.DB().Use[model.PendingTool]().Where("OwnerID", owner).Where("SessionID", input.SessionID).Where("Status", "!=", "completed").Where("Status", "!=", "cancelled").Get(ctx)
	if err != nil {
		return err
	}
	if input.Trigger == "regenerate-message" {
		if len(approvals) > 0 || len(pending) > 0 {
			if err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
				for _, a := range approvals {
					update := oro.Map{"Finished": true}
					if a.Status == "pending" {
						update["Status"] = "cancelled"
					}
					if _, err := tx.Use[model.Approval]().Where("ID", a.ID).Where("OwnerID", owner).Where("Finished", false).Update(ctx, update); err != nil {
						return err
					}
				}
				if len(pending) > 0 {
					if _, err := tx.Use[model.PendingTool]().Where("OwnerID", owner).Where("SessionID", input.SessionID).Where("Status", "!=", "completed").Where("Status", "!=", "cancelled").Update(ctx, oro.Map{"Status": "cancelled"}); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				slog.Warn("ai: failed to cancel approvals/pending tools before regenerate", "session_id", input.SessionID, "owner_id", owner, "error", err)
				return err
			}
			if err := state.Checkpoints.Delete(ctx, input.SessionID); err != nil {
				slog.Warn("ai: failed to delete checkpoint before regenerate", "session_id", input.SessionID, "error", err)
			}
			if err := state.Kit.ResolveNotice(ctx, approvalNoticeKey(input.SessionID), owner); err != nil {
				slog.Warn("ai: failed to resolve approval notice before regenerate", "session_id", input.SessionID, "owner_id", owner, "error", err)
			}
		}
		approvals = nil
		pending = nil
	} else if input.Trigger == "submit-message" || input.Message != "" {
		// Auto-finish stale non-pending approvals left behind by a previously crashed resume
		// while preserving strict 409 blocking for genuinely pending approvals.
		var stillPending []*model.Approval
		for _, a := range approvals {
			if a.Status == "pending" {
				stillPending = append(stillPending, a)
				continue
			}
			_, _ = state.Kit.DB().Use[model.Approval]().Where("ID", a.ID).Where("OwnerID", owner).Where("Finished", false).Update(ctx, oro.Map{"Finished": true})
		}
		approvals = stillPending
		if len(approvals) == 0 && len(pending) > 0 {
			if _, err := state.Kit.DB().Use[model.PendingTool]().Where("OwnerID", owner).Where("SessionID", input.SessionID).Where("Status", "!=", "completed").Where("Status", "!=", "cancelled").Update(ctx, oro.Map{"Status": "cancelled"}); err != nil {
				return err
			}
			pending = nil
		}
	}
	resuming := len(approvals)+len(pending) > 0
	if resuming && (input.Trigger == "submit-message" || input.Message != "") {
		return inputError(http.StatusConflict, "Complete the pending tool calls before sending another message")
	}
	overrideModelID := input.ModelID
	if overrideModelID == 0 && !fresh && resuming {
		overrideModelID, _ = strconv.ParseUint(conversation.Model, 10, 64)
	}
	if resuming && overrideModelID != 0 && conversation.Model != fmt.Sprint(overrideModelID) {
		return inputError(http.StatusConflict, "The model cannot change while a tool call is pending")
	}
	candidates, err := state.ResolveModelRoutes(ctx, assistant, overrideModelID)
	if err != nil {
		return err
	}
	active := candidates[0]
	var activeMu sync.Mutex
	getActive := func() RouteCandidate {
		activeMu.Lock()
		defer activeMu.Unlock()
		return active
	}
	setActive := func(next RouteCandidate) {
		activeMu.Lock()
		active = next
		activeMu.Unlock()
	}
	selectedID := active.ModelID
	caller := opts.Caller
	caller.AssistantID = assistant.ID
	caller.SessionID = input.SessionID
	if caller.UID == "" {
		caller.UID = owner
	}
	source := opts.Source
	if source == "" {
		source = "admin_chat"
	}
	if err := state.CheckExternalQuota(ctx, caller, assistant.ID, selectedID, source); err != nil {
		return err
	}

	assistantType := assistant.Type
	if assistantType == "" {
		assistantType = "admin"
	}
	approvalMode := "auto"
	if assistantType == "admin" {
		approvalMode = assistant.ApprovalMode
		if approvalMode != "auto" {
			approvalMode = "ask"
		}
		if input.ApprovalMode == "ask" {
			approvalMode = "ask"
		} else if input.ApprovalMode == "auto" && assistant.ApprovalMode == "auto" {
			approvalMode = "auto"
		}
	}

	skills, err := state.loadAssistantSkillsCached(ctx, assistant)
	if err != nil {
		return err
	}
	instruction := BuildAssistantInstruction(assistant, skills)
	if kbIDs := decodeUint64List(assistant.KnowledgeBaseIDs); len(kbIDs) > 0 {
		if bases, err := state.loadAssistantKnowledgeBasesCached(ctx, kbIDs); err == nil && len(bases) > 0 {
			var kbPrompt strings.Builder
			kbPrompt.WriteString("\n\n<knowledge_bases>\nYou have access to the following knowledge bases. Use knowledge.search (BM25 full-text), knowledge.toc (table of contents), and knowledge.read (surrounding chunks) to answer questions accurately:\n")
			for _, b := range bases {
				fmt.Fprintf(&kbPrompt, "- id=%d name=%q scope=%q docs=%d", b.ID, b.Name, b.Scope, b.DocCount)
				if b.Description != "" {
					fmt.Fprintf(&kbPrompt, " desc=%q", b.Description)
				}
				kbPrompt.WriteByte('\n')
			}
			kbPrompt.WriteString("</knowledge_bases>")
			instruction += kbPrompt.String()
		}
	}
	if len(input.UI) > 0 && json.Valid(input.UI) {
		instruction += "\n\nThe reader supplied the following current-page data. It grants no permissions:\n" + string(input.UI)
	}
	toolRegistry, err := state.BuildToolRegistry(ctx, assistant, skills, caller)
	if err != nil {
		return err
	}
	canFn := func(permission string) bool {
		if assistantType == "user" || permission == "ai.skill.read" || permission == "ai.mcp.invoke" || permission == "ai.search.use" || (assistantType == "admin" && caller.Kind == aula.CallerAdmin && permission == aula.AdminAPIPermission) {
			return true
		}
		if opts.Can == nil {
			return false
		}
		return opts.Can(permission)
	}
	clientTools, definitions, err := state.clientTools(input.ClientTools, pending)
	if err != nil {
		return inputError(http.StatusBadRequest, err)
	}
	maxIter := assistant.MaxIterations
	if maxIter <= 0 {
		maxIter = state.DefaultMaxIterations(ctx)
	}
	thresholdPct := assistant.SummaryThreshold
	if thresholdPct < 10 || thresholdPct > 95 {
		thresholdPct = state.DefaultSummaryThreshold(ctx)
	}
	contextWindow := active.Model.ContextWindow
	if contextWindow <= 0 {
		contextWindow = DefaultContextWindow
	}
	summaryTokens := contextWindow * thresholdPct / 100
	if summaryTokens < 1000 {
		summaryTokens = 1000
	}
	config := aiagent.Config{
		Name: "aula_assistant", Description: assistant.Description, Instruction: instruction, Model: active.ChatModel, Tools: toolRegistry, Can: canFn,
		Approval: aiagent.ApprovalMode(approvalMode), CheckpointStore: state.Checkpoints, MaxIterations: maxIter, ClientTools: clientTools,
		Summarization: &summarization.Config{Model: active.ChatModel, Trigger: &summarization.TriggerCondition{ContextTokens: summaryTokens}},
		Audit: func(callCtx context.Context, record aiagent.AuditRecord) error {
			status := "completed"
			if !record.Success {
				status = "failed"
			}
			return state.WriteAudit(callCtx, model.ToolAudit{OwnerID: owner, ToolName: record.Name, Permission: record.Permission, Risk: string(record.Risk), Arguments: redactAuditArguments(record.Arguments), Status: status, StartedAt: record.StartedAt, Duration: record.Duration, Error: record.Error})
		},
	}
	config.Middleware = append(config.Middleware, &requiredToolApproval{kit: state.Kit, tools: toolRegistry, audit: config.Audit, mode: config.Approval})
	if len(candidates) > 1 {
		nextIdx := 1
		config.Failover = &adk.ModelFailoverConfig[*schema.Message]{
			MaxRetries: uint(len(candidates) - 1),
			ShouldFailover: func(callCtx context.Context, _ *schema.Message, callErr error) bool {
				activeMu.Lock()
				ok := callErr != nil && callCtx.Err() == nil && nextIdx < len(candidates)
				activeMu.Unlock()
				return ok
			},
			GetFailoverModel: func(callCtx context.Context, _ *adk.FailoverContext[*schema.Message]) (einomodel.BaseModel[*schema.Message], []*schema.Message, error) {
				prev := getActive()
				state.RecordModelFailure(callCtx, prev.ModelID)
				var lastErr error
				for {
					if err := callCtx.Err(); err != nil {
						return nil, nil, err
					}
					activeMu.Lock()
					if nextIdx >= len(candidates) {
						activeMu.Unlock()
						if lastErr != nil {
							return nil, nil, lastErr
						}
						return nil, nil, errors.New("no more failover models available")
					}
					next := candidates[nextIdx]
					nextIdx++
					activeMu.Unlock()

					cm, err := state.EnsureCandidateChatModel(callCtx, &next)
					if err != nil {
						lastErr = err
						state.RecordModelFailure(callCtx, next.ModelID)
						continue
					}
					setActive(next)
					return cm, nil, nil
				}
			},
		}
	}
	agent, err := aiagent.New(ctx, config)
	if err != nil {
		return err
	}
	if fresh {
		message, err := input.newUserMessage()
		if err != nil {
			return inputError(http.StatusBadRequest, err)
		}
		conversation = session.Session{ID: input.SessionID, OwnerID: owner, AssistantID: fmt.Sprint(assistant.ID), Title: title(message.Content), Model: fmt.Sprint(selectedID)}
		if err := state.Sessions.Create(ctx, conversation); err != nil {
			return err
		}
	}
	history, err := state.Sessions.History(ctx, owner, conversation.ID)
	if err != nil {
		return err
	}
	native := make([]*schema.Message, 0, len(history)+1)
	for _, item := range history {
		native = append(native, item.Value)
	}
	if !resuming {
		if input.Trigger == "regenerate-message" {
			index := -1
			if targetID := strings.TrimSpace(input.MessageID); targetID != "" {
				for i, value := range native {
					if value != nil && value.Extra["id"] == targetID {
						for j := i - 1; j >= 0; j-- {
							if native[j] != nil && native[j].Role == schema.User {
								index = j
								break
							}
						}
						break
					}
				}
			}
			if index < 0 {
				for i := len(native) - 1; i >= 0; i-- {
					if native[i] != nil && native[i].Role == schema.User {
						index = i
						break
					}
				}
			}
			if index < 0 {
				// Retrying a brand-new conversation whose first turn failed before persisting:
				// append the user message into this same session instead of failing or creating a new one.
				message, err := input.newUserMessage()
				if err != nil {
					return inputError(http.StatusBadRequest, "There is no user message to regenerate")
				}
				if err := state.Sessions.Append(ctx, owner, conversation.ID, message); err != nil {
					return err
				}
				native = append(native, message)
			} else {
				native = native[:index+1]
				if err := state.Sessions.ReplaceHistory(ctx, owner, conversation.ID, native); err != nil {
					return err
				}
			}
		} else {
			message, err := input.newUserMessage()
			if err != nil {
				return inputError(http.StatusBadRequest, err)
			}
			for index, value := range native {
				if message.Extra["id"] != "" && message.Extra["id"] != nil && value.Role == schema.User && value.Extra["id"] == message.Extra["id"] {
					if value.Content == message.Content {
						return inputError(http.StatusConflict, "This user message was already processed")
					}
					native = native[:index]
					if err := state.Sessions.ReplaceHistory(ctx, owner, conversation.ID, native); err != nil {
						return err
					}
					break
				}
			}
			if err := state.Sessions.Append(ctx, owner, conversation.ID, message); err != nil {
				return err
			}
			native = append(native, message)
		}
	}
	if conversation.Model != fmt.Sprint(selectedID) {
		if err := state.Sessions.SetModel(ctx, owner, conversation.ID, fmt.Sprint(selectedID)); err != nil {
			return err
		}
	}
	responseID, err := randomID()
	if err != nil {
		return err
	}
	var events *adk.AsyncIterator[*adk.TypedAgentEvent[*schema.Message]]
	if resuming {
		targets, messageID, err := state.resumeTargets(ctx, owner, conversation.ID, input, approvals, pending)
		if err != nil {
			return inputError(http.StatusConflict, err)
		}
		responseID = messageID
		events, err = agent.ResumeWithParams(ctx, conversation.ID, &adk.ResumeParams{Targets: targets}, adk.WithCheckPointID(conversation.ID))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Best-effort transactional cleanup so a corrupted/missing checkpoint never wedges the conversation.
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if txErr := state.Kit.DB().Transaction(cleanupCtx, func(tx *oro.DB) error {
				if _, uErr := tx.Use[model.Approval]().Where("OwnerID", owner).Where("SessionID", conversation.ID).Where("Finished", false).Update(cleanupCtx, oro.Map{"Finished": true, "Status": "failed"}); uErr != nil {
					return uErr
				}
				if _, uErr := tx.Use[model.PendingTool]().Where("OwnerID", owner).Where("SessionID", conversation.ID).Where("Status", "!=", "completed").Where("Status", "!=", "cancelled").Update(cleanupCtx, oro.Map{"Status": "cancelled"}); uErr != nil {
					return uErr
				}
				return nil
			}); txErr != nil {
				slog.Warn("ai: failed to clean up approvals/pending tools after resume error", "session_id", conversation.ID, "owner_id", owner, "error", txErr)
			}
			if messageID != "" {
				if pErr := state.persistApprovalParts(cleanupCtx, owner, conversation.ID, messageID); pErr != nil {
					slog.Warn("ai: failed to persist approval parts after resume error", "session_id", conversation.ID, "message_id", messageID, "error", pErr)
				}
			}
			if nErr := state.syncApprovalNotice(cleanupCtx, owner, conversation); nErr != nil {
				slog.Warn("ai: failed to sync approval notice after resume error", "session_id", conversation.ID, "owner_id", owner, "error", nErr)
			}
			if cErr := state.Checkpoints.Delete(cleanupCtx, conversation.ID); cErr != nil {
				slog.Warn("ai: failed to delete checkpoint after resume error", "session_id", conversation.ID, "error", cErr)
			}
			return err
		}
	} else {
		// UI metadata and protocol-specific thinking signatures are never model input,
		// and any interrupted tool call without a stored tool output must be paired with
		// a synthetic error output so providers never reject the history.
		messages := sanitizeModelHistory(native)
		events = agent.Run(ctx, messages, adk.WithCheckPointID(conversation.ID))
	}
	initial := getActive()
	usage := model.Usage{
		OwnerID:     owner,
		SessionID:   conversation.ID,
		AssistantID: assistant.ID,
		ProviderID:  initial.Provider.ID,
		ModelID:     initial.Model.ID,
		ModelName:   initial.Model.ModelName,
		Source:      source,
		Status:      "success",
	}
	started := time.Now()
	var ttftOnce sync.Once
	var ttftMs int64
	markFirstToken := func() {
		ttftOnce.Do(func() {
			ms := time.Since(started).Milliseconds()
			if ms < 1 {
				ms = 1
			}
			ttftMs = ms
		})
	}
	streamErr := write(ctx, events, uistream.StreamOptions{
		MessageID: responseID, Metadata: map[string]any{"sessionId": conversation.ID, "modelId": initial.Model.ID},
		OnFirstToken: markFirstToken,
		OnMessage: func(value *schema.Message) error {
			if value.Role != schema.Assistant && value.Role != schema.Tool {
				return nil
			}
			if value.Role == schema.Assistant {
				markFirstToken()
			}
			if value.Extra == nil {
				value.Extra = make(map[string]any)
			}
			value.Extra["id"] = responseID
			if value.ResponseMeta != nil && value.ResponseMeta.Usage != nil {
				usage.PromptTokens += int64(value.ResponseMeta.Usage.PromptTokens)
				usage.CachedTokens += int64(value.ResponseMeta.Usage.PromptTokenDetails.CachedTokens)
				usage.CompletionTokens += int64(value.ResponseMeta.Usage.CompletionTokens)
			}
			if err := state.Sessions.Append(ctx, owner, conversation.ID, value); err != nil {
				return err
			}
			if value.Role == schema.Tool {
				if _, err := state.Kit.DB().Use[model.Approval]().Where("OwnerID", owner).Where("SessionID", conversation.ID).Where("ToolCallID", value.ToolCallID).Update(ctx, oro.Map{"Finished": true}); err != nil {
					return err
				}
				if _, err := state.Kit.DB().Use[model.PendingTool]().Where("OwnerID", owner).Where("SessionID", conversation.ID).Where("CallID", value.ToolCallID).Update(ctx, oro.Map{"Status": "completed"}); err != nil {
					return err
				}
			}
			return nil
		},
		OnInterrupt: func(interrupted *adk.InterruptCtx) error {
			return state.persistInterrupt(ctx, owner, conversation.ID, responseID, interrupted, definitions)
		},
	})
	finalActive := getActive()
	usage.TTFTMs = ttftMs
	usage.Duration = time.Since(started)
	usage.ProviderID = finalActive.Provider.ID
	usage.ModelID = finalActive.Model.ID
	usage.ModelName = finalActive.Model.ModelName
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	callerErr := ctx.Err()
	if streamErr == nil {
		streamErr = callerErr
	}
	cancelRun()
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if streamErr != nil {
		usage.Status = "error"
		usage.Error = streamErr.Error()
	}
	state.recordChatOutcome(saveCtx, finalActive.ModelID, callerErr, streamErr)
	if err := state.RecordUsage(saveCtx, usage, caller); err != nil {
		return err
	}
	if opts.OnUsage != nil {
		opts.OnUsage(usage.TotalTokens)
	}
	if assistantType == "admin" {
		// A notice is best effort: the conversation itself already holds the approval.
		_ = state.syncApprovalNotice(saveCtx, owner, conversation)
	}
	return streamErr
}

func (state *Service) clientTools(input []clientToolInput, pending []*model.PendingTool) ([]aiagent.ClientTool, map[string]clientToolInput, error) {
	definitions := make(map[string]clientToolInput)
	for _, definition := range input {
		if _, exists := definitions[definition.Name]; exists {
			return nil, nil, errors.New("browser tool names must be unique")
		}
		definitions[definition.Name] = definition
	}
	for _, value := range pending {
		if _, exists := definitions[value.ToolName]; !exists {
			definitions[value.ToolName] = clientToolInput{Name: value.ToolName, Description: "Complete the browser action already requested", InputSchema: json.RawMessage(value.InputSchema)}
		}
	}
	tools := make([]aiagent.ClientTool, 0, len(definitions))
	for _, definition := range definitions {
		if !clientToolPattern.MatchString(definition.Name) || definition.Description == "" || len(definition.InputSchema) > 64<<10 {
			return nil, nil, errors.New("invalid browser tool definition")
		}
		if _, err := state.Kit.Tools().Get(definition.Name); err == nil {
			return nil, nil, errors.New("browser tools cannot replace backend tools")
		}
		var schema einoschema.Schema
		if err := json.Unmarshal(definition.InputSchema, &schema); err != nil {
			return nil, nil, err
		}
		tools = append(tools, aiagent.ClientTool{Name: definition.Name, Description: definition.Description, InputSchema: &schema})
	}
	return tools, definitions, nil
}

func (state *Service) persistInterrupt(ctx context.Context, owner, sessionID, messageID string, interrupted *adk.InterruptCtx, definitions map[string]clientToolInput) error {
	data, err := json.Marshal(interrupted.Info)
	if err != nil {
		return err
	}
	var info struct {
		Name       string `json:"name"`
		Arguments  string `json:"arguments"`
		ToolCallID string `json:"toolCallId"`
		Risk       string `json:"risk"`
		Client     bool   `json:"client"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return err
	}
	if info.Name == "" || info.ToolCallID == "" {
		return errors.New("interrupt does not identify a tool call")
	}
	if info.Client {
		definition := definitions[info.Name]
		_, err = state.Kit.DB().Use[model.PendingTool]().Upsert(ctx, &model.PendingTool{OwnerID: owner, SessionID: sessionID, CallID: info.ToolCallID, InterruptID: interrupted.ID, ToolName: info.Name, Arguments: info.Arguments, Status: "pending", MessageID: messageID, InputSchema: string(definition.InputSchema)}, oro.ConflictBy("SessionID", "MessageID", "CallID").Update("OwnerID"))
		return err
	}
	_, err = state.Kit.DB().Use[model.Approval]().Upsert(ctx, &model.Approval{OwnerID: owner, SessionID: sessionID, ApprovalID: interrupted.ID, ToolCallID: info.ToolCallID, ToolName: info.Name, Arguments: info.Arguments, Risk: info.Risk, Status: "pending", MessageID: messageID}, oro.ConflictBy("SessionID", "MessageID", "ApprovalID").Update("OwnerID"))
	if err != nil {
		return err
	}
	return state.persistApprovalParts(ctx, owner, sessionID, messageID)
}

func (state *Service) persistApprovalParts(ctx context.Context, owner, sessionID, messageID string) error {
	rows, err := state.Kit.DB().Use[model.Approval]().Where("OwnerID", owner).Where("SessionID", sessionID).Where("MessageID", messageID).Get(ctx)
	if err != nil {
		return err
	}
	parts := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		parts = append(parts, map[string]any{"type": "approval", "id": row.ApprovalID, "toolCallId": row.ToolCallID, "title": approvalTitle(row.ToolName, row.Arguments), "status": row.Status})
	}
	return state.Sessions.UpdateExtra(ctx, owner, sessionID, messageID, "approvals", parts)
}

func approvalTitle(toolName, arguments string) string {
	if toolName == "admin.api.write" || toolName == "admin.api.delete" {
		var args struct {
			Method string `json:"method"`
			Path   string `json:"path"`
		}
		if json.Unmarshal([]byte(arguments), &args) == nil && strings.TrimSpace(args.Path) != "" {
			method := strings.ToUpper(strings.TrimSpace(args.Method))
			if toolName == "admin.api.delete" {
				method = http.MethodDelete
			}
			if method != "" {
				return "Allow " + method + " " + strings.TrimSpace(args.Path)
			}
		}
	}
	return "Allow " + toolName
}

func (state *Service) resumeTargets(ctx context.Context, owner, sessionID string, input ChatInput, approvals []*model.Approval, pending []*model.PendingTool) (map[string]any, string, error) {
	targets := make(map[string]any)
	messageID := ""
	latest := input.latest()
	for _, approval := range approvals {
		decided, approved := false, approval.Decision
		if approval.Status != "pending" {
			decided = true
		}
		if input.Approval != nil && input.Approval.ApprovalID == approval.ApprovalID {
			decided, approved = true, input.Approval.Approved
		}
		for _, raw := range latest.Parts {
			var part struct {
				Type       string `json:"type"`
				ID         string `json:"id"`
				Status     string `json:"status"`
				ToolCallID string `json:"toolCallId"`
			}
			if json.Unmarshal(raw, &part) != nil || part.Type != "approval" || part.ID != approval.ApprovalID {
				continue
			}
			if part.ToolCallID != "" && part.ToolCallID != approval.ToolCallID {
				return nil, "", errors.New("approval does not match the pending call")
			}
			if part.Status == "approved" || part.Status == "rejected" {
				decided, approved = true, part.Status == "approved"
			}
		}
		if !decided {
			return nil, "", errors.New("all pending approvals require a decision")
		}
		if approval.Status != "pending" && approved != approval.Decision {
			return nil, "", errors.New("an approval decision cannot be changed")
		}
		status := "rejected"
		if approved {
			status = "approved"
		}
		if _, err := state.Kit.DB().Use[model.Approval]().Where("ID", approval.ID).Where("OwnerID", owner).Where("Finished", false).Update(ctx, oro.Map{"Status": status, "Decision": approved}); err != nil {
			return nil, "", err
		}
		targets[approval.ApprovalID] = aiagent.ApprovalDecision{Approved: approved}
		messageID = approval.MessageID
	}
	for _, call := range pending {
		var result aiagent.ClientToolResult
		found := call.Status == "received"
		if found {
			result.Output = json.RawMessage(call.Result)
			result.Error = call.Error
		}
		for _, raw := range latest.Parts {
			var part struct {
				Type       string          `json:"type"`
				ToolCallID string          `json:"toolCallId"`
				ToolName   string          `json:"toolName"`
				Status     string          `json:"status"`
				Output     json.RawMessage `json:"output"`
				Error      string          `json:"errorText"`
				ErrorAlt   string          `json:"error"`
			}
			if json.Unmarshal(raw, &part) != nil || part.Type != "tool-call" || part.ToolCallID != call.CallID {
				continue
			}
			if part.ToolName != call.ToolName {
				return nil, "", errors.New("browser result does not match the pending tool")
			}
			if !found && (part.Status == "success" || part.Status == "done" || part.Status == "error") {
				errMsg := part.Error
				if errMsg == "" {
					errMsg = part.ErrorAlt
				}
				result = aiagent.ClientToolResult{Output: part.Output, Error: errMsg}
				found = true
				if len(result.Output) == 0 {
					result.Output = json.RawMessage("null")
				}
			}
		}
		if !found {
			return nil, "", errors.New("a result is required for each pending browser call")
		}
		if _, err := state.Kit.DB().Use[model.PendingTool]().Where("ID", call.ID).Where("OwnerID", owner).Update(ctx, oro.Map{"Status": "received", "Result": string(result.Output), "Error": result.Error}); err != nil {
			return nil, "", err
		}
		targets[call.InterruptID] = result
		messageID = call.MessageID
	}
	if len(targets) == 0 {
		return nil, "", errors.New("there are no pending tool calls")
	}
	if err := state.persistApprovalParts(ctx, owner, sessionID, messageID); err != nil {
		return nil, "", err
	}
	return targets, messageID, nil
}

type StreamWriter func(context.Context, *adk.AsyncIterator[*adk.AgentEvent], uistream.StreamOptions) error

// InputError is a request the chat cannot serve. Code, when set, names it
// for the reader: the endpoint translates ai.chat.error.<code> into the
// requester's language and falls back to Message.
type InputError struct {
	Status  int
	Code    string
	Message string
}

func (err *InputError) Error() string        { return err.Message }
func (err *InputError) ErrorStatus() int     { return err.Status }
func (err *InputError) ErrorCode() string    { return err.Code }
func (err *InputError) ErrorMessage() string { return err.Message }
func inputError(status int, value any) error {
	return &InputError{Status: status, Message: fmt.Sprint(value)}
}

func (state *Service) Chat(ctx context.Context, owner string, input ChatInput, can func(string) bool, write StreamWriter) error {
	return state.ChatWithOptions(ctx, input, ChatOptions{
		Caller: aula.Caller{Kind: aula.CallerAdmin, UID: owner},
		Source: "admin_chat",
		Can:    can,
		AllowedAssistant: func(a *model.Assistant) bool {
			return a != nil && (a.Type == "" || a.Type == "admin")
		},
	}, write)
}

func (state *Service) recordChatOutcome(ctx context.Context, modelID uint64, callerErr, streamErr error) {
	if callerErr != nil {
		return
	}
	if streamErr == nil {
		state.RecordModelSuccess(modelID)
	} else if !isNonModelError(streamErr) {
		state.RecordModelFailure(ctx, modelID)
	}
}

func isNonModelError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var inputErr *InputError
	if errors.As(err, &inputErr) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "admin api ") && strings.Contains(msg, " denied (HTTP ")
}

func redactAuditArguments(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) == 0 {
		return ""
	}
	return string(aula.RedactSensitiveJSON([]byte(trimmed)))
}

// WithSessionLock serializes edits and chat turns for one owned conversation.
func (state *Service) WithSessionLock(ctx context.Context, owner, sessionID string, fn func(context.Context) error) error {
	return state.Kit.Locker().With(ctx, "aula:ai:session:"+owner+":"+sessionID, fn, lock.AutoRenew(true))
}

// ChatWithOptions executes a full agent turn for either back-office admins or external/user callers.
func (state *Service) ChatWithOptions(ctx context.Context, input ChatInput, opts ChatOptions, write StreamWriter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !opts.SkipEnabledCheck && !state.Enabled(ctx) {
		return &InputError{Status: http.StatusForbidden, Code: "switched_off", Message: "The AI assistant is switched off"}
	}
	owner := opts.Caller.UID
	if owner == "" {
		return inputError(http.StatusUnauthorized, "Caller identity is required")
	}
	var err error
	if input.SessionID == "" {
		input.SessionID = strings.TrimSpace(input.ID)
	}
	if input.SessionID == "" {
		input.SessionID, err = randomID()
		if err != nil {
			return err
		}
	}
	if !sessionIDPattern.MatchString(input.SessionID) || len(input.ClientTools) > 32 || len(input.UI) > 64<<10 {
		return inputError(http.StatusBadRequest, "Invalid conversation identifier or oversized browser context")
	}
	if len(input.ToolResults) > 0 {
		return inputError(http.StatusBadRequest, "Tool results must identify a stored pending call in the latest assistant message")
	}
	if input.ApprovalMode != "" && input.ApprovalMode != "ask" && input.ApprovalMode != "auto" {
		return inputError(http.StatusBadRequest, "Invalid approval mode")
	}
	return state.WithSessionLock(ctx, owner, input.SessionID, func(callCtx context.Context) error {
		return state.chatTurn(callCtx, owner, input, opts, write)
	})
}

// approvalNoticeKey names the notice about a conversation's waiting approvals.
func approvalNoticeKey(sessionID string) string { return "ai.approval:" + sessionID }

// formatUserContextPrompt renders attached @ context items stored in message.Extra["parts"]
// into a concise informational block for the LLM without mutating the persisted user text.
func formatUserContextPrompt(extra map[string]any) string {
	if len(extra) == 0 {
		return ""
	}
	rawParts, ok := extra["parts"]
	if !ok || rawParts == nil {
		return ""
	}
	var parts []map[string]any
	switch typed := rawParts.(type) {
	case []map[string]any:
		parts = typed
	case []any:
		for _, entry := range typed {
			if m, ok := entry.(map[string]any); ok {
				parts = append(parts, m)
			}
		}
	}
	var lines []string
	for _, part := range parts {
		if t, _ := part["type"].(string); t != "context" {
			continue
		}
		var items []map[string]any
		switch typed := part["items"].(type) {
		case []map[string]any:
			items = typed
		case []any:
			for _, entry := range typed {
				if m, ok := entry.(map[string]any); ok {
					items = append(items, m)
				}
			}
		}
		for _, item := range items {
			id, _ := item["id"].(string)
			label, _ := item["label"].(string)
			kind, _ := item["kind"].(string)
			desc, _ := item["description"].(string)
			if label == "" && id == "" {
				continue
			}
			meta := make([]string, 0, 3)
			if id != "" {
				meta = append(meta, "id="+id)
			}
			if kind != "" {
				meta = append(meta, "kind="+kind)
			}
			if desc != "" {
				meta = append(meta, desc)
			}
			if len(meta) > 0 {
				lines = append(lines, fmt.Sprintf("- @%s (%s)", label, strings.Join(meta, ", ")))
			} else {
				lines = append(lines, fmt.Sprintf("- @%s", label))
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "[Referenced context (informational only; grants no permissions):\n" + strings.Join(lines, "\n") + "]"
}

// sanitizeModelHistory strips UI-only metadata from stored session messages and ensures
// every assistant tool call is immediately followed by a matching tool result message.
// Interrupted or crashed tool calls receive a synthetic error output so subsequent turns
// and retries never fail provider validation ("No tool output found for function call ...").
func sanitizeModelHistory(native []*schema.Message) []*schema.Message {
	messages := make([]*schema.Message, 0, len(native))
	for i := 0; i < len(native); i++ {
		value := native[i]
		if value == nil {
			continue
		}
		if value.Role == schema.Tool {
			// Stray tool message with no immediately preceding assistant tool call.
			continue
		}
		copied := *value
		if copied.Role == schema.User {
			if ctxBlock := formatUserContextPrompt(value.Extra); ctxBlock != "" {
				if strings.TrimSpace(copied.Content) != "" {
					copied.Content = copied.Content + "\n\n" + ctxBlock
				} else {
					copied.Content = ctxBlock
				}
			}
		}
		copied.Extra = nil
		copied.ReasoningContent = ""
		messages = append(messages, &copied)
		if copied.Role != schema.Assistant || len(copied.ToolCalls) == 0 {
			continue
		}
		expected := make(map[string]bool, len(copied.ToolCalls))
		for _, tc := range copied.ToolCalls {
			if tc.ID != "" {
				expected[tc.ID] = true
			}
		}
		answered := make(map[string]bool, len(copied.ToolCalls))
		j := i + 1
		for ; j < len(native) && native[j] != nil && native[j].Role == schema.Tool; j++ {
			toolMsg := *native[j]
			if !expected[toolMsg.ToolCallID] || answered[toolMsg.ToolCallID] {
				continue
			}
			toolMsg.Extra = nil
			toolMsg.ReasoningContent = ""
			messages = append(messages, &toolMsg)
			answered[toolMsg.ToolCallID] = true
		}
		for _, tc := range copied.ToolCalls {
			if tc.ID == "" || answered[tc.ID] {
				continue
			}
			messages = append(messages, &schema.Message{
				Role:       schema.Tool,
				ToolCallID: tc.ID,
				ToolName:   tc.Function.Name,
				Content:    `{"error":"Tool call was interrupted before producing a result"}`,
			})
		}
		i = j - 1
	}
	return messages
}

// syncApprovalNotice tells the owner when an agent waits on their approval
// and clears the notice once nothing in the conversation is waiting. The
// notice opens the conversation in the assistant panel, where they decide.
func (state *Service) syncApprovalNotice(ctx context.Context, owner string, conversation session.Session) error {
	waiting, err := state.Kit.DB().Use[model.Approval]().Where("OwnerID", owner).Where("SessionID", conversation.ID).Where("Finished", false).Where("Status", "pending").Get(ctx)
	if err != nil {
		return err
	}
	if len(waiting) == 0 {
		return state.Kit.ResolveNotice(ctx, approvalNoticeKey(conversation.ID), owner)
	}
	tool := waiting[0].ToolName
	if len(waiting) > 1 {
		tool = fmt.Sprintf("%s +%d", tool, len(waiting)-1)
	}
	return state.Kit.Notify(ctx, aula.Notice{
		Recipients: []string{owner}, Kind: aula.NoticeAction, Key: approvalNoticeKey(conversation.ID),
		Title: "An agent is waiting for your approval", TitleKey: "ai.notice.approvalTitle",
		Body: "{tool} in {conversation}", BodyKey: "ai.notice.approvalBody",
		Params: map[string]string{"tool": tool, "conversation": conversation.Title},
		Link:   "assistant:" + conversation.ID,
	})
}
