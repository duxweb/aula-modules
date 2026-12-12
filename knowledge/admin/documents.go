package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/route"
)

func registerDocuments(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	admin := state.Kit.Admin().Group

	admin.Get("/knowledge/documents", state.listDocuments).Name("knowledge.document.list").Summary("List knowledge documents")
	admin.Get("/knowledge/documents/{id}", state.getDocument).Name("knowledge.document.show").Summary("Get a knowledge document")
	admin.Post("/knowledge/documents", state.uploadDocument).Name("knowledge.document.upload").Meta("labelKey", "knowledge.action.upload").Summary("Upload knowledge document files")
	admin.Post("/knowledge/documents/text", state.importText).Name("knowledge.document.importText").Meta("labelKey", "knowledge.action.upload").Summary("Import manual text/Markdown document")
	admin.Post("/knowledge/documents/url", state.importURLs).Name("knowledge.document.importURL").Meta("labelKey", "knowledge.action.upload").Summary("Import web pages by URL")
	admin.Post("/knowledge/documents/qa", state.importQA).Name("knowledge.document.importQA").Meta("labelKey", "knowledge.action.upload").Summary("Import Q&A pairs")
	admin.Get("/knowledge/documents/qa/template", state.downloadQATemplate).Name("knowledge.document.qaTemplate").Summary("Download Q&A Excel template").SkipPermission()
	admin.Post("/knowledge/documents/qa/upload", state.uploadQAFile).Name("knowledge.document.importQAFile").Meta("labelKey", "knowledge.action.upload").Summary("Import Q&A pairs from XLSX or CSV file")
	admin.Post("/knowledge/preview-chunks", state.previewChunks).Name("knowledge.document.preview").Summary("Preview chunk splitting and PageIndex TOC").SkipPermission()
	admin.Put("/knowledge/documents/{id}", state.updateDocument).Name("knowledge.document.edit").Summary("Update document title, tags, metadata, sync interval, or enabled state")
	admin.Patch("/knowledge/documents/{id}", state.updateDocument).Name("knowledge.document.patch").Meta("labelKey", "knowledge.edit").Summary("Partially update document metadata, tags, sync interval, or enabled state")
	admin.Post("/knowledge/documents/batch", state.batchDocuments).Name("knowledge.document.batch").Meta("labelKey", "knowledge.action.batch").Summary("Batch enable, disable, move, or delete knowledge documents")
	admin.Post("/knowledge/documents/{id}/rechunk", state.rechunkDocument).Name("knowledge.document.rechunk").Meta("labelKey", "knowledge.action.rechunk").Summary("Re-chunk and re-index a document")
	admin.Delete("/knowledge/documents/{id}", state.deleteDocument).Name("knowledge.document.delete").Summary("Delete a knowledge document")

	admin.Get("/knowledge/documents/{id}/chunks", state.listChunks).Name("knowledge.chunk.list").Summary("List document chunks")
	admin.Post("/knowledge/documents/{id}/chunks", state.createChunk).Name("knowledge.chunk.create").Summary("Create a manual chunk")
	admin.Put("/knowledge/chunks/{id}", state.updateChunk).Name("knowledge.chunk.edit").Summary("Update a chunk")
	admin.Delete("/knowledge/chunks/{id}", state.deleteChunk).Name("knowledge.chunk.delete").Summary("Delete a chunk")
	admin.Get("/knowledge/documents/{id}/read", state.readDocument).Name("knowledge.document.read").Meta("labelKey", "knowledge.action.read").Summary("Read surrounding chunks of a document")

	if err := kit.Permissions().Resource("knowledge.document", "Documents", "knowledge.documents"); err != nil {
		return err
	}
	if err := kit.Permissions().Resource("knowledge.chunk", "Chunks", "knowledge.docChunks"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "knowledge.document.list",
		Path:     "/knowledge/documents",
		Module:   "pages/documents.js",
		Title:    "Documents",
		TitleKey: "knowledge.documents",
		Icon:     "file-02",
	}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("knowledge.document.list").Icon("file-02").Parent("knowledge.content").Sort(20))
}

