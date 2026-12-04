package admin

import (
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/reportservice"
	"github.com/duxweb/runa/route"
)

type exportListInput struct {
	ID       uint64 `query:"id"`
	Page     int    `query:"page"`
	PageSize int    `query:"page_size"`
}

func file(r *route.Context, f *reportservice.ExportFile) error {
	defer f.Reader.Close()
	h := r.Response().Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	h.Set("Content-Length", strconv.FormatInt(f.Size, 10))
	h.Set("Content-Type", f.ContentType)
	_, err := io.Copy(r.Response(), f.Reader)
	return err
}

func (c controller) exports(audit route.Middleware) {
	g := c.kit.Admin().Resource("/data/exports").Name("data.export")
	g.Get("list", "", func(r *route.Context) error {
		v, e := c.report.Exports(r.Context(), r.Query[int]("page"), r.Query[int]("page_size"), r.Query[uint64]("id"))
		return write(r, v, e)
	}).Summary("List my exports").Schema(route.TypedSchema[exportListInput, reportservice.ExportList]())
	g.Post("create", "", func(r *route.Context) error {
		var in struct {
			Body reportservice.ExportInput `body:"json"`
		}
		if err := r.Bind(&in); err != nil {
			return r.Error(400, err)
		}
		row, f, e := c.report.Export(r.Context(), in.Body)
		if e != nil {
			return e
		}
		if f != nil {
			return file(r, f)
		}
		return r.Status(http.StatusAccepted).JSON(row)
	}).Meta(aula.AdminAPIRequireApproval, true).Summary("Download a file or queue a report export").Description("Returns the requested file with HTTP 200 for up to 5,000 rows, or an export record with HTTP 202 when queued.").Status(http.StatusAccepted).Use(audit).Schema(route.TypedSchema[reportservice.ExportInput, model.ReportExport]())
	downloadSchema := route.TypedSchema[byID, []byte]()
	downloadSchema.ResponseContentType = "application/octet-stream"
	g.Get("download", "/{id}/download", func(r *route.Context) error {
		f, e := c.report.Download(r.Context(), r.Param[uint64]("id"))
		if e != nil {
			return e
		}
		return file(r, f)
	}).Summary("Download an export file").SkipPermission().Schema(downloadSchema)
	g.Delete("delete", "/{id}", func(r *route.Context) error {
		if e := c.report.DeleteExport(r.Context(), r.Param[uint64]("id")); e != nil {
			return e
		}
		return r.SendStatus(204)
	}).Summary("Delete an export").Status(http.StatusNoContent).Use(audit).Schema(route.TypedSchema[byID, empty]())
}
