package model

import (
	"time"

	"github.com/duxweb/oro"
)

type KnowledgeBase struct {
	oro.Model
	Name           string `json:"name"`
	Description    string `json:"description"`
	Scope          string `json:"scope"`
	ScopeID        string `json:"scope_id,omitempty"`
	Icon           string `json:"icon"`
	Color          string `json:"color"`
	ChunkStrategy  string `json:"chunk_strategy"`
	ChunkSize      int    `json:"chunk_size"`
	ChunkOverlap   int    `json:"chunk_overlap"`
	ChunkDelimiter string `json:"chunk_delimiter"`
	Enabled        bool   `json:"enabled"`
}

func (KnowledgeBase) Define(schema *oro.SchemaBuilder) {
	schema.Table("knowledge_bases")
	schema.Field("Name").String().Size(128)
	schema.Field("Description").Text().Nullable()
	schema.Field("Scope").String().Size(64).Default("general").Index()
	schema.Field("ScopeID").String().Size(64).Default("").Index()
	schema.Field("Icon").String().Size(64).Default("book-open-01")
	schema.Field("Color").String().Size(32).Default("#3b82f6")
	schema.Field("ChunkStrategy").String().Size(32).Default("heading")
	schema.Field("ChunkSize").Int().Default(800)
	schema.Field("ChunkOverlap").Int().Default(100)
	schema.Field("ChunkDelimiter").String().Size(64).Nullable()
	schema.Field("Enabled").Bool().Default(true).Index()
}

type Document struct {
	oro.Model
	KnowledgeBaseID uint64      `json:"knowledge_base_id"`
	DocumentID      string      `json:"document_id"`
	ExternalID      string      `json:"external_id,omitempty"`
	Title           string      `json:"title"`
	Filename        string      `json:"filename"`
	SourceType      string      `json:"source_type"`
	SourceURL       string      `json:"source_url,omitempty"`
	StoragePath     string      `json:"-"`
	Size            int64       `json:"size"`
	CharCount       int         `json:"char_count"`
	ChunkCount      int         `json:"chunk_count"`
	ContentHash     string      `json:"content_hash,omitempty"`
	Tags            oro.JSONRaw `json:"tags,omitempty"`
	Metadata        oro.JSONRaw `json:"metadata,omitempty"`
	SyncInterval    string      `json:"sync_interval,omitempty"`
	LastSyncedAt    *time.Time  `json:"last_synced_at,omitempty"`
	TOC             oro.JSONRaw `json:"toc,omitempty"`
	ChunkConfig     oro.JSONRaw `json:"chunk_config,omitempty"`
	Enabled         bool        `json:"enabled"`
	Status          string      `json:"status"`
	Error           string      `json:"error,omitempty"`
}

func (Document) Define(schema *oro.SchemaBuilder) {
	schema.Table("knowledge_documents")
	schema.Field("KnowledgeBaseID").UnsignedBigInt().Index()
	schema.Field("DocumentID").String().Size(64).Unique()
	schema.Field("ExternalID").String().Size(128).Default("").Index()
	schema.Field("Title").String().Size(255)
	schema.Field("Filename").String().Size(255)
	schema.Field("SourceType").String().Size(16).Default("file").Index()
	schema.Field("SourceURL").String().Size(1024).Nullable()
	schema.Field("StoragePath").String().Size(512).Hidden()
	schema.Field("Size").BigInt().Default(0)
	schema.Field("CharCount").Int().Default(0)
	schema.Field("ChunkCount").Int().Default(0)
	schema.Field("ContentHash").String().Size(64).Default("").Index()
	schema.Field("Tags").JSON().Nullable()
	schema.Field("Metadata").JSON().Nullable()
	schema.Field("SyncInterval").String().Size(16).Default("").Index()
	schema.Field("LastSyncedAt").Timestamp().Nullable()
	schema.Field("TOC").JSON().Nullable()
	schema.Field("ChunkConfig").JSON().Nullable()
	schema.Field("Enabled").Bool().Default(true).Index()
	schema.Field("Status").String().Size(16).Index()
	schema.Field("Error").Text().Nullable()
}

const ChunkTable = "knowledge_chunks"

type Chunk struct {
	IndexPending string `json:"-"`
	oro.Model
	KnowledgeBaseID uint64 `json:"knowledge_base_id"`
	DocumentID      uint64 `json:"document_id"`
	Seq             int    `json:"seq"`
	HeadingPath     string `json:"heading_path,omitempty"`
	Content         string `json:"content"`
	Answer          string `json:"answer,omitempty"`
	CharCount       int    `json:"char_count"`
	HitCount        int64  `json:"hit_count"`
	Enabled         bool   `json:"enabled"`
}

func (Chunk) Define(schema *oro.SchemaBuilder) {
	schema.Table(ChunkTable)
	schema.Field("IndexPending").String().Size(32).Default("")
	schema.Field("KnowledgeBaseID").UnsignedBigInt().Index()
	schema.Field("DocumentID").UnsignedBigInt().Index()
	schema.Field("Seq").Int().Index()
	schema.Field("HeadingPath").String().Size(512).Nullable()
	schema.Field("Content").Text()
	schema.Field("Answer").Text().Nullable()
	schema.Field("CharCount").Int().Default(0)
	schema.Field("HitCount").BigInt().Default(0)
	schema.Field("Enabled").Bool().Default(true).Index()
}

type SearchLog struct {
	oro.Model
	KnowledgeBaseID uint64  `json:"knowledge_base_id"`
	Query           string  `json:"query"`
	HitCount        int     `json:"hit_count"`
	TopScore        float64 `json:"top_score"`
	DurationMS      int64   `json:"duration_ms"`
	Source          string  `json:"source"`
}

func (SearchLog) Define(schema *oro.SchemaBuilder) {
	schema.Table("knowledge_search_logs")
	schema.Field("KnowledgeBaseID").UnsignedBigInt().Default(0).Index()
	schema.Field("Query").String().Size(512)
	schema.Field("HitCount").Int().Default(0).Index()
	schema.Field("TopScore").Float().Default(0)
	schema.Field("DurationMS").BigInt().Default(0)
	schema.Field("Source").String().Size(32).Default("api").Index()
}

// PendingCleanup survives interruptions between SQL deletion and external
// cleanup. An empty StoragePath denotes the base's search index.
type PendingCleanup struct {
	oro.Model
	KnowledgeBaseID uint64
	StoragePath     string
}

func (PendingCleanup) Define(schema *oro.SchemaBuilder) {
	schema.Table("knowledge_pending_cleanup")
	schema.Field("KnowledgeBaseID").UnsignedBigInt().Index()
	schema.Field("StoragePath").String().Size(512).Default("")
}
