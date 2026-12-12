package service

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/adk"
	einomodel "github.com/cloudwego/eino/components/model"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/duxweb/aula"
	aiagent "github.com/duxweb/runa/ai/agent"
	"github.com/duxweb/runa/ai/tool"
)

type memCheckpointStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (s *memCheckpointStore) Get(_ context.Context, id string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.data[id]
	return b, ok, nil
}

func (s *memCheckpointStore) Set(_ context.Context, id string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data == nil {
		s.data = make(map[string][]byte)
	}
	cp := make([]byte, len(value))
	copy(cp, value)
	s.data[id] = cp
	return nil
}

type approvalTestChatModel struct {
	mu       sync.Mutex
	toolName string
	calls    int
}

func (m *approvalTestChatModel) Generate(_ context.Context, _ []*schema.Message, _ ...einomodel.Option) (*schema.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.calls == 1 {
		return &schema.Message{
			Role: schema.Assistant,
			ToolCalls: []schema.ToolCall{
				{
					ID:   "call-1",
					Type: "function",
					Function: schema.FunctionCall{
						Name:      m.toolName,
						Arguments: `{"id":1}`,
					},
				},
			},
		}, nil
	}
	return &schema.Message{Role: schema.Assistant, Content: "done"}, nil
}

func (m *approvalTestChatModel) Stream(ctx context.Context, in []*schema.Message, opts ...einomodel.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, err := m.Generate(ctx, in, opts...)
	if err != nil {
		return nil, err
	}
	sr, sw := schema.Pipe[*schema.Message](1)
	sw.Send(msg, nil)
	sw.Close()
	return sr, nil
}

func (m *approvalTestChatModel) WithTools(_ []*schema.ToolInfo) (einomodel.ToolCallingChatModel, error) {
	return m, nil
}

func TestRequiredToolApprovalReadAndNilAudit(t *testing.T) {
	ctx := context.Background()
	app := aula.New()
	kit := app.Kit()

	type readReq struct {
		ID int `json:"id"`
	}
	type emptyReq struct{}

	reg := tool.NewRegistry()
	readExecuted := 0
	if err := reg.Register(tool.Define[readReq, map[string]any]{
		Name:        "secret.read",
		Description: "Reads sensitive data",
		Permission:  "secret.read",
		Risk:        tool.Read,
		Handler: func(_ context.Context, _ readReq) (map[string]any, error) {
			readExecuted++
			return map[string]any{"ok": true}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(tool.Define[emptyReq, map[string]any]{
		Name:        "danger.delete",
		Description: "Destructive tool",
		Permission:  "danger.delete",
		Risk:        tool.Destructive,
		Handler: func(_ context.Context, _ emptyReq) (map[string]any, error) {
			return map[string]any{"ok": true}, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	kit.SetToolMeta(aula.ToolMeta{Name: "secret.read", RequireApproval: true})
	kit.SetToolMeta(aula.ToolMeta{Name: "danger.delete", RequireApproval: true})

	mw := &requiredToolApproval{kit: kit, tools: reg, audit: nil}

	// 1. tool.Destructive must be skipped by requiredToolApproval (handled by runa/ai/agent).
	nextCalled := false
	wrappedDestructive, err := mw.WrapInvokableToolCall(ctx, func(_ context.Context, _ string, _ ...einotool.Option) (string, error) {
		nextCalled = true
		return `{"ok":true}`, nil
	}, &adk.ToolContext{Name: "danger.delete", CallID: "c-dest"})
	if err != nil {
		t.Fatalf("WrapInvokableToolCall(destructive): %v", err)
	}
	if _, err := wrappedDestructive(ctx, `{}`); err != nil {
		t.Fatalf("destructive tool should pass through without interrupt, got %v", err)
	}
	if !nextCalled {
		t.Fatal("expected destructive tool to pass through directly to next")
	}

	// 2. tool.Read with RequireApproval must interrupt AND rejecting with audit == nil must not panic.
	store := &memCheckpointStore{}
	agent, err := aiagent.New(ctx, aiagent.Config{
		Name:            "approval-test-agent",
		Description:     "Tests read tool approval and nil audit rejection",
		Model:           &approvalTestChatModel{toolName: "secret.read"},
		Tools:           reg,
		Approval:        aiagent.ApprovalAuto,
		Can:             func(string) bool { return true },
		CheckpointStore: store,
		Middleware:      []adk.ChatModelAgentMiddleware{mw},
	})
	if err != nil {
		t.Fatalf("aiagent.New: %v", err)
	}

	var interruptID string
	iter := agent.Query(ctx, "read secret", adk.WithCheckPointID("cp-1"))
	for {
		ev, ok := iter.Next()
		if !ok {
			break
		}
		if ev.Err != nil {
			t.Fatalf("initial run error: %v", ev.Err)
		}
		if ev.Action != nil && ev.Action.Interrupted != nil {
			for _, ic := range ev.Action.Interrupted.InterruptContexts {
				interruptID = ic.ID
			}
		}
	}
	if interruptID == "" {
		t.Fatal("expected tool.Read with RequireApproval to trigger an approval interrupt")
	}
	if readExecuted != 0 {
		t.Fatalf("expected tool.Read handler not to execute before approval, executed=%d", readExecuted)
	}

	// Resume with rejection and nil audit hook -> must complete cleanly without panicking.
	resumeIter, err := agent.Runner.ResumeWithParams(ctx, "cp-1", &adk.ResumeParams{
		Targets: map[string]any{
			interruptID: aiagent.ApprovalDecision{Approved: false},
		},
	})
	if err != nil {
		t.Fatalf("ResumeWithParams: %v", err)
	}
	for {
		ev, ok := resumeIter.Next()
		if !ok {
			break
		}
		if ev.Err != nil {
			t.Fatalf("resume after rejection returned error: %v", ev.Err)
		}
	}
	if readExecuted != 0 {
		t.Fatalf("expected rejected tool.Read handler not to execute, executed=%d", readExecuted)
	}
}

func TestAssistantMetaCacheConcurrentInit(t *testing.T) {
	svc := &Service{}
	const goroutines = 32
	results := make([]*assistantMetaCache, goroutines)
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := range goroutines {
		go func(idx int) {
			defer wg.Done()
			if idx%4 == 0 {
				svc.InvalidateAssistantMetaCache()
			}
			results[idx] = svc.assistantMeta()
			if idx%4 == 1 {
				svc.InvalidateAssistantMetaCache()
			}
		}(i)
	}
	wg.Wait()

	first := results[0]
	if first == nil {
		t.Fatal("expected non-nil assistantMetaCache")
	}
	for i, c := range results {
		if c != first {
			t.Fatalf("goroutine %d got different cache pointer", i)
		}
	}
}

func TestUsageStatsMySQLUTCNormalization(t *testing.T) {
	wantUTC := "IFNULL(CONVERT_TZ(created_at, @@session.time_zone, '+00:00'), created_at)"
	for _, gran := range []string{"hour", "day", "month"} {
		expr, err := sqlUsageBucketExpr("mysql", gran)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(expr, wantUTC) {
			t.Fatalf("sqlUsageBucketExpr(mysql, %q) = %q, want UTC normalization %q", gran, expr, wantUTC)
		}
	}
	dowExpr, hrExpr := sqlUsageHourlyExpr("mysql")
	if !strings.Contains(dowExpr, wantUTC) || !strings.Contains(hrExpr, wantUTC) {
		t.Fatalf("sqlUsageHourlyExpr(mysql) = (%q, %q), want UTC normalization %q", dowExpr, hrExpr, wantUTC)
	}
}
