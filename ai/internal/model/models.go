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
	ProviderID       uint64  `json:"provider_id"`
	Name             string  `json:"name"`
	ModelName        string  `json:"model"`
	Kind             string  `json:"kind"`
	ContextWindow    int     `json:"context_window"`
	MaxTokens        int     `json:"max_tokens"`
	Temperature      float32 `json:"temperature"`
	ReasoningEfforts string  `json:"-"`
	InputModalities  string  `json:"-"`
	OutputModalities string  `json:"-"`
	Enabled          bool    `json:"enabled"`
}

func (Model) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_models")
	schema.Field("ProviderID").UnsignedBigInt().Index()
	schema.Field("Name").String().Size(128)
	schema.Field("ModelName").Column("model").String().Size(191)
	schema.Field("Kind").String().Size(32).Index()
	schema.Field("ContextWindow").Int().Default(200000)
	schema.Field("MaxTokens").Int().Default(0)
	schema.Field("Temperature").Float().Default(0)
	schema.Field("ReasoningEfforts").Text()
	schema.Field("InputModalities").Text()
	schema.Field("OutputModalities").Text()
	schema.Field("Enabled").Bool().Default(true).Index()
}

type ModelCatalog struct {
	oro.Model
	Source   string     `json:"source"`
	Count    int        `json:"count"`
	Data     string     `json:"-"`
	SyncedAt *time.Time `json:"synced_at"`
}

func (ModelCatalog) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_model_catalog")
	schema.Field("Source").String().Size(255)
	schema.Field("Count").Int().Default(0)
	schema.Field("Data").Text()
	schema.Field("SyncedAt").Timestamp().Nullable()
}

type Assistant struct {
	oro.Model
	Name             string `json:"name"`
	Icon             string `json:"icon"`
	Color            string `json:"color"`
	Type             string `json:"type"`
	Description      string `json:"description"`
	Instruction      string `json:"instruction"`
	ModelStrategy    string `json:"model_strategy"`
	ModelID          uint64 `json:"model_id"`
	Tools            string `json:"-"`
	SkillIDs         string `json:"-"`
	MCPTools         string `json:"-"`
	KnowledgeBaseIDs string `json:"-"`
	ApprovalMode     string `json:"approval_mode"`
	MaxIterations    int    `json:"max_iterations"`
	SummaryThreshold int    `json:"summary_threshold"`
	Enabled          bool   `json:"enabled"`
}

func (Assistant) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_assistants")
	schema.Field("Name").String().Size(128)
	schema.Field("Icon").String().Size(64).Default("robotic")
	schema.Field("Color").String().Size(16).Default("#3b82f6")
	schema.Field("Type").String().Size(16).Default("admin").Index()
	schema.Field("Description").String().Size(255)
	schema.Field("Instruction").Text()
	schema.Field("ModelStrategy").String().Size(24).Default("failover")
	schema.Field("ModelID").UnsignedBigInt().Default(0).Index()
	schema.Field("Tools").Text()
	schema.Field("SkillIDs").Text()
	schema.Field("MCPTools").Text()
	schema.Field("KnowledgeBaseIDs").Text()
	schema.Field("ApprovalMode").String().Size(16).Default("ask")
	schema.Field("MaxIterations").Int().Default(20)
	schema.Field("SummaryThreshold").Int().Default(80)
	schema.Field("Enabled").Bool().Default(true).Index()
}

type AssistantModel struct {
	oro.Model
	AssistantID     uint64 `json:"assistant_id"`
	ModelID         uint64 `json:"model_id"`
	Sort            int    `json:"sort"`
	Weight          int    `json:"weight"`
	ReasoningEffort string `json:"reasoning_effort"`
	Enabled         bool   `json:"enabled"`
}

func (AssistantModel) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_assistant_models")
	schema.Field("AssistantID").UnsignedBigInt().Index()
	schema.Field("ModelID").UnsignedBigInt().Index()
	schema.Field("Sort").Int().Default(0)
	schema.Field("Weight").Int().Default(1)
	schema.Field("ReasoningEffort").String().Size(32)
	schema.Field("Enabled").Bool().Default(true)
}

