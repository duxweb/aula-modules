package contract

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/runa/ai/rag"
)

const ParserDrivers = "rag.parsers"

const (
	ScopeGeneral = "general"
	ScopeAdmin   = "admin"
)

type Parsers struct{ Registry *rag.ParserRegistry }

// BasesList returns summary metadata for knowledge bases, filtered optionally by
// domain scope / scope_id / explicit IDs so extensions and AI assistants stay isolated.
var BasesList = aula.RequestOf[BasesListInput, []BaseSummary]("knowledge.bases.list")

// EnsureBase idempotently gets or creates a knowledge base for an extension's (scope, scope_id).
var EnsureBase = aula.RequestOf[EnsureBaseInput, BaseSummary]("knowledge.base.ensure")

// UpsertText idempotently creates or replaces a text/markdown document by (knowledge_base_id, external_id).
var UpsertText = aula.RequestOf[UpsertTextInput, DocumentSummary]("knowledge.document.upsert_text")

// DeleteExternal removes a synced document by (knowledge_base_id, external_id).
var DeleteExternal = aula.RequestOf[DeleteExternalInput, bool]("knowledge.document.delete_external")

// Search executes a cross-module Bleve BM25 search scoped by base IDs or (scope, scope_id).
var Search = aula.RequestOf[SearchInput, SearchResult]("knowledge.search")

type BasesListInput struct {
	IDs         []uint64 `json:"ids,omitempty"`
	Scope       string   `json:"scope,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
	ScopeID     string   `json:"scope_id,omitempty"`
	EnabledOnly bool     `json:"enabled_only,omitempty"`
}

type BaseSummary struct {
	ID          uint64 `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Scope       string `json:"scope"`
	ScopeID     string `json:"scope_id,omitempty"`
	Icon        string `json:"icon"`
	Color       string `json:"color"`
	DocCount    int64  `json:"doc_count"`
	ChunkCount  int64  `json:"chunk_count"`
	CharCount   int64  `json:"char_count"`
	Enabled     bool   `json:"enabled"`
}

type EnsureBaseInput struct {
	Scope         string `json:"scope"`
	ScopeID       string `json:"scope_id,omitempty"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Icon          string `json:"icon,omitempty"`
	Color         string `json:"color,omitempty"`
	ChunkStrategy string `json:"chunk_strategy,omitempty"`
	ChunkSize     int    `json:"chunk_size,omitempty"`
	ChunkOverlap  int    `json:"chunk_overlap,omitempty"`
}

type UpsertTextInput struct {
	KnowledgeBaseID uint64 `json:"knowledge_base_id"`
	ExternalID      string `json:"external_id"`
	Title           string `json:"title"`
	Content         string `json:"content"`
	ChunkStrategy   string `json:"chunk_strategy,omitempty"`
	ChunkSize       int    `json:"chunk_size,omitempty"`
	ChunkOverlap    int    `json:"chunk_overlap,omitempty"`
}

type DeleteExternalInput struct {
	KnowledgeBaseID uint64 `json:"knowledge_base_id"`
	ExternalID      string `json:"external_id"`
}

type DocumentSummary struct {
	ID              uint64 `json:"id"`
	KnowledgeBaseID uint64 `json:"knowledge_base_id"`
	ExternalID      string `json:"external_id,omitempty"`
	Title           string `json:"title"`
	ChunkCount      int    `json:"chunk_count"`
	CharCount       int    `json:"char_count"`
	Status          string `json:"status"`
}

type SearchInput struct {
	KnowledgeBaseID  uint64   `json:"knowledge_base_id,omitempty"`
	KnowledgeBaseIDs []uint64 `json:"knowledge_base_ids,omitempty"`
	Scope            string   `json:"scope,omitempty"`
	ScopeID          string   `json:"scope_id,omitempty"`
	DocumentID       uint64   `json:"document_id,omitempty"`
	Query            string   `json:"query"`
	Limit            int      `json:"limit,omitempty"`
	MinScore         float64  `json:"min_score,omitempty"`
	TitleBoost       *bool    `json:"title_boost,omitempty"`
}

type SearchHit struct {
	ChunkID         uint64  `json:"chunk_id"`
	DocumentID      uint64  `json:"document_id"`
	KnowledgeBaseID uint64  `json:"knowledge_base_id"`
	DocumentTitle   string  `json:"document_title"`
	SourceType      string  `json:"source_type"`
	Seq             int     `json:"seq"`
	HeadingPath     string  `json:"heading_path,omitempty"`
	Content         string  `json:"content"`
	Answer          string  `json:"answer,omitempty"`
	Highlight       string  `json:"highlight,omitempty"`
	Score           float64 `json:"score"`
}

type SearchResult struct {
	Items      []SearchHit `json:"items"`
	Total      int         `json:"total"`
	DurationMS int64       `json:"duration_ms"`
	Engine     string      `json:"engine"`
}
