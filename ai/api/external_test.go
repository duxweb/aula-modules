package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/runa/ai/uistream"
)

func TestCollectAgentTextPropagatesMidStreamError(t *testing.T) {
	iter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	sr, sw := schema.Pipe[*schema.Message](4)
	wantErr := errors.New("upstream stream interrupted")

	go func() {
		sw.Send(&schema.Message{Role: schema.Assistant, Content: "partial "}, nil)
		sw.Send(nil, wantErr)
		sw.Close()
	}()
	go func() {
		gen.Send(&adk.AgentEvent{
			Output: &adk.AgentOutput{
				MessageOutput: &adk.MessageVariant{
					IsStreaming:   true,
					MessageStream: sr,
				},
			},
		})
		gen.Close()
	}()

	text, _, _, err := collectAgentText(context.Background(), iter, uistream.StreamOptions{}, nil)
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected error %v, got %v (text=%q)", wantErr, err, text)
	}
	if text != "partial " {
		t.Fatalf("text = %q, want %q", text, "partial ")
	}
}

func TestCollectAgentTextUsesMessageRoleAndFirstToken(t *testing.T) {
	for _, stream := range []bool{false, true} {
		iter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
		variant := &adk.MessageVariant{Role: schema.Assistant, IsStreaming: stream}
		if stream {
			variant.MessageStream = schema.StreamReaderFromArray([]*schema.Message{{Role: schema.Assistant, Content: "One"}, {Content: "Two"}})
		} else {
			variant.Message = &schema.Message{Content: "OneTwo"}
		}
		gen.Send(&adk.AgentEvent{Output: &adk.AgentOutput{MessageOutput: variant}})
		gen.Close()
		var text, persisted string
		first := 0
		result, _, _, err := collectAgentText(t.Context(), iter, uistream.StreamOptions{OnMessage: func(msg *schema.Message) error {
			if msg.Role != schema.Assistant {
				t.Errorf("unexpected role %q", msg.Role)
			}
			persisted = msg.Content
			return nil
		}, OnFirstToken: func() { first++ }}, func(chunk string) error {
			if first != 1 {
				t.Error("first token not recorded before output")
			}
			text += chunk
			return nil
		})
		if err != nil || first != 1 || result != "OneTwo" || persisted != result || text != result {
			t.Fatalf("stream=%v first=%d collected=%q persisted=%q emitted=%q err=%v", stream, first, result, persisted, text, err)
		}
	}
}

func TestCollectAgentTextCancellation(t *testing.T) {
	for _, blockedStream := range []bool{false, true} {
		iter, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
		defer gen.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if blockedStream {
			reader, writer := schema.Pipe[*schema.Message](1)
			defer writer.Close()
			writer.Send(&schema.Message{Role: schema.Assistant, Content: "one"}, nil)
			gen.Send(&adk.AgentEvent{Output: &adk.AgentOutput{MessageOutput: &adk.MessageVariant{IsStreaming: true, MessageStream: reader}}})
		} else {
			cancel()
		}
		done := make(chan error, 1)
		go func() {
			_, _, _, err := collectAgentText(ctx, iter, uistream.StreamOptions{OnFirstToken: cancel}, nil)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation, got %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("cancellation did not release reader")
		}
	}
}

func TestOpenAIStreamErrorTerminatesResponse(t *testing.T) {
	w := httptest.NewRecorder()
	writeOpenAIStreamError(w)
	if !strings.HasPrefix(w.Body.String(), `data: {"error":`) || !strings.HasSuffix(w.Body.String(), "data: [DONE]\n\n") || !w.Flushed {
		t.Fatalf("unexpected error frame: %q", w.Body.String())
	}
}
