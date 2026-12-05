package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

var (
	ErrBaseNotFound     = errors.New("knowledge base not found")
	ErrDocumentNotFound = errors.New("document not found")
	ErrChunkNotFound    = errors.New("chunk not found")
)

// DocumentSource is a validated uploaded file source.
type DocumentSource struct {
	Filename    string
	Title       string
	ContentType string
	Data        []byte
	Text        string
	ExternalID  string
}

func resolveChunkOpts(base *model.KnowledgeBase, override *ChunkOptions) ChunkOptions {
	opts := ChunkOptions{
		Strategy:     base.ChunkStrategy,
		ChunkSize:    base.ChunkSize,
		ChunkOverlap: base.ChunkOverlap,
		Delimiter:    base.ChunkDelimiter,
	}
	if override != nil {
		if override.Strategy != "" {
			opts.Strategy = override.Strategy
		}
		if override.ChunkSize > 0 {
			opts.ChunkSize = override.ChunkSize
		}
		if override.ChunkOverlap >= 0 && (override.ChunkSize > 0 || override.ChunkOverlap > 0) {
			opts.ChunkOverlap = override.ChunkOverlap
		}
		if override.Delimiter != "" {
			opts.Delimiter = override.Delimiter
		}
		if override.NormalizeWhitespace != nil {
			opts.NormalizeWhitespace = override.NormalizeWhitespace
		}
	}
	return opts.normalized()
}

// IngestDocument ingests an uploaded file into private storage, SQL chunks, and Bleve.
func (state *Service) IngestDocument(ctx context.Context, base *model.KnowledgeBase, source DocumentSource, extension string, override *ChunkOptions) (*model.Document, error) {
	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(source.Title)
	if title == "" {
		title = strings.TrimSuffix(source.Filename, filepath.Ext(source.Filename))
		if title == "" {
			title = source.Filename
		}
	}
	var storagePath string
	if len(source.Data) > 0 {
		storagePath = fmt.Sprintf("knowledge/%d/%s%s", base.ID, documentID, extension)
		if disk, err := state.Kit.Storage().Of(storage.DiskPrivate); err == nil && disk != nil {
			if err := disk.PutBytes(ctx, storagePath, source.Data, storage.ContentType(source.ContentType)); err != nil {
				return nil, err
			}
		} else {
			storagePath = ""
		}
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
		return nil, err
	}

	if len(source.Data) > 0 && IsTabularExtension(extension) && opts.Strategy != "qa" {
		sheets, parseErr := ParseTabularFile(source.Filename, source.Data)
		if parseErr != nil {
			return nil, state.failDocument(ctx, record, parseErr)
		}
		preview := BuildTabularChunks(sheets, opts)
		return state.finalizePreview(ctx, base, record, preview)
	}

	text := source.Text
	if text == "" && len(source.Data) > 0 {
		parsed, err := state.Parsers.Parse(ctx, source.Filename, source.Data)
		if err != nil {
			return nil, state.failDocument(ctx, record, err)
		}
		text = parsed
	}
	return state.finalizeIngest(ctx, base, record, text, nil, opts)
}

// IngestText ingests manual Markdown / plain text directly into SQL chunks and Bleve.
func (state *Service) IngestText(ctx context.Context, base *model.KnowledgeBase, title, content, externalID string, override *ChunkOptions) (*model.Document, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, &WriteError{Cause: errors.New("title is required")}
	}
	if strings.TrimSpace(content) == "" {
		return nil, &WriteError{Cause: errors.New("content is required")}
	}
	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
	}
	opts := resolveChunkOpts(base, override)
	cfgJSON, _ := json.Marshal(opts)
	filename := title + ".md"
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		ExternalID:      strings.TrimSpace(externalID),
		Title:           title,
		Filename:        filename,
		SourceType:      "text",
		Size:            int64(len(content)),
		ChunkConfig:     oro.JSONRaw(cfgJSON),
		Enabled:         true,
		Status:          "processing",
	})
	if err != nil {
		return nil, err
	}
	return state.finalizeIngest(ctx, base, record, content, nil, opts)
}

