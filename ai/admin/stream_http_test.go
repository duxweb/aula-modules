package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/runa/core/sse"
)

// Hold a content write instead of relying on platform-specific socket buffer sizes.
type pausedSubscriber struct {
	http.ResponseWriter
	ctx     context.Context
	blocked chan struct{}
}

func (w *pausedSubscriber) Flush() { w.ResponseWriter.(http.Flusher).Flush() }

func (w *pausedSubscriber) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(`"content":"first"`)) {
		close(w.blocked)
		<-w.ctx.Done()
		return 0, w.ctx.Err()
	}
	return w.ResponseWriter.Write(p)
}

func TestExternalStreamOverLoopback(t *testing.T) {
	for _, tc := range []struct {
		protocol string
		cases    []string
	}{
		{"openai", []string{"complete", "truncated", "transport_abort", "disconnect"}},
		{"openai-responses", []string{"complete", "truncated", "provider_error", "disconnect", "slow_subscriber", "deadline"}},
	} {
		for _, scenario := range tc.cases {
			t.Run(tc.protocol+"/"+scenario, func(t *testing.T) {
				testExternalStream(t, tc.protocol, scenario)
			})
		}
	}
}

func testExternalStream(t *testing.T, protocol, scenario string) {
	fixture := newModelsFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	firstRead := make(chan struct{})
	providerCanceled := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Stream bool }
		path := "/v1/responses"
		if protocol == "openai" {
			path = "/v1/chat/completions"
		}
		if r.URL.Path != path || json.NewDecoder(r.Body).Decode(&body) != nil || !body.Stream {
			t.Error("expected a streaming model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(frame string) {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", frame)
			w.(http.Flusher).Flush()
		}
		if protocol == "openai" {
			send(`{"id":"test","object":"chat.completion.chunk","model":"loopback","choices":[{"index":0,"delta":{"role":"assistant","content":"first"},"finish_reason":null}]}`)
		} else {
			send(`{"type":"response.output_text.delta","delta":"first"}`)
		}
		// The client must receive actual content, not just the assistant role,
		// before the upstream can finish. No timing threshold approximates TTFT.
		select {
		case <-firstRead:
		case <-r.Context().Done():
			providerCanceled <- struct{}{}
			return
		case <-ctx.Done():
			return
		}
		switch scenario {
		case "complete":
			if protocol == "openai" {
				send(`{"id":"test","object":"chat.completion.chunk","model":"loopback","choices":[{"index":0,"delta":{"content":" second"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
				send("[DONE]")
				return
			}
			send(`{"type":"response.output_text.delta","delta":" second"}`)
			send(`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":3,"output_tokens":2,"total_tokens":5}}}`)
		case "truncated":
			// Clean HTTP EOF without a terminal event.
			return
		case "transport_abort":
			// End the chunked transfer abruptly at the socket level.
			panic(http.ErrAbortHandler)
		case "provider_error":
			send(`{"type":"response.failed","response":{"error":{"message":"private-upstream-detail"}}}`)
		default:
			select {
			case <-r.Context().Done():
				providerCanceled <- struct{}{}
			case <-ctx.Done():
			}
		}
	}))
	t.Cleanup(upstream.Close)
	modelID, assistantID, key := createStreamAssistant(t, fixture, protocol, upstream.URL)

	done := make(chan struct{})
	blocked := make(chan struct{})
	handler := fixture.app.Kit().RouteRegistry().Handler()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		if scenario == "deadline" {
			run, stop := context.WithTimeout(r.Context(), 2*time.Second)
			defer stop()
			r = r.WithContext(run)
		}
		if scenario == "slow_subscriber" {
			w = &pausedSubscriber{w, r.Context(), blocked}
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(gateway.Close)
	body := fmt.Sprintf(`{"model":"assistant:%d","session_id":"stream-test","stream":true,"messages":[{"role":"user","content":"hello"}]}`, assistantID)
	client, disconnect := context.WithCancel(ctx)
	defer disconnect()
	req, err := http.NewRequestWithContext(client, http.MethodPost, gateway.URL+"/api/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := gateway.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected an SSE response, got HTTP %d", res.StatusCode)
	}
	wait := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		}
	}
	if scenario == "slow_subscriber" {
		wait(blocked, "blocked downstream write")
		disconnect()
	} else {
		checkStreamFrames(t, res.Body, scenario, firstRead, disconnect)
	}
	if scenario == "disconnect" || scenario == "slow_subscriber" || scenario == "deadline" {
		wait(providerCanceled, "upstream request cancellation")
	}
	wait(done, "request handler exit")
	rows, err := fixture.db.Use[model.Usage]().Where("SessionID", "stream-test").Get(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected one recorded usage row, got %d, error %v", len(rows), err)
	}
	if scenario == "complete" {
		if rows[0].Status != "success" || rows[0].TotalTokens != 5 {
			t.Fatalf("unexpected successful usage: status %s, tokens %d", rows[0].Status, rows[0].TotalTokens)
		}
	} else if rows[0].Status != "error" || rows[0].Error == "" {
		t.Fatal("interrupted turn recorded as a successful completion")
	}
	if rows[0].TTFTMs < 1 || rows[0].Source != "external_api" || rows[0].ModelID != modelID {
		t.Fatal("missing first token or incorrect usage attribution")
	}
	if err := fixture.state.WithSessionLock(ctx, rows[0].OwnerID, rows[0].SessionID, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("session lock was not released: %v", err)
	}
}

