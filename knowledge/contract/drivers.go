package contract

import (
	"sort"
	"strings"
	"sync"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/ai/rag"
)

const ParserDrivers = "rag.parsers"

// ScopeDrivers is a source-only event emitted during Boot so external modules
// can register their own knowledge base domain scopes (label, tone, permissions).
const ScopeDrivers = "knowledge.scopes"

const ScopeGeneral = "general"

type Parsers struct{ Registry *rag.ParserRegistry }

// ScopeSpec describes a registered knowledge base domain scope.
type ScopeSpec struct {
	Key               string `json:"key"`
	Label             string `json:"label"`
	LabelKey          string `json:"label_key,omitempty"`
	Description       string `json:"description,omitempty"`
	DescriptionKey    string `json:"description_key,omitempty"`
	Tone              string `json:"tone,omitempty"`
	AllowManualCreate bool   `json:"allow_manual_create"`
	Builtin           bool   `json:"builtin,omitempty"`
	Order             int    `json:"order,omitempty"`
}

// ScopeRegistry holds the default "general" scope plus any scopes registered by
// external modules during Boot via ScopeDrivers.
type ScopeRegistry struct {
	mu    sync.RWMutex
	items map[string]ScopeSpec
}

// NewScopeRegistry creates a registry containing only the standalone "general" scope.
func NewScopeRegistry() *ScopeRegistry {
	r := &ScopeRegistry{items: make(map[string]ScopeSpec)}
	r.Register(ScopeSpec{
		Key:               ScopeGeneral,
		Label:             "General",
		LabelKey:          "knowledge.scopeGeneral",
		Tone:              "neutral",
		AllowManualCreate: true,
		Builtin:           true,
		Order:             10,
	})
	return r
}

// Register adds or updates a scope specification by Key.
func (r *ScopeRegistry) Register(spec ScopeSpec) {
	if r == nil {
		return
	}
	key := strings.TrimSpace(spec.Key)
	if key == "" {
		return
	}
	spec.Key = key
	if strings.TrimSpace(spec.Label) == "" {
		spec.Label = key
	}
	if strings.TrimSpace(spec.Tone) == "" {
		spec.Tone = "brand"
	}
	if spec.Order == 0 {
		spec.Order = 100
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = make(map[string]ScopeSpec)
	}
	r.items[key] = spec
}

// Get returns a registered scope specification by key.
func (r *ScopeRegistry) Get(key string) (ScopeSpec, bool) {
	if r == nil {
		return ScopeSpec{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.items[strings.TrimSpace(key)]
	return spec, ok
}

// List returns all registered scopes sorted by (Order, Key).
func (r *ScopeRegistry) List() []ScopeSpec {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	out := make([]ScopeSpec, 0, len(r.items))
	for _, spec := range r.items {
		out = append(out, spec)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Key < out[j].Key
	})
	return out
}

type Scopes struct{ Registry *ScopeRegistry }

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