// IngestURL fetches a public web page safely, extracts Markdown, and indexes it.
func (state *Service) IngestURL(ctx context.Context, base *model.KnowledgeBase, rawURL string, override *ChunkOptions) (*model.Document, error) {
	rawURL = strings.TrimSpace(rawURL)
	if _, err := ValidateFetchURL(rawURL); err != nil {
		return nil, &WriteError{Cause: err}
	}
	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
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
		return nil, err
	}
	title, md, err := FetchWebPage(ctx, rawURL)
	if err != nil {
		return nil, state.failDocument(ctx, record, err)
	}
	record.Title = title
	record.Size = int64(len(md))
	_, _ = state.Kit.DB().Use[model.Document]().Where("ID", record.ID).Update(ctx, oro.Map{
		"Title": title,
		"Size":  record.Size,
	})
	return state.finalizeIngest(ctx, base, record, md, nil, opts)
}

// IngestQA ingests structured Q&A pairs as discrete searchable chunks.
func (state *Service) IngestQA(ctx context.Context, base *model.KnowledgeBase, title string, pairs []QAPair) (*model.Document, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, &WriteError{Cause: errors.New("title is required")}
	}
	if len(pairs) == 0 {
		return nil, &WriteError{Cause: errors.New("at least one Q&A pair is required")}
	}
	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
	}
	opts := ChunkOptions{Strategy: "qa"}
	cfgJSON, _ := json.Marshal(opts)
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		Title:           title,
		Filename:        title + ".qa",
		SourceType:      "qa",
		ChunkConfig:     oro.JSONRaw(cfgJSON),
		Enabled:         true,
		Status:          "processing",
	})
	if err != nil {
		return nil, err
	}
	return state.finalizeIngest(ctx, base, record, "", pairs, opts)
}

// UpsertExternalText creates or replaces a document identified by (knowledge_base_id, external_id).
func (state *Service) UpsertExternalText(ctx context.Context, input contract.UpsertTextInput) (contract.DocumentSummary, error) {
	if input.KnowledgeBaseID == 0 || strings.TrimSpace(input.ExternalID) == "" {
		return contract.DocumentSummary{}, &WriteError{Cause: errors.New("knowledge_base_id and external_id are required")}
	}
	base, err := state.KnowledgeBase(ctx, input.KnowledgeBaseID)
	if err != nil {
		return contract.DocumentSummary{}, err
	}
	existing, err := state.Kit.DB().Use[model.Document]().
		Where("KnowledgeBaseID", base.ID).
		Where("ExternalID", strings.TrimSpace(input.ExternalID)).
		First(ctx)
	if err != nil {
		return contract.DocumentSummary{}, err
	}
	if existing != nil {
		if err := state.RemoveDocument(ctx, existing); err != nil {
			return contract.DocumentSummary{}, err
		}
	}
	override := &ChunkOptions{
		Strategy:     input.ChunkStrategy,
		ChunkSize:    input.ChunkSize,
		ChunkOverlap: input.ChunkOverlap,
	}
	doc, err := state.IngestText(ctx, base, input.Title, input.Content, input.ExternalID, override)
	if err != nil {
		return contract.DocumentSummary{}, err
	}
	return contract.DocumentSummary{
		ID:              doc.ID,
		KnowledgeBaseID: doc.KnowledgeBaseID,
		ExternalID:      doc.ExternalID,
		Title:           doc.Title,
		ChunkCount:      doc.ChunkCount,
		CharCount:       doc.CharCount,
		Status:          doc.Status,
	}, nil
}

