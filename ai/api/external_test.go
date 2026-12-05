package api

import (
	"context"
	"errors"
	"testing"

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
