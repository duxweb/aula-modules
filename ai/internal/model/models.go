package model

import (
	"time"

	"github.com/duxweb/oro"
)

type Provider struct {
	oro.Model
	Name             string `json:"name"`
	Protocol         string `json:"protocol"`
	BaseURL          string `json:"base_url"`
	APIKeyCiphertext string `json:"-"`
	Enabled          bool   `json:"enabled"`
}

func (Provider) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_providers")
	schema.Field("Name").String().Size(128)
	schema.Field("Protocol").String().Size(32).Index()
	schema.Field("BaseURL").String().Size(512)
	schema.Field("APIKeyCiphertext").Text().Hidden()
	schema.Field("Enabled").Bool().Default(true).Index()
}

type Model struct {
	oro.Model
	ProviderID  uint64  `json:"provider_id"`
	Name        string  `json:"name"`
	ModelName   string  `json:"model"`
	Kind        string  `json:"kind"`
	MaxTokens   int     `json:"max_tokens"`
	Temperature float32 `json:"temperature"`
	Enabled     bool    `json:"enabled"`
}

func (Model) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_models")
	schema.Field("ProviderID").UnsignedBigInt().Index()
	schema.Field("Name").String().Size(128)
	schema.Field("ModelName").Column("model").String().Size(191)
	schema.Field("Kind").String().Size(32).Index()
	schema.Field("MaxTokens").Int().Default(0)
	schema.Field("Temperature").Float().Default(0)
	schema.Field("Enabled").Bool().Default(true).Index()
}

type Assistant struct {
	oro.Model
	Name            string `json:"name"`
	Description     string `json:"description"`
	Instruction     string `json:"instruction"`
	ModelID         uint64 `json:"model_id"`
	FallbackModelID uint64 `json:"fallback_model_id"`
	ApprovalMode    string `json:"approval_mode"`
	MaxIterations   int    `json:"max_iterations"`
	Enabled         bool   `json:"enabled"`
}

func (Assistant) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_assistants")
	schema.Field("Name").String().Size(128)
	schema.Field("Description").String().Size(255)
	schema.Field("Instruction").Text()
	schema.Field("ModelID").UnsignedBigInt().Index()
	schema.Field("FallbackModelID").UnsignedBigInt().Default(0)
	schema.Field("ApprovalMode").String().Size(16).Default("ask")
	schema.Field("MaxIterations").Int().Default(20)
	schema.Field("Enabled").Bool().Default(true).Index()
}

type MCPToken struct {
	oro.Model
	Name       string     `json:"name"`
	TokenHash  string     `json:"-"`
	AdminID    string     `json:"admin_id"`
	AllowWrite bool       `json:"allow_write"`
	ExpiresAt  *time.Time `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

func (MCPToken) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_mcp_tokens")
	schema.Field("Name").String().Size(128)
	schema.Field("TokenHash").String().Size(64).Unique().Hidden()
	schema.Field("AdminID").String().Size(64).Index()
	schema.Field("AllowWrite").Bool().Default(false)
	schema.Field("ExpiresAt").Timestamp().Nullable()
	schema.Field("RevokedAt").Timestamp().Nullable()
}

type Usage struct {
	oro.Model
	OwnerID          string        `json:"owner_id"`
	SessionID        string        `json:"session_id"`
	ProviderID       uint64        `json:"provider_id"`
	ModelName        string        `json:"model"`
	PromptTokens     int64         `json:"prompt_tokens"`
	CompletionTokens int64         `json:"completion_tokens"`
	Duration         time.Duration `json:"duration"`
	Error            string        `json:"error,omitempty"`
}

func (Usage) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_usage")
	schema.Field("OwnerID").String().Size(64).Index()
	schema.Field("SessionID").String().Size(128).Index()
	schema.Field("ProviderID").UnsignedBigInt().Default(0).Index()
	schema.Field("ModelName").String().Size(191)
	schema.Field("PromptTokens").BigInt().Default(0)
	schema.Field("CompletionTokens").BigInt().Default(0)
	schema.Field("Duration").BigInt().Default(0)
	schema.Field("Error").Text().Nullable()
}

type Approval struct {
	oro.Model
	OwnerID    string `json:"owner_id"`
	SessionID  string `json:"session_id"`
	ApprovalID string `json:"approval_id"`
	ToolCallID string `json:"tool_call_id"`
	ToolName   string `json:"tool_name"`
	Arguments  string `json:"arguments"`
	Risk       string `json:"risk"`
	Status     string `json:"status"`
	Decision   bool   `json:"decision"`
	Finished   bool   `json:"finished"`
	MessageID  string `json:"message_id"`
}

func (Approval) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_approvals")
	schema.Field("OwnerID").String().Size(64).Index()
	schema.Field("SessionID").String().Size(128).Index()
	schema.Field("ApprovalID").String().Size(512)
	schema.Field("ToolCallID").String().Size(128)
	schema.Field("ToolName").String().Size(128)
	schema.Field("Arguments").Text()
	schema.Field("Risk").String().Size(16)
	schema.Field("Status").String().Size(16).Index()
	schema.Field("Decision").Bool().Default(false)
	schema.Field("Finished").Bool().Default(false)
	schema.Field("MessageID").String().Size(128)
	schema.Unique("ai_approval_call", "SessionID", "MessageID", "ApprovalID")
}

type ToolAudit struct {
	oro.Model
	OwnerID    string        `json:"owner_id"`
	ToolName   string        `json:"tool_name"`
	Permission string        `json:"permission"`
	Risk       string        `json:"risk"`
	Arguments  string        `json:"arguments"`
	Status     string        `json:"status"`
	StartedAt  time.Time     `json:"started_at"`
	Duration   time.Duration `json:"duration"`
	Error      string        `json:"error,omitempty"`
}

// PendingTool records exactly which browser tool result may resume a checkpoint.
type PendingTool struct {
	oro.Model
	OwnerID     string `json:"owner_id"`
	SessionID   string `json:"session_id"`
	CallID      string `json:"call_id"`
	InterruptID string `json:"interrupt_id"`
	ToolName    string `json:"tool_name"`
	Arguments   string `json:"arguments"`
	Status      string `json:"status"`
	MessageID   string `json:"message_id"`
	InputSchema string `json:"input_schema"`
	Result      string `json:"result"`
	Error       string `json:"error"`
}

func (PendingTool) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_pending_tools")
	schema.Field("OwnerID").String().Size(64).Index()
	schema.Field("SessionID").String().Size(128).Index()
	schema.Field("CallID").String().Size(128)
	schema.Field("InterruptID").String().Size(512)
	schema.Field("ToolName").String().Size(128)
	schema.Field("Arguments").Text()
	schema.Field("Status").String().Size(16).Index()
	schema.Field("MessageID").String().Size(128)
	schema.Field("InputSchema").Text()
	schema.Field("Result").Text()
	schema.Field("Error").Text()
	schema.Unique("ai_pending_call", "SessionID", "MessageID", "CallID")
}

func (ToolAudit) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_tool_audits")
	schema.Field("OwnerID").String().Size(64).Index()
	schema.Field("ToolName").String().Size(128).Index()
	schema.Field("Permission").String().Size(191)
	schema.Field("Risk").String().Size(16)
	schema.Field("Arguments").Text()
	schema.Field("Status").String().Size(16).Index()
	schema.Field("StartedAt").Timestamp()
	schema.Field("Duration").BigInt().Default(0)
	schema.Field("Error").Text().Nullable()
}
