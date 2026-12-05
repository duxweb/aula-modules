package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/storage"
	"github.com/duxweb/runa/task"
)

const (
	QueueKnowledge         = "knowledge"
	TaskDocumentRechunk    = "knowledge.document.rechunk"
	TaskBaseRebuild        = "knowledge.base.rebuild"
	TaskDocumentIngestFile = "knowledge.document.ingest_file"
	TaskDocumentIngestURL  = "knowledge.document.ingest_url"

	stalledDocumentAge = 10 * time.Minute
)

func jobParamUint64(params map[string]any, key string) (uint64, error) {
	if params == nil {
		return 0, fmt.Errorf("missing %s", key)
	}
	v, ok := params[key]
	if !ok || v == nil {
		return 0, fmt.Errorf("missing %s", key)
	}
	switch n := v.(type) {
	case uint64:
		if n == 0 {
			return 0, fmt.Errorf("expected positive %s", key)
		}
		return n, nil
	case int:
		if n <= 0 {
			return 0, fmt.Errorf("expected positive %s", key)
		}
		return uint64(n), nil
	case int64:
		if n <= 0 {
			return 0, fmt.Errorf("expected positive %s", key)
		}
		return uint64(n), nil
	case float64:
		if n <= 0 {
			return 0, fmt.Errorf("expected positive %s", key)
		}
		return uint64(n), nil
	default:
		id, err := strconv.ParseUint(strings.TrimSpace(fmt.Sprint(v)), 10, 64)
		if err != nil || id == 0 {
			return 0, fmt.Errorf("expected positive %s", key)
		}
		return id, nil
	}
}

func jobParamInt(params map[string]any, key string) int {
	if params == nil {
		return 0
	}
	v, ok := params[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		out, _ := strconv.Atoi(strings.TrimSpace(fmt.Sprint(v)))
		return out
	}
}

func jobParamChunkOptions(params map[string]any) *ChunkOptions {
	if params == nil {
		return nil
	}
	strategy, _ := params["chunk_strategy"].(string)
	strategy = strings.TrimSpace(strategy)
	size := jobParamInt(params, "chunk_size")
	overlap := jobParamInt(params, "chunk_overlap")
	delim, _ := params["chunk_delimiter"].(string)
	if strategy == "" && size == 0 && overlap == 0 && delim == "" {
		return nil
	}
	return &ChunkOptions{
		Strategy:     strategy,
		ChunkSize:    size,
		ChunkOverlap: overlap,
		Delimiter:    delim,
	}
}

func (state *Service) withBaseLock(ctx context.Context, baseID uint64, fn func(context.Context) error) error {
	if state.Kit == nil || state.Kit.Locker() == nil || baseID == 0 {
		return fn(ctx)
	}
	return state.Kit.Locker().With(ctx, fmt.Sprintf("aula:knowledge:base:%d", baseID), fn, lock.AutoRenew(true))
}

// RegisterJobs registers durable internal queue tasks for heavy knowledge operations.
func (state *Service) RegisterJobs() error {
	k := state.Kit
	if k == nil || k.Tasks() == nil {
		return nil
	}
	k.Tasks().Register[map[string]any](TaskDocumentRechunk, func(ctx context.Context, item *task.TaskOf[map[string]any]) error {
		docID, err := jobParamUint64(item.Payload, "document_id")
		if err != nil {
			return err
		}
		override := jobParamChunkOptions(item.Payload)
		return state.runDocumentRechunkJob(ctx, docID, override)
	}, task.Meta("aula.internal", true))

	k.Tasks().Register[map[string]any](TaskBaseRebuild, func(ctx context.Context, item *task.TaskOf[map[string]any]) error {
		baseID, err := jobParamUint64(item.Payload, "base_id")
		if err != nil {
			return err
		}
		return state.withBaseLock(ctx, baseID, func(callCtx context.Context) error {
			_, err := state.RebuildBaseIndex(callCtx, baseID)
			return err
		})
	}, task.Meta("aula.internal", true))

	k.Tasks().Register[map[string]any](TaskDocumentIngestFile, func(ctx context.Context, item *task.TaskOf[map[string]any]) error {
		docID, err := jobParamUint64(item.Payload, "document_id")
		if err != nil {
			return err
		}
		return state.runDocumentIngestFileJob(ctx, docID)
	}, task.Meta("aula.internal", true))

	k.Tasks().Register[map[string]any](TaskDocumentIngestURL, func(ctx context.Context, item *task.TaskOf[map[string]any]) error {
		docID, err := jobParamUint64(item.Payload, "document_id")
		if err != nil {
			return err
		}
		return state.runDocumentIngestURLJob(ctx, docID)
	}, task.Meta("aula.internal", true))

	return nil
}

