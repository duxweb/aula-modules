package contract

import "github.com/duxweb/aula"

// ResolveCallerInput passes raw HTTP authentication headers to an external user-center module.
type ResolveCallerInput struct {
	Authorization string            `json:"authorization,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Scope         string            `json:"scope,omitempty"`
}

// ResolveCallerOutput returns the authenticated user caller when handled by a user-center module.
type ResolveCallerOutput struct {
	Matched bool        `json:"matched"`
	Caller  aula.Caller `json:"caller"`
}

// ResolveCaller lets a user-center module authenticate end-user requests for external AI APIs
// without creating a reverse dependency from the AI module to the user center.
var ResolveCaller = aula.RequestOf[ResolveCallerInput, ResolveCallerOutput]("ai.caller.resolve")

// CheckQuotaInput lets a billing or user-center module enforce balance/quota before a model call.
type CheckQuotaInput struct {
	Caller      aula.Caller `json:"caller"`
	AssistantID uint64      `json:"assistant_id,omitempty"`
	ModelID     uint64      `json:"model_id,omitempty"`
	Source      string      `json:"source,omitempty"`
}

// CheckQuotaOutput reports whether the call may proceed.
type CheckQuotaOutput struct {
	Allowed bool   `json:"allowed"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// CheckQuota is invoked before running a chat or embedding request when a handler is registered.
var CheckQuota = aula.RequestOf[CheckQuotaInput, CheckQuotaOutput]("ai.quota.check")

// UsageEvent is emitted after every recorded AI call for billing or telemetry subscribers.
type UsageEvent struct {
	Caller           aula.Caller `json:"caller"`
	AssistantID      uint64      `json:"assistant_id,omitempty"`
	ProviderID       uint64      `json:"provider_id,omitempty"`
	ModelID          uint64      `json:"model_id,omitempty"`
	ModelName        string      `json:"model"`
	Source           string      `json:"source"`
	Status           string      `json:"status"`
	PromptTokens     int64       `json:"prompt_tokens"`
	CachedTokens     int64       `json:"cached_tokens,omitempty"`
	CompletionTokens int64       `json:"completion_tokens"`
	TotalTokens      int64       `json:"total_tokens"`
	TTFTMs           int64       `json:"ttft_ms"`
	DurationMs       int64       `json:"duration_ms"`
}

// UsageRecorded is broadcast whenever an AI usage row is persisted.
const UsageRecorded = "ai.usage.recorded"