func (state *controller) writeServiceError(ctx *route.Context, err error) error {
	if errors.Is(err, service.ErrBaseNotFound) || errors.Is(err, service.ErrDocumentNotFound) || errors.Is(err, service.ErrChunkNotFound) {
		return ctx.Error(http.StatusNotFound, err)
	}
	var writeErr *service.WriteError
	if errors.As(err, &writeErr) {
		return ctx.Error(writeErr.ErrorStatus(), state.Kit.Translator(ctx)("knowledge.error.invalidRequest", "Invalid request"))
	}
	return err
}

func (state *controller) listDocuments(ctx *route.Context) error {
	base := ctx.Query[uint64]("knowledge_base_id")
	status := strings.TrimSpace(ctx.Query[string]("status"))
	sourceType := strings.TrimSpace(ctx.Query[string]("source_type"))
	keyword := strings.TrimSpace(ctx.Query[string]("keyword"))

	filtered := func() *oro.ModelQuery[model.Document] {
		query := state.Kit.DB().Use[model.Document]()
		if base != 0 {
			query = query.Where("KnowledgeBaseID", base)
		}
		if status != "" {
			query = query.Where("Status", status)
		}
		if sourceType != "" {
			query = query.Where("SourceType", sourceType)
		}
		if keyword != "" {
			like := "%" + keyword + "%"
			query = query.Where(oro.Or(
				oro.Field("Title").Like(like),
				oro.Field("Filename").Like(like),
				oro.Field("SourceURL").Like(like),
			))
		}
		return query
	}
	page, size := max(ctx.Query[int]("page"), 1), ctx.Query[int]("pageSize")
	if size <= 0 {
		size = 20
	}
	size = min(size, 100)

	total, err := filtered().Count(ctx.Context())
	if err != nil {
		return err
	}
	paged, err := filtered().OrderByDesc("ID").Limit(size).Offset((page - 1) * size).Get(ctx.Context())
	if err != nil {
		return err
	}

	baseIDs := make([]uint64, 0, len(paged))
	for _, row := range paged {
		baseIDs = append(baseIDs, row.KnowledgeBaseID)
	}
	bases, err := aula.NamesByID[model.KnowledgeBase](state.Kit, "Name", baseIDs...)(ctx.Context())
	if err != nil {
		return err
	}
	type documentListRow struct {
		model.Document
		KnowledgeBaseName string `json:"knowledge_base_name"`
	}
	rows := make([]documentListRow, 0, len(paged))
	for _, item := range paged {
		doc := *item
		if doc.Title == "" {
			doc.Title = doc.Filename
		}
		rows = append(rows, documentListRow{
			Document:          doc,
			KnowledgeBaseName: bases[strconv.FormatUint(item.KnowledgeBaseID, 10)],
		})
	}
	return ctx.JSON(map[string]any{"data": rows, "meta": map[string]int64{"total": total}})
}

func (state *controller) getDocument(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	doc, err := state.Kit.DB().Use[model.Document]().Where("ID", id).First(ctx.Context())
	if err != nil {
		return err
	}
	if doc == nil {
		return ctx.Error(http.StatusNotFound, "document not found")
	}
	return ctx.JSON(map[string]any{"data": doc})
}

func parseChunkFormOverride(r *http.Request) *service.ChunkOptions {
	strategy := strings.TrimSpace(r.FormValue("chunk_strategy"))
	size, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("chunk_size")))
	overlap, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("chunk_overlap")))
	delim := r.FormValue("chunk_delimiter")
	if strategy == "" && size == 0 && overlap == 0 && delim == "" {
		return nil
	}
	return &service.ChunkOptions{
		Strategy:     strategy,
		ChunkSize:    size,
		ChunkOverlap: overlap,
		Delimiter:    delim,
	}
}

