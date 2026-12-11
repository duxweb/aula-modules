package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/cloudwego/eino/adk"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/duxweb/aula"
	aiagent "github.com/duxweb/runa/ai/agent"
	"github.com/duxweb/runa/ai/tool"
)

// requiredToolApproval applies a module's approval requirement in both auto and ask modes.
// In ask mode Runa already checkpoints Write/Destructive tools, so this middleware only guards
// Read tools that explicitly declare RequireApproval=true; in auto mode it guards Read & Write.
type requiredToolApproval struct {
	adk.BaseChatModelAgentMiddleware
	kit   *aula.Kit
	tools *tool.Registry
	audit func(context.Context, aiagent.AuditRecord) error
	mode  aiagent.ApprovalMode
}

func (m *requiredToolApproval) WrapInvokableToolCall(_ context.Context, next adk.InvokableToolCallEndpoint, call *adk.ToolContext) (adk.InvokableToolCallEndpoint, error) {
	def, err := m.tools.Get(call.Name)
	if err != nil || def.Risk == tool.Destructive {
		return next, nil
	}
	if m.mode == aiagent.ApprovalAsk && def.Risk == tool.Write {
		return next, nil
	}
	return func(ctx context.Context, arguments string, opts ...einotool.Option) (string, error) {
		interrupted, saved, info := einotool.GetInterruptState[aiagent.ApprovalInfo](ctx)
		if !saved {
			if m.kit == nil || !m.kit.ToolRequiresApproval(call.Name, json.RawMessage(arguments)) {
				return next(ctx, arguments, opts...)
			}
			info = aiagent.ApprovalInfo{Name: def.Name, ToolCallID: call.CallID, Arguments: arguments, Risk: def.Risk}
		}
		target, hasDecision, decision := einotool.GetResumeContext[aiagent.ApprovalDecision](ctx)
		if !interrupted || !target {
			return "", einotool.StatefulInterrupt(ctx, info, info)
		}
		if !hasDecision || !decision.Approved {
			var err error
			if m.audit != nil {
				err = m.audit(ctx, aiagent.AuditRecord{Name: def.Name, Permission: def.Permission, Risk: def.Risk, Arguments: json.RawMessage(info.Arguments), StartedAt: time.Now(), Error: "tool call was rejected"})
			}
			return `{"error":"Tool call was rejected by the reader"}`, err
		}
		return next(ctx, info.Arguments, opts...)
	}, nil
}
