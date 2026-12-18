package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/analysis"
	"github.com/blevesearch/bleve/v2/mapping"
	"github.com/blevesearch/bleve/v2/registry"
	"github.com/blevesearch/bleve/v2/search"
	"github.com/blevesearch/bleve/v2/search/highlight/highlighter/html"
	"github.com/blevesearch/bleve/v2/search/query"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
	"github.com/go-ego/gse"
)

const (
	gseTokenizerName = "aula_gse_tokenizer"
	gseAnalyzerName  = "aula_gse_analyzer"
)

var (
	gseOnce sync.Once
	gseSeg  gse.Segmenter
)

func getSegmenter() *gse.Segmenter {
	gseOnce.Do(func() {
		gseSeg.SkipLog = true
		_ = gseSeg.LoadDictEmbed()
	})
	return &gseSeg
}

type gseTokenizer struct{}

func (t *gseTokenizer) Tokenize(input []byte) analysis.TokenStream {
	if len(input) == 0 {
		return nil
	}
	seg := getSegmenter()
	segments := seg.Segment(input)
	tokens := make(analysis.TokenStream, 0, len(segments)*2)
	pos := 1
	for _, s := range segments {
		raw := s.Token().Text()
		lowerRaw := strings.ToLower(raw)
		term := strings.TrimSpace(lowerRaw)
		if term == "" || isPunctOrSpace(term) {
			continue
		}
		start := s.Start()
		end := s.End()
		if start < 0 || end <= start || end > len(input) {
			continue
		}
		tokens = append(tokens, &analysis.Token{
			Term:     []byte(term),
			Position: pos,
			Start:    start,
			End:      end,
			Type:     analysis.Ideographic,
		})
		// Emit sub-tokens for longer CJK compounds so partial queries match cleanly
		// while preserving exact byte offsets for Bleve highlighting.
		if utf8.RuneCountInString(term) >= 3 && hasCJK(term) {
			subPos := pos
			for _, sub := range seg.CutSearch(raw, true) {
				subTerm := strings.TrimSpace(strings.ToLower(sub))
				if subTerm == "" || subTerm == term || isPunctOrSpace(subTerm) {
					continue
				}
				if idx := strings.Index(lowerRaw, subTerm); idx >= 0 {
					subStart := start + idx
					subEnd := subStart + len(subTerm)
					if subEnd <= end {
						tokens = append(tokens, &analysis.Token{
							Term:     []byte(subTerm),
							Position: subPos,
							Start:    subStart,
							End:      subEnd,
							Type:     analysis.Ideographic,
						})
					}
				}
			}
		}
		pos++
	}
	return tokens
}

func isPunctOrSpace(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return false
		}
	}
	return true
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func init() {
	registry.RegisterTokenizer(gseTokenizerName, func(config map[string]any, cache *registry.Cache) (analysis.Tokenizer, error) {
		return &gseTokenizer{}, nil
	})
	registry.RegisterAnalyzer(gseAnalyzerName, func(config map[string]any, cache *registry.Cache) (analysis.Analyzer, error) {
		tokenizer, err := cache.TokenizerNamed(gseTokenizerName)
		if err != nil {
			return nil, err
		}
		return &analysis.DefaultAnalyzer{
			Tokenizer: tokenizer,
		}, nil
	})
}

type chunkIndexDoc struct {
	Type        string   `json:"type"`
	BaseID      string   `json:"base_id"`
	Scope       string   `json:"scope"`
	ScopeID     string   `json:"scope_id"`
	DocID       string   `json:"doc_id"`
	SourceType  string   `json:"source_type"`
	Tags        []string `json:"tags,omitempty"`
	Title       string   `json:"title"`
	HeadingPath string   `json:"heading_path"`
	Content     string   `json:"content"`
	Answer      string   `json:"answer"`
}

func buildBleveMapping() mapping.IndexMapping {
	idxMapping := bleve.NewIndexMapping()
	idxMapping.DefaultAnalyzer = gseAnalyzerName
	idxMapping.IndexDynamic = false

	kw := bleve.NewKeywordFieldMapping()
	kw.Store = false
	kw.IncludeInAll = false

	titleField := bleve.NewTextFieldMapping()
	titleField.Analyzer = gseAnalyzerName
	titleField.Store = false
	titleField.IncludeTermVectors = false
	titleField.IncludeInAll = false

	textField := bleve.NewTextFieldMapping()
	textField.Analyzer = gseAnalyzerName
	textField.Store = true
	textField.IncludeTermVectors = true
	textField.IncludeInAll = false

	docMapping := bleve.NewDocumentMapping()
	docMapping.Dynamic = false
	docMapping.AddFieldMappingsAt("base_id", kw)
	docMapping.AddFieldMappingsAt("scope", kw)
	docMapping.AddFieldMappingsAt("scope_id", kw)
	docMapping.AddFieldMappingsAt("doc_id", kw)
	docMapping.AddFieldMappingsAt("source_type", kw)
	docMapping.AddFieldMappingsAt("tags", kw)
	docMapping.AddFieldMappingsAt("title", titleField)
	docMapping.AddFieldMappingsAt("heading_path", textField)
	docMapping.AddFieldMappingsAt("content", textField)
	docMapping.AddFieldMappingsAt("answer", textField)

	idxMapping.AddDocumentMapping("chunk", docMapping)
	idxMapping.DefaultMapping = docMapping
	return idxMapping
}