func parseFormTags(r *http.Request) []string {
	if r == nil {
		return nil
	}
	var rawValues []string
	if r.MultipartForm != nil {
		rawValues = append(rawValues, r.MultipartForm.Value["tags"]...)
		rawValues = append(rawValues, r.MultipartForm.Value["tags[]"]...)
	} else if v := strings.TrimSpace(r.FormValue("tags")); v != "" {
		rawValues = append(rawValues, v)
	}
	var out []string
	for _, raw := range rawValues {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			var arr []string
			if err := json.Unmarshal([]byte(trimmed), &arr); err == nil {
				out = append(out, arr...)
				continue
			}
		}
		for _, part := range strings.Split(trimmed, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	return service.NormalizeTags(out)
}

func parseFormMetadata(r *http.Request) map[string]string {
	if r == nil {
		return nil
	}
	raw := strings.TrimSpace(r.FormValue("metadata"))
	if raw == "" {
		return nil
	}
	var meta map[string]string
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return nil
	}
	return meta
}

func parseFormIngestOptions(r *http.Request) service.IngestOptions {
	return service.IngestOptions{
		Chunk:           parseChunkFormOverride(r),
		DuplicatePolicy: strings.TrimSpace(r.FormValue("duplicate_policy")),
		Tags:            parseFormTags(r),
		Metadata:        parseFormMetadata(r),
		SyncInterval:    strings.TrimSpace(r.FormValue("sync_interval")),
	}
}

func wantsAsync(ctx *route.Context, bodyFlag bool) bool {
	if bodyFlag {
		return true
	}
	q := strings.ToLower(strings.TrimSpace(ctx.Query[string]("async")))
	if q == "1" || q == "true" {
		return true
	}
	if r := ctx.Request(); r != nil && r.MultipartForm != nil {
		fv := strings.ToLower(strings.TrimSpace(r.FormValue("async")))
		if fv == "1" || fv == "true" {
			return true
		}
	}
	return false
}