type Skill struct {
	oro.Model
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Content     string `json:"content"`
	InjectMode  string `json:"inject_mode"`
	SourceType  string `json:"source_type"`
	SourceURL   string `json:"source_url"`
	SourceRef   string `json:"source_ref"`
	Version     string `json:"version"`
	Tools       string `json:"-"`
	Enabled     bool   `json:"enabled"`
}

func (Skill) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_skills")
	schema.Field("Slug").String().Size(96).Unique()
	schema.Field("Name").String().Size(128)
	schema.Field("Icon").String().Size(64).Default("book-open-01")
	schema.Field("Color").String().Size(16).Default("#8b5cf6")
	schema.Field("Description").String().Size(255)
	schema.Field("Content").Text()
	schema.Field("InjectMode").String().Size(24).Default("on_demand")
	schema.Field("SourceType").String().Size(32).Default("manual")
	schema.Field("SourceURL").String().Size(512)
	schema.Field("SourceRef").String().Size(128)
	schema.Field("Version").String().Size(64)
	schema.Field("Tools").Text()
	schema.Field("Enabled").Bool().Default(true).Index()
}

type SkillFile struct {
	oro.Model
	SkillID uint64 `json:"skill_id"`
	Path    string `json:"path"`
	Content string `json:"content"`
	Size    int    `json:"size"`
}

func (SkillFile) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_skill_files")
	schema.Field("SkillID").UnsignedBigInt().Index()
	schema.Field("Path").String().Size(255)
	schema.Field("Content").Text()
	schema.Field("Size").Int().Default(0)
}

type MCPServer struct {
	oro.Model
	Name              string     `json:"name"`
	Transport         string     `json:"transport"`
	Endpoint          string     `json:"endpoint"`
	HeadersCiphertext string     `json:"-"`
	TimeoutSec        int        `json:"timeout_sec"`
	Enabled           bool       `json:"enabled"`
	LastSyncedAt      *time.Time `json:"last_synced_at"`
	LastError         string     `json:"last_error"`
}

func (MCPServer) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_mcp_servers")
	schema.Field("Name").String().Size(128)
	schema.Field("Transport").String().Size(24).Default("streamable_http")
	schema.Field("Endpoint").String().Size(512)
	schema.Field("HeadersCiphertext").Text().Hidden()
	schema.Field("TimeoutSec").Int().Default(30)
	schema.Field("Enabled").Bool().Default(true).Index()
	schema.Field("LastSyncedAt").Timestamp().Nullable()
	schema.Field("LastError").String().Size(512)
}

