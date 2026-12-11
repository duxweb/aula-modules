package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

func normalizeBaseDefaults(base *model.KnowledgeBase) error {
	base.Name = strings.TrimSpace(base.Name)
	if base.Name == "" {
		return errors.New("knowledge base name is required")
	}
	base.Scope = strings.TrimSpace(base.Scope)
	if base.Scope == "" {
		base.Scope = contract.ScopeGeneral
	}
	base.ScopeID = strings.TrimSpace(base.ScopeID)
	if base.Icon == "" {
		base.Icon = "book-open-01"
	}
	if base.Color == "" {
		base.Color = "#3b82f6"
	}
	if base.ChunkStrategy == "" {
		base.ChunkStrategy = "heading"
	}
	switch base.ChunkStrategy {
	case "heading", "fixed", "qa", "delimiter":
	default:
		return errors.New("invalid chunk strategy")
	}
	if base.ChunkSize == 0 {
		base.ChunkSize = 800
	}
	if base.ChunkSize < 100 || base.ChunkSize > 10000 {
		return errors.New("chunk size must be between 100 and 10000")
	}
	if base.ChunkOverlap < 0 || base.ChunkOverlap > base.ChunkSize/2 {
		return errors.New("chunk overlap must be between 0 and half the chunk size")
	}
	return nil
}

func (state *Service) CreateBase(ctx context.Context, base *model.KnowledgeBase) (*model.KnowledgeBase, error) {
	if err := normalizeBaseDefaults(base); err != nil {
		return nil, &WriteError{Cause: err}
	}
	return state.Kit.DB().Use[model.KnowledgeBase]().Create(ctx, base)
}

func (state *Service) EnsureBase(ctx context.Context, input contract.EnsureBaseInput) (contract.BaseSummary, error) {
	scope := strings.TrimSpace(input.Scope)
	if scope == "" {
		scope = contract.ScopeGeneral
	}
	scopeID := strings.TrimSpace(input.ScopeID)
	existing, err := state.Kit.DB().Use[model.KnowledgeBase]().
		Where("Scope", scope).
		Where("ScopeID", scopeID).
		First(ctx)
	if err != nil {
		return contract.BaseSummary{}, err
	}
	if existing != nil {
		summaries, err := state.ListBaseSummaries(ctx, contract.BasesListInput{IDs: []uint64{existing.ID}})
		if err != nil || len(summaries) == 0 {
			return baseToSummary(existing, 0, 0, 0), err
		}
		return summaries[0], nil
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = scope
		if scopeID != "" {
			name += " " + scopeID
		}
	}
	created, err := state.CreateBase(ctx, &model.KnowledgeBase{
		Name:          name,
		Description:   input.Description,
		Scope:         scope,
		ScopeID:       scopeID,
		Icon:          input.Icon,
		Color:         input.Color,
		ChunkStrategy: input.ChunkStrategy,
		ChunkSize:     input.ChunkSize,
		ChunkOverlap:  input.ChunkOverlap,
		Enabled:       true,
	})
	if err != nil {
		return contract.BaseSummary{}, err
	}
	return baseToSummary(created, 0, 0, 0), nil
}

func (state *Service) UpdateBase(ctx context.Context, id uint64, mutate func(*model.KnowledgeBase)) (*model.KnowledgeBase, error) {
	existing, err := state.KnowledgeBaseAny(ctx, id)
	if err != nil {
		return nil, err
	}
	prevEnabled := existing.Enabled
	prevScope := existing.Scope
	prevScopeID := existing.ScopeID
	mutate(existing)
	if err := normalizeBaseDefaults(existing); err != nil {
		return nil, &WriteError{Cause: err}
	}
	if _, err := state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", id).Update(ctx, oro.Map{
		"Name":           existing.Name,
		"Description":    existing.Description,
		"Scope":          existing.Scope,
		"ScopeID":        existing.ScopeID,
		"Icon":           existing.Icon,
		"Color":          existing.Color,
		"ChunkStrategy":  existing.ChunkStrategy,
		"ChunkSize":      existing.ChunkSize,
		"ChunkOverlap":   existing.ChunkOverlap,
		"ChunkDelimiter": existing.ChunkDelimiter,
		"Enabled":        existing.Enabled,
	}); err != nil {
		return nil, err
	}
	if prevEnabled != existing.Enabled || prevScope != existing.Scope || prevScopeID != existing.ScopeID {
		if _, err := state.RebuildBaseIndex(ctx, id); err != nil {
			return nil, err
		}
	}
	return existing, nil
}

