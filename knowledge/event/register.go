package event

import (
	"context"
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/runa/event"
)

func Register(kit *aula.Kit, state *service.Service) {
	kit.Events().On(contract.ParserDrivers, func(context.Context, *event.EventOf[*contract.Parsers]) error { return nil }, event.ListenerName("knowledge.parser.defaults"), event.Meta("aula.source_only", true))
	kit.Events().On(contract.ScopeDrivers, func(context.Context, *event.EventOf[*contract.Scopes]) error { return nil }, event.ListenerName("knowledge.scope.defaults"), event.Meta("aula.source_only", true))

	_ = aula.Handle(kit, contract.BasesList, func(ctx context.Context, input contract.BasesListInput) ([]contract.BaseSummary, error) {
		return state.ListBaseSummaries(ctx, input)
	})
	_ = aula.Handle(kit, contract.EnsureBase, func(ctx context.Context, input contract.EnsureBaseInput) (contract.BaseSummary, error) {
		return state.EnsureBase(ctx, input)
	})
	_ = aula.Handle(kit, contract.UpsertText, func(ctx context.Context, input contract.UpsertTextInput) (contract.DocumentSummary, error) {
		return state.UpsertExternalText(ctx, input)
	})
	_ = aula.Handle(kit, contract.DeleteExternal, func(ctx context.Context, input contract.DeleteExternalInput) (bool, error) {
		return state.DeleteByExternalID(ctx, input)
	})
	_ = aula.Handle(kit, contract.Search, func(ctx context.Context, input contract.SearchInput) (contract.SearchResult, error) {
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
	return state.RecoverStalledDocuments(ctx)
}