type MCPTool struct {
	oro.Model
	ServerID    uint64 `json:"server_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema string `json:"input_schema"`
	Risk        string `json:"risk"`
	Enabled     bool   `json:"enabled"`
}

func (MCPTool) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_mcp_tools")
	schema.Field("ServerID").UnsignedBigInt().Index()
	schema.Field("Name").String().Size(128)
	schema.Field("Description").String().Size(512)
	schema.Field("InputSchema").Text()
	schema.Field("Risk").String().Size(16).Default("read")
	schema.Field("Enabled").Bool().Default(true)
}

type APIKey struct {
	oro.Model
	Name                 string     `json:"name"`
	KeyPrefix            string     `json:"key_prefix"`
	KeyHash              string     `json:"-"`
	KeyCiphertext        string     `json:"-"`
	AssistantIDs         string     `json:"-"`
	Scopes               string     `json:"-"`
	AllowAdminAssistants bool       `json:"allow_admin_assistants"`
	RPMLimit             int        `json:"rpm_limit"`
	DailyTokenLimit      int64      `json:"daily_token_limit"`
	TotalTokenLimit      int64      `json:"total_token_limit"`
	UsedTokens           int64      `json:"used_tokens"`
	LastUsedAt           *time.Time `json:"last_used_at"`
	ExpiresAt            *time.Time `json:"expires_at"`
	Enabled              bool       `json:"enabled"`
}

func (APIKey) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_api_keys")
	schema.Field("Name").String().Size(128)
	schema.Field("KeyPrefix").String().Size(32)
	schema.Field("KeyHash").String().Size(64).Unique().Hidden()
	schema.Field("KeyCiphertext").Text().Hidden()
	schema.Field("AssistantIDs").Text()
	schema.Field("Scopes").Text()
	schema.Field("AllowAdminAssistants").Bool().Default(false)
	schema.Field("RPMLimit").Int().Default(60)
	schema.Field("DailyTokenLimit").BigInt().Default(0)
	schema.Field("TotalTokenLimit").BigInt().Default(0)
	schema.Field("UsedTokens").BigInt().Default(0)
	schema.Field("LastUsedAt").Timestamp().Nullable()
	schema.Field("ExpiresAt").Timestamp().Nullable()
	schema.Field("Enabled").Bool().Default(true).Index()
}

type Usage struct {
	oro.Model
	OwnerID          string        `json:"owner_id"`
	APIKeyID         uint64        `json:"api_key_id,omitempty"`
	SessionID        string        `json:"session_id"`
	AssistantID      uint64        `json:"assistant_id"`
	ProviderID       uint64        `json:"provider_id"`
	ModelID          uint64        `json:"model_id"`
	ModelName        string        `json:"model"`
	Source           string        `json:"source"`
	Status           string        `json:"status"`
	ErrorCode        string        `json:"error_code,omitempty"`
	PromptTokens     int64         `json:"prompt_tokens"`
	CachedTokens     int64         `json:"cached_tokens"`
	CompletionTokens int64         `json:"completion_tokens"`
	TotalTokens      int64         `json:"total_tokens"`
	TTFTMs           int64         `json:"ttft_ms"`
	Duration         time.Duration `json:"duration"`
	Error            string        `json:"error,omitempty"`
}

func (Usage) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_usage")
	schema.Field("OwnerID").String().Size(64).Index()
	schema.Field("APIKeyID").UnsignedBigInt().Default(0).Index()
	schema.Field("SessionID").String().Size(128).Index()
	schema.Field("AssistantID").UnsignedBigInt().Default(0).Index()
	schema.Field("ProviderID").UnsignedBigInt().Default(0).Index()
	schema.Field("ModelID").UnsignedBigInt().Default(0).Index()
	schema.Field("ModelName").String().Size(191)
	schema.Field("Source").String().Size(24).Default("admin_chat").Index()
	schema.Field("Status").String().Size(16).Default("success").Index()
	schema.Field("ErrorCode").String().Size(64)
	schema.Field("PromptTokens").BigInt().Default(0)
	schema.Field("CachedTokens").BigInt().Default(0)
	schema.Field("CompletionTokens").BigInt().Default(0)
	schema.Field("TotalTokens").BigInt().Default(0)
	schema.Field("TTFTMs").BigInt().Default(0)
	schema.Field("Duration").BigInt().Default(0)
	schema.Field("Error").Text().Nullable()
	schema.Index("ai_usage_created_at", "CreatedAt")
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

type SearchEngine struct {
	oro.Model
	Name             string `json:"name"`
	Driver           string `json:"driver"`
	BaseURL          string `json:"base_url,omitempty"`
	APIKeyCiphertext string `json:"-"`
	Priority         int    `json:"priority"`
	MaxResults       int    `json:"max_results"`
	TimeoutSec       int    `json:"timeout_sec"`
	Options          string `json:"options,omitempty"`
	Enabled          bool   `json:"enabled"`
	IsDefault        bool   `json:"is_default"`
}

func (SearchEngine) Define(schema *oro.SchemaBuilder) {
	schema.Table("ai_search_engines")
	schema.Field("Name").String().Size(120)
	schema.Field("Driver").String().Size(64).Index()
	schema.Field("BaseURL").String().Size(512)
	schema.Field("APIKeyCiphertext").Text().Nullable().Hidden()
	schema.Field("Priority").Int().Default(100)
	schema.Field("MaxResults").Int().Default(5)
	schema.Field("TimeoutSec").Int().Default(15)
	schema.Field("Options").Text().Nullable()
	schema.Field("Enabled").Bool().Default(true).Index()
	schema.Field("IsDefault").Bool().Default(false)
}