func (state *controller) uploadDocument(ctx *route.Context) error {
	ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, (50<<20)+(1<<20))
	if err := ctx.Request().ParseMultipartForm(4 << 20); err != nil {
		return ctx.Error(http.StatusBadRequest, "A document file is required")
	}
	if ctx.Request().MultipartForm != nil {
		defer ctx.Request().MultipartForm.RemoveAll()
	}
	baseID, err := strconv.ParseUint(ctx.Request().FormValue("knowledge_base_id"), 10, 64)
	if err != nil || baseID == 0 {
		return ctx.Error(http.StatusBadRequest, "A knowledge base is required")
	}
	ingestOpts := parseFormIngestOptions(ctx.Request())

	var headers []*multipart.FileHeader
	if ctx.Request().MultipartForm != nil {
		if list := ctx.Request().MultipartForm.File["files"]; len(list) > 0 {
			headers = append(headers, list...)
		}
		if list := ctx.Request().MultipartForm.File["file"]; len(list) > 0 {
			headers = append(headers, list...)
		}
	}
	if len(headers) == 0 {
		return ctx.Error(http.StatusBadRequest, "A document file is required")
	}
	if wantsAsync(ctx, false) {
		base, err := state.KnowledgeBase(ctx.Context(), baseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		created := make([]*model.Document, 0, len(headers))
		jobIDs := make([]string, 0, len(headers))
		var dupIDs []uint64
		for _, fh := range headers {
			res, jobID, status, err := state.queueSingleHeader(ctx.Context(), base, fh, ingestOpts)
			if err != nil {
				if len(headers) == 1 {
					return ctx.Error(status, err)
				}
				continue
			}
			created = append(created, res.Document)
			if jobID != "" {
				jobIDs = append(jobIDs, jobID)
			}
			if res.Duplicate {
				dupIDs = append(dupIDs, res.Document.ID)
			}
		}
		if len(created) == 0 {
			return ctx.Error(http.StatusBadRequest, "No files could be imported")
		}
		if len(headers) == 1 {
			if len(dupIDs) == 1 {
				ctx.Status(http.StatusOK)
				return ctx.JSON(map[string]any{"data": created[0], "duplicate": true, "status": created[0].Status})
			}
			ctx.Status(http.StatusAccepted)
			return ctx.JSON(map[string]any{"data": created[0], "job_id": jobIDs[0], "status": "processing"})
		}
		ctx.Status(http.StatusAccepted)
		resp := map[string]any{"data": created, "job_ids": jobIDs, "status": "processing"}
		if len(dupIDs) > 0 {
			resp["duplicate"] = true
			resp["duplicate_ids"] = dupIDs
		}
		return ctx.JSON(resp)
	}
	return state.baseLock(ctx, baseID, func() error {
		workCtx, cancel := context.WithTimeout(ctx.Context(), 3*time.Minute)
		defer cancel()
		ctx.SetContext(workCtx)
		base, err := state.KnowledgeBase(ctx.Context(), baseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		created := make([]*model.Document, 0, len(headers))
		var dupIDs []uint64
		for _, fh := range headers {
			res, status, err := state.ingestSingleHeader(ctx.Context(), base, fh, ingestOpts)
			if err != nil {
				if len(headers) == 1 {
					return ctx.Error(status, err)
				}
				continue
			}
			created = append(created, res.Document)
			if res.Duplicate {
				dupIDs = append(dupIDs, res.Document.ID)
			}
		}
		if len(created) == 0 {
			return ctx.Error(http.StatusBadRequest, "No files could be imported")
		}
		if len(headers) == 1 {
			if len(dupIDs) == 1 {
				ctx.Status(http.StatusOK)
				return ctx.JSON(map[string]any{"data": created[0], "duplicate": true})
			}
			ctx.Status(http.StatusCreated)
			return ctx.JSON(map[string]any{"data": created[0], "duplicate": false})
		}
		ctx.Status(http.StatusCreated)
		resp := map[string]any{"data": created}
		if len(dupIDs) > 0 {
			resp["duplicate"] = true
			resp["duplicate_ids"] = dupIDs
		}
		return ctx.JSON(resp)
	})
}

func (state *controller) ingestSingleHeader(ctx context.Context, base *model.KnowledgeBase, fh *multipart.FileHeader, ingestOpts service.IngestOptions) (*service.IngestResult, int, error) {
	if fh.Size > 20<<20 {
		return nil, http.StatusRequestEntityTooLarge, errors.New("file exceeds 20 MiB limit")
	}
	f, err := fh.Open()
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (20<<20)+1))
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	if len(data) == 0 || len(data) > 20<<20 {
		return nil, http.StatusRequestEntityTooLarge, errors.New("a non-empty document of at most 20 MiB is required")
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	var parsedText string
	if !service.IsTabularExtension(ext) {
		parsedText, err = state.Parsers.Parse(ctx, fh.Filename, data)
		if err != nil {
			return nil, http.StatusUnsupportedMediaType, err
		}
	}
	contentType := fh.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	res, err := state.IngestDocumentWithOptions(ctx, base, service.DocumentSource{
		Filename:    fh.Filename,
		ContentType: contentType,
		Data:        data,
		Text:        parsedText,
	}, ext, ingestOpts)
	if err != nil {
		var writeErr *service.WriteError
		if errors.As(err, &writeErr) {
			return nil, writeErr.ErrorStatus(), writeErr
		}
		return nil, http.StatusInternalServerError, err
	}
	return res, http.StatusCreated, nil
}

func (state *controller) queueSingleHeader(ctx context.Context, base *model.KnowledgeBase, fh *multipart.FileHeader, ingestOpts service.IngestOptions) (*service.IngestResult, string, int, error) {
	if fh.Size > 20<<20 {
		return nil, "", http.StatusRequestEntityTooLarge, errors.New("file exceeds 20 MiB limit")
	}
	f, err := fh.Open()
	if err != nil {
		return nil, "", http.StatusBadRequest, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (20<<20)+1))
	if err != nil {
		return nil, "", http.StatusBadRequest, err
	}
	if len(data) == 0 || len(data) > 20<<20 {
		return nil, "", http.StatusRequestEntityTooLarge, errors.New("a non-empty document of at most 20 MiB is required")
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	contentType := fh.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	res, jobID, err := state.QueueIngestFileWithOptions(ctx, base, service.DocumentSource{
		Filename:    fh.Filename,
		ContentType: contentType,
		Data:        data,
	}, ext, ingestOpts)
	if err != nil {
		var writeErr *service.WriteError
		if errors.As(err, &writeErr) {
			return nil, "", writeErr.ErrorStatus(), writeErr
		}
		return nil, "", http.StatusInternalServerError, err
	}
	return res, jobID, http.StatusAccepted, nil
}

