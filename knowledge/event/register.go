package event

import (
	"context"
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
)

// Register preserves the original callback signature.
// Deprecated: use RegisterHandlers to propagate registration errors to the caller.
func Register(kit *aula.Kit, state *service.Service) {
	if err := RegisterHandlers(kit, state); err != nil {
		kit.Logger().Error("Knowledge handler registration failed", "error", err)
	}
}

// RegisterHandlers registers the knowledge contracts and returns the first registration error.
func RegisterHandlers(kit *aula.Kit, state *service.Service) error {
	kit.DeclareSourceEvents(contract.ParserDrivers, contract.ScopeDrivers)
	if err := aula.Handle(kit, contract.BasesList, state.ListBaseSummaries); err != nil {
		return err
	}
	if err := aula.Handle(kit, contract.EnsureBase, state.EnsureBase); err != nil {
		return err
	}
	if err := aula.Handle(kit, contract.UpsertText, state.UpsertExternalText); err != nil {
		return err
	}
	if err := aula.Handle(kit, contract.DeleteExternal, state.DeleteByExternalID); err != nil {
		return err
	}
	kit.AddDynamicPages("knowledge.reader.pages", func(ctx context.Context) ([]aula.DynamicPage, error) {
		pages, err := state.ReaderPages(ctx)
		if err != nil {
			// A listener error would discard every module's dynamic pages.
			kit.Logger().WarnContext(ctx, "Loading knowledge reader pages", "error", err)
			return nil, nil
		}
		return pages, nil
	})
	return aula.Handle(kit, contract.Search, func(ctx context.Context, input contract.SearchInput) (contract.SearchResult, error) {
		res, err := state.Search(ctx, service.SearchInput{
			KnowledgeBaseID:  input.KnowledgeBaseID,
			KnowledgeBaseIDs: input.KnowledgeBaseIDs,
			Scope:            input.Scope,
			ScopeID:          input.ScopeID,
			DocumentID:       input.DocumentID,
			Query:            input.Query,
			Limit:            input.Limit,
			MinScore:         input.MinScore,
			TitleBoost:       input.TitleBoost,
		})
		if err != nil {
			return contract.SearchResult{}, err
		}
		items := make([]contract.SearchHit, 0, len(res.Items))
		for _, it := range res.Items {
			items = append(items, contract.SearchHit{
				ChunkID:         it.ChunkID,
				DocumentID:      it.DocumentID,
				KnowledgeBaseID: it.KnowledgeBaseID,
				DocumentTitle:   it.DocumentTitle,
				SourceType:      it.SourceType,
				Seq:             it.Seq,
				HeadingPath:     it.HeadingPath,
				Content:         it.Content,
				Answer:          it.Answer,
				Highlight:       it.Highlight,
				Score:           it.Score,
			})
		}
		return contract.SearchResult{
			Items:      items,
			Total:      res.Total,
			DurationMS: res.DurationMS,
			Engine:     res.Engine,
		}, nil
	})
}

func Boot(ctx context.Context, kit *aula.Kit) error {
	state, err := service.FromKit(kit)
	if err != nil {
		return err
	}
	if err := kit.Events().Emit(ctx, contract.ParserDrivers, &contract.Parsers{Registry: state.Parsers}); err != nil {
		return err
	}
	if err := kit.Events().Emit(ctx, contract.ScopeDrivers, &contract.Scopes{Registry: state.Scopes}); err != nil {
		return err
	}
	if err := state.SyncFromDB(ctx); err != nil {
		// When another live server process holds the Bleve bbolt flock (e.g. during CLI commands
		// such as i18n:audit / db:sync / event:list), skip index sync instead of blocking forever.
		if errors.Is(err, service.ErrIndexLocked) {
			return nil
		}
		return err
	}
	if err := state.RecoverCleanup(ctx); err != nil {
		kit.Logger().WarnContext(ctx, "Knowledge cleanup pending", "error", err)
	}
	return state.RecoverStalledDocuments(ctx)
}
