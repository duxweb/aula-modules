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
	admin.Put("/knowledge/documents/{id}", state.updateDocument).Name("knowledge.document.edit").Summary("Update document title or enabled state")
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

func (state *controller) listDocuments(ctx *route.Context) error {
	base := ctx.Query[uint64]("knowledge_base_id")
	status := strings.TrimSpace(ctx.Query[string]("status"))
	sourceType := strings.TrimSpace(ctx.Query[string]("source_type"))
	keyword := strings.ToLower(strings.TrimSpace(ctx.Query[string]("keyword")))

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
		return query
	}
	page, size := max(ctx.Query[int]("page"), 1), ctx.Query[int]("pageSize")
	if size <= 0 {
		size = 20
	}
	size = min(size, 100)

	items, err := filtered().OrderByDesc("ID").Get(ctx.Context())
	if err != nil {
		return err
	}
	if keyword != "" {
		matched := make([]*model.Document, 0, len(items))
		for _, item := range items {
			if strings.Contains(strings.ToLower(item.Title), keyword) ||
				strings.Contains(strings.ToLower(item.Filename), keyword) ||
				strings.Contains(strings.ToLower(item.SourceURL), keyword) {
				matched = append(matched, item)
			}
		}
		items = matched
	}
	total := int64(len(items))
	start := (page - 1) * size
	if start > len(items) {
		start = len(items)
	}
	end := min(start+size, len(items))
	paged := items[start:end]

	bases, err := aula.NamesOf[model.KnowledgeBase](state.Kit, "Name")(ctx.Context())
	if err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(paged))
	for _, item := range paged {
		row := map[string]any{}
		if data, err := json.Marshal(item); err == nil {
			_ = json.Unmarshal(data, &row)
		}
		if row["title"] == "" || row["title"] == nil {
			row["title"] = item.Filename
		}
		row["knowledge_base_name"] = bases[strconv.FormatUint(item.KnowledgeBaseID, 10)]
		rows = append(rows, row)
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
	override := parseChunkFormOverride(ctx.Request())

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
	return state.baseLock(ctx, baseID, func() error {
		workCtx, cancel := context.WithTimeout(ctx.Context(), 3*time.Minute)
		defer cancel()
		ctx.SetContext(workCtx)
		base, err := state.KnowledgeBase(ctx.Context(), baseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		created := make([]*model.Document, 0, len(headers))
		for _, fh := range headers {
			doc, status, err := state.ingestSingleHeader(ctx.Context(), base, fh, override)
			if err != nil {
				if len(headers) == 1 {
					return ctx.Error(status, err)
				}
				continue
			}
			created = append(created, doc)
		}
		if len(created) == 0 {
			return ctx.Error(http.StatusBadRequest, "No files could be imported")
		}
		ctx.Status(http.StatusCreated)
		if len(headers) == 1 {
			return ctx.JSON(map[string]any{"data": created[0]})
		}
		return ctx.JSON(map[string]any{"data": created})
	})
}

func (state *controller) ingestSingleHeader(ctx context.Context, base *model.KnowledgeBase, fh *multipart.FileHeader, override *service.ChunkOptions) (*model.Document, int, error) {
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
	doc, err := state.IngestDocument(ctx, base, service.DocumentSource{
		Filename:    fh.Filename,
		ContentType: contentType,
		Data:        data,
		Text:        parsedText,
	}, ext, override)
	if err != nil {
		var writeErr *service.WriteError
		if errors.As(err, &writeErr) {
			return nil, writeErr.ErrorStatus(), writeErr
		}
		return nil, http.StatusInternalServerError, err
	}
	return doc, http.StatusCreated, nil
}

type importTextInput struct {
	KnowledgeBaseID uint64 `json:"knowledge_base_id"`
	Title           string `json:"title"`
	Content         string `json:"content"`
	ExternalID      string `json:"external_id,omitempty"`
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
		doc, err := state.IngestText(ctx.Context(), base, input.Title, input.Content, input.ExternalID, &input.ChunkOptions)
		if err != nil {
			var writeErr *service.WriteError
			if errors.As(err, &writeErr) {
				return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
			}
			return err
		}
		ctx.Status(http.StatusCreated)
		return ctx.JSON(map[string]any{"data": doc})
	})
}