// DeleteByExternalID deletes a synced document by (knowledge_base_id, external_id).
func (state *Service) DeleteByExternalID(ctx context.Context, input contract.DeleteExternalInput) (bool, error) {
	if input.KnowledgeBaseID == 0 || strings.TrimSpace(input.ExternalID) == "" {
		return false, nil
	}
	existing, err := state.Kit.DB().Use[model.Document]().
		SelectHidden("StoragePath").
		Where("KnowledgeBaseID", input.KnowledgeBaseID).
		Where("ExternalID", strings.TrimSpace(input.ExternalID)).
		First(ctx)
	if err != nil || existing == nil {
		return false, err
	}
	if err := state.RemoveDocument(ctx, existing); err != nil {
		return false, err
	}
	return true, nil
}

func (state *Service) finalizeIngest(ctx context.Context, base *model.KnowledgeBase, record *model.Document, text string, pairs []QAPair, opts ChunkOptions) (*model.Document, error) {
	preview := BuildChunks(text, pairs, opts)
	return state.finalizePreview(ctx, base, record, preview)
}

const chunkInsertBatchSize = 300

func (state *Service) finalizePreview(ctx context.Context, base *model.KnowledgeBase, record *model.Document, preview ChunkPreview) (*model.Document, error) {
	return state.commitDocumentChunks(ctx, base, record, preview, nil, false)
}

func (state *Service) commitDocumentChunks(ctx context.Context, base *model.KnowledgeBase, record *model.Document, preview ChunkPreview, extraDocFields oro.Map, replaceExisting bool) (*model.Document, error) {
	if len(preview.Chunks) == 0 {
		if replaceExisting {
			return nil, &WriteError{Cause: errors.New("no indexable content found")}
		}
		return nil, state.failDocument(ctx, record, errors.New("no indexable content found"))
	}

	tocJSON, _ := json.Marshal(preview.TOC)
	createdChunks := make([]*model.Chunk, len(preview.Chunks))
	for i, draft := range preview.Chunks {
		createdChunks[i] = &model.Chunk{
			KnowledgeBaseID: base.ID,
			DocumentID:      record.ID,
			Seq:             draft.Seq,
			HeadingPath:     draft.HeadingPath,
			Content:         draft.Content,
			Answer:          draft.Answer,
			CharCount:       draft.CharCount,
			Enabled:         true,
		}
	}

	if err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		if replaceExisting {
			if _, err := tx.Use[model.Chunk]().Where("DocumentID", record.ID).Delete(ctx); err != nil {
				return err
			}
		}
		for start := 0; start < len(createdChunks); start += chunkInsertBatchSize {
			end := min(start+chunkInsertBatchSize, len(createdChunks))
			if _, err := tx.Use[model.Chunk]().CreateMany(ctx, createdChunks[start:end]); err != nil {
				return err
			}
		}
		if state.Index != nil && base.Enabled && record.Enabled && len(createdChunks) > 0 && createdChunks[0].ID == 0 {
			loaded, err := tx.Use[model.Chunk]().Where("DocumentID", record.ID).OrderBy("Seq").Get(ctx)
			if err != nil {
				return err
			}
			createdChunks = loaded
		}
		updates := oro.Map{
			"Status":     "ready",
			"Error":      "",
			"ChunkCount": preview.TotalChunks,
			"CharCount":  preview.TotalChars,
			"TOC":        oro.JSONRaw(tocJSON),
		}
		for k, v := range extraDocFields {
			updates[k] = v
		}
		_, err := tx.Use[model.Document]().Where("ID", record.ID).Update(ctx, updates)
		return err
	}); err != nil {
		if replaceExisting {
			return nil, &WriteError{Cause: err}
		}
		return nil, state.failDocument(ctx, record, err)
	}

	if state.Index != nil {
		if replaceExisting {
			_ = state.Index.DeleteByField("doc_id", strconv.FormatUint(record.ID, 10))
		}
		if base.Enabled && record.Enabled {
			title := record.Title
			if title == "" {
				title = record.Filename
			}
			if err := state.Index.IndexChunks(createdChunks, base.Scope, base.ScopeID, title, record.SourceType); err != nil {
				return nil, state.failDocument(ctx, record, err)
			}
		}
	}

	record.Status = "ready"
	record.Error = ""
	record.ChunkCount = preview.TotalChunks
	record.CharCount = preview.TotalChars
	record.TOC = oro.JSONRaw(tocJSON)
	return record, nil
}

