package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/rag"
)

type Service struct {
	Kit              *aula.Kit
	Parsers          *rag.ParserRegistry
	Scopes           *contract.ScopeRegistry
	Index            *BleveEngine
	IndexPath        string
	FetchWebPageFunc func(ctx context.Context, rawURL string) (string, string, error)
	telemetry        searchTelemetry
}

func (state *Service) fetchWebPage(ctx context.Context, rawURL string) (string, string, error) {
	if state.FetchWebPageFunc != nil {
		return state.FetchWebPageFunc(ctx, rawURL)
	}
	return FetchWebPage(ctx, rawURL)
}

func resolveIndexPath(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if env := strings.TrimSpace(os.Getenv("AULA_KNOWLEDGE_INDEX")); env != "" {
		return env
	}
	if info, err := os.Stat("storage"); err == nil && info.IsDir() {
		return filepath.Join("storage", "knowledge.bleve")
	}
	return ":memory:"
}

func New(kit *aula.Kit, extra map[string]rag.Parser, indexPath string, extraScopes ...contract.ScopeSpec) (*Service, error) {
	parsers := rag.NewDefaultParserRegistry()
	_ = parsers.Replace(".html", htmlFileParser{})
	_ = parsers.Replace(".htm", htmlFileParser{})
	_ = parsers.Replace(".xlsx", tabularFileParser{})
	_ = parsers.Replace(".csv", tabularFileParser{})
	_ = parsers.Replace(".docx", docxFileParser{})
	_ = parsers.Replace(".pptx", pptxFileParser{})
	_ = parsers.Replace(".pdf", pdfFileParser{})
	_ = parsers.Replace(".json", jsonFileParser{})
	for _, ext := range []string{".md", ".markdown", ".txt", ".yaml", ".yml", ".log"} {
		_ = parsers.Replace(ext, cleanTextFileParser{})
	}
	for extension, parser := range extra {
		if err := parsers.Replace(extension, parser); err != nil {
			return nil, err
		}
	}
	scopes := contract.NewScopeRegistry()
	for _, spec := range extraScopes {
		scopes.Register(spec)
	}
	resolved := resolveIndexPath(indexPath)
	engine, err := NewLazyBleveEngine(resolved)
	if err != nil {
		return nil, err
	}
	return &Service{
		Kit:       kit,
		Parsers:   parsers,
		Scopes:    scopes,
		Index:     engine,
		IndexPath: resolved,
	}, nil
}

// ListScopes returns all registered scopes plus fallback entries for any
// unregistered scope strings already stored in knowledge_bases.
func (state *Service) ListScopes(ctx context.Context) ([]contract.ScopeSpec, error) {
	registered := state.Scopes.List()
	seen := make(map[string]struct{}, len(registered))
	for _, spec := range registered {
		seen[spec.Key] = struct{}{}
	}
	rows, err := state.Kit.DB().Use[model.KnowledgeBase]().Get(ctx)
	if err != nil {
		return nil, err
	}
	var extras []contract.ScopeSpec
	for _, b := range rows {
		sc := strings.TrimSpace(b.Scope)
		if sc == "" {
			sc = contract.ScopeGeneral
		}
		if _, ok := seen[sc]; ok {
			continue
		}
		seen[sc] = struct{}{}
		extras = append(extras, contract.ScopeSpec{
			Key:               sc,
			Label:             sc,
			Tone:              "brand",
			AllowManualCreate: false,
			Order:             900,
		})
	}
	sort.Slice(extras, func(i, j int) bool { return extras[i].Key < extras[j].Key })
	return append(registered, extras...), nil
}

func (state *Service) Close() error {
	state.stopTelemetry()
	if state.Index == nil {
		return nil
	}
	return state.Index.Close()
}

func FromKit(kit *aula.Kit) (*Service, error) {
	state, ok := kit.RouteRegistry().LookupService[*Service]()
	if !ok {
		return nil, errors.New("knowledge: module state is unavailable")
	}
	return state, nil
}

func (state *Service) selectedBases(ctx context.Context) *oro.ModelQuery[model.KnowledgeBase] {
	q := state.Kit.DB().Use[model.KnowledgeBase]()
	ids, limited := contract.BaseSelection(ctx)
	if !limited {
		return q
	}
	if len(ids) == 0 {
		return q.WhereRaw("1=0")
	}
	values := make([]any, len(ids))
	for i, id := range ids {
		values[i] = id
	}
	return q.Where(oro.Field("ID").In(values...))
}

func (state *Service) KnowledgeBase(ctx context.Context, id uint64) (*model.KnowledgeBase, error) {
	value, err := state.selectedBases(ctx).Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if value == nil || !value.Enabled {
		return nil, errors.New("knowledge base is missing or disabled")
	}
	return value, nil
}

func (state *Service) KnowledgeBaseAny(ctx context.Context, id uint64) (*model.KnowledgeBase, error) {
	value, err := state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, ErrBaseNotFound
	}
	return value, nil
}

// ListBasesToolInput is the input for the knowledge.list AI tool.
type ListBasesToolInput struct {
	Scope   string `json:"scope,omitempty"`
	ScopeID string `json:"scope_id,omitempty"`
}

func (state *Service) ListBasesTool(ctx context.Context, input ListBasesToolInput) ([]contract.BaseSummary, error) {
	return state.ListBaseSummaries(ctx, contract.BasesListInput{
		Scope:       input.Scope,
		ScopeID:     input.ScopeID,
		EnabledOnly: true,
	})
}