func (state *Service) runDocumentRechunkJob(ctx context.Context, docID uint64, override *ChunkOptions) error {
	doc, err := state.Kit.DB().Use[model.Document]().Select("ID", "KnowledgeBaseID").Where("ID", docID).First(ctx)
	if err != nil {
		return err
	}
	if doc == nil {
		return nil
	}
	return state.withBaseLock(ctx, doc.KnowledgeBaseID, func(callCtx context.Context) error {
		_, err := state.RechunkDocument(callCtx, docID, override)
		if errors.Is(err, ErrDocumentNotFound) || errors.Is(err, ErrBaseNotFound) {
			return nil
		}
		return err
	})
}

func (state *Service) runDocumentIngestFileJob(ctx context.Context, docID uint64) error {
	doc, err := state.Kit.DB().Use[model.Document]().SelectHidden("StoragePath").Where("ID", docID).First(ctx)
	if err != nil {
		return err
	}
	if doc == nil {
		return nil
	}
	return state.withBaseLock(ctx, doc.KnowledgeBaseID, func(callCtx context.Context) error {
		base, err := state.KnowledgeBaseAny(callCtx, doc.KnowledgeBaseID)
		if err != nil {
			if errors.Is(err, ErrBaseNotFound) {
				return nil
			}
			return state.failDocument(callCtx, doc, err)
		}
		if doc.StoragePath == "" {
			return state.failDocument(callCtx, doc, errors.New("document storage path is missing"))
		}
		disk, err := state.Kit.Storage().Of(storage.DiskPrivate)
		if err != nil || disk == nil {
			if err == nil {
				err = errors.New("private storage disk is unavailable")
			}
			return state.failDocument(callCtx, doc, err)
		}
		data, err := disk.GetBytes(callCtx, doc.StoragePath)
		if err != nil {
			return state.failDocument(callCtx, doc, err)
		}
		var savedOpts ChunkOptions
		if len(doc.ChunkConfig) > 0 {
			_ = json.Unmarshal(doc.ChunkConfig, &savedOpts)
		}
		opts := resolveChunkOpts(base, &savedOpts)
		ext := strings.ToLower(filepath.Ext(doc.Filename))
		if IsTabularExtension(ext) && opts.Strategy != "qa" {
			sheets, parseErr := ParseTabularFile(doc.Filename, data)
			if parseErr != nil {
				return state.failDocument(callCtx, doc, parseErr)
			}
			preview := BuildTabularChunks(sheets, opts)
			_, err = state.commitDocumentChunks(callCtx, base, doc, preview, nil, true)
			return err
		}
		parsed, err := state.Parsers.Parse(callCtx, doc.Filename, data)
		if err != nil {
			return state.failDocument(callCtx, doc, err)
		}
		preview := BuildChunks(parsed, nil, opts)
		_, err = state.commitDocumentChunks(callCtx, base, doc, preview, nil, true)
		return err
	})
}