type importURLInput struct {
	KnowledgeBaseID uint64   `json:"knowledge_base_id"`
	URLs            []string `json:"urls"`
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
	return state.baseLock(ctx, input.KnowledgeBaseID, func() error {
		base, err := state.KnowledgeBase(ctx.Context(), input.KnowledgeBaseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		created := make([]*model.Document, 0, len(cleanURLs))
		var firstErr error
		for _, rawURL := range cleanURLs {
			doc, err := state.IngestURL(ctx.Context(), base, rawURL, &input.ChunkOptions)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			created = append(created, doc)
		}
		if len(created) == 0 && firstErr != nil {
			var writeErr *service.WriteError
			if errors.As(firstErr, &writeErr) {
				return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
			}
			return ctx.Error(http.StatusBadRequest, firstErr)
		}
		ctx.Status(http.StatusCreated)
		return ctx.JSON(map[string]any{"data": created})
	})
}

type importQAInput struct {
	KnowledgeBaseID uint64           `json:"knowledge_base_id"`
	Title           string           `json:"title"`
	Pairs           []service.QAPair `json:"pairs"`
	RawText         string           `json:"raw_text,omitempty"`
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
		doc, err := state.IngestQA(ctx.Context(), base, input.Title, pairs)
		if err != nil {
			var writeErr *service.WriteError
			if errors.As(err, &writeErr) {
				return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
			}
			return err
		}
		ctx.Status(http.StatusCreated)
		return ctx.JSON(map[string]any{"data": doc})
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
	if err := req.ParseMultipartForm(20 << 20); err != nil {
		return ctx.Error(http.StatusBadRequest, "invalid multipart form")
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
	return state.baseLock(ctx, baseID, func() error {
		base, err := state.KnowledgeBase(ctx.Context(), baseID)
		if err != nil {
			return ctx.Error(http.StatusNotFound, err)
		}
		doc, err := state.IngestQA(ctx.Context(), base, title, pairs)
		if err != nil {
			var writeErr *service.WriteError
			if errors.As(err, &writeErr) {
				return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
			}
			return err
		}
		ctx.Status(http.StatusCreated)
		return ctx.JSON(map[string]any{"data": doc})
	})
}

type previewChunksInput struct {
	Text       string           `json:"text"`
	SourceType string           `json:"source_type,omitempty"`
	Pairs      []service.QAPair `json:"pairs,omitempty"`
	service.ChunkOptions
}

func (state *controller) previewChunks(ctx *route.Context) error {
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
	Title   *string `json:"title"`
	Enabled *bool   `json:"enabled"`
}

func (state *controller) updateDocument(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	input, err := ctx.Input[updateDocumentInput]()
	if err != nil {
		return err
	}
	doc, err := state.UpdateDocument(ctx.Context(), id, input.Title, input.Enabled)
	if err != nil {
		if errors.Is(err, service.ErrDocumentNotFound) {
			return ctx.Error(http.StatusNotFound, err)
		}
		var writeErr *service.WriteError
		if errors.As(err, &writeErr) {
			return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
		}
		return err
	}
	return ctx.JSON(map[string]any{"data": doc})
}

func (state *controller) rechunkDocument(ctx *route.Context) error {
	id := ctx.Param[uint64]("id")
	var opts *service.ChunkOptions
	if ctx.Request().ContentLength > 0 {
		if parsed, err := ctx.Input[service.ChunkOptions](); err == nil {
			opts = parsed
		}
	}
	doc, err := state.RechunkDocument(ctx.Context(), id, opts)
	if err != nil {
		if errors.Is(err, service.ErrDocumentNotFound) {
			return ctx.Error(http.StatusNotFound, err)
		}
		var writeErr *service.WriteError
		if errors.As(err, &writeErr) {
			return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
		}
		return err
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
	docID := ctx.Param[uint64]("id")
	keyword := strings.ToLower(strings.TrimSpace(ctx.Query[string]("keyword")))
	page, size := max(ctx.Query[int]("page"), 1), ctx.Query[int]("pageSize")
	if size <= 0 {
		size = 30
	}
	size = min(size, 100)

	all, err := state.Kit.DB().Use[model.Chunk]().Where("DocumentID", docID).OrderBy("Seq").Get(ctx.Context())
	if err != nil {
		return err
	}
	if keyword != "" {
		filtered := make([]*model.Chunk, 0, len(all))
		for _, ch := range all {
			if strings.Contains(strings.ToLower(ch.Content), keyword) ||
				strings.Contains(strings.ToLower(ch.Answer), keyword) ||
				strings.Contains(strings.ToLower(ch.HeadingPath), keyword) {
				filtered = append(filtered, ch)
			}
		}
		all = filtered
	}
	total := len(all)
	start := (page - 1) * size
	if start > total {
		start = total
	}
	end := min(start+size, total)
	return ctx.JSON(map[string]any{
		"data": all[start:end],
		"meta": map[string]int{"total": total},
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
		if errors.Is(err, service.ErrDocumentNotFound) {
			return ctx.Error(http.StatusNotFound, err)
		}
		var writeErr *service.WriteError
		if errors.As(err, &writeErr) {
			return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
		}
		return err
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
		if errors.Is(err, service.ErrChunkNotFound) {
			return ctx.Error(http.StatusNotFound, err)
		}
		var writeErr *service.WriteError
		if errors.As(err, &writeErr) {
			return ctx.Error(writeErr.ErrorStatus(), writeErr.Error())
		}
		return err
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