// ErrIndexLocked is returned when the disk-backed Bleve bbolt file lock is held by another process.
var ErrIndexLocked = errors.New("knowledge index locked by another process")

// BleveEngine wraps a Bleve v2 full-text index with thread-safe lifecycle management.
type BleveEngine struct {
	mu     sync.RWMutex
	path   string
	lazy   bool
	closed bool
	index  bleve.Index
}

func openBleveIndex(indexPath string) (bleve.Index, error) {
	m := buildBleveMapping()
	if indexPath == "" || indexPath == ":memory:" {
		return bleve.NewMemOnly(m)
	}
	idx, err := bleve.OpenUsing(indexPath, map[string]any{"bolt_timeout": "500ms"})
	if errors.Is(err, bleve.ErrorIndexPathDoesNotExist) {
		if mkErr := os.MkdirAll(filepath.Dir(indexPath), 0o755); mkErr != nil {
			return nil, mkErr
		}
		return bleve.New(indexPath, m)
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "timeout") {
		return nil, fmt.Errorf("%w: %v", ErrIndexLocked, err)
	}
	return idx, err
}

// OpenBleveEngine opens or creates a Bleve index eagerly (in-memory if path is empty or ":memory:").
func OpenBleveEngine(indexPath string) (*BleveEngine, error) {
	idx, err := openBleveIndex(indexPath)
	if err != nil {
		return nil, err
	}
	return &BleveEngine{path: indexPath, index: idx}, nil
}

// NewLazyBleveEngine defers opening a disk-backed Bleve index until first use so CLI commands
// (e.g. db:sync, event:list, i18n:audit) do not block on bbolt.flock while the server is running.
func NewLazyBleveEngine(indexPath string) (*BleveEngine, error) {
	if indexPath == "" || indexPath == ":memory:" {
		return OpenBleveEngine(indexPath)
	}
	return &BleveEngine{path: indexPath, lazy: true}, nil
}

func (e *BleveEngine) ensureOpen() error {
	e.mu.RLock()
	if e.closed {
		e.mu.RUnlock()
		return errors.New("knowledge index is closed")
	}
	ready := e.index != nil || !e.lazy
	e.mu.RUnlock()
	if ready {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return errors.New("knowledge index is closed")
	}
	if e.index != nil || !e.lazy {
		return nil
	}
	idx, err := openBleveIndex(e.path)
	if err != nil {
		return err
	}
	e.index = idx
	return nil
}

func (e *BleveEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	if e.index == nil {
		return nil
	}
	err := e.index.Close()
	e.index = nil
	return err
}

func chunkBleveID(chunkID uint64) string {
	return "c:" + strconv.FormatUint(chunkID, 10)
}

func parseChunkBleveID(id string) uint64 {
	v, _ := strconv.ParseUint(strings.TrimPrefix(id, "c:"), 10, 64)
	return v
}

func (e *BleveEngine) IndexChunks(chunks []*model.Chunk, scope, scopeID, docTitle, sourceType string, tags ...string) error {
	if len(chunks) == 0 {
		return nil
	}
	if err := e.ensureOpen(); err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil
	}
	if scope == "" {
		scope = "general"
	}
	cleanTags := NormalizeTags(tags)
	const bleveBatchSize = 2000
	batch := e.index.NewBatch()
	for _, ch := range chunks {
		if ch == nil || ch.ID == 0 {
			continue
		}
		if !ch.Enabled {
			batch.Delete(chunkBleveID(ch.ID))
		} else {
			if err := batch.Index(chunkBleveID(ch.ID), chunkIndexDoc{
				Type:        "chunk",
				BaseID:      strconv.FormatUint(ch.KnowledgeBaseID, 10),
				Scope:       scope,
				ScopeID:     scopeID,
				DocID:       strconv.FormatUint(ch.DocumentID, 10),
				SourceType:  sourceType,
				Tags:        cleanTags,
				Title:       docTitle,
				HeadingPath: ch.HeadingPath,
				Content:     ch.Content,
				Answer:      ch.Answer,
			}); err != nil {
				return err
			}
		}
		if batch.Size() >= bleveBatchSize {
			if err := e.index.Batch(batch); err != nil {
				return err
			}
			batch = e.index.NewBatch()
		}
	}
	if batch.Size() == 0 {
		return nil
	}
	return e.index.Batch(batch)
}