type importTextInput struct {
	KnowledgeBaseID uint64            `json:"knowledge_base_id"`
	Title           string            `json:"title"`
	Content         string            `json:"content"`
	ExternalID      string            `json:"external_id,omitempty"`
	DuplicatePolicy string            `json:"duplicate_policy,omitempty"`
	Tags            []string          `json:"tags,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	service.ChunkOptions
}

func (state *controller) importText(ctx *route.Context) error {
	input, err := ctx.Input[importTextInput]()
	if err != nil {
		return err
	}
	if input.KnowledgeBaseID == 0 {
		return ctx.Error(http.StatusBadRequest, "knowledge_base_id is required")
	}
	return state.baseLock(ctx, input.KnowledgeBaseID, func() error {
		base, err := state.KnowledgeBase(ctx.Context(), input.KnowledgeBaseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		res, err := state.IngestTextWithOptions(ctx.Context(), base, input.Title, input.Content, input.ExternalID, service.IngestOptions{
			Chunk:           &input.ChunkOptions,
			DuplicatePolicy: input.DuplicatePolicy,
			Tags:            input.Tags,
			Metadata:        input.Metadata,
		})
		if err != nil {
			return state.writeServiceError(ctx, err)
		}
		if res.Duplicate {
			ctx.Status(http.StatusOK)
		} else {
			ctx.Status(http.StatusCreated)
		}
		return ctx.JSON(map[string]any{"data": res.Document, "duplicate": res.Duplicate})
	})
}

type importURLInput struct {
	KnowledgeBaseID uint64            `json:"knowledge_base_id"`
	URLs            []string          `json:"urls"`
	Async           bool              `json:"async,omitempty"`
	DuplicatePolicy string            `json:"duplicate_policy,omitempty"`
	Tags            []string          `json:"tags,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	SyncInterval    string            `json:"sync_interval,omitempty"`
	service.ChunkOptions
}

