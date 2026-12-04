package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/rag"
	"github.com/duxweb/runa/storage"
)

var ErrBaseNotFound = errors.New("knowledge base not found")

// DocumentSource is an already validated multipart document.
type DocumentSource struct {
	Filename, ContentType string
	Data                  []byte
	Text                  string
}

// IngestDocument coordinates private storage, SQL and vector indexing.
func (state *Service) IngestDocument(ctx context.Context, base *model.KnowledgeBase, source DocumentSource, extension string) (*model.Document, error) {
	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("knowledge/%d/%s%s", base.ID, documentID, extension)
	disk, err := state.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return nil, err
	}
	if err := disk.PutBytes(ctx, path, source.Data, storage.ContentType(source.ContentType)); err != nil {
		return nil, err
	}
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID, DocumentID: documentID, Filename: source.Filename,
		StoragePath: path, Size: int64(len(source.Data)), Status: "processing",
	})
	if err != nil {
		_ = disk.Delete(ctx, path)
		return nil, err
	}
	embedder := Embedder{Kit: state.Kit, ModelID: base.EmbeddingModelID}
	vectors, err := state.VectorStore(ctx, base)
	if err != nil {
		return nil, state.failDocument(ctx, record, err)
	}
	service := &rag.Service{Parsers: state.Parsers, Embedder: embedder, Vectors: vectors, ChunkSize: base.ChunkSize, Overlap: base.ChunkOverlap}
	var chunks int
	if source.Text != "" {
		chunks, err = service.IngestText(ctx, state.Collection(base.ID), documentID, source.Filename, source.Text)
	} else {
		chunks, err = service.Ingest(ctx, state.Collection(base.ID), documentID, source.Filename, source.Data)
	}
	if err != nil {
		return nil, state.failDocument(ctx, record, err)
	}
	if _, err := state.Kit.DB().Use[model.Document]().Where("ID", record.ID).Update(ctx, oro.Map{"Status": "ready", "ChunkCount": chunks}); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		cleanupErr := service.DeleteDocument(cleanupCtx, state.Collection(base.ID), documentID, chunks)
		return nil, state.failDocument(ctx, record, errors.Join(err, cleanupErr))
	}
	record.Status = "ready"
	record.ChunkCount = chunks
	return record, nil
}

func (state *Service) failDocument(ctx context.Context, record *model.Document, cause error) error {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = state.Kit.DB().Use[model.Document]().Where("ID", record.ID).Update(saveCtx, oro.Map{"Status": "failed", "Error": cause.Error()})
	return &WriteError{Cause: cause}
}

// RemoveDocument removes vectors and the private original before its SQL row.
func (state *Service) RemoveDocument(ctx context.Context, document *model.Document) error {
	base, err := state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", document.KnowledgeBaseID).First(ctx)
	if err != nil {
		return err
	}
	if base == nil {
		return ErrBaseNotFound
	}
	vectors, err := state.VectorStore(ctx, base)
	if err != nil {
		return err
	}
	service := &rag.Service{Vectors: vectors}
	if err := service.DeleteDocument(ctx, state.Collection(document.KnowledgeBaseID), document.DocumentID, document.ChunkCount); err != nil {
		return err
	}
	disk, err := state.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return err
	}
	if err := disk.Delete(ctx, document.StoragePath); err != nil {
		return err
	}
	_, err = state.Kit.DB().Use[model.Document]().Where("ID", document.ID).Delete(ctx)
	if err != nil {
		return err
	}
	return nil
}

func newDocumentID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}