func (e *BleveEngine) DeleteChunk(chunkID uint64) error {
	if err := e.ensureOpen(); err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil
	}
	return e.index.Delete(chunkBleveID(chunkID))
}

func (e *BleveEngine) DeleteChunks(chunkIDs []uint64) error {
	if len(chunkIDs) == 0 {
		return nil
	}
	if err := e.ensureOpen(); err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil
	}
	const deleteBatchSize = 500
	batch := e.index.NewBatch()
	for _, id := range chunkIDs {
		batch.Delete(chunkBleveID(id))
		if batch.Size() >= deleteBatchSize {
			if err := e.index.Batch(batch); err != nil {
				return err
			}
			batch = e.index.NewBatch()
		}
	}
	if batch.Size() == 0 {
		return nil
	}
	return e.index.Batch(batch)
}

func (e *BleveEngine) DeleteByField(field, value string) error {
	if err := e.ensureOpen(); err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil
	}
	q := bleve.NewTermQuery(value)
	q.SetField(field)
	req := bleve.NewSearchRequestOptions(q, 10000, 0, false)
	for {
		res, err := e.index.Search(req)
		if err != nil {
			return err
		}
		if len(res.Hits) == 0 {
			return nil
		}
		batch := e.index.NewBatch()
		for _, hit := range res.Hits {
			batch.Delete(hit.ID)
		}
		if err := e.index.Batch(batch); err != nil {
			return err
		}
		if len(res.Hits) < 10000 {
			return nil
		}
	}
}

func (e *BleveEngine) DeleteRawIDs(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := e.ensureOpen(); err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil
	}
	const deleteBatchSize = 500
	batch := e.index.NewBatch()
	for _, id := range ids {
		batch.Delete(id)
		if batch.Size() >= deleteBatchSize {
			if err := e.index.Batch(batch); err != nil {
				return err
			}
			batch = e.index.NewBatch()
		}
	}
	if batch.Size() == 0 {
		return nil
	}
	return e.index.Batch(batch)
}

func (e *BleveEngine) ClearAll() error {
	if err := e.ensureOpen(); err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil
	}
	q := bleve.NewMatchAllQuery()
	req := bleve.NewSearchRequestOptions(q, 10000, 0, false)
	for {
		res, err := e.index.Search(req)
		if err != nil {
			return err
		}
		if len(res.Hits) == 0 {
			return nil
		}
		batch := e.index.NewBatch()
		for _, hit := range res.Hits {
			batch.Delete(hit.ID)
		}
		if err := e.index.Batch(batch); err != nil {
			return err
		}
		if len(res.Hits) < 10000 {
			return nil
		}
	}
}

func (e *BleveEngine) AllDocIDs() (map[string]struct{}, error) {
	return e.indexedIDs(bleve.NewMatchAllQuery())
}

func (e *BleveEngine) indexedIDs(q query.Query) (map[string]struct{}, error) {
	if err := e.ensureOpen(); err != nil {
		return nil, err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil, nil
	}
	const pageSize = 10000
	ids := make(map[string]struct{})
	for offset := 0; ; offset += pageSize {
		req := bleve.NewSearchRequestOptions(q, pageSize, offset, false)
		res, err := e.index.Search(req)
		if err != nil {
			return nil, err
		}
		for _, hit := range res.Hits {
			ids[hit.ID] = struct{}{}
		}
		if len(res.Hits) < pageSize {
			break
		}
	}
	return ids, nil
}

func (e *BleveEngine) DocCount() (uint64, error) {
	if err := e.ensureOpen(); err != nil {
		return 0, err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return 0, nil
	}
	return e.index.DocCount()
}