func (state *controller) importURLs(ctx *route.Context) error {
	input, err := ctx.Input[importURLInput]()
	if err != nil {
		return err
	}
	if input.KnowledgeBaseID == 0 {
		return ctx.Error(http.StatusBadRequest, "knowledge_base_id is required")
	}
	cleanURLs := make([]string, 0, len(input.URLs))
	for _, u := range input.URLs {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			cleanURLs = append(cleanURLs, trimmed)
		}
	}
	if len(cleanURLs) == 0 {
		return ctx.Error(http.StatusBadRequest, "at least one URL is required")
	}
	if len(cleanURLs) > 20 {
		return ctx.Error(http.StatusBadRequest, "at most 20 URLs per batch")
	}
	ingestOpts := service.IngestOptions{
		Chunk:           &input.ChunkOptions,
		DuplicatePolicy: input.DuplicatePolicy,
		Tags:            input.Tags,
		Metadata:        input.Metadata,
		SyncInterval:    input.SyncInterval,
	}
	if wantsAsync(ctx, input.Async) {
		base, err := state.KnowledgeBase(ctx.Context(), input.KnowledgeBaseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		created := make([]*model.Document, 0, len(cleanURLs))
		jobIDs := make([]string, 0, len(cleanURLs))
		var firstErr error
		for _, rawURL := range cleanURLs {
			doc, jobID, err := state.QueueIngestURLWithOptions(ctx.Context(), base, rawURL, ingestOpts)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			created = append(created, doc)
			jobIDs = append(jobIDs, jobID)
		}
		if len(created) == 0 && firstErr != nil {
			var writeErr *service.WriteError
			if errors.As(firstErr, &writeErr) {
				return ctx.Error(writeErr.ErrorStatus(), state.Kit.Translator(ctx)("knowledge.error.urlImportFailed", "Failed to import URL"))
			}
			return ctx.Error(http.StatusBadRequest, firstErr)
		}
		ctx.Status(http.StatusAccepted)
		return ctx.JSON(map[string]any{"data": created, "job_ids": jobIDs, "status": "processing"})
	}
	return state.baseLock(ctx, input.KnowledgeBaseID, func() error {
		base, err := state.KnowledgeBase(ctx.Context(), input.KnowledgeBaseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		created := make([]*model.Document, 0, len(cleanURLs))
		var dupIDs []uint64
		var firstErr error
		for _, rawURL := range cleanURLs {
			res, err := state.IngestURLWithOptions(ctx.Context(), base, rawURL, ingestOpts)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			created = append(created, res.Document)
			if res.Duplicate {
				dupIDs = append(dupIDs, res.Document.ID)
			}
		}
		if len(created) == 0 && firstErr != nil {
			var writeErr *service.WriteError
			if errors.As(firstErr, &writeErr) {
				return ctx.Error(writeErr.ErrorStatus(), state.Kit.Translator(ctx)("knowledge.error.urlImportFailed", "Failed to import URL"))
			}
			return ctx.Error(http.StatusBadRequest, firstErr)
		}
		ctx.Status(http.StatusCreated)
		resp := map[string]any{"data": created}
		if len(dupIDs) > 0 {
			resp["duplicate"] = true
			resp["duplicate_ids"] = dupIDs
		}
		return ctx.JSON(resp)
	})
}

type importQAInput struct {
	KnowledgeBaseID uint64            `json:"knowledge_base_id"`
	Title           string            `json:"title"`
	Pairs           []service.QAPair  `json:"pairs"`
	RawText         string            `json:"raw_text,omitempty"`
	DuplicatePolicy string            `json:"duplicate_policy,omitempty"`
	Tags            []string          `json:"tags,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
}

func (state *controller) importQA(ctx *route.Context) error {
	input, err := ctx.Input[importQAInput]()
	if err != nil {
		return err
	}
	if input.KnowledgeBaseID == 0 {
		return ctx.Error(http.StatusBadRequest, "knowledge_base_id is required")
	}
	pairs := input.Pairs
	if len(pairs) == 0 && strings.TrimSpace(input.RawText) != "" {
		pairs = service.ParseQAText(input.RawText)
	}
	return state.baseLock(ctx, input.KnowledgeBaseID, func() error {
		base, err := state.KnowledgeBase(ctx.Context(), input.KnowledgeBaseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		res, err := state.IngestQAWithOptions(ctx.Context(), base, input.Title, pairs, service.IngestOptions{
			DuplicatePolicy: input.DuplicatePolicy,
			Tags:            input.Tags,
			Metadata:        input.Metadata,
		})
		if err != nil {
			return state.writeServiceError(ctx, err)
		}
		if res.Duplicate {
			ctx.Status(http.StatusOK)
		} else {
			ctx.Status(http.StatusCreated)
		}
		return ctx.JSON(map[string]any{"data": res.Document, "duplicate": res.Duplicate})
	})
}

func (state *controller) downloadQATemplate(ctx *route.Context) error {
	data, err := service.GenerateQATemplateXLSX()
	if err != nil {
		return err
	}
	w := ctx.Response()
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="knowledge-qa-template.xlsx"`)
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(data)
	return err
}

func (state *controller) uploadQAFile(ctx *route.Context) error {
	req := ctx.Request()
	req.Body = http.MaxBytesReader(ctx.Response(), req.Body, (20<<20)+(1<<20))
	if err := req.ParseMultipartForm(4 << 20); err != nil {
		return ctx.Error(http.StatusBadRequest, "invalid multipart form")
	}
	if req.MultipartForm != nil {
		defer req.MultipartForm.RemoveAll()
	}
	baseID, err := strconv.ParseUint(strings.TrimSpace(req.FormValue("knowledge_base_id")), 10, 64)
	if err != nil || baseID == 0 {
		return ctx.Error(http.StatusBadRequest, "knowledge_base_id is required")
	}
	file, header, err := req.FormFile("file")
	if err != nil {
		return ctx.Error(http.StatusBadRequest, "file is required")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 20<<20))
	if err != nil {
		return err
	}
	pairs, err := service.ParseQAFile(header.Filename, data)
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	title := strings.TrimSpace(req.FormValue("title"))
	if title == "" {
		baseName := filepath.Base(header.Filename)
		title = strings.TrimSuffix(baseName, filepath.Ext(baseName))
	}
	ingestOpts := parseFormIngestOptions(req)
	return state.baseLock(ctx, baseID, func() error {
		base, err := state.KnowledgeBase(ctx.Context(), baseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		res, err := state.IngestQAWithOptions(ctx.Context(), base, title, pairs, ingestOpts)
		if err != nil {
			return state.writeServiceError(ctx, err)
		}
		if res.Duplicate {
			ctx.Status(http.StatusOK)
		} else {
			ctx.Status(http.StatusCreated)
		}
		return ctx.JSON(map[string]any{"data": res.Document, "duplicate": res.Duplicate})
	})
}

