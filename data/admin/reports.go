package admin

import (
	"context"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/reportservice"
	"github.com/duxweb/runa/route"
)

type updateInput struct {
	byID
	model.Definition
}

func (c controller) definitions(audit route.Middleware) {
	g := c.kit.Admin().Resource("/data/reports").Name("data.report")
	g.Get("datasets", "/datasets", func(r *route.Context) error { v, e := c.report.Datasets(r.Context()); return write(r, v, e) }).Summary("List permitted datasets").SkipPermission().Schema(route.TypedSchema[empty, reportservice.DatasetsOutput]())
	g.Get("parents", "/menu-parents", c.parents).Summary("List navigation groups").SkipPermission().Schema(route.TypedSchema[empty, items[choice]]())
	g.Get("list", "/definitions", func(r *route.Context) error {
		var in reportservice.ListInput
		if err := r.Bind(&in); err != nil {
			return r.Error(400, err)
		}
		out, err := c.report.List(r.Context(), in)
		return write(r, out, err)
	}).Summary("List reports").Schema(route.TypedSchema[reportservice.ListInput, reportservice.ListOutput]())
	g.Get("show", "/definitions/{id}", func(r *route.Context) error {
		out, e := c.report.Get(r.Context(), r.Param[uint64]("id"), "")
		return write(r, out, e)
	}).Summary("Read report configuration").SkipPermission().Schema(route.TypedSchema[byID, model.Report]())
	g.Get("bySlug", "/by-slug/{slug}", func(r *route.Context) error {
		out, e := c.report.Get(r.Context(), 0, r.Param[string]("slug"))
		return write(r, out, e)
	}).Summary("Read a report by slug").SkipPermission().Schema(route.TypedSchema[bySlug, model.Report]())
	g.Post("create", "/definitions", body(func(ctx context.Context, d model.Definition) (*model.Report, error) { return c.report.Save(ctx, 0, d) })).Meta(aula.AdminAPIRequireApproval, true).Summary("Create a report").Use(audit).Schema(route.TypedSchema[model.Definition, model.Report]())
	g.Put("edit", "/definitions/{id}", func(r *route.Context) error {
		if r.Param[uint64]("id") == 0 {
			return r.Error(http.StatusBadRequest, "Invalid report ID")
		}
		return body(func(ctx context.Context, d model.Definition) (*model.Report, error) {
			return c.report.Save(ctx, r.Param[uint64]("id"), d)
		})(r)
	}).Meta(aula.AdminAPIRequireApproval, true).Summary("Update a report").Use(audit).Schema(route.TypedSchema[updateInput, model.Report]())
	g.Delete("delete", "/definitions/{id}", func(r *route.Context) error {
		if e := c.report.Delete(r.Context(), r.Param[uint64]("id")); e != nil {
			return e
		}
		return r.SendStatus(http.StatusNoContent)
	}).Summary("Delete a report").Status(http.StatusNoContent).Use(audit).Schema(route.TypedSchema[byID, empty]())
	g.Post("duplicate", "/definitions/{id}/duplicate", func(r *route.Context) error {
		v, e := c.report.Duplicate(r.Context(), r.Param[uint64]("id"))
		return write(r, v, e)
	}).Meta(aula.AdminAPIRequireApproval, true).Summary("Duplicate a report").Meta("labelKey", "report.action.duplicate").Use(audit).Schema(route.TypedSchema[byID, model.Report]())
	g.Post("query", "/query", body(c.report.Query)).Summary("Execute a report query").SkipPermission().Schema(route.TypedSchema[reportservice.QueryInput, reportservice.QueryOutput]())
	g.Post("snapshot", "/definitions/{id}/snapshot", func(r *route.Context) error {
		v, e := c.report.QueueSnapshot(r.Context(), r.Param[uint64]("id"))
		return write(r, v, e)
	}).Summary("Queue a report snapshot").Meta("labelKey", "report.action.snapshot").Use(audit).Schema(route.TypedSchema[byID, reportservice.SnapshotJob]())
	g.Get("snapshots", "/definitions/{id}/snapshots", func(r *route.Context) error {
		v, e := c.report.Snapshots(r.Context(), r.Param[uint64]("id"))
		return write(r, items[*model.ReportSnapshot]{v}, e)
	}).Summary("List report snapshot history").SkipPermission().Schema(route.TypedSchema[byID, items[*model.ReportSnapshot]]())
	g.Post("validateFormula", "/formula/validate", body(c.report.ValidateFormula)).Summary("Validate a report formula").SkipPermission().Schema(route.TypedSchema[reportservice.FormulaInput, reportservice.FormulaOutput]())
}
