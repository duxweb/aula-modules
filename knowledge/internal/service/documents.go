package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

const (
	DuplicatePolicyAllow     = "allow"
	DuplicatePolicySkip      = "skip"
	DuplicatePolicyOverwrite = "overwrite"

	SyncIntervalNone   = ""
	SyncIntervalDaily  = "daily"
	SyncIntervalWeekly = "weekly"
)

// IngestOptions configures deduplication, tags, metadata, sync schedule, and chunk overrides.
type IngestOptions struct {
	Chunk           *ChunkOptions
	DuplicatePolicy string
	Tags            []string
	Metadata        map[string]string
	SyncInterval    string
}

// IngestResult wraps the resulting document and whether it was skipped as a duplicate.
type IngestResult struct {
	Document  *model.Document
	Duplicate bool
}

// UpdateDocumentInput describes editable metadata and state fields for a document.
type UpdateDocumentInput struct {
	Title        *string
	Enabled      *bool
	Tags         *[]string
	Metadata     *map[string]string
	SyncInterval *string
}

// NormalizeDuplicatePolicy normalizes duplicate_policy to "allow", "skip", or "overwrite".
func NormalizeDuplicatePolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case DuplicatePolicySkip:
		return DuplicatePolicySkip
	case DuplicatePolicyOverwrite:
		return DuplicatePolicyOverwrite
	default:
		return DuplicatePolicyAllow
	}
}

// NormalizeSyncInterval validates and normalizes sync_interval ("", "daily", "weekly").
func NormalizeSyncInterval(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "none", "off":
		return SyncIntervalNone, nil
	case SyncIntervalDaily:
		return SyncIntervalDaily, nil
	case SyncIntervalWeekly:
		return SyncIntervalWeekly, nil
	default:
		return "", &WriteError{Cause: fmt.Errorf("invalid sync_interval %q (expected empty, daily, or weekly)", raw)}
	}
}

// NormalizeTags trims, drops empties, and deduplicates tags preserving order.
func NormalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ParseDocumentTags decodes a document's JSON tags array.
func ParseDocumentTags(raw oro.JSONRaw) []string {
	if len(raw) == 0 {
		return nil
	}
	var tags []string
	if err := json.Unmarshal(raw, &tags); err != nil {
		return nil
	}
	return NormalizeTags(tags)
}

// EncodeTags encodes normalized tags as JSONRaw.
func EncodeTags(tags []string) oro.JSONRaw {
	clean := NormalizeTags(tags)
	if len(clean) == 0 {
		return oro.JSONRaw("[]")
	}
	b, _ := json.Marshal(clean)
	return oro.JSONRaw(b)
}

// EncodeMetadata encodes cleaned key-value metadata as JSONRaw.
func EncodeMetadata(meta map[string]string) oro.JSONRaw {
	if len(meta) == 0 {
		return oro.JSONRaw("{}")
	}
	clean := make(map[string]string, len(meta))
	for k, v := range meta {
		kk := strings.TrimSpace(k)
		if kk == "" {
			continue
		}
		clean[kk] = strings.TrimSpace(v)
	}
	b, _ := json.Marshal(clean)
	return oro.JSONRaw(b)
}