func (state *Service) failDocument(ctx context.Context, record *model.Document, cause error) error {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = state.Kit.DB().Use[model.Document]().Where("ID", record.ID).Update(saveCtx, oro.Map{
		"Status": "failed",
		"Error":  cause.Error(),
	})
	return &WriteError{Cause: cause}
}

func (state *Service) deletePrivateFile(ctx context.Context, path string) {
	if path == "" {
		return
	}
	if disk, err := state.Kit.Storage().Of(storage.DiskPrivate); err == nil && disk != nil {
		_ = disk.Delete(ctx, path)
	}
}

// UpdateDocument updates title and/or enabled status and keeps Bleve in sync.
func (state *Service) UpdateDocument(ctx context.Context, id uint64, title *string, enabled *bool) (*model.Document, error) {
	doc, err := state.Kit.DB().Use[model.Document]().Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrDocumentNotFound
	}
	updates := oro.Map{}
	if title != nil {
		t := strings.TrimSpace(*title)
		if t == "" {
			return nil, &WriteError{Cause: errors.New("title is required")}
		}
		doc.Title = t
		updates["Title"] = t
	}
	if enabled != nil {
		doc.Enabled = *enabled
		updates["Enabled"] = *enabled
	}
	if len(updates) == 0 {
		return doc, nil
	}
	if _, err := state.Kit.DB().Use[model.Document]().Where("ID", id).Update(ctx, updates); err != nil {
		return nil, err
	}
	if state.Index != nil {
		if !doc.Enabled || doc.Status != "ready" {
			_ = state.Index.DeleteByField("doc_id", strconv.FormatUint(doc.ID, 10))
		} else {
			base, _ := state.KnowledgeBaseAny(ctx, doc.KnowledgeBaseID)
			if base != nil && base.Enabled {
				chunks, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).Where("Enabled", true).OrderBy("Seq").Get(ctx)
				if err == nil {
					t := doc.Title
					if t == "" {
						t = doc.Filename
					}
					_ = state.Index.IndexChunks(chunks, base.Scope, base.ScopeID, t, doc.SourceType)
				}
			}
		}
	}
	return doc, nil
}