type previewChunksInput struct {
	Text       string           `json:"text"`
	SourceType string           `json:"source_type,omitempty"`
	Pairs      []service.QAPair `json:"pairs,omitempty"`
	service.ChunkOptions
}

func (state *controller) previewChunks(ctx *route.Context) error {
	if !aula.Allowed(state.Kit, ctx, "knowledge.document.create") &&
		!aula.Allowed(state.Kit, ctx, "knowledge.document.upload") &&
		!aula.Allowed(state.Kit, ctx, "knowledge.document.edit") {
		return ctx.Error(http.StatusForbidden, "Permission denied")
	}
	input, err := ctx.Input[previewChunksInput]()
	if err != nil {
		return err
	}
	opts := input.ChunkOptions
	if input.SourceType == "qa" && opts.Strategy == "" {
		opts.Strategy = "qa"
	}
	preview := service.BuildChunks(input.Text, input.Pairs, opts)
	if len(preview.Chunks) > 15 {
		preview.Chunks = preview.Chunks[:15]
	}
	return ctx.JSON(map[string]any{"data": preview})
}

type updateDocumentInput struct {
	Title        *string            `json:"title"`
	Enabled      *bool              `json:"enabled"`
	Tags         *[]string          `json:"tags"`
	Metadata     *map[string]string `json:"metadata"`
	SyncInterval *string            `json:"sync_interval"`
}

func (state *controller) updateDocument(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	input, err := ctx.Input[updateDocumentInput]()
	if err != nil {
		return err
	}
	doc, err := state.UpdateDocumentFields(ctx.Context(), id, service.UpdateDocumentInput{
		Title:        input.Title,
		Enabled:      input.Enabled,
		Tags:         input.Tags,
		Metadata:     input.Metadata,
		SyncInterval: input.SyncInterval,
	})
	if err != nil {
		return state.writeServiceError(ctx, err)
	}
	return ctx.JSON(map[string]any{"data": doc})
}

type batchDocumentsInput struct {
	Action       string   `json:"action"`
	IDs          []uint64 `json:"ids"`
	TargetBaseID uint64   `json:"target_base_id,omitempty"`
}

func (state *controller) batchDocuments(ctx *route.Context) error {
	input, err := ctx.Input[batchDocumentsInput]()
	if err != nil {
		return err
	}
	affected, err := state.BatchDocuments(ctx.Context(), input.Action, input.IDs, input.TargetBaseID)
	if err != nil {
		return state.writeServiceError(ctx, err)
	}
	return ctx.JSON(map[string]any{"data": map[string]any{"affected": affected}})
}

type rechunkDocumentInput struct {
	Async bool `json:"async,omitempty"`
	service.ChunkOptions
}

func (state *controller) rechunkDocument(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	var opts *service.ChunkOptions
	var asyncFlag bool
	if ctx.Request().ContentLength > 0 {
		if parsed, err := ctx.Input[rechunkDocumentInput](); err == nil {
			asyncFlag = parsed.Async
			if parsed.Strategy != "" || parsed.ChunkSize > 0 || parsed.ChunkOverlap > 0 || parsed.Delimiter != "" || parsed.NormalizeWhitespace != nil {
				copied := parsed.ChunkOptions
				opts = &copied
			}
		}
	}
	if wantsAsync(ctx, asyncFlag) {
		doc, jobID, err := state.QueueRechunkDocument(ctx.Context(), id, opts)
		if err != nil {
			return state.writeServiceError(ctx, err)
		}
		ctx.Status(http.StatusAccepted)
		return ctx.JSON(map[string]any{"data": doc, "job_id": jobID, "status": "processing"})
	}
	doc, err := state.RechunkDocument(ctx.Context(), id, opts)
	if err != nil {
		return state.writeServiceError(ctx, err)
	}
	return ctx.JSON(map[string]any{"data": doc})
}