// TOCInput queries PageIndex hierarchical outlines for a base or a specific document.
type TOCInput struct {
	KnowledgeBaseID uint64 `json:"knowledge_base_id,omitempty"`
	DocumentID      uint64 `json:"document_id,omitempty"`
}

type DocumentTOC struct {
	DocumentID      uint64    `json:"document_id"`
	KnowledgeBaseID uint64    `json:"knowledge_base_id"`
	Title           string    `json:"title"`
	SourceType      string    `json:"source_type"`
	ChunkCount      int       `json:"chunk_count"`
	CharCount       int       `json:"char_count"`
	TOC             []TOCNode `json:"toc"`
}

func (state *Service) GetTOC(ctx context.Context, input TOCInput) ([]DocumentTOC, error) {
	q := state.Kit.DB().Use[model.Document]().
		Select("ID", "KnowledgeBaseID", "Title", "Filename", "SourceType", "ChunkCount", "CharCount", "TOC").
		Where("Enabled", true).Where("Status", "ready")
	if input.DocumentID > 0 {
		q = q.Where("ID", input.DocumentID)
	}
	if input.KnowledgeBaseID > 0 {
		if _, err := state.KnowledgeBase(ctx, input.KnowledgeBaseID); err != nil {
			return nil, err
		}
		q = q.Where("KnowledgeBaseID", input.KnowledgeBaseID)
	} else if input.DocumentID == 0 {
		bases := state.selectedBases(ctx).Select("ID").Where("Enabled", true)
		q = q.WhereIn("KnowledgeBaseID", oro.Query(bases))
	}
	docs, err := q.OrderByDesc("ID").Limit(50).Get(ctx)
	if err != nil {
		return nil, err
	}
	if input.DocumentID > 0 && input.KnowledgeBaseID == 0 && len(docs) > 0 {
		if _, err := state.KnowledgeBase(ctx, docs[0].KnowledgeBaseID); err != nil {
			return nil, err
		}
	}
	out := make([]DocumentTOC, 0, len(docs))
	for _, d := range docs {
		var nodes []TOCNode
		if len(d.TOC) > 0 {
			_ = json.Unmarshal(d.TOC, &nodes)
		}
		title := d.Title
		if title == "" {
			title = d.Filename
		}
		out = append(out, DocumentTOC{
			DocumentID:      d.ID,
			KnowledgeBaseID: d.KnowledgeBaseID,
			Title:           title,
			SourceType:      d.SourceType,
			ChunkCount:      d.ChunkCount,
			CharCount:       d.CharCount,
			TOC:             nodes,
		})
	}
	return out, nil
}

// ReadInput reads a contiguous range of chunks from a document for full context.
type ReadInput struct {
	DocumentID uint64 `json:"document_id"`
	ChunkStart int    `json:"chunk_start,omitempty"`
	ChunkEnd   int    `json:"chunk_end,omitempty"`
	AroundSeq  int    `json:"around_seq,omitempty"`
}

type ReadOutput struct {
	DocumentID      uint64        `json:"document_id"`
	KnowledgeBaseID uint64        `json:"knowledge_base_id"`
	Title           string        `json:"title"`
	SourceType      string        `json:"source_type"`
	TotalChunks     int           `json:"total_chunks"`
	Chunks          []model.Chunk `json:"chunks"`
}

func (state *Service) ReadDocument(ctx context.Context, input ReadInput) (*ReadOutput, error) {
	if input.DocumentID == 0 {
		return nil, errors.New("document_id is required")
	}
	doc, err := state.Kit.DB().Use[model.Document]().
		Select("ID", "Title", "Filename", "Enabled", "KnowledgeBaseID", "SourceType", "ChunkCount", "Status").
		Where("ID", input.DocumentID).First(ctx)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("document not found")
	}
	if !doc.Enabled {
		return nil, errors.New("document is disabled")
	}
	if doc.Status != "ready" {
		return nil, errors.New("document is not ready")
	}
	if _, err := state.KnowledgeBase(ctx, doc.KnowledgeBaseID); err != nil {
		return nil, err
	}
	start, end := input.ChunkStart, input.ChunkEnd
	if input.AroundSeq > 0 {
		start = max(1, input.AroundSeq-2)
		end = input.AroundSeq + 2
	}
	if start <= 0 {
		start = 1
	}
	if end < start {
		end = start + 4
	}
	if end-start > 30 {
		end = start + 30
	}
	rows, err := state.Kit.DB().Use[model.Chunk]().
		Where("DocumentID", doc.ID).Where("KnowledgeBaseID", doc.KnowledgeBaseID).Where("Enabled", true).
		Where("Seq", ">=", start).
		Where("Seq", "<=", end).
		OrderBy("Seq").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	chunks := make([]model.Chunk, 0, len(rows))
	for _, r := range rows {
		chunks = append(chunks, *r)
	}
	title := doc.Title
	if title == "" {
		title = doc.Filename
	}
	return &ReadOutput{
		DocumentID:      doc.ID,
		KnowledgeBaseID: doc.KnowledgeBaseID,
		Title:           title,
		SourceType:      doc.SourceType,
		TotalChunks:     doc.ChunkCount,
		Chunks:          chunks,
	}, nil
}