// RechunkDocument re-parses (for file/URL) or re-chunks an existing document with new or saved options.
func (state *Service) RechunkDocument(ctx context.Context, id uint64, override *ChunkOptions) (*model.Document, error) {
	doc, err := state.Kit.DB().Use[model.Document]().SelectHidden("StoragePath").Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrDocumentNotFound
	}
	base, err := state.KnowledgeBaseAny(ctx, doc.KnowledgeBaseID)
	if err != nil {
		return nil, err
	}

	var savedOpts ChunkOptions
	if len(doc.ChunkConfig) > 0 {
		_ = json.Unmarshal(doc.ChunkConfig, &savedOpts)
	}
	effective := resolveChunkOpts(base, &savedOpts)
	if override != nil {
		effective = resolveChunkOpts(base, override)
	}

	var text string
	var pairs []QAPair
	var tabularPreview *ChunkPreview
	switch doc.SourceType {
	case "url":
		title, md, err := FetchWebPage(ctx, doc.SourceURL)
		if err != nil {
			return nil, state.failDocument(ctx, doc, err)
		}
		text = md
		if title != "" {
			doc.Title = title
		}
	case "file":
		if doc.StoragePath != "" {
			disk, err := state.Kit.Storage().Of(storage.DiskPrivate)
			if err != nil {
				return nil, state.failDocument(ctx, doc, err)
			}
			data, err := disk.GetBytes(ctx, doc.StoragePath)
			if err != nil {
				return nil, state.failDocument(ctx, doc, err)
			}
			if IsTabularExtension(filepath.Ext(doc.Filename)) && effective.Strategy != "qa" {
				sheets, parseErr := ParseTabularFile(doc.Filename, data)
				if parseErr != nil {
					return nil, state.failDocument(ctx, doc, parseErr)
				}
				p := BuildTabularChunks(sheets, effective)
				tabularPreview = &p
			} else {
				parsed, err := state.Parsers.Parse(ctx, doc.Filename, data)
				if err != nil {
					return nil, state.failDocument(ctx, doc, err)
				}
				text = parsed
			}
		}
	case "qa":
		chunks, _ := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).OrderBy("Seq").Get(ctx)
		for _, ch := range chunks {
			pairs = append(pairs, QAPair{Question: ch.Content, Answer: ch.Answer})
		}
	default:
		chunks, _ := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).OrderBy("Seq").Get(ctx)
		parts := make([]string, 0, len(chunks))
		for _, ch := range chunks {
			parts = append(parts, ch.Content)
		}
		text = strings.Join(parts, "\n\n")
	}

	var preview ChunkPreview
	if tabularPreview != nil {
		preview = *tabularPreview
	} else {
		preview = BuildChunks(text, pairs, effective)
	}
	cfgJSON, _ := json.Marshal(effective)
	doc.ChunkConfig = oro.JSONRaw(cfgJSON)
	return state.commitDocumentChunks(ctx, base, doc, preview, oro.Map{
		"Title":       doc.Title,
		"ChunkConfig": doc.ChunkConfig,
	}, true)
}

// RemoveDocument removes SQL chunks and document row first, then Bleve entries and private original.
func (state *Service) RemoveDocument(ctx context.Context, document *model.Document) error {
	if err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		if _, err := tx.Use[model.Chunk]().Where("DocumentID", document.ID).Delete(ctx); err != nil {
			return err
		}
		_, err := tx.Use[model.Document]().Where("ID", document.ID).Delete(ctx)
		return err
	}); err != nil {
		return err
	}
	if state.Index != nil {
		_ = state.Index.DeleteByField("doc_id", strconv.FormatUint(document.ID, 10))
	}
	state.deletePrivateFile(ctx, document.StoragePath)
	return nil
}

// CreateChunk appends a new manual chunk or QA pair to an existing document and indexes it.
func (state *Service) CreateChunk(ctx context.Context, docID uint64, headingPath, content, answer string) (*model.Chunk, error) {
	doc, err := state.Kit.DB().Use[model.Document]().Where("ID", docID).First(ctx)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrDocumentNotFound
	}
	content = strings.TrimSpace(content)
	answer = strings.TrimSpace(answer)
	if content == "" {
		return nil, &WriteError{Cause: errors.New("chunk content is required")}
	}
	last, _ := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", docID).OrderByDesc("Seq").First(ctx)
	nextSeq := 1
	if last != nil {
		nextSeq = last.Seq + 1
	}
	cc := utf8.RuneCountInString(content) + utf8.RuneCountInString(answer)
	created, err := state.Kit.DB().Use[model.Chunk]().Create(ctx, &model.Chunk{
		KnowledgeBaseID: doc.KnowledgeBaseID,
		DocumentID:      doc.ID,
		Seq:             nextSeq,
		HeadingPath:     strings.TrimSpace(headingPath),
		Content:         content,
		Answer:          answer,
		CharCount:       cc,
		Enabled:         true,
	})
	if err != nil {
		return nil, err
	}
	_ = state.refreshDocumentStats(ctx, doc.ID)
	if state.Index != nil && doc.Enabled && doc.Status == "ready" {
		if base, err := state.KnowledgeBaseAny(ctx, doc.KnowledgeBaseID); err == nil && base.Enabled {
			t := doc.Title
			if t == "" {
				t = doc.Filename
			}
			_ = state.Index.IndexChunks([]*model.Chunk{created}, base.Scope, base.ScopeID, t, doc.SourceType)
		}
	}
	return created, nil
}