func (state *Service) runDocumentIngestURLJob(ctx context.Context, docID uint64) error {
	doc, err := state.Kit.DB().Use[model.Document]().Where("ID", docID).First(ctx)
	if err != nil {
		return err
	}
	if doc == nil {
		return nil
	}
	return state.withBaseLock(ctx, doc.KnowledgeBaseID, func(callCtx context.Context) error {
		base, err := state.KnowledgeBaseAny(callCtx, doc.KnowledgeBaseID)
		if err != nil {
			if errors.Is(err, ErrBaseNotFound) {
				return nil
			}
			return state.failDocument(callCtx, doc, err)
		}
		var savedOpts ChunkOptions
		if len(doc.ChunkConfig) > 0 {
			_ = json.Unmarshal(doc.ChunkConfig, &savedOpts)
		}
		opts := resolveChunkOpts(base, &savedOpts)
		title, md, err := FetchWebPage(callCtx, doc.SourceURL)
		if err != nil {
			return state.failDocument(callCtx, doc, err)
		}
		doc.Title = title
		doc.Size = int64(len(md))
		preview := BuildChunks(md, nil, opts)
		_, err = state.commitDocumentChunks(callCtx, base, doc, preview, oro.Map{
			"Title": doc.Title,
			"Size":  doc.Size,
		}, true)
		return err
	})
}

// QueueRechunkDocument marks a document as processing and enqueues a background rechunk task.
func (state *Service) QueueRechunkDocument(ctx context.Context, id uint64, override *ChunkOptions) (*model.Document, string, error) {
	doc, err := state.Kit.DB().Use[model.Document]().Where("ID", id).First(ctx)
	if err != nil {
		return nil, "", err
	}
	if doc == nil {
		return nil, "", ErrDocumentNotFound
	}
	if _, err := state.KnowledgeBaseAny(ctx, doc.KnowledgeBaseID); err != nil {
		return nil, "", err
	}
	if _, err := state.Kit.DB().Use[model.Document]().Where("ID", doc.ID).Update(ctx, oro.Map{
		"Status": "processing",
		"Error":  "",
	}); err != nil {
		return nil, "", err
	}
	doc.Status = "processing"
	doc.Error = ""

	payload := map[string]any{"document_id": doc.ID}
	if override != nil {
		if override.Strategy != "" {
			payload["chunk_strategy"] = override.Strategy
		}
		if override.ChunkSize > 0 {
			payload["chunk_size"] = override.ChunkSize
		}
		if override.ChunkOverlap > 0 {
			payload["chunk_overlap"] = override.ChunkOverlap
		}
		if override.Delimiter != "" {
			payload["chunk_delimiter"] = override.Delimiter
		}
	}
	jobID, err := state.Kit.Tasks().Dispatch(ctx, TaskDocumentRechunk, payload, task.Queue(QueueKnowledge))
	if err != nil {
		_ = state.failDocument(ctx, doc, err)
		return nil, "", err
	}
	return doc, jobID, nil
}

// QueueRebuildBase verifies the knowledge base exists and enqueues a background index rebuild task.
func (state *Service) QueueRebuildBase(ctx context.Context, baseID uint64) (string, error) {
	if _, err := state.KnowledgeBaseAny(ctx, baseID); err != nil {
		return "", err
	}
	return state.Kit.Tasks().Dispatch(ctx, TaskBaseRebuild, map[string]any{"base_id": baseID}, task.Queue(QueueKnowledge))
}

// QueueIngestFile persists an uploaded file to private storage, creates a processing document row,
// and enqueues background parsing/chunking/indexing.
func (state *Service) QueueIngestFile(ctx context.Context, base *model.KnowledgeBase, source DocumentSource, extension string, override *ChunkOptions) (*model.Document, string, error) {
	documentID, err := newDocumentID()
	if err != nil {
		return nil, "", err
	}
	title := strings.TrimSpace(source.Title)
	if title == "" {
		title = strings.TrimSuffix(source.Filename, filepath.Ext(source.Filename))
		if title == "" {
			title = source.Filename
		}
	}
	storagePath := fmt.Sprintf("knowledge/%d/%s%s", base.ID, documentID, extension)
	disk, err := state.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil || disk == nil {
		if err == nil {
			err = errors.New("private storage disk is required for async file ingestion")
		}
		return nil, "", err
	}
	if err := disk.PutBytes(ctx, storagePath, source.Data, storage.ContentType(source.ContentType)); err != nil {
		return nil, "", err
	}

	opts := resolveChunkOpts(base, override)
	cfgJSON, _ := json.Marshal(opts)
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		ExternalID:      strings.TrimSpace(source.ExternalID),
		Title:           title,
		Filename:        source.Filename,
		SourceType:      "file",
		StoragePath:     storagePath,
		Size:            int64(len(source.Data)),
		ChunkConfig:     oro.JSONRaw(cfgJSON),
		Enabled:         true,
		Status:          "processing",
	})
	if err != nil {
		state.deletePrivateFile(ctx, storagePath)
		return nil, "", err
	}

	jobID, err := state.Kit.Tasks().Dispatch(ctx, TaskDocumentIngestFile, map[string]any{"document_id": record.ID}, task.Queue(QueueKnowledge))
	if err != nil {
		_ = state.failDocument(ctx, record, err)
		return nil, "", err
	}
	return record, jobID, nil
}

