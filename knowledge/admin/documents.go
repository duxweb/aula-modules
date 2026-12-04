package admin

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/runa/route"
)

func registerDocuments(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	admin := state.Kit.Admin().Group

	admin.Get("/knowledge/documents", func(ctx *route.Context) error {
		base := ctx.Query[uint64]("knowledge_base_id")
		filtered := func() *oro.ModelQuery[model.Document] {
			query := state.Kit.DB().Use[model.Document]()
			if base != 0 {
				query = query.Where("KnowledgeBaseID", base)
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
		items, err := filtered().OrderByDesc("ID").Offset((page - 1) * size).Limit(size).Get(ctx.Context())
		if err != nil {
			return err
		}
		// Each row names its knowledge base, which the list shows instead of the id.
		bases, err := aula.NamesOf[model.KnowledgeBase](state.Kit, "Name")(ctx.Context())
		if err != nil {
			return err
		}
		rows := make([]map[string]any, 0, len(items))
		for _, item := range items {
			row := map[string]any{}
			if data, err := json.Marshal(item); err == nil {
				_ = json.Unmarshal(data, &row)
			}
			row["knowledge_base_name"] = bases[strconv.FormatUint(item.KnowledgeBaseID, 10)]
			rows = append(rows, row)
		}
		return ctx.JSON(map[string]any{"data": rows, "meta": map[string]int64{"total": total}})
	}).Name("knowledge.document.list").Summary("List knowledge documents")
	admin.Post("/knowledge/documents", state.uploadDocument).Name("knowledge.document.upload").Meta("labelKey", "knowledge.action.upload").Summary("Upload a knowledge document")
	admin.Delete("/knowledge/documents/{id}", state.deleteDocument).Name("knowledge.document.delete").Summary("Delete a knowledge document")
	if err := kit.Permissions().Resource("knowledge.document", "Documents", "knowledge.documents"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "knowledge.document.list", Path: "/knowledge/documents", Page: "pages/documents.json", Title: "Documents", TitleKey: "knowledge.documents"}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("knowledge.document.list").Parent("knowledge.content"))
}

func (state *controller) uploadDocument(ctx *route.Context) error {
	ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, (20<<20)+(1<<20))
	if err := ctx.Request().ParseMultipartForm(2 << 20); err != nil {
		return ctx.Error(http.StatusBadRequest, "A document file is required")
	}
	if ctx.Request().MultipartForm != nil {
		defer ctx.Request().MultipartForm.RemoveAll()
	}
	baseID, err := strconv.ParseUint(ctx.Request().FormValue("knowledge_base_id"), 10, 64)
	if err != nil || baseID == 0 {
		return ctx.Error(http.StatusBadRequest, "A knowledge base is required")
	}
	return state.baseLock(ctx, baseID, func() error { return state.ingestDocument(ctx, baseID) })
}

func (state *controller) ingestDocument(ctx *route.Context, baseID uint64) error {
	workCtx, cancel := context.WithTimeout(ctx.Context(), 2*time.Minute)
	defer cancel()
	ctx.SetContext(workCtx)
	base, err := state.KnowledgeBase(ctx.Context(), baseID)
	if err != nil {
		return ctx.Error(http.StatusNotFound, err)
	}
	fileHeader, ok := ctx.File("file")
	if !ok || fileHeader.Size > 20<<20 {
		return ctx.Error(http.StatusRequestEntityTooLarge, "A document file of at most 20 MiB is required")
	}
	file, err := fileHeader.Open()
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (20<<20)+1))
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > 20<<20 {
		return ctx.Error(http.StatusRequestEntityTooLarge, "A non-empty document of at most 20 MiB is required")
	}
	parsedText, err := state.Parsers.Parse(ctx.Context(), fileHeader.Filename, data)
	if err != nil {
		return ctx.Error(http.StatusUnsupportedMediaType, err)
	}
	extension := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if len(extension) > 12 || strings.ContainsAny(extension, `/\\`) {
		return ctx.Error(http.StatusBadRequest, "Invalid file extension")
	}
	record, err := state.IngestDocument(ctx.Context(), base, service.DocumentSource{Filename: fileHeader.Filename, ContentType: http.DetectContentType(data), Data: data, Text: parsedText}, extension)
	if err != nil {
		return err
	}
	ctx.Status(http.StatusCreated)
	// The result opens the admin document view; originals remain on private storage.
	return ctx.JSON(map[string]any{"data": map[string]any{"id": record.ID, "document_id": record.DocumentID, "filename": record.Filename, "size": record.Size, "chunks": record.ChunkCount, "status": "ready", "url": "/admin/knowledge/documents?document=" + strconv.FormatUint(record.ID, 10), "name": record.Filename, "type": http.DetectContentType(data)}})
}

func (state *controller) deleteDocument(ctx *route.Context) error {
	document, err := state.Kit.DB().Use[model.Document]().SelectHidden("StoragePath").Where("ID", ctx.Param[uint64]("id")).First(ctx.Context())
	if err != nil {
		return err
	}
	if document == nil {
		return ctx.Error(http.StatusNotFound, "Document not found")
	}
	return state.baseLock(ctx, document.KnowledgeBaseID, func() error {
		if err := state.RemoveDocument(ctx.Context(), document); err != nil {
			if errors.Is(err, service.ErrBaseNotFound) {
				return ctx.Error(http.StatusNotFound, err)
			}
			return err
		}
		return ctx.JSON(map[string]any{"data": map[string]bool{"ok": true}})
	})
}