// SHA256Hex computes a lowercase 64-char SHA-256 hex digest.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SHA256QAPairs computes a deterministic SHA-256 hex digest for Q&A pairs.
func SHA256QAPairs(pairs []QAPair) string {
	h := sha256.New()
	for _, p := range pairs {
		h.Write([]byte(strings.TrimSpace(p.Question)))
		h.Write([]byte{0})
		h.Write([]byte(strings.TrimSpace(p.Answer)))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (state *Service) findDuplicateByHash(ctx context.Context, baseID uint64, hash string) (*model.Document, error) {
	if hash == "" {
		return nil, nil
	}
	return state.Kit.DB().Use[model.Document]().
		SelectHidden("StoragePath").
		Where("KnowledgeBaseID", baseID).
		Where("ContentHash", hash).
		OrderByDesc("ID").
		First(ctx)
}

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
	res, err := state.IngestDocumentWithOptions(ctx, base, source, extension, IngestOptions{Chunk: override})
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// IngestDocumentWithOptions ingests an uploaded file with deduplication policy, tags, and metadata.
func (state *Service) IngestDocumentWithOptions(ctx context.Context, base *model.KnowledgeBase, source DocumentSource, extension string, ingestOpts IngestOptions) (*IngestResult, error) {
	title := strings.TrimSpace(source.Title)
	if title == "" {
		title = strings.TrimSuffix(source.Filename, filepath.Ext(source.Filename))
		if title == "" {
			title = source.Filename
		}
	}
	var contentHash string
	if len(source.Data) > 0 {
		contentHash = SHA256Hex(source.Data)
	} else if source.Text != "" {
		contentHash = SHA256Hex([]byte(source.Text))
	}

	policy := NormalizeDuplicatePolicy(ingestOpts.DuplicatePolicy)
	var existing *model.Document
	if policy == DuplicatePolicySkip || policy == DuplicatePolicyOverwrite {
		var err error
		existing, err = state.findDuplicateByHash(ctx, base.ID, contentHash)
		if err != nil {
			return nil, err
		}
		if existing != nil && policy == DuplicatePolicySkip {
			return &IngestResult{Document: existing, Duplicate: true}, nil
		}
	}

	opts := resolveChunkOpts(base, ingestOpts.Chunk)
	cfgJSON, _ := json.Marshal(opts)

	var tagsJSON oro.JSONRaw
	if len(ingestOpts.Tags) > 0 {
		tagsJSON = EncodeTags(ingestOpts.Tags)
	}
	var metaJSON oro.JSONRaw
	if len(ingestOpts.Metadata) > 0 {
		metaJSON = EncodeMetadata(ingestOpts.Metadata)
	}

	if existing != nil && policy == DuplicatePolicyOverwrite {
		oldStoragePath := existing.StoragePath
		newStoragePath := oldStoragePath
		if len(source.Data) > 0 {
			candidatePath := fmt.Sprintf("knowledge/%d/%s%s", base.ID, existing.DocumentID, extension)
			if disk, err := state.Kit.Storage().Of(storage.DiskPrivate); err == nil && disk != nil {
				if err := disk.PutBytes(ctx, candidatePath, source.Data, storage.ContentType(source.ContentType)); err != nil {
					return nil, err
				}
				newStoragePath = candidatePath
			}
		}
		var preview ChunkPreview
		if len(source.Data) > 0 && IsTabularExtension(extension) && opts.Strategy != "qa" {
			sheets, parseErr := ParseTabularFile(source.Filename, source.Data)
			if parseErr != nil {
				return nil, &WriteError{Cause: parseErr}
			}
			preview = BuildTabularChunks(sheets, opts)
		} else {
			text := source.Text
			if text == "" && len(source.Data) > 0 {
				parsed, err := state.Parsers.Parse(ctx, source.Filename, source.Data)
				if err != nil {
					return nil, &WriteError{Cause: err}
				}
				text = parsed
			}
			preview = BuildChunks(text, nil, opts)
		}
		existing.Title = title
		existing.Filename = source.Filename
		existing.Size = int64(len(source.Data))
		existing.ContentHash = contentHash
		existing.ChunkConfig = oro.JSONRaw(cfgJSON)
		existing.StoragePath = newStoragePath
		extra := oro.Map{
			"Title":       existing.Title,
			"Filename":    existing.Filename,
			"Size":        existing.Size,
			"ContentHash": existing.ContentHash,
			"ChunkConfig": existing.ChunkConfig,
			"StoragePath": existing.StoragePath,
		}
		if len(tagsJSON) > 0 {
			existing.Tags = tagsJSON
			extra["Tags"] = tagsJSON
		}
		if len(metaJSON) > 0 {
			existing.Metadata = metaJSON
			extra["Metadata"] = metaJSON
		}
		if extID := strings.TrimSpace(source.ExternalID); extID != "" {
			existing.ExternalID = extID
			extra["ExternalID"] = extID
		}
		doc, err := state.commitDocumentChunks(ctx, base, existing, preview, extra, true)
		if err != nil {
			return nil, err
		}
		if oldStoragePath != "" && oldStoragePath != newStoragePath {
			state.deletePrivateFile(ctx, oldStoragePath)
		}
		return &IngestResult{Document: doc, Duplicate: false}, nil
	}

	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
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

	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		ExternalID:      strings.TrimSpace(source.ExternalID),
		Title:           title,
		Filename:        source.Filename,
		SourceType:      "file",
		StoragePath:     storagePath,
		Size:            int64(len(source.Data)),
		ContentHash:     contentHash,
		Tags:            tagsJSON,
		Metadata:        metaJSON,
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
		doc, err := state.finalizePreview(ctx, base, record, preview)
		if err != nil {
			return nil, err
		}
		return &IngestResult{Document: doc}, nil
	}

	text := source.Text
	if text == "" && len(source.Data) > 0 {
		parsed, err := state.Parsers.Parse(ctx, source.Filename, source.Data)
		if err != nil {
			return nil, state.failDocument(ctx, record, err)
		}
		text = parsed
	}
	doc, err := state.finalizeIngest(ctx, base, record, text, nil, opts)
	if err != nil {
		return nil, err
	}
	return &IngestResult{Document: doc}, nil
}

// IngestText ingests manual Markdown / plain text directly into SQL chunks and Bleve.
func (state *Service) IngestText(ctx context.Context, base *model.KnowledgeBase, title, content, externalID string, override *ChunkOptions) (*model.Document, error) {
	res, err := state.IngestTextWithOptions(ctx, base, title, content, externalID, IngestOptions{Chunk: override})
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// IngestTextWithOptions ingests manual text with deduplication policy, tags, and metadata.
func (state *Service) IngestTextWithOptions(ctx context.Context, base *model.KnowledgeBase, title, content, externalID string, ingestOpts IngestOptions) (*IngestResult, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, &WriteError{Cause: errors.New("title is required")}
	}
	if strings.TrimSpace(content) == "" {
		return nil, &WriteError{Cause: errors.New("content is required")}
	}
	contentHash := SHA256Hex([]byte(content))
	policy := NormalizeDuplicatePolicy(ingestOpts.DuplicatePolicy)
	var existing *model.Document
	if policy == DuplicatePolicySkip || policy == DuplicatePolicyOverwrite {
		var err error
		existing, err = state.findDuplicateByHash(ctx, base.ID, contentHash)
		if err != nil {
			return nil, err
		}
		if existing != nil && policy == DuplicatePolicySkip {
			return &IngestResult{Document: existing, Duplicate: true}, nil
		}
	}

	opts := resolveChunkOpts(base, ingestOpts.Chunk)
	cfgJSON, _ := json.Marshal(opts)
	filename := title + ".md"
	var tagsJSON oro.JSONRaw
	if len(ingestOpts.Tags) > 0 {
		tagsJSON = EncodeTags(ingestOpts.Tags)
	}
	var metaJSON oro.JSONRaw
	if len(ingestOpts.Metadata) > 0 {
		metaJSON = EncodeMetadata(ingestOpts.Metadata)
	}

	if existing != nil && policy == DuplicatePolicyOverwrite {
		existing.Title = title
		existing.Filename = filename
		existing.Size = int64(len(content))
		existing.ContentHash = contentHash
		existing.ChunkConfig = oro.JSONRaw(cfgJSON)
		extra := oro.Map{
			"Title":       existing.Title,
			"Filename":    existing.Filename,
			"Size":        existing.Size,
			"ContentHash": existing.ContentHash,
			"ChunkConfig": existing.ChunkConfig,
		}
		if len(tagsJSON) > 0 {
			existing.Tags = tagsJSON
			extra["Tags"] = tagsJSON
		}
		if len(metaJSON) > 0 {
			existing.Metadata = metaJSON
			extra["Metadata"] = metaJSON
		}
		if extID := strings.TrimSpace(externalID); extID != "" {
			existing.ExternalID = extID
			extra["ExternalID"] = extID
		}
		preview := BuildChunks(content, nil, opts)
		doc, err := state.commitDocumentChunks(ctx, base, existing, preview, extra, true)
		if err != nil {
			return nil, err
		}
		return &IngestResult{Document: doc}, nil
	}

	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
	}
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		ExternalID:      strings.TrimSpace(externalID),
		Title:           title,
		Filename:        filename,
		SourceType:      "text",
		Size:            int64(len(content)),
		ContentHash:     contentHash,
		Tags:            tagsJSON,
		Metadata:        metaJSON,
		ChunkConfig:     oro.JSONRaw(cfgJSON),
		Enabled:         true,
		Status:          "processing",
	})
	if err != nil {
		return nil, err
	}
	doc, err := state.finalizeIngest(ctx, base, record, content, nil, opts)
	if err != nil {
		return nil, err
	}
	return &IngestResult{Document: doc}, nil
}