// UpdateChunk edits a chunk's fields and updates Bleve immediately.
func (state *Service) UpdateChunk(ctx context.Context, chunkID uint64, headingPath, content, answer *string, enabled *bool) (*model.Chunk, error) {
	ch, err := state.Kit.DB().Use[model.Chunk]().Where("ID", chunkID).First(ctx)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		return nil, ErrChunkNotFound
	}
	if headingPath != nil {
		ch.HeadingPath = strings.TrimSpace(*headingPath)
	}
	if content != nil {
		c := strings.TrimSpace(*content)
		if c == "" {
			return nil, &WriteError{Cause: errors.New("chunk content is required")}
		}
		ch.Content = c
	}
	if answer != nil {
		ch.Answer = strings.TrimSpace(*answer)
	}
	if enabled != nil {
		ch.Enabled = *enabled
	}
	ch.CharCount = utf8.RuneCountInString(ch.Content) + utf8.RuneCountInString(ch.Answer)
	if _, err := state.Kit.DB().Use[model.Chunk]().Where("ID", ch.ID).Update(ctx, oro.Map{
		"HeadingPath": ch.HeadingPath,
		"Content":     ch.Content,
		"Answer":      ch.Answer,
		"CharCount":   ch.CharCount,
		"Enabled":     ch.Enabled,
	}); err != nil {
		return nil, err
	}
	_ = state.refreshDocumentStats(ctx, ch.DocumentID)
	if state.Index != nil {
		if !ch.Enabled {
			_ = state.Index.DeleteChunk(ch.ID)
		} else if doc, err := state.Kit.DB().Use[model.Document]().Where("ID", ch.DocumentID).First(ctx); err == nil && doc != nil && doc.Enabled && doc.Status == "ready" {
			if base, err := state.KnowledgeBaseAny(ctx, ch.KnowledgeBaseID); err == nil && base.Enabled {
				t := doc.Title
				if t == "" {
					t = doc.Filename
				}
				_ = state.Index.IndexChunks([]*model.Chunk{ch}, base.Scope, base.ScopeID, t, doc.SourceType)
			}
		}
	}
	return ch, nil
}

// DeleteChunk deletes a chunk from SQL and Bleve and updates document counters.
func (state *Service) DeleteChunk(ctx context.Context, chunkID uint64) error {
	ch, err := state.Kit.DB().Use[model.Chunk]().Where("ID", chunkID).First(ctx)
	if err != nil {
		return err
	}
	if ch == nil {
		return ErrChunkNotFound
	}
	if state.Index != nil {
		_ = state.Index.DeleteChunk(ch.ID)
	}
	if _, err := state.Kit.DB().Use[model.Chunk]().Where("ID", ch.ID).Delete(ctx); err != nil {
		return err
	}
	return state.refreshDocumentStats(ctx, ch.DocumentID)
}

func (state *Service) refreshDocumentStats(ctx context.Context, docID uint64) error {
	count, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", docID).Count(ctx)
	if err != nil {
		return err
	}
	totalChars := 0
	if count > 0 {
		sumDec, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", docID).Sum(ctx, "CharCount")
		if err != nil {
			return err
		}
		raw := strings.SplitN(string(sumDec), ".", 2)[0]
		if v, parseErr := strconv.Atoi(raw); parseErr == nil {
			totalChars = v
		}
	}
	_, err = state.Kit.DB().Use[model.Document]().Where("ID", docID).Update(ctx, oro.Map{
		"ChunkCount": int(count),
		"CharCount":  totalChars,
	})
	return err
}

func newDocumentID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}