func checkStreamFrames(t *testing.T, reader io.Reader, scenario string, firstRead chan<- struct{}, disconnect context.CancelFunc) {
	t.Helper()
	var frames []string
	for frame, readErr := range sse.Events(reader, 64<<10) {
		if readErr != nil {
			t.Fatal(readErr)
		}
		if bytes.Contains(frame.Data, []byte("private-upstream-detail")) || bytes.Contains(frame.Data, []byte(providerKey)) {
			t.Fatal("stream leaked provider details")
		}
		if string(frame.Data) == "[DONE]" {
			frames = append(frames, "done")
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta  struct{ Role, Content string }
				Finish string `json:"finish_reason"`
			}
			Error struct{ Code string }
		}
		if json.Unmarshal(frame.Data, &chunk) != nil {
			t.Fatal("invalid downstream JSON event")
		}
		if chunk.Error.Code != "" {
			frames = append(frames, chunk.Error.Code)
			continue
		}
		if len(chunk.Choices) != 1 {
			t.Fatal("expected one downstream choice")
		}
		choice := chunk.Choices[0]
		frames = append(frames, choice.Delta.Role+choice.Delta.Content+choice.Finish)
		if choice.Delta.Content == "first" {
			if len(frames) != 2 {
				t.Fatal("first content appeared out of order")
			}
			close(firstRead)
			if scenario == "disconnect" {
				disconnect()
				break
			}
		}
	}
	want := "assistant|first"
	switch scenario {
	case "complete":
		want += "| second|stop|done"
	case "truncated", "transport_abort", "provider_error":
		want += "|stream_error|done"
	}
	if strings.Join(frames, "|") != want {
		t.Fatalf("unexpected downstream frame sequence, want %q, got %d frames", want, len(frames))
	}
}

func createStreamAssistant(t *testing.T, fixture *modelsFixture, protocol, baseURL string) (uint64, uint64, string) {
	t.Helper()
	providerID := fixture.provider("Loopback", protocol, baseURL+"/v1")
	modelID := fixture.model(providerID, "loopback", "chat")
	assistant := fixture.request("POST", "/ai/assistants", fmt.Sprintf(
		`{"name":"Test Bot","type":"user","instruction":"Reply","models":[{"model_id":%d,"weight":1,"enabled":true}],"enabled":true}`, modelID), "admin")
	var created struct{ Data struct{ ID uint64 } }
	if json.Unmarshal(assistant.Body.Bytes(), &created) != nil || created.Data.ID == 0 {
		t.Fatalf("creating assistant returned HTTP %d", assistant.Code)
	}
	key := fixture.request("POST", "/ai/api-keys", fmt.Sprintf(
		`{"name":"Loopback","scopes":["openai"],"assistant_ids":[%d],"enabled":true}`, created.Data.ID), "admin")
	var issued struct{ Data struct{ Key string } }
	if json.Unmarshal(key.Body.Bytes(), &issued) != nil || issued.Data.Key == "" {
		t.Fatalf("issuing local API key returned HTTP %d", key.Code)
	}

	return modelID, created.Data.ID, issued.Data.Key
}