// IngestURL fetches a public web page safely, extracts Markdown, and indexes it.
func (state *Service) IngestURL(ctx context.Context, base *model.KnowledgeBase, rawURL string, override *ChunkOptions) (*model.Document, error) {
	res, err := state.IngestURLWithOptions(ctx, base, rawURL, IngestOptions{Chunk: override})
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// IngestURLWithOptions fetches a web page with deduplication, tags, metadata, and sync schedule.
func (state *Service) IngestURLWithOptions(ctx context.Context, base *model.KnowledgeBase, rawURL string, ingestOpts IngestOptions) (*IngestResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	if state.FetchWebPageFunc == nil {
		if _, err := ValidateFetchURL(rawURL); err != nil {
			return nil, &WriteError{Cause: err}
		}
	} else if rawURL == "" {
		return nil, &WriteError{Cause: errors.New("url is required")}
	}
	syncInterval, err := NormalizeSyncInterval(ingestOpts.SyncInterval)
	if err != nil {
		return nil, err
	}

	opts := resolveChunkOpts(base, ingestOpts.Chunk)
	cfgJSON, _ := json.Marshal(opts)
	var tagsJSON oro.JSONRaw
	if len(ingestOpts.Tags) > 0 {
		tagsJSON = EncodeTags(ingestOpts.Tags)
	}
	var metaJSON oro.JSONRaw
	if len(ingestOpts.Metadata) > 0 {
		metaJSON = EncodeMetadata(ingestOpts.Metadata)
	}

	title, md, fetchErr := state.fetchWebPage(ctx, rawURL)
	if fetchErr != nil {
		return nil, &WriteError{Cause: fetchErr}
	}
	if strings.TrimSpace(title) == "" {
		title = rawURL
	}
	contentHash := SHA256Hex([]byte(md))
	now := time.Now().UTC()

	policy := NormalizeDuplicatePolicy(ingestOpts.DuplicatePolicy)
	if policy == DuplicatePolicySkip || policy == DuplicatePolicyOverwrite {
		existing, err := state.findDuplicateByHash(ctx, base.ID, contentHash)
		if err != nil {
			return nil, err
		}
		if existing != nil && policy == DuplicatePolicySkip {
			return &IngestResult{Document: existing, Duplicate: true}, nil
		}
		if existing != nil && policy == DuplicatePolicyOverwrite {
			existing.Title = title
			existing.SourceURL = rawURL
			existing.Size = int64(len(md))
			existing.ContentHash = contentHash
			existing.ChunkConfig = oro.JSONRaw(cfgJSON)
			existing.LastSyncedAt = &now
			extra := oro.Map{
				"Title":        existing.Title,
				"SourceURL":    existing.SourceURL,
				"Size":         existing.Size,
				"ContentHash":  existing.ContentHash,
				"ChunkConfig":  existing.ChunkConfig,
				"LastSyncedAt": existing.LastSyncedAt,
			}
			if syncInterval != "" {
				existing.SyncInterval = syncInterval
				extra["SyncInterval"] = syncInterval
			}
			if len(tagsJSON) > 0 {
				existing.Tags = tagsJSON
				extra["Tags"] = tagsJSON
			}
			if len(metaJSON) > 0 {
				existing.Metadata = metaJSON
				extra["Metadata"] = metaJSON
			}
			preview := BuildChunks(md, nil, opts)
			doc, err := state.commitDocumentChunks(ctx, base, existing, preview, extra, true)
			if err != nil {
				return nil, err
			}
			return &IngestResult{Document: doc}, nil
		}
	}

	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
	}
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		Title:           title,
		Filename:        rawURL,
		SourceType:      "url",
		SourceURL:       rawURL,
		Size:            int64(len(md)),
		ContentHash:     contentHash,
		Tags:            tagsJSON,
		Metadata:        metaJSON,
		SyncInterval:    syncInterval,
		LastSyncedAt:    &now,
		ChunkConfig:     oro.JSONRaw(cfgJSON),
		Enabled:         true,
		Status:          "processing",
	})
	if err != nil {
		return nil, err
	}
	doc, err := state.finalizeIngest(ctx, base, record, md, nil, opts)
	if err != nil {
		return nil, err
	}
	return &IngestResult{Document: doc}, nil
}

