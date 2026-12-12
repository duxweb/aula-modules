package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/runa/ai/uistream"
	"github.com/duxweb/runa/route"
)

func registerExternal(kit *aula.Kit, state *service.Service) error {
	// OpenAI-compatible protocol: /api/v1/*
	v1 := kit.RouteRegistry().Group("/api/v1")

	v1.Get("/models", func(ctx *route.Context) error {
		ext, err := state.ResolveExternalAuth(ctx.Context(), ctx.Request(), "openai")
		if err != nil {
			return err
		}
		rows, err := state.Kit.DB().Use[model.Assistant]().Select("ID", "Name", "Enabled", "Type", "CreatedAt").Where("Enabled", true).OrderBy("ID").Get(ctx.Context())
		if err != nil {
			return err
		}
		data := make([]map[string]any, 0, len(rows))
		for _, item := range rows {
			if !ext.CanAccessAssistant(item) {
				continue
			}
			data = append(data, map[string]any{
				"id":       fmt.Sprintf("assistant:%d", item.ID),
				"object":   "model",
				"created":  item.CreatedAt.Unix(),
				"owned_by": "aula",
				"name":     item.Name,
				"type":     item.Type,
			})
		}
		return ctx.JSON(map[string]any{"object": "list", "data": data})
	}).Name("ai.external.models").Summary("List accessible AI assistants (OpenAI compatible)").SkipAuth().SkipPermission().SkipDoc()

	v1.Post("/chat/completions", func(ctx *route.Context) error {
		ext, err := state.ResolveExternalAuth(ctx.Context(), ctx.Request(), "openai")
		if err != nil {
			return err
		}
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, 4<<20)
		var req struct {
			Model     string         `json:"model"`
			Stream    bool           `json:"stream"`
			User      string         `json:"user"`
			SessionID string         `json:"session_id"`
			Metadata  map[string]any `json:"metadata"`
			Messages  []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(ctx.Request().Body).Decode(&req); err != nil {
			return &service.InputError{Status: http.StatusBadRequest, Code: "invalid_json", Message: "Invalid JSON request body"}
		}
		assistantID, err := parseAssistantRef(req.Model)
		if err != nil {
			return &service.InputError{Status: http.StatusBadRequest, Code: "invalid_model", Message: err.Error()}
		}
		if len(req.Messages) == 0 {
			return &service.InputError{Status: http.StatusBadRequest, Code: "empty_messages", Message: "messages must not be empty"}
		}
		caller := ext.Caller
		if uid := strings.TrimSpace(req.User); uid != "" && ext.APIKey != nil {
			caller.Kind = aula.CallerUser
			caller.UID = uid
		}
		if len(req.Metadata) > 0 {
			extra := make(map[string]any, len(caller.Extra)+len(req.Metadata))
			for k, v := range caller.Extra {
				extra[k] = v
			}
			for k, v := range req.Metadata {
				// Never let unverified request metadata overwrite claims populated by a User Center JWT resolver.
				if ext.APIKey == nil {
					if _, exists := extra[k]; exists {
						continue
					}
				}
				extra[k] = v
			}
			caller.Extra = extra
		}

		// Extract latest user message text for the unified agent pipeline.
		lastText := ""
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == "user" {
				lastText = extractOpenAIContent(req.Messages[i].Content)
				break
			}
		}
		if strings.TrimSpace(lastText) == "" {
			return &service.InputError{Status: http.StatusBadRequest, Code: "empty_message", Message: "A user message is required"}
		}

		chatInput := service.ChatInput{
			SessionID:   req.SessionID,
			AssistantID: assistantID,
			Message:     lastText,
		}
		chatOpts := service.ChatOptions{
			Caller:           caller,
			Source:           "external_api",
			SkipEnabledCheck: true,
			AllowedAssistant: ext.CanAccessAssistant,
			OnUsage: func(totalTokens int64) {
				saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Context()), 5*time.Second)
				defer cancel()
				state.RecordAPIKeyUsage(saveCtx, ext.APIKey, totalTokens)
			},
		}

		if req.Stream {
			return writeOpenAIStream(ctx, state, req.Model, chatInput, chatOpts)
		}
		return writeOpenAIJSON(ctx, state, req.Model, chatInput, chatOpts)
	}).Name("ai.external.completions").Summary("OpenAI-compatible chat completions").SkipAuth().SkipPermission().SkipDoc()

	v1.Post("/embeddings", func(ctx *route.Context) error {
		ext, err := state.ResolveExternalAuth(ctx.Context(), ctx.Request(), "embeddings")
		if err != nil {
			return err
		}
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, 4<<20)
		var req struct {
			Model string          `json:"model"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.NewDecoder(ctx.Request().Body).Decode(&req); err != nil {
			return &service.InputError{Status: http.StatusBadRequest, Code: "invalid_json", Message: "Invalid JSON request body"}
		}
		texts := parseEmbeddingInputs(req.Input)
		if len(texts) == 0 {
			return &service.InputError{Status: http.StatusBadRequest, Code: "empty_input", Message: "input must be a non-empty string or string array"}
		}
		selected, err := findEmbeddingModel(ctx.Context(), state, req.Model)
		if err != nil {
			return err
		}
		if err := state.CheckExternalQuota(ctx.Context(), ext.Caller, 0, selected.ID, "embedding"); err != nil {
			return err
		}
		embedder, err := state.EmbeddingModel(ctx.Context(), selected.ID)
		if err != nil {
			return &service.InputError{Status: http.StatusConflict, Code: "no_model", Message: err.Error()}
		}
		started := time.Now()
		vectors, err := embedder.EmbedStrings(ctx.Context(), texts)
		dur := time.Since(started)
		usage := model.Usage{
			OwnerID:    ext.Caller.UID,
			ProviderID: selected.ProviderID,
			ModelID:    selected.ID,
			ModelName:  selected.ModelName,
			Source:     "embedding",
			Status:     "success",
			Duration:   dur,
		}
		if err != nil {
			usage.Status = "error"
			usage.Error = err.Error()
			_ = state.RecordUsage(ctx.Context(), usage, ext.Caller)
			return err
		}
		_ = state.RecordUsage(ctx.Context(), usage, ext.Caller)
		state.RecordAPIKeyUsage(ctx.Context(), ext.APIKey, 0)
		items := make([]map[string]any, 0, len(vectors))
		for i, vec := range vectors {
			items = append(items, map[string]any{
				"object":    "embedding",
				"index":     i,
				"embedding": vec,
			})
		}
		return ctx.JSON(map[string]any{
			"object": "list",
			"model":  selected.ModelName,
			"data":   items,
			"usage":  map[string]int{"prompt_tokens": 0, "total_tokens": 0},
		})
	}).Name("ai.external.embeddings").Summary("OpenAI-compatible embeddings").SkipAuth().SkipPermission().SkipDoc()

	// Native external streaming chat & user-scoped sessions: /api/ai/v1/*
	native := kit.RouteRegistry().Group("/api/ai/v1")

	native.Post("/chat", func(ctx *route.Context) error {
		ext, err := state.ResolveExternalAuth(ctx.Context(), ctx.Request(), "chat")
		if err != nil {
			return err
		}
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, 4<<20)
		input, err := ctx.Input[service.ChatInput]()
		if err != nil {
			return err
		}
		opts := service.ChatOptions{
			Caller:           ext.Caller,
			Source:           "user_chat",
			SkipEnabledCheck: true,
			AllowedAssistant: ext.CanAccessAssistant,
			OnUsage: func(totalTokens int64) {
				saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Context()), 5*time.Second)
				defer cancel()
				state.RecordAPIKeyUsage(saveCtx, ext.APIKey, totalTokens)
			},
		}
		return state.ChatWithOptions(ctx.Context(), *input, opts, func(callCtx context.Context, events *adk.AsyncIterator[*adk.AgentEvent], options uistream.StreamOptions) error {
			return uistream.WriteResponse(ctx.Response(), callCtx, events, options)
		})
	}).Name("ai.external.chat").Summary("Native streaming chat for end users and apps").SkipAuth().SkipPermission().SkipDoc()

	native.Get("/sessions", func(ctx *route.Context) error {
		ext, err := state.ResolveExternalAuth(ctx.Context(), ctx.Request(), "chat")
		if err != nil {
			return err
		}
		items, err := state.Sessions.List(ctx.Context(), ext.Caller.UID)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": items, "meta": map[string]int{"total": len(items)}})
	}).Name("ai.external.session.list").Summary("List caller's own chat sessions").SkipAuth().SkipPermission().SkipDoc()

	native.Get("/sessions/{id}", func(ctx *route.Context) error {
		ext, err := state.ResolveExternalAuth(ctx.Context(), ctx.Request(), "chat")
		if err != nil {
			return err
		}
		value, err := state.Sessions.Get(ctx.Context(), ext.Caller.UID, ctx.Param[string]("id"))
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		history, err := state.Sessions.History(ctx.Context(), ext.Caller.UID, value.ID)
		if err != nil {
			return err
		}
		messages := make([]*schema.Message, 0, len(history))
		for _, m := range history {
			messages = append(messages, m.Value)
		}
		return ctx.JSON(map[string]any{"data": map[string]any{
			"id":           value.ID,
			"title":        value.Title,
			"assistant_id": value.AssistantID,
			"messages":     uistream.Messages(messages),
		}})
	}).Name("ai.external.session.show").Summary("Read caller's own chat session").SkipAuth().SkipPermission().SkipDoc()

	native.Delete("/sessions/{id}", func(ctx *route.Context) error {
		ext, err := state.ResolveExternalAuth(ctx.Context(), ctx.Request(), "chat")
		if err != nil {
			return err
		}
		if err := state.Sessions.Delete(ctx.Context(), ext.Caller.UID, ctx.Param[string]("id")); err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		return ctx.JSON(map[string]any{"deleted": true})
	}).Name("ai.external.session.delete").Summary("Delete caller's own chat session").SkipAuth().SkipPermission().SkipDoc()

	return nil
}

func parseAssistantRef(raw string) (uint64, error) {
	ref := strings.TrimSpace(raw)
	if ref == "" {
		return 0, errors.New("model is required (use assistant:<id>)")
	}
	ref = strings.TrimPrefix(ref, "assistant:")
	id, err := strconv.ParseUint(ref, 10, 64)
	if err != nil || id == 0 {
		return 0, errors.New("model must identify an assistant (e.g. assistant:1)")
	}
	return id, nil
}

func extractOpenAIContent(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "text" {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	}
	return ""
}

func parseEmbeddingInputs(raw json.RawMessage) []string {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if strings.TrimSpace(single) != "" {
			return []string{single}
		}
		return nil
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		out := make([]string, 0, len(many))
		for _, s := range many {
			if strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func findEmbeddingModel(ctx context.Context, state *service.Service, ref string) (*model.Model, error) {
	query := state.Kit.DB().Use[model.Model]().Where("Kind", "embedding").Where("Enabled", true)
	ref = strings.TrimSpace(ref)
	if id, err := strconv.ParseUint(ref, 10, 64); err == nil && id > 0 {
		query = query.Where("ID", id)
	} else if ref != "" {
		query = query.Where("ModelName", ref)
	}
	selected, err := query.First(ctx)
	if err != nil {
		return nil, err
	}
	if selected == nil {
		return nil, &service.InputError{Status: http.StatusNotFound, Code: "no_model", Message: "Enabled embedding model not found"}
	}
	return selected, nil
}

// Keep callbacks on the request goroutine so cancellation cannot race writes.
func consumeAgentItems[T any](next func() (T, error), consume func(T) error) error {
	for {
		item, err := next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := consume(item); err != nil {
			return err
		}
	}
}

func collectAgentText(ctx context.Context, events *adk.AsyncIterator[*adk.AgentEvent], options uistream.StreamOptions, onChunk func(delta string) error) (string, int, int, error) {
	var full strings.Builder
	var promptTokens, completionTokens int
	emit := func(msg *schema.Message, role schema.RoleType) error {
		if role != schema.Assistant {
			return nil
		}
		if options.OnFirstToken != nil && (msg.Content != "" || msg.ReasoningContent != "") {
			options.OnFirstToken()
			options.OnFirstToken = nil
		}
		if msg.Content != "" {
			full.WriteString(msg.Content)
			if onChunk != nil {
				return onChunk(msg.Content)
			}
		}
		return nil
	}
	next, stop := uistream.PullEvents(ctx, events)
	defer stop()
	err := consumeAgentItems(next, func(event *adk.AgentEvent) error {
		if event == nil {
			return nil
		}
		if event.Output == nil || event.Output.MessageOutput == nil {
			return nil
		}
		mv := event.Output.MessageOutput
		role := mv.Role
		msg := mv.Message
		if mv.IsStreaming && mv.MessageStream != nil {
			var chunks []*schema.Message
			nextChunk, stopChunks := uistream.PullMessages(ctx, mv.MessageStream)
			defer stopChunks()
			err := consumeAgentItems(nextChunk, func(chunk *schema.Message) error {
				if chunk == nil {
					return nil
				}
				if role == "" {
					role = chunk.Role
				}
				chunks = append(chunks, chunk)
				return emit(chunk, role)
			})
			if err != nil || len(chunks) == 0 {
				return err
			}
			msg, err = schema.ConcatMessages(chunks)
			if err != nil {
				return err
			}
		} else if msg != nil {
			if role == "" {
				role = msg.Role
			}
			if err := emit(msg, role); err != nil {
				return err
			}
		}
		if msg == nil {
			return nil
		}
		if msg.Role == "" {
			copy := *msg
			copy.Role = role
			msg = &copy
		}
		if msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
			promptTokens += msg.ResponseMeta.Usage.PromptTokens
			completionTokens += msg.ResponseMeta.Usage.CompletionTokens
		}
		if options.OnMessage != nil {
			return options.OnMessage(msg)
		}
		return nil
	})
	return full.String(), promptTokens, completionTokens, err
}

func writeOpenAIJSON(ctx *route.Context, state *service.Service, modelRef string, input service.ChatInput, opts service.ChatOptions) error {
	var text string
	var promptTokens, completionTokens int
	var messageID string
	err := state.ChatWithOptions(ctx.Context(), input, opts, func(callCtx context.Context, events *adk.AsyncIterator[*adk.AgentEvent], options uistream.StreamOptions) error {
		messageID = options.MessageID
		var runErr error
		text, promptTokens, completionTokens, runErr = collectAgentText(callCtx, events, options, nil)
		return runErr
	})
	if err != nil {
		return err
	}
	return ctx.JSON(map[string]any{
		"id":      "chatcmpl-" + messageID,
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   modelRef,
		"choices": []map[string]any{{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": text},
			"finish_reason": "stop",
		}},
		"usage": map[string]int{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
			"total_tokens":      promptTokens + completionTokens,
		},
	})
}

func writeOpenAIStream(ctx *route.Context, state *service.Service, modelRef string, input service.ChatInput, opts service.ChatOptions) error {
	w := ctx.Response()
	flusher, _ := w.(http.Flusher)
	headersSent := false
	sendHeaders := func() {
		if headersSent {
			return
		}
		headersSent = true
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
	}
	writeChunk := func(id string, delta map[string]any, finish *string) error {
		sendHeaders()
		payload, err := json.Marshal(map[string]any{
			"id":      "chatcmpl-" + id,
			"object":  "chat.completion.chunk",
			"created": time.Now().Unix(),
			"model":   modelRef,
			"choices": []map[string]any{{
				"index":         0,
				"delta":         delta,
				"finish_reason": finish,
			}},
		})
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}

	var messageID string
	err := state.ChatWithOptions(ctx.Context(), input, opts, func(callCtx context.Context, events *adk.AsyncIterator[*adk.AgentEvent], options uistream.StreamOptions) error {
		messageID = options.MessageID
		if err := writeChunk(messageID, map[string]any{"role": "assistant"}, nil); err != nil {
			return err
		}
		_, _, _, runErr := collectAgentText(callCtx, events, options, func(delta string) error {
			return writeChunk(messageID, map[string]any{"content": delta}, nil)
		})
		return runErr
	})
	if !headersSent {
		return err
	}
	if ctx.Context().Err() != nil {
		return nil
	}
	if err != nil {
		writeOpenAIStreamError(w)
		return nil
	}
	stop := "stop"
	if err := writeChunk(messageID, map[string]any{}, &stop); err == nil {
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}
	return nil
}

// The HTTP status is already committed. Report an error without exposing
// provider details or sending a successful finish reason.
func writeOpenAIStreamError(w http.ResponseWriter) {
	_, _ = io.WriteString(w, `data: {"error":{"message":"The chat stream was interrupted","type":"server_error","code":"stream_error"}}`+"\n\ndata: [DONE]\n\n")
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}
