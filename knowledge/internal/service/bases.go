package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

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
	return state.withBaseLock(ctx, id, func(ctx context.Context) error {
		err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
			q := tx.Use[model.KnowledgeBase]().Where("ID", id)
			current, err := q.LockForUpdate().First(ctx)
			if err != nil || current == nil {
				return err
			}
			pending := tx.Use[model.PendingCleanup]()
			if _, err = pending.Create(ctx, &model.PendingCleanup{KnowledgeBaseID: id}); err != nil {
				return err
			}
			docs := tx.Use[model.Document]().Select("ID").SelectHidden("StoragePath").Where("KnowledgeBaseID", id)
			for batch, err := range docs.ChunkByIDSeq(ctx, 200) {
				if err != nil {
					return err
				}
				files := make([]*model.PendingCleanup, 0, len(batch))
				for _, doc := range batch {
					if doc.StoragePath != "" {
						files = append(files, &model.PendingCleanup{KnowledgeBaseID: id, StoragePath: doc.StoragePath})
					}
				}
				if len(files) > 0 {
					if _, err = pending.CreateMany(ctx, files); err != nil {
						return err
					}
				}
			}
			if _, err = tx.Use[model.Chunk]().Where("KnowledgeBaseID", id).Delete(ctx); err != nil {
				return err
			}
			if _, err = tx.Use[model.Document]().Where("KnowledgeBaseID", id).Delete(ctx); err != nil {
				return err
			}
			_, err = q.Delete(ctx)
			return err
		})
		if err != nil {
			return err
		}
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err = state.processCleanup(done, id); err != nil {
			return fmt.Errorf("knowledge base deleted, external cleanup pending: %w", err)
		}
		return nil
	})
}

// RecoverCleanup retries durable cleanup records on startup and scheduled sync.
func (state *Service) RecoverCleanup(ctx context.Context) error {
	return state.processCleanup(ctx, 0)
}

func (state *Service) processCleanup(ctx context.Context, id uint64) error {
	records := state.Kit.DB().Use[model.PendingCleanup]().UsePrimary()
	if id != 0 {
		records = records.Where("KnowledgeBaseID", id)
	}
	for batch, err := range records.ChunkByIDSeq(ctx, 200) {
		if err != nil {
			return err
		}
		ids := make([]any, 0, len(batch))
		for _, item := range batch {
			if item.StoragePath == "" {
				if state.Index != nil {
					if err = state.Index.DeleteByField("base_id", strconv.FormatUint(item.KnowledgeBaseID, 10)); err != nil {
						return err
					}
				}
			} else {
				disk, err := state.Kit.Storage().Of(storage.DiskPrivate)
				if err != nil {
					return err
				}
				if err = disk.Delete(ctx, item.StoragePath); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			ids = append(ids, item.ID)
		}
		if _, err = state.Kit.DB().Use[model.PendingCleanup]().Where(oro.Field("ID").In(ids...)).Delete(ctx); err != nil {
			return err
		}
	}
	return nil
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
	q := state.selectedBases(ctx).Select("ID", "Name", "Description", "Scope", "ScopeID", "Icon", "Color", "Enabled")
	if input.EnabledOnly {
		q = q.Where("Enabled", true)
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
	var bases []*model.KnowledgeBase
	if len(input.IDs) > 0 {
		byID, err := q.LoadByKeys(ctx, "ID", input.IDs, func(b *model.KnowledgeBase) uint64 { return b.ID })
		if err != nil {
			return nil, err
		}
		bases = make([]*model.KnowledgeBase, 0, len(byID))
		for _, b := range byID {
			bases = append(bases, &b)
		}
		slices.SortFunc(bases, func(a, b *model.KnowledgeBase) int { return cmp.Compare(b.ID, a.ID) })
	} else {
		var err error
		bases, err = q.OrderByDesc("ID").Get(ctx)
		if err != nil {
			return nil, err
		}
	}
	type totals struct {
		KnowledgeBaseID uint64
		DocCount        int64
		ChunkCount      int64
		CharCount       int64
	}
	out := make([]contract.BaseSummary, 0, len(bases))
	for batch := range slices.Chunk(bases, 500) {
		ids := make([]any, len(batch))
		for i, b := range batch {
			ids[i] = b.ID
		}
		rows, err := state.Kit.DB().Table("knowledge_documents").
			Select("knowledge_base_id", oro.Count("*").As("doc_count"),
				oro.Raw("COALESCE(SUM(chunk_count), 0) AS chunk_count"),
				oro.Raw("COALESCE(SUM(char_count), 0) AS char_count")).
			Where(oro.Field("knowledge_base_id").In(ids...)).
			GroupBy("knowledge_base_id").
			MapTo[totals]().Get(ctx)
		if err != nil {
			return nil, err
		}
		stats := make(map[uint64]totals, len(rows))
		for _, row := range rows {
			stats[row.KnowledgeBaseID] = *row
		}
		for _, b := range batch {
			values := stats[b.ID]
			out = append(out, baseToSummary(b, values.DocCount, values.ChunkCount, values.CharCount))
		}
	}
	return out, nil
}

// WriteError identifies a client/validation error without an HTTP transport dependency.
type WriteError struct{ Cause error }

func (err *WriteError) Error() string    { return err.Cause.Error() }
func (err *WriteError) Unwrap() error    { return err.Cause }
func (err *WriteError) ErrorStatus() int { return 400 }