// IngestQA ingests structured Q&A pairs as discrete searchable chunks.
func (state *Service) IngestQA(ctx context.Context, base *model.KnowledgeBase, title string, pairs []QAPair) (*model.Document, error) {
	res, err := state.IngestQAWithOptions(ctx, base, title, pairs, IngestOptions{})
	if err != nil {
		return nil, err
	}
	return res.Document, nil
}

// IngestQAWithOptions ingests Q&A pairs with deduplication policy, tags, and metadata.
func (state *Service) IngestQAWithOptions(ctx context.Context, base *model.KnowledgeBase, title string, pairs []QAPair, ingestOpts IngestOptions) (*IngestResult, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, &WriteError{Cause: errors.New("title is required")}
	}
	if len(pairs) == 0 {
		return nil, &WriteError{Cause: errors.New("at least one Q&A pair is required")}
	}
	contentHash := SHA256QAPairs(pairs)
	policy := NormalizeDuplicatePolicy(ingestOpts.DuplicatePolicy)
	var existing *model.Document
	if policy == DuplicatePolicySkip || policy == DuplicatePolicyOverwrite {
		var err error
		existing, err = state.findDuplicateByHash(ctx, base.ID, contentHash)
		if err != nil {
			return nil, err
		}
		if existing != nil && policy == DuplicatePolicySkip {
			return &IngestResult{Document: existing, Duplicate: true}, nil
		}
	}

	opts := ChunkOptions{Strategy: "qa"}
	cfgJSON, _ := json.Marshal(opts)
	var tagsJSON oro.JSONRaw
	if len(ingestOpts.Tags) > 0 {
		tagsJSON = EncodeTags(ingestOpts.Tags)
	}
	var metaJSON oro.JSONRaw
	if len(ingestOpts.Metadata) > 0 {
		metaJSON = EncodeMetadata(ingestOpts.Metadata)
	}

	if existing != nil && policy == DuplicatePolicyOverwrite {
		existing.Title = title
		existing.Filename = title + ".qa"
		existing.ContentHash = contentHash
		existing.ChunkConfig = oro.JSONRaw(cfgJSON)
		extra := oro.Map{
			"Title":       existing.Title,
			"Filename":    existing.Filename,
			"ContentHash": existing.ContentHash,
			"ChunkConfig": existing.ChunkConfig,
		}
		if len(tagsJSON) > 0 {
			existing.Tags = tagsJSON
			extra["Tags"] = tagsJSON
		}
		if len(metaJSON) > 0 {
			existing.Metadata = metaJSON
			extra["Metadata"] = metaJSON
		}
		preview := BuildChunks("", pairs, opts)
		doc, err := state.commitDocumentChunks(ctx, base, existing, preview, extra, true)
		if err != nil {
			return nil, err
		}
		return &IngestResult{Document: doc}, nil
	}

	documentID, err := newDocumentID()
	if err != nil {
		return nil, err
	}
	record, err := state.Kit.DB().Use[model.Document]().Create(ctx, &model.Document{
		KnowledgeBaseID: base.ID,
		DocumentID:      documentID,
		Title:           title,
		Filename:        title + ".qa",
		SourceType:      "qa",
		ContentHash:     contentHash,
		Tags:            tagsJSON,
		Metadata:        metaJSON,
		ChunkConfig:     oro.JSONRaw(cfgJSON),
		Enabled:         true,
		Status:          "processing",
	})
	if err != nil {
		return nil, err
	}
	doc, err := state.finalizeIngest(ctx, base, record, "", pairs, opts)
	if err != nil {
		return nil, err
	}
	return &IngestResult{Document: doc}, nil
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
		if err := state.withBaseLock(ctx, base.ID, func(_ context.Context) error {
			if replaceExisting {
				if err := state.Index.DeleteByField("doc_id", strconv.FormatUint(record.ID, 10)); err != nil {
					slog.Error("knowledge: failed to clear Bleve chunks before reindex", "doc_id", record.ID, "error", err)
					return fmt.Errorf("clear search index: %w", err)
				}
			}
			if base.Enabled && record.Enabled {
				title := record.Title
				if title == "" {
					title = record.Filename
				}
				if err := state.Index.IndexChunks(createdChunks, base.Scope, base.ScopeID, title, record.SourceType, ParseDocumentTags(record.Tags)...); err != nil {
					slog.Error("knowledge: failed to index chunks into Bleve", "doc_id", record.ID, "error", err)
					return err
				}
			}
			return nil
		}); err != nil {
			return nil, state.failDocument(ctx, record, err)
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
	return state.UpdateDocumentFields(ctx, id, UpdateDocumentInput{Title: title, Enabled: enabled})
}