func (state *Service) DeleteBase(ctx context.Context, base *model.KnowledgeBase) error {
	id := base.ID
	_, err := state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", id).Update(ctx, oro.Map{"Enabled": false})
	if err != nil {
		return err
	}
	documents, err := state.Kit.DB().Use[model.Document]().SelectHidden("StoragePath").Where("KnowledgeBaseID", id).Get(ctx)
	if err != nil {
		return err
	}
	disk, diskErr := state.Kit.Storage().Of(storage.DiskPrivate)
	for _, document := range documents {
		if document.StoragePath != "" && diskErr == nil && disk != nil {
			_ = disk.Delete(ctx, document.StoragePath)
		}
	}
	if state.Index != nil {
		if err := state.Index.DeleteByField("base_id", strconv.FormatUint(id, 10)); err != nil {
			return err
		}
	}
	return state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		if _, err := tx.Use[model.Chunk]().Where("KnowledgeBaseID", id).Delete(ctx); err != nil {
			return err
		}
		if _, err := tx.Use[model.Document]().Where("KnowledgeBaseID", id).Delete(ctx); err != nil {
			return err
		}
		_, err := tx.Use[model.KnowledgeBase]().Where("ID", id).Delete(ctx)
		return err
	})
}

func baseToSummary(b *model.KnowledgeBase, docs, chunks, chars int64) contract.BaseSummary {
	scope := b.Scope
	if scope == "" {
		scope = contract.ScopeGeneral
	}
	return contract.BaseSummary{
		ID:          b.ID,
		Name:        b.Name,
		Description: b.Description,
		Scope:       scope,
		ScopeID:     b.ScopeID,
		Icon:        b.Icon,
		Color:       b.Color,
		DocCount:    docs,
		ChunkCount:  chunks,
		CharCount:   chars,
		Enabled:     b.Enabled,
	}
}

func (state *Service) ListBaseSummaries(ctx context.Context, input contract.BasesListInput) ([]contract.BaseSummary, error) {
	q := state.Kit.DB().Use[model.KnowledgeBase]()
	if input.EnabledOnly {
		q = q.Where("Enabled", true)
	}
	if len(input.IDs) > 0 {
		raw := make([]any, 0, len(input.IDs))
		for _, id := range input.IDs {
			raw = append(raw, id)
		}
		q = q.Where(oro.Field("ID").In(raw...))
	}
	if scope := strings.TrimSpace(input.Scope); scope != "" {
		q = q.Where("Scope", scope)
	}
	if len(input.Scopes) > 0 {
		raw := make([]any, 0, len(input.Scopes))
		for _, s := range input.Scopes {
			raw = append(raw, s)
		}
		q = q.Where(oro.Field("Scope").In(raw...))
	}
	if scopeID := strings.TrimSpace(input.ScopeID); scopeID != "" {
		q = q.Where("ScopeID", scopeID)
	}
	bases, err := q.OrderByDesc("ID").Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(bases) == 0 {
		return []contract.BaseSummary{}, nil
	}
	baseIDs := make([]any, 0, len(bases))
	for _, b := range bases {
		baseIDs = append(baseIDs, b.ID)
	}
	rows, err := state.Kit.DB().Table("knowledge_documents").
		Select(
			"knowledge_base_id",
			oro.Raw("COUNT(*) AS doc_count"),
			oro.Raw("COALESCE(SUM(chunk_count), 0) AS chunk_count"),
			oro.Raw("COALESCE(SUM(char_count), 0) AS char_count"),
		).
		Where(oro.Field("knowledge_base_id").In(baseIDs...)).
		GroupBy("knowledge_base_id").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	type stat struct{ docs, chunks, chars int64 }
	stats := make(map[uint64]*stat, len(rows))
	for _, row := range rows {
		id := parseUint64Val(row["knowledge_base_id"])
		if id == 0 {
			continue
		}
		stats[id] = &stat{
			docs:   parseInt64Val(row["doc_count"]),
			chunks: parseInt64Val(row["chunk_count"]),
			chars:  parseInt64Val(row["char_count"]),
		}
	}
	out := make([]contract.BaseSummary, 0, len(bases))
	for _, b := range bases {
		s := stats[b.ID]
		if s == nil {
			s = &stat{}
		}
		out = append(out, baseToSummary(b, s.docs, s.chunks, s.chars))
	}
	return out, nil
}

// WriteError identifies a client/validation error without an HTTP transport dependency.
type WriteError struct{ Cause error }

func (err *WriteError) Error() string    { return err.Cause.Error() }
func (err *WriteError) Unwrap() error    { return err.Cause }
func (err *WriteError) ErrorStatus() int { return 400 }

func parseInt64Val(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		if n, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(string(x), 64); err == nil {
			return int64(f)
		}
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return int64(f)
		}
	}
	return 0
}

func parseUint64Val(v any) uint64 {
	switch x := v.(type) {
	case uint64:
		return x
	case int64:
		if x > 0 {
			return uint64(x)
		}
	case int:
		if x > 0 {
			return uint64(x)
		}
	case float64:
		if x > 0 {
			return uint64(x)
		}
	case []byte:
		if n, err := strconv.ParseUint(string(x), 10, 64); err == nil {
			return n
		}
	case string:
		if n, err := strconv.ParseUint(x, 10, 64); err == nil {
			return n
		}
	}
	return 0
}
