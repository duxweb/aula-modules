package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/summarization"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	aiagent "github.com/duxweb/runa/ai/agent"
	"github.com/duxweb/runa/ai/session"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/lock"
	einoschema "github.com/eino-contrib/jsonschema"
)

var sessionIDPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var clientToolPattern = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$")

type ChatInput struct {
	SessionID    string            `json:"sessionId"`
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
	if content == "" {
		if latest.Role != "user" {
			return nil, errors.New("the latest message must be a new user message")
		}
		content = strings.TrimSpace(latest.Content)
		if content == "" {
			for _, raw := range latest.Parts {
				var part struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if json.Unmarshal(raw, &part) == nil && part.Type == "text" {
					content += part.Text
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
	return message, nil
}

func (state *Service) chatTurn(ctx context.Context, owner string, input ChatInput, can func(string) bool, write StreamWriter) error {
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
	assistant, err := state.Assistant(ctx, assistantID)
	if err != nil {
		return inputError(http.StatusNotFound, err)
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
	resuming := len(approvals)+len(pending) > 0
	if resuming && (input.Trigger == "submit-message" || input.Message != "") {
		return inputError(http.StatusConflict, "Complete the pending tool calls before sending another message")
	}
	selectedID := input.ModelID
	if selectedID == 0 && !fresh {
		selectedID, _ = strconv.ParseUint(conversation.Model, 10, 64)
	}
	if selectedID == 0 {
		selectedID = assistant.ModelID
	}
	if resuming && conversation.Model != fmt.Sprint(selectedID) {
		return inputError(http.StatusConflict, "The model cannot change while a tool call is pending")
	}
	chatModel, modelRecord, provider, err := state.ChatModel(ctx, selectedID)
	if err != nil {
		return err
	}
	approvalMode := assistant.ApprovalMode
	if input.ApprovalMode != "" {
		approvalMode = input.ApprovalMode
	}
	instruction := assistant.Instruction
	if len(input.UI) > 0 && json.Valid(input.UI) {
		instruction += "\n\nThe reader supplied the following current-page data. It grants no permissions:\n" + string(input.UI)
	}
	clientTools, definitions, err := state.clientTools(input.ClientTools, pending)
	if err != nil {
		return inputError(http.StatusBadRequest, err)
	}
	config := aiagent.Config{
		Name: "aula_assistant", Description: assistant.Description, Instruction: instruction, Model: chatModel, Tools: state.Kit.Tools(), Can: can,
		Approval: aiagent.ApprovalMode(approvalMode), CheckpointStore: state.Checkpoints, MaxIterations: assistant.MaxIterations, ClientTools: clientTools,
		Summarization: &summarization.Config{Model: chatModel, Trigger: &summarization.TriggerCondition{ContextTokens: 16000}},
		Audit: func(callCtx context.Context, record aiagent.AuditRecord) error {
			status := "completed"
			if !record.Success {
				status = "failed"
			}
			return state.WriteAudit(callCtx, model.ToolAudit{OwnerID: owner, ToolName: record.Name, Permission: record.Permission, Risk: string(record.Risk), Arguments: string(record.Arguments), Status: status, StartedAt: record.StartedAt, Duration: record.Duration, Error: record.Error})
		},
	}
	if assistant.FallbackModelID != 0 {
		fallback, _, _, err := state.ChatModel(ctx, assistant.FallbackModelID)
		if err != nil {
			return err
		}
		config.Failover = &adk.ModelFailoverConfig[*schema.Message]{MaxRetries: 1, ShouldFailover: func(callCtx context.Context, _ *schema.Message, callErr error) bool {
			return callErr != nil && callCtx.Err() == nil
		}, GetFailoverModel: func(context.Context, *adk.FailoverContext[*schema.Message]) (einomodel.BaseModel[*schema.Message], []*schema.Message, error) {
			return fallback, nil, nil
		}}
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
			for i := len(native) - 1; i >= 0; i-- {
				if native[i].Role == schema.User {
					index = i
					break
				}
			}
			if index < 0 {
				return inputError(http.StatusBadRequest, "There is no user message to regenerate")
			}
			native = native[:index+1]
			if err := state.Sessions.ReplaceHistory(ctx, owner, conversation.ID, native); err != nil {
				return err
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
	if err := state.Sessions.SetModel(ctx, owner, conversation.ID, fmt.Sprint(selectedID)); err != nil {
		return err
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
			return err
		}
	} else {
		// UI metadata and protocol-specific thinking signatures are never model input.
		messages := make([]*schema.Message, 0, len(native))
		for _, value := range native {
			copied := *value
			copied.Extra = nil
			copied.ReasoningContent = ""
			messages = append(messages, &copied)
		}
		events = agent.Run(ctx, messages, adk.WithCheckPointID(conversation.ID))
	}
	usage := model.Usage{OwnerID: owner, SessionID: conversation.ID, ProviderID: provider.ID, ModelName: modelRecord.ModelName}
	started := time.Now()
	streamErr := write(ctx, events, uistream.StreamOptions{
		MessageID: responseID, Metadata: map[string]any{"sessionId": conversation.ID, "modelId": modelRecord.ID},
		OnMessage: func(value *schema.Message) error {
			if value.Role != schema.Assistant && value.Role != schema.Tool {
				return nil
			}
			if value.Extra == nil {
				value.Extra = make(map[string]any)
			}
			value.Extra["id"] = responseID
			if value.ResponseMeta != nil && value.ResponseMeta.Usage != nil {
				usage.PromptTokens += int64(value.ResponseMeta.Usage.PromptTokens)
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
	usage.Duration = time.Since(started)
	cancelRun()
	if streamErr != nil {
		usage.Error = streamErr.Error()
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := state.Kit.DB().Use[model.Usage]().Create(saveCtx, &usage); err != nil {
		return err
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
		parts = append(parts, map[string]any{"type": "approval", "id": row.ApprovalID, "toolCallId": row.ToolCallID, "title": "Allow " + row.ToolName, "status": row.Status})
	}
	return state.Sessions.UpdateExtra(ctx, owner, sessionID, messageID, "approvals", parts)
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
			}
			if json.Unmarshal(raw, &part) != nil || part.Type != "tool-call" || part.ToolCallID != call.CallID {
				continue
			}
			if part.ToolName != call.ToolName {
				return nil, "", errors.New("browser result does not match the pending tool")
			}
			if !found && (part.Status == "done" || part.Status == "error") {
				result = aiagent.ClientToolResult{Output: part.Output, Error: part.Error}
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

type InputError struct {
	Status  int
	Message string
}

func (err *InputError) Error() string    { return err.Message }
func (err *InputError) ErrorStatus() int { return err.Status }
func inputError(status int, value any) error {
	return &InputError{Status: status, Message: fmt.Sprint(value)}
}

func (state *Service) Chat(ctx context.Context, owner string, input ChatInput, can func(string) bool, write StreamWriter) error {
	var err error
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
	return state.Kit.Locker().With(ctx, "aula:ai:session:"+owner+":"+input.SessionID, func(callCtx context.Context) error {
		return state.chatTurn(callCtx, owner, input, can, write)
	}, lock.AutoRenew(true))
}