// UpdateDocumentFields updates document metadata (title, enabled, tags, metadata, sync_interval) and syncs Bleve.
func (state *Service) UpdateDocumentFields(ctx context.Context, id uint64, input UpdateDocumentInput) (*model.Document, error) {
	doc, err := state.Kit.DB().Use[model.Document]().Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrDocumentNotFound
	}
	updates := oro.Map{}
	reindexNeeded := false
	if input.Title != nil {
		t := strings.TrimSpace(*input.Title)
		if t == "" {
			return nil, &WriteError{Cause: errors.New("title is required")}
		}
		doc.Title = t
		updates["Title"] = t
		reindexNeeded = true
	}
	if input.Enabled != nil {
		doc.Enabled = *input.Enabled
		updates["Enabled"] = *input.Enabled
		reindexNeeded = true
	}
	if input.Tags != nil {
		encoded := EncodeTags(*input.Tags)
		doc.Tags = encoded
		updates["Tags"] = encoded
		reindexNeeded = true
	}
	if input.Metadata != nil {
		encoded := EncodeMetadata(*input.Metadata)
		doc.Metadata = encoded
		updates["Metadata"] = encoded
	}
	if input.SyncInterval != nil {
		norm, err := NormalizeSyncInterval(*input.SyncInterval)
		if err != nil {
			return nil, err
		}
		doc.SyncInterval = norm
		updates["SyncInterval"] = norm
	}
	if len(updates) == 0 {
		return doc, nil
	}
	if _, err := state.Kit.DB().Use[model.Document]().Where("ID", id).Update(ctx, updates); err != nil {
		return nil, err
	}
	if reindexNeeded && state.Index != nil {
		if err := state.withBaseLock(ctx, doc.KnowledgeBaseID, func(callCtx context.Context) error {
			if !doc.Enabled || doc.Status != "ready" {
				if err := state.Index.DeleteByField("doc_id", strconv.FormatUint(doc.ID, 10)); err != nil {
					slog.Error("knowledge: failed to delete document chunks from Bleve", "doc_id", doc.ID, "error", err)
					return fmt.Errorf("sync search index: %w", err)
				}
				return nil
			}
			base, err := state.KnowledgeBaseAny(callCtx, doc.KnowledgeBaseID)
			if err != nil {
				slog.Error("knowledge: failed to load knowledge base for Bleve sync", "doc_id", doc.ID, "base_id", doc.KnowledgeBaseID, "error", err)
				return fmt.Errorf("sync search index: %w", err)
			}
			if base != nil && base.Enabled {
				chunks, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).Where("Enabled", true).OrderBy("Seq").Get(callCtx)
				if err != nil {
					slog.Error("knowledge: failed to load chunks for Bleve sync", "doc_id", doc.ID, "error", err)
					return fmt.Errorf("sync search index: %w", err)
				}
				t := doc.Title
				if t == "" {
					t = doc.Filename
				}
				if err := state.Index.IndexChunks(chunks, base.Scope, base.ScopeID, t, doc.SourceType, ParseDocumentTags(doc.Tags)...); err != nil {
					slog.Error("knowledge: failed to reindex document chunks in Bleve", "doc_id", doc.ID, "error", err)
					return fmt.Errorf("sync search index: %w", err)
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

// ReconcileDocumentIndex deterministically reconciles a single document's Bleve
// index entries against SQL truth. Existing entries for docID are always cleared
// first. When the document is enabled in an enabled knowledge base and has
// enabled SQL chunks, those chunks are re-indexed into Bleve; if the document
// had previously failed after SQL chunks were persisted (Status == "failed"),
// its status is restored to "ready" with Error cleared.
func (state *Service) ReconcileDocumentIndex(ctx context.Context, docID uint64) (int, error) {
	if state == nil || state.Kit == nil {
		return 0, errors.New("knowledge: service is unavailable")
	}
	doc, err := state.Kit.DB().Use[model.Document]().Where("ID", docID).First(ctx)
	if err != nil {
		return 0, err
	}
	if doc == nil {
		if state.Index != nil {
			_ = state.Index.DeleteByField("doc_id", strconv.FormatUint(docID, 10))
		}
		return 0, ErrDocumentNotFound
	}
	if state.Index == nil {
		return 0, nil
	}
	reindexed := 0
	err = state.withBaseLock(ctx, doc.KnowledgeBaseID, func(callCtx context.Context) error {
		if err := state.Index.DeleteByField("doc_id", strconv.FormatUint(doc.ID, 10)); err != nil {
			return fmt.Errorf("clear search index for doc %d: %w", doc.ID, err)
		}
		base, err := state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", doc.KnowledgeBaseID).First(callCtx)
		if err != nil {
			return err
		}
		if base == nil || !base.Enabled || !doc.Enabled {
			return nil
		}
		if doc.Status != "ready" && doc.Status != "failed" {
			return nil
		}
		chunks, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).Where("Enabled", true).OrderBy("Seq").Get(callCtx)
		if err != nil {
			return err
		}
		if doc.Status == "failed" && len(chunks) == 0 {
			return nil
		}
		title := doc.Title
		if title == "" {
			title = doc.Filename
		}
		if err := state.Index.IndexChunks(chunks, base.Scope, base.ScopeID, title, doc.SourceType, ParseDocumentTags(doc.Tags)...); err != nil {
			return fmt.Errorf("reindex doc %d: %w", doc.ID, err)
		}
		reindexed = len(chunks)
		if doc.Status == "failed" {
			if _, err := state.Kit.DB().Use[model.Document]().Where("ID", doc.ID).Update(callCtx, oro.Map{
				"Status": "ready",
				"Error":  "",
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return reindexed, err
}

// BatchDocuments executes enable, disable, delete, or move on a batch of documents with SQL + Bleve consistency.
func (state *Service) BatchDocuments(ctx context.Context, action string, ids []uint64, targetBaseID uint64) (int, error) {
	action = strings.ToLower(strings.TrimSpace(action))
	switch action {
	case "enable", "disable", "delete", "move":
	default:
		return 0, &WriteError{Cause: fmt.Errorf("unsupported batch action %q", action)}
	}
	uniqueIDs := make([]uint64, 0, len(ids))
	seen := make(map[uint64]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(uniqueIDs) == 0 {
		return 0, &WriteError{Cause: errors.New("at least one document id is required")}
	}

	var targetBase *model.KnowledgeBase
	if action == "move" {
		if targetBaseID == 0 {
			return 0, &WriteError{Cause: errors.New("target_base_id is required for move")}
		}
		var err error
		targetBase, err = state.KnowledgeBaseAny(ctx, targetBaseID)
		if err != nil {
			return 0, err
		}
	}

	affected := 0
	for _, id := range uniqueIDs {
		doc, err := state.Kit.DB().Use[model.Document]().SelectHidden("StoragePath").Where("ID", id).First(ctx)
		if err != nil {
			return affected, err
		}
		if doc == nil {
			continue
		}
		switch action {
		case "enable":
			flag := true
			if _, err := state.UpdateDocumentFields(ctx, doc.ID, UpdateDocumentInput{Enabled: &flag}); err != nil {
				return affected, err
			}
			affected++
		case "disable":
			flag := false
			if _, err := state.UpdateDocumentFields(ctx, doc.ID, UpdateDocumentInput{Enabled: &flag}); err != nil {
				return affected, err
			}
			affected++
		case "delete":
			if err := state.RemoveDocument(ctx, doc); err != nil {
				return affected, err
			}
			affected++
		case "move":
			if doc.KnowledgeBaseID == targetBase.ID {
				affected++
				continue
			}
			if err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
				if _, err := tx.Use[model.Document]().Where("ID", doc.ID).Update(ctx, oro.Map{
					"KnowledgeBaseID": targetBase.ID,
				}); err != nil {
					return err
				}
				_, err := tx.Use[model.Chunk]().Where("DocumentID", doc.ID).Update(ctx, oro.Map{
					"KnowledgeBaseID": targetBase.ID,
				})
				return err
			}); err != nil {
				return affected, err
			}
			if state.Index != nil {
				firstBase, secondBase := doc.KnowledgeBaseID, targetBase.ID
				if firstBase > secondBase {
					firstBase, secondBase = secondBase, firstBase
				}
				_ = state.withBaseLock(ctx, firstBase, func(callCtx context.Context) error {
					return state.withBaseLock(callCtx, secondBase, func(innerCtx context.Context) error {
						_ = state.Index.DeleteByField("doc_id", strconv.FormatUint(doc.ID, 10))
						if targetBase.Enabled && doc.Enabled && doc.Status == "ready" {
							chunks, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).Where("Enabled", true).OrderBy("Seq").Get(innerCtx)
							if err == nil {
								t := doc.Title
								if t == "" {
									t = doc.Filename
								}
								_ = state.Index.IndexChunks(chunks, targetBase.Scope, targetBase.ScopeID, t, doc.SourceType, ParseDocumentTags(doc.Tags)...)
							}
						}
						return nil
					})
				})
			}
			affected++
		}
	}
	return affected, nil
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
		title, md, err := state.fetchWebPage(ctx, doc.SourceURL)
		if err != nil {
			return nil, state.failDocument(ctx, doc, err)
		}
		text = md
		doc.ContentHash = SHA256Hex([]byte(md))
		doc.Size = int64(len(md))
		now := time.Now().UTC()
		doc.LastSyncedAt = &now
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
		chunks, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).OrderBy("Seq").Get(ctx)
		if err != nil {
			return nil, fmt.Errorf("load existing chunks: %w", err)
		}
		for _, ch := range chunks {
			pairs = append(pairs, QAPair{Question: ch.Content, Answer: ch.Answer})
		}
	default:
		chunks, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", doc.ID).OrderBy("Seq").Get(ctx)
		if err != nil {
			return nil, fmt.Errorf("load existing chunks: %w", err)
		}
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
	extra := oro.Map{
		"Title":       doc.Title,
		"ChunkConfig": doc.ChunkConfig,
	}
	if doc.ContentHash != "" {
		extra["ContentHash"] = doc.ContentHash
	}
	if doc.LastSyncedAt != nil {
		extra["LastSyncedAt"] = doc.LastSyncedAt
	}
	return state.commitDocumentChunks(ctx, base, doc, preview, extra, true)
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
		_ = state.withBaseLock(ctx, document.KnowledgeBaseID, func(_ context.Context) error {
			_ = state.Index.DeleteByField("doc_id", strconv.FormatUint(document.ID, 10))
			return nil
		})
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
		_ = state.withBaseLock(ctx, doc.KnowledgeBaseID, func(callCtx context.Context) error {
			if base, err := state.KnowledgeBaseAny(callCtx, doc.KnowledgeBaseID); err == nil && base.Enabled {
				t := doc.Title
				if t == "" {
					t = doc.Filename
				}
				_ = state.Index.IndexChunks([]*model.Chunk{created}, base.Scope, base.ScopeID, t, doc.SourceType, ParseDocumentTags(doc.Tags)...)
			}
			return nil
		})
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
	ch.IndexPending, err = newDocumentID()
	if err != nil {
		return nil, err
	}
	err = state.withBaseLock(ctx, ch.KnowledgeBaseID, func(ctx context.Context) error {
		n, err := state.Kit.DB().Use[model.Chunk]().Where("ID", ch.ID).Update(ctx, oro.Map{
			"HeadingPath": ch.HeadingPath, "Content": ch.Content, "Answer": ch.Answer, "CharCount": ch.CharCount, "Enabled": ch.Enabled, "IndexPending": ch.IndexPending,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrChunkNotFound
		}
		if err = state.refreshDocumentStats(ctx, ch.DocumentID); err != nil {
			return err
		}
		if state.Index == nil {
			return nil
		}
		doc, err := state.Kit.DB().Use[model.Document]().UsePrimary().Where("ID", ch.DocumentID).First(ctx)
		if err != nil {
			return err
		}
		base, err := state.Kit.DB().Use[model.KnowledgeBase]().UsePrimary().Where("ID", ch.KnowledgeBaseID).First(ctx)
		if err != nil {
			return err
		}
		if !ch.Enabled || doc == nil || !doc.Enabled || doc.Status != "ready" || base == nil || !base.Enabled {
			err = state.Index.DeleteChunk(ch.ID)
		} else {
			title := doc.Title
			if title == "" {
				title = doc.Filename
			}
			err = state.Index.IndexChunks([]*model.Chunk{ch}, base.Scope, base.ScopeID, title, doc.SourceType, ParseDocumentTags(doc.Tags)...)
		}
		if err != nil {
			return fmt.Errorf("chunk saved, index update pending: %w", err)
		}
		return state.acknowledgeIndex(ctx, ch)
	})
	if err != nil {
		return nil, err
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
		_ = state.withBaseLock(ctx, ch.KnowledgeBaseID, func(_ context.Context) error {
			_ = state.Index.DeleteChunk(ch.ID)
			return nil
		})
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