// SearchInput configures a Bleve BM25 full-text search request.
type SearchInput struct {
	KnowledgeBaseID  uint64   `json:"knowledge_base_id,omitempty"`
	KnowledgeBaseIDs []uint64 `json:"knowledge_base_ids,omitempty"`
	Scope            string   `json:"scope,omitempty"`
	ScopeID          string   `json:"scope_id,omitempty"`
	DocumentID       uint64   `json:"document_id,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	Query            string   `json:"query"`
	Limit            int      `json:"limit,omitempty"`
	PageSize         int      `json:"pageSize,omitempty"`
	Cursor           string   `json:"cursor,omitempty"`
	MinScore         float64  `json:"min_score,omitempty"`
	TitleBoost       *bool    `json:"title_boost,omitempty"`
	Source           string   `json:"source,omitempty"`
}

// SearchHit represents one ranked chunk returned by Bleve BM25 search.
type SearchHit struct {
	ChunkID         uint64   `json:"chunk_id"`
	DocumentID      uint64   `json:"document_id"`
	KnowledgeBaseID uint64   `json:"knowledge_base_id"`
	DocumentTitle   string   `json:"document_title"`
	Filename        string   `json:"filename"`
	SourceType      string   `json:"source_type"`
	Tags            []string `json:"tags,omitempty"`
	Seq             int      `json:"seq"`
	HeadingPath     string   `json:"heading_path,omitempty"`
	Content         string   `json:"content"`
	Answer          string   `json:"answer,omitempty"`
	Highlight       string   `json:"highlight,omitempty"`
	Score           float64  `json:"score"`
}

// SearchResponse wraps ranked hits with timing and engine metadata.
type SearchResponse struct {
	Items      []SearchHit `json:"items"`
	Total      int         `json:"total"`
	NextCursor string      `json:"next_cursor,omitempty"`
	DurationMS int64       `json:"duration_ms"`
	Engine     string      `json:"engine"`
}

func buildFieldMatchQuery(term string, op query.MatchQueryOperator, titleBoost bool) query.Query {
	contentQ := bleve.NewMatchQuery(term)
	contentQ.SetField("content")
	contentQ.SetBoost(1.5)
	contentQ.SetOperator(op)

	answerQ := bleve.NewMatchQuery(term)
	answerQ.SetField("answer")
	answerQ.SetBoost(1.0)
	answerQ.SetOperator(op)

	parts := []query.Query{contentQ, answerQ}
	if titleBoost {
		titleQ := bleve.NewMatchQuery(term)
		titleQ.SetField("title")
		titleQ.SetBoost(2.5)
		titleQ.SetOperator(op)

		headingQ := bleve.NewMatchQuery(term)
		headingQ.SetField("heading_path")
		headingQ.SetBoost(2.0)
		headingQ.SetOperator(op)

		parts = append(parts, titleQ, headingQ)
	}
	return bleve.NewDisjunctionQuery(parts...)
}

func buildTextQuery(qText string, titleBoost bool, strictAND bool) query.Query {
	phraseQ := bleve.NewMatchPhraseQuery(qText)
	phraseQ.SetField("content")
	phraseQ.SetBoost(2.0)

	if !strictAND {
		return bleve.NewDisjunctionQuery(
			buildFieldMatchQuery(qText, query.MatchQueryOperatorOr, titleBoost),
			phraseQ,
		)
	}

	terms := strings.Fields(qText)
	var mustQ query.Query
	if len(terms) <= 1 {
		mustQ = buildFieldMatchQuery(qText, query.MatchQueryOperatorAnd, titleBoost)
	} else {
		conj := bleve.NewConjunctionQuery()
		for _, term := range terms {
			conj.AddQuery(buildFieldMatchQuery(term, query.MatchQueryOperatorAnd, titleBoost))
		}
		mustQ = conj
	}

	boolQ := bleve.NewBooleanQuery()
	boolQ.AddMust(mustQ)
	boolQ.AddShould(phraseQ)
	return boolQ
}

func (state *Service) Search(ctx context.Context, input SearchInput) (*SearchResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	start := time.Now()
	qText := strings.TrimSpace(input.Query)
	if qText == "" {
		return &SearchResponse{Items: []SearchHit{}, Total: 0, DurationMS: 0, Engine: "bleve-bm25"}, nil
	}
	cursor, err := decodeSearchCursor(input.Cursor)
	if err != nil {
		return nil, err
	}
	paged := input.PageSize > 0 || input.Cursor != ""
	limit := input.Limit
	if input.PageSize > 0 {
		limit = input.PageSize
	}
	if limit <= 0 {
		limit = 5
	}
	if limit > 50 {
		limit = 50
	}

	// Resolve allowed enabled knowledge base IDs.
	allowedBases, err := state.resolveSearchBaseIDs(ctx, input.KnowledgeBaseID, input.KnowledgeBaseIDs, input.Scope, input.ScopeID)
	if err != nil {
		return nil, err
	}
	if len(allowedBases) == 0 {
		dur := time.Since(start).Milliseconds()
		state.enqueueSearchTelemetry(input, qText, nil, dur)
		return &SearchResponse{Items: []SearchHit{}, Total: 0, DurationMS: dur, Engine: "bleve-bm25"}, nil
	}

	titleBoost := true
	if input.TitleBoost != nil {
		titleBoost = *input.TitleBoost
	}

	// Build base filter query.
	allowed := make(map[uint64]bool, len(allowedBases))
	baseQueries := make([]query.Query, 0, len(allowedBases))
	for _, id := range allowedBases {
		allowed[id] = true
		tq := bleve.NewTermQuery(strconv.FormatUint(id, 10))
		tq.SetField("base_id")
		baseQueries = append(baseQueries, tq)
	}
	var baseFilter query.Query
	if len(baseQueries) == 1 {
		baseFilter = baseQueries[0]
	} else {
		baseFilter = bleve.NewDisjunctionQuery(baseQueries...)
	}

	// Build multi-field BM25 query: prefer matching all query terms (AND) across
	// fields for precision, then automatically fall back to OR recall if 0 hits.
	buildSearchRequest := func(textQ query.Query) *bleve.SearchRequest {
		conj := bleve.NewConjunctionQuery(baseFilter, textQ)
		if input.DocumentID != 0 {
			docQ := bleve.NewTermQuery(strconv.FormatUint(input.DocumentID, 10))
			docQ.SetField("doc_id")
			conj.AddQuery(docQ)
		}
		if cleanTags := NormalizeTags(input.Tags); len(cleanTags) > 0 {
			tagQueries := make([]query.Query, 0, len(cleanTags))
			for _, tag := range cleanTags {
				tq := bleve.NewTermQuery(tag)
				tq.SetField("tags")
				tagQueries = append(tagQueries, tq)
			}
			if len(tagQueries) == 1 {
				conj.AddQuery(tagQueries[0])
			} else {
				conj.AddQuery(bleve.NewDisjunctionQuery(tagQueries...))
			}
		}
		req := bleve.NewSearchRequestOptions(conj, limit+1, 0, false)
		req.SortBy([]string{"-_score", "_id"})
		req.Highlight = bleve.NewHighlightWithStyle(html.Name)
		req.Highlight.AddField("content")
		req.Highlight.AddField("answer")
		req.Highlight.AddField("heading_path")
		return req
	}

	if err := state.Index.ensureOpen(); err != nil {
		return nil, err
	}
	req := buildSearchRequest(buildTextQuery(qText, titleBoost, !cursor.fallback))
	if input.Cursor != "" {
		req.SetSearchAfter(searchAfter(cursor.score, chunkBleveID(cursor.chunkID)))
	}
	want := limit
	if paged {
		want++ // Only a visible, hydrated hit can prove there is another page.
	}
	items := make([]SearchHit, 0, want)
	for len(items) < want {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		hits, err := state.Index.searchBatch(ctx, req)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, err
		}
		if len(hits) == 0 {
			// Decide recall only on the initial unpositioned search, before filtering.
			if req.SearchAfter == nil && !cursor.fallback {
				cursor.fallback = true
				req = buildSearchRequest(buildTextQuery(qText, titleBoost, false))
				continue
			}
			break
		}
		if input.MinScore > 0 {
			for len(hits) > 0 && hits[len(hits)-1].Score < input.MinScore {
				hits = hits[:len(hits)-1]
			}
		}
		if len(hits) == 0 {
			break
		}
		items, err = state.appendSearchHits(ctx, input.DocumentID, allowed, hits, items, want)
		if err != nil {
			return nil, err
		}
		if len(hits) < req.Size || len(items) == want {
			break
		}
		// Refill past stale entries in bounded batches without growing an offset.
		last := hits[len(hits)-1]
		req.SetSearchAfter(searchAfter(last.Score, last.ID))
		req.Size = min(100, req.Size*2)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var next string
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		cursor.score, cursor.chunkID = last.Score, last.ChunkID
		next = cursor.encode()
	}
	dur := time.Since(start).Milliseconds()
	state.enqueueSearchTelemetry(input, qText, items, dur)
	return &SearchResponse{
		Items:      items,
		Total:      len(items),
		NextCursor: next,
		DurationMS: dur,
		Engine:     "bleve-bm25",
	}, nil
}

func (e *BleveEngine) searchBatch(ctx context.Context, req *bleve.SearchRequest) (search.DocumentMatchCollection, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.index == nil {
		return nil, nil
	}
	res, err := e.index.SearchInContext(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Hits, nil
}

func (state *Service) appendSearchHits(ctx context.Context, documentID uint64, allowed map[uint64]bool, hits search.DocumentMatchCollection, items []SearchHit, want int) ([]SearchHit, error) {
	chunkIDs := make([]uint64, 0, len(hits))
	for _, h := range hits {
		if id := parseChunkBleveID(h.ID); id > 0 {
			chunkIDs = append(chunkIDs, id)
		}
	}
	if len(chunkIDs) == 0 {
		return items, nil
	}

	chunkMap, err := state.Kit.DB().Use[model.Chunk]().
		Select("ID", "DocumentID", "KnowledgeBaseID", "Seq", "HeadingPath", "Content", "Answer").
		Where("Enabled", true).LoadByKeys(ctx, "ID", chunkIDs, func(ch *model.Chunk) uint64 { return ch.ID })
	if err != nil {
		return nil, err
	}
	// A stale index entry must not expand the scope of a query.
	docIDs := make([]uint64, 0, len(chunkMap))
	for id, ch := range chunkMap {
		if !allowed[ch.KnowledgeBaseID] || (documentID != 0 && ch.DocumentID != documentID) {
			delete(chunkMap, id)
			continue
		}
		docIDs = append(docIDs, ch.DocumentID)
	}
	docMap, err := state.Kit.DB().Use[model.Document]().
		Select("ID", "KnowledgeBaseID", "Title", "Filename", "SourceType", "Tags").
		Where("Enabled", true).Where("Status", "ready").
		LoadByKeys(ctx, "ID", docIDs, func(d *model.Document) uint64 { return d.ID })
	if err != nil {
		return nil, err
	}

	for _, h := range hits {
		if len(items) >= want {
			break
		}
		cid := parseChunkBleveID(h.ID)
		ch, ok := chunkMap[cid]
		if !ok {
			continue
		}
		doc, ok := docMap[ch.DocumentID]
		if !ok || doc.KnowledgeBaseID != ch.KnowledgeBaseID {
			continue
		}
		hl := ""
		if frags := h.Fragments["content"]; len(frags) > 0 {
			hl = strings.Join(frags, " … ")
		} else if frags := h.Fragments["answer"]; len(frags) > 0 {
			hl = strings.Join(frags, " … ")
		}
		title := doc.Title
		if title == "" {
			title = doc.Filename
		}
		items = append(items, SearchHit{
			ChunkID:         ch.ID,
			DocumentID:      doc.ID,
			KnowledgeBaseID: ch.KnowledgeBaseID,
			DocumentTitle:   title,
			Filename:        doc.Filename,
			SourceType:      doc.SourceType,
			Tags:            ParseDocumentTags(doc.Tags),
			Seq:             ch.Seq,
			HeadingPath:     ch.HeadingPath,
			Content:         ch.Content,
			Answer:          ch.Answer,
			Highlight:       hl,
			Score:           h.Score,
		})
	}
	return items, nil
}

const (
	telemetryQueueSize  = 256
	telemetryBatchLimit = 64
)

type searchTelemetryEvent struct {
	chunkIDs []uint64
	log      *model.SearchLog
	flush    chan struct{}
}

type searchTelemetry struct {
	mu     sync.Mutex
	ch     chan searchTelemetryEvent
	closed bool
	wg     sync.WaitGroup
}

func (state *Service) enqueueSearchTelemetry(input SearchInput, qText string, items []SearchHit, durationMS int64) {
	if state == nil || state.Kit == nil || state.Kit.DB() == nil {
		return
	}
	var chunkIDs []uint64
	if len(items) > 0 {
		chunkIDs = make([]uint64, 0, len(items))
		for _, item := range items {
			if item.ChunkID > 0 {
				chunkIDs = append(chunkIDs, item.ChunkID)
			}
		}
	}
	var logEntry *model.SearchLog
	if qText != "" && input.Cursor == "" {
		source := strings.TrimSpace(input.Source)
		if source == "" {
			source = "api"
		}
		if len(qText) > 512 {
			qText = string([]rune(qText)[:min(len([]rune(qText)), 512)])
		}
		var topScore float64
		if len(items) > 0 {
			topScore = items[0].Score
		}
		logEntry = &model.SearchLog{
			KnowledgeBaseID: input.KnowledgeBaseID,
			Query:           qText,
			HitCount:        len(items),
			TopScore:        topScore,
			DurationMS:      durationMS,
			Source:          source,
		}
	}
	if len(chunkIDs) == 0 && logEntry == nil {
		return
	}

	state.telemetry.mu.Lock()
	if state.telemetry.closed {
		state.telemetry.mu.Unlock()
		return
	}
	if state.telemetry.ch == nil {
		state.telemetry.ch = make(chan searchTelemetryEvent, telemetryQueueSize)
		ch := state.telemetry.ch
		state.telemetry.wg.Add(1)
		go state.runTelemetryWorker(ch)
	}
	select {
	case state.telemetry.ch <- searchTelemetryEvent{chunkIDs: chunkIDs, log: logEntry}:
	default:
		// Drop telemetry when buffer is saturated so concurrent RAG reads never stall.
	}
	state.telemetry.mu.Unlock()
}

// Flush waits until all previously enqueued search telemetry events have been persisted.
func (state *Service) Flush(ctx context.Context) error {
	if state == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	for {
		state.telemetry.mu.Lock()
		if state.telemetry.closed || state.telemetry.ch == nil {
			state.telemetry.mu.Unlock()
			return nil
		}
		select {
		case state.telemetry.ch <- searchTelemetryEvent{flush: done}:
			state.telemetry.mu.Unlock()
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		default:
			state.telemetry.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Millisecond):
			}
		}
	}
}

func (state *Service) stopTelemetry() {
	if state == nil {
		return
	}
	state.telemetry.mu.Lock()
	if state.telemetry.closed {
		state.telemetry.mu.Unlock()
		return
	}
	state.telemetry.closed = true
	if state.telemetry.ch != nil {
		close(state.telemetry.ch)
	}
	state.telemetry.mu.Unlock()
	state.telemetry.wg.Wait()
}

func (state *Service) runTelemetryWorker(ch <-chan searchTelemetryEvent) {
	defer state.telemetry.wg.Done()
	for first := range ch {
		batch := make([]searchTelemetryEvent, 1, telemetryBatchLimit)
		batch[0] = first
	drain:
		for len(batch) < telemetryBatchLimit {
			select {
			case ev, ok := <-ch:
				if !ok {
					break drain
				}
				batch = append(batch, ev)
			default:
				break drain
			}
		}
		state.persistTelemetryBatch(batch)
		for _, ev := range batch {
			if ev.flush != nil {
				close(ev.flush)
			}
		}
	}
}

func (state *Service) persistTelemetryBatch(batch []searchTelemetryEvent) {
	if state.Kit == nil || state.Kit.DB() == nil || len(batch) == 0 {
		return
	}
	hits := make(map[uint64]int64)
	logs := make([]*model.SearchLog, 0, len(batch))
	for _, ev := range batch {
		for _, cid := range ev.chunkIDs {
			hits[cid]++
		}
		if ev.log != nil {
			logs = append(logs, ev.log)
		}
	}
	if len(hits) == 0 && len(logs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db := state.Kit.DB()

	if len(hits) > 0 {
		byDelta := make(map[int64][]any)
		for cid, delta := range hits {
			byDelta[delta] = append(byDelta[delta], cid)
		}
		// A read increments the counter without touching the document edit timestamp.
		for delta, ids := range byDelta {
			for batch := range slices.Chunk(ids, 500) {
				if _, err := db.Table(model.ChunkTable).Where(oro.Field("id").In(batch...)).
					Update(ctx, oro.Map{"hit_count": oro.Increment(delta)}); err != nil {
					slog.Warn("knowledge: failed to persist chunk hit counts", "delta", delta, "count", len(batch), "error", err)
				}
			}
		}
	}
	if len(logs) == 1 {
		if _, err := db.Use[model.SearchLog]().Create(ctx, logs[0]); err != nil {
			slog.Warn("knowledge: failed to persist search log", "error", err)
		}
	} else if len(logs) > 1 {
		if err := db.Transaction(ctx, func(tx *oro.DB) error {
			for _, entry := range logs {
				if _, err := tx.Use[model.SearchLog]().Create(ctx, entry); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			slog.Warn("knowledge: failed to persist search logs batch", "count", len(logs), "error", err)
		}
	}
}

func (state *Service) resolveSearchBaseIDs(ctx context.Context, single uint64, multi []uint64, scope, scopeID string) ([]uint64, error) {
	if single > 0 {
		base, err := state.KnowledgeBase(ctx, single)
		if err != nil {
			return nil, err
		}
		if scope != "" && base.Scope != scope {
			return nil, nil
		}
		if scopeID != "" && base.ScopeID != scopeID {
			return nil, nil
		}
		return []uint64{base.ID}, nil
	}
	q := state.selectedBases(ctx).Select("ID").Where("Enabled", true)
	if len(multi) > 0 {
		raw := make([]any, 0, len(multi))
		for _, id := range multi {
			if id > 0 {
				raw = append(raw, id)
			}
		}
		if len(raw) == 0 {
			return nil, nil
		}
		q = q.Where(oro.Field("ID").In(raw...))
	}
	if scope = strings.TrimSpace(scope); scope != "" {
		q = q.Where("Scope", scope)
	}
	if scopeID = strings.TrimSpace(scopeID); scopeID != "" {
		q = q.Where("ScopeID", scopeID)
	}
	rows, err := q.Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids, nil
}

// SyncFromDB repairs missing and interrupted writes before pruning stale IDs.
func (state *Service) SyncFromDB(ctx context.Context) error {
	if state.Index == nil {
		return nil
	}
	_, err := state.syncIndex(ctx, 0)
	return err
}

// RebuildBaseIndex refreshes the requested base in place. Keep the old
// searchable records until replacements are available.
func (state *Service) RebuildBaseIndex(ctx context.Context, baseID uint64) (int, error) {
	if state.Index == nil {
		return 0, nil
	}
	if baseID == 0 {
		return 0, ErrBaseNotFound
	}
	total := 0
	err := state.withBaseLock(ctx, baseID, func(ctx context.Context) error {
		var err error
		total, err = state.syncIndex(ctx, baseID)
		return err
	})
	return total, err
}

func (state *Service) syncIndex(ctx context.Context, baseID uint64) (int, error) {
	db := state.Kit.DB()
	bases := db.Use[model.KnowledgeBase]().UsePrimary().Select("ID", "Scope", "ScopeID").Where("Enabled", true)
	var filter query.Query = bleve.NewMatchAllQuery()
	if baseID != 0 {
		term := bleve.NewTermQuery(strconv.FormatUint(baseID, 10))
		term.SetField("base_id")
		filter = term
		bases = bases.Where("ID", baseID)
	}
	stale, err := state.Index.indexedIDs(filter)
	if err != nil {
		return 0, err
	}
	total := 0
	for batch, err := range bases.ChunkByIDSeq(ctx, 100) {
		if err != nil {
			return total, err
		}
		byID := make(map[uint64]*model.KnowledgeBase, len(batch))
		ids := make([]any, 0, len(batch))
		for _, b := range batch {
			byID[b.ID] = b
			ids = append(ids, b.ID)
		}
		docs := db.Use[model.Document]().UsePrimary().Select("ID", "KnowledgeBaseID", "Title", "Filename", "SourceType", "Tags").
			Where("Enabled", true).Where("Status", "ready").Where(oro.Field("KnowledgeBaseID").In(ids...))
		for page, err := range docs.ChunkByIDSeq(ctx, 200) {
			if err != nil {
				return total, err
			}
			n, err := state.syncDocumentPage(ctx, byID, page, stale, baseID != 0)
			total += n
			if err != nil {
				return total, err
			}
		}
	}
	orphans := make([]string, 0, 500)
	for id := range stale {
		orphans = append(orphans, id)
		if len(orphans) == cap(orphans) {
			if err = state.Index.DeleteRawIDs(orphans); err != nil {
				return total, err
			}
			orphans = orphans[:0]
		}
	}
	if len(orphans) > 0 {
		err = state.Index.DeleteRawIDs(orphans)
	}
	return total, err
}

func (state *Service) syncDocumentPage(ctx context.Context, bases map[uint64]*model.KnowledgeBase, docs []*model.Document, stale map[string]struct{}, force bool) (int, error) {
	byID := make(map[uint64]*model.Document, len(docs))
	ids := make([]any, 0, len(docs))
	for _, d := range docs {
		byID[d.ID] = d
		ids = append(ids, d.ID)
	}
	chunks := state.Kit.DB().Use[model.Chunk]().UsePrimary().Where("Enabled", true).Where(oro.Field("DocumentID").In(ids...))
	total := 0
	for batch, err := range chunks.Select("ID", "IndexPending").ChunkByIDSeq(ctx, 500) {
		if err != nil {
			return total, err
		}
		needed := make([]any, 0, len(batch))
		for _, ch := range batch {
			id := chunkBleveID(ch.ID)
			_, present := stale[id]
			delete(stale, id)
			if force || !present || ch.IndexPending != "" {
				needed = append(needed, ch.ID)
			}
		}
		if len(needed) == 0 {
			continue
		}
		rows, err := chunks.Where(oro.Field("ID").In(needed...)).Get(ctx)
		if err != nil {
			return total, err
		}
		groups := make(map[uint64][]*model.Chunk)
		for _, ch := range rows {
			groups[ch.DocumentID] = append(groups[ch.DocumentID], ch)
		}
		for docID, group := range groups {
			doc := byID[docID]
			base := bases[doc.KnowledgeBaseID]
			title := doc.Title
			if title == "" {
				title = doc.Filename
			}
			if err = state.Index.IndexChunks(group, base.Scope, base.ScopeID, title, doc.SourceType, ParseDocumentTags(doc.Tags)...); err != nil {
				return total, err
			}
			for _, ch := range group {
				if err = state.acknowledgeIndex(ctx, ch); err != nil {
					return total, err
				}
			}
			total += len(group)
		}
	}
	return total, nil
}

// Only clear the revision we actually sent. A later edit still needs indexing.
func (state *Service) acknowledgeIndex(ctx context.Context, ch *model.Chunk) error {
	if ch.IndexPending == "" {
		return nil
	}
	_, err := state.Kit.DB().Use[model.Chunk]().Where("ID", ch.ID).Where("IndexPending", ch.IndexPending).Update(ctx, oro.Map{"IndexPending": ""})
	return err
}
