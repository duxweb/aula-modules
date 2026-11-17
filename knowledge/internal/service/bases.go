package service

import (
	"context"
	"errors"

	"github.com/duxweb/aula"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

func (state *Service) CreateBase(ctx context.Context, base *model.KnowledgeBase) (*model.KnowledgeBase, error) {
	vectors, err := state.VectorStore(ctx, base)
	if err != nil {
		return nil, &WriteError{Cause: err}
	}
	info, err := aula.Request(ctx, state.Kit, aiContract.EmbeddingModel, aiContract.EmbeddingModelInput{ModelID: base.EmbeddingModelID})
	if err != nil {
		return nil, &WriteError{Cause: err}
	}
	base.Dimensions = info.Dimensions
	created, err := state.Kit.DB().Use[model.KnowledgeBase]().Create(ctx, base)
	if err != nil {
		return nil, err
	}
	if err := vectors.CreateCollection(ctx, state.Collection(created.ID), created.Dimensions); err != nil {
		_ = vectors.DeleteCollection(context.WithoutCancel(ctx), state.Collection(created.ID))
		_, cleanup := state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", created.ID).Delete(context.WithoutCancel(ctx))
		return nil, &WriteError{Cause: errors.Join(err, cleanup)}
	}

	return created, nil
}

func (state *Service) DeleteBase(ctx context.Context, base *model.KnowledgeBase) error {
	id := base.ID
	vectors, err := state.VectorStore(ctx, base)
	if err != nil {
		return err
	}
	// Keep the record until all retryable external cleanup has succeeded.
	_, err = state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", id).Update(ctx, oro.Map{"Enabled": false})
	if err != nil {
		return err
	}
	documents, err := state.Kit.DB().Use[model.Document]().SelectHidden("StoragePath").Where("KnowledgeBaseID", id).Get(ctx)
	if err != nil {
		return err
	}
	disk, err := state.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return err
	}
	for _, document := range documents {
		if err := disk.Delete(ctx, document.StoragePath); err != nil {
			return err
		}
	}
	if err := vectors.DeleteCollection(ctx, state.Collection(id)); err != nil {
		return err
	}
	if err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		if _, err := tx.Use[model.Document]().Where("KnowledgeBaseID", id).Delete(ctx); err != nil {
			return err
		}
		_, err := tx.Use[model.KnowledgeBase]().Where("ID", id).Delete(ctx)
		return err
	}); err != nil {
		return err
	}

	return nil
}

// WriteError identifies an invalid external collection request without an HTTP transport dependency.
type WriteError struct{ Cause error }

func (err *WriteError) Error() string    { return err.Cause.Error() }
func (err *WriteError) Unwrap() error    { return err.Cause }
func (err *WriteError) ErrorStatus() int { return 400 }