// QueueIngestURL validates a public URL, creates a processing document row, and enqueues background fetch/chunking.
func (state *Service) QueueIngestURL(ctx context.Context, base *model.KnowledgeBase, rawURL string, override *ChunkOptions) (*model.Document, string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if _, err := ValidateFetchURL(rawURL); err != nil {
		return nil, "", &WriteError{Cause: err}
	}
	documentID, err := newDocumentID()
	if err != nil {
		return nil, "", err
	}
	opts := resolveChunkOpts(base, override)
	cfgJSON, _ := json.Marshal(opts)
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		Title:           rawURL,
		Filename:        rawURL,
		SourceType:      "url",
		SourceURL:       rawURL,
		ChunkConfig:     oro.JSONRaw(cfgJSON),
		Enabled:         true,
		Status:          "processing",
	})
	if err != nil {
		return nil, "", err
	}

	jobID, err := state.Kit.Tasks().Dispatch(ctx, TaskDocumentIngestURL, map[string]any{"document_id": record.ID}, task.Queue(QueueKnowledge))
	if err != nil {
		_ = state.failDocument(ctx, record, err)
		return nil, "", err
	}
	return record, jobID, nil
}

// RecoverStalledDocuments re-enqueues or fails documents left in "processing" state after a restart.
func (state *Service) RecoverStalledDocuments(ctx context.Context) error {
	return state.recoverStalledDocumentsBefore(ctx, time.Now().Add(-stalledDocumentAge))
}

func (state *Service) recoverStalledDocumentsBefore(ctx context.Context, cutoff time.Time) error {
	if state.Kit == nil || state.Kit.DB() == nil || state.Kit.Tasks() == nil {
		return nil
	}
	rows, err := state.Kit.DB().Use[model.Document]().
		SelectHidden("StoragePath").
		Where("Status", "processing").
		Get(ctx)
	if err != nil {
		return err
	}
	for _, doc := range rows {
		if !doc.UpdatedAt.IsZero() && doc.UpdatedAt.After(cutoff) {
			continue
		}
		var taskName string
		switch doc.SourceType {
		case "file":
			if doc.StoragePath != "" {
				taskName = TaskDocumentIngestFile
			}
		case "url":
			if strings.TrimSpace(doc.SourceURL) != "" {
				taskName = TaskDocumentIngestURL
			}
		default:
			if doc.ChunkCount > 0 {
				taskName = TaskDocumentRechunk
			}
		}
		if taskName == "" {
			_ = state.failDocument(ctx, doc, errors.New("document processing was interrupted and cannot be automatically recovered"))
			continue
		}
		// Touch UpdatedAt before dispatching to avoid duplicate recovery loops.
		_, _ = state.Kit.DB().Use[model.Document]().Where("ID", doc.ID).Update(ctx, oro.Map{
			"Error": "",
		})
		if _, err := state.Kit.Tasks().Dispatch(ctx, taskName, map[string]any{"document_id": doc.ID}, task.Queue(QueueKnowledge)); err != nil {
			_ = state.failDocument(ctx, doc, err)
		}
	}
	return nil
}