func (state *controller) deleteDocument(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	document, err := state.Kit.DB().Use[model.Document]().SelectHidden("StoragePath").Where("ID", id).First(ctx.Context())
	if err != nil {
		return err
	}
	if document == nil {
		return ctx.Error(http.StatusNotFound, "document not found")
	}
	return state.baseLock(ctx, document.KnowledgeBaseID, func() error {
		if err := state.RemoveDocument(ctx.Context(), document); err != nil {
			return err
		}
		ctx.Status(http.StatusNoContent)
		return nil
	})
}

func (state *controller) listChunks(ctx *route.Context) error {
	_ = state.Flush(ctx.Context())
	docID := ctx.Param[uint64]("id")
	keyword := strings.TrimSpace(ctx.Query[string]("keyword"))
	page, size := max(ctx.Query[int]("page"), 1), ctx.Query[int]("pageSize")
	if size <= 0 {
		size = 30
	}
	size = min(size, 100)

	filtered := func() *oro.ModelQuery[model.Chunk] {
		query := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", docID)
		if keyword != "" {
			like := "%" + keyword + "%"
			query = query.Where(oro.Or(
				oro.Field("Content").Like(like),
				oro.Field("Answer").Like(like),
				oro.Field("HeadingPath").Like(like),
			))
		}
		return query
	}
	total, err := filtered().Count(ctx.Context())
	if err != nil {
		return err
	}
	items, err := filtered().OrderBy("Seq").Limit(size).Offset((page - 1) * size).Get(ctx.Context())
	if err != nil {
		return err
	}
	return ctx.JSON(map[string]any{
		"data": items,
		"meta": map[string]int64{"total": total},
	})
}

type chunkPayload struct {
	HeadingPath *string `json:"heading_path"`
	Content     *string `json:"content"`
	Answer      *string `json:"answer"`
	Enabled     *bool   `json:"enabled"`
}

func (state *controller) createChunk(ctx *route.Context) error {
	docID := ctx.Param[uint64]("id")
	input, err := ctx.Input[chunkPayload]()
	if err != nil {
		return err
	}
	hp, content, answer := "", "", ""
	if input.HeadingPath != nil {
		hp = *input.HeadingPath
	}
	if input.Content != nil {
		content = *input.Content
	}
	if input.Answer != nil {
		answer = *input.Answer
	}
	ch, err := state.CreateChunk(ctx.Context(), docID, hp, content, answer)
	if err != nil {
		return state.writeServiceError(ctx, err)
	}
	ctx.Status(http.StatusCreated)
	return ctx.JSON(map[string]any{"data": ch})
}

func (state *controller) updateChunk(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	input, err := ctx.Input[chunkPayload]()
	if err != nil {
		return err
	}
	ch, err := state.UpdateChunk(ctx.Context(), id, input.HeadingPath, input.Content, input.Answer, input.Enabled)
	if err != nil {
		return state.writeServiceError(ctx, err)
	}
	return ctx.JSON(map[string]any{"data": ch})
}

func (state *controller) deleteChunk(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	if err := state.DeleteChunk(ctx.Context(), id); err != nil {
		if errors.Is(err, service.ErrChunkNotFound) {
			return ctx.Error(http.StatusNotFound, err)
		}
		return err
	}
	ctx.Status(http.StatusNoContent)
	return nil
}

func (state *controller) readDocument(ctx *route.Context) error {
	docID := ctx.Param[uint64]("id")
	start := ctx.Query[int]("start")
	end := ctx.Query[int]("end")
	around := ctx.Query[int]("around")
	out, err := state.ReadDocument(ctx.Context(), service.ReadInput{
		DocumentID: docID,
		ChunkStart: start,
		ChunkEnd:   end,
		AroundSeq:  around,
	})
	if err != nil {
		return ctx.Error(http.StatusNotFound, err)
	}
	return ctx.JSON(map[string]any{"data": out})
}
