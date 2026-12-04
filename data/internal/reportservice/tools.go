package reportservice

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/ai/tool"
)

type aiQuery struct {
	ReportID   uint64                  `json:"report_id,omitempty"`
	Slug       string                  `json:"slug,omitempty"`
	DatasetKey string                  `json:"dataset_key,omitempty"`
	Joins      []string                `json:"joins,omitempty"`
	Mode       string                  `json:"mode,omitempty"`
	Fields     []string                `json:"fields,omitempty"`
	Filters    []aula.ReportFilter     `json:"filters,omitempty"`
	FilterMode string                  `json:"filter_mode,omitempty"`
	GroupBy    []string                `json:"group_by,omitempty"`
	TimeBucket string                  `json:"time_bucket,omitempty"`
	Metrics    []aula.ReportMetricSpec `json:"metrics,omitempty"`
	Formulas   []model.ColumnConfig    `json:"formulas,omitempty"`
	Sort       []string                `json:"sort,omitempty"`
	Page       int                     `json:"page,omitempty"`
	PageSize   int                     `json:"page_size,omitempty"`
}

func (in aiQuery) input() QueryInput {
	q := QueryInput{ReportID: in.ReportID, Slug: in.Slug, Sort: in.Sort, Filters: in.Filters, Page: in.Page, PageSize: in.PageSize, Formulas: in.Formulas}
	if in.DatasetKey != "" {
		q.Query = &aula.ReportQuery{DatasetKey: in.DatasetKey, Joins: in.Joins, Mode: in.Mode, Fields: in.Fields, Filters: in.Filters, FilterMode: in.FilterMode, Metrics: in.Metrics, GroupBy: in.GroupBy, TimeBucket: in.TimeBucket, WithTotals: true}
		q.Filters = nil
	}
	return q
}

type aiSave struct {
	ID         uint64           `json:"id,omitempty"`
	Definition model.Definition `json:"definition"`
}

type aiSaveOutput struct {
	ID   uint64 `json:"id"`
	Slug string `json:"slug"`
	Path string `json:"path"`
}

type aiExport struct {
	aiQuery
	Format string `json:"format,omitempty"`
}

func registerReportTool[I, O any](s *Service, name, description, permission, labelKey string, risk tool.Risk, handler func(context.Context, I) (O, error)) error {
	return s.Kit.RegisterTool(tool.Define[I, O]{Name: name, Description: description, Permission: permission, Risk: risk, Handler: func(ctx context.Context, in I) (O, error) {
		var zero O
		ctx, err := s.Kit.ReportContext(ctx)
		if err != nil {
			return zero, err
		}
		if !s.Kit.ReportAllowed(ctx, permission) {
			return zero, aula.ReportPermissionDenied(permission)
		}
		return handler(ctx, in)
	}}, aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "data", Label: description, LabelKey: labelKey, RequireApproval: risk == tool.Write})
}

func (s *Service) RegisterTools() error {
	const list = "data.report.list"
	if err := registerReportTool(s, "data.reports.datasets", "Discover permitted report datasets, fields, aggregates, operators, formula functions and relations. Enabling a relation in joins adds its columns, named <relation>__<field>, as dimensions", list, "report.tool.datasets", tool.Read, func(ctx context.Context, _ struct{}) (DatasetsOutput, error) { return s.Datasets(ctx) }); err != nil {
		return err
	}
	if err := registerReportTool(s, "data.reports.list", "List visible reports, publication state and refresh configuration", list, "report.tool.list", tool.Read, s.List); err != nil {
		return err
	}
	if err := registerReportTool(s, "data.reports.query", "Query a saved report by ID or slug, or group and aggregate an allowed dataset with filters and formulas. Returns up to 50 rows and totals.", list, "report.tool.query", tool.Read, func(ctx context.Context, in aiQuery) (QueryOutput, error) {
		q := in.input()
		if q.PageSize <= 0 || q.PageSize > 50 {
			q.PageSize = 50
		}
		return s.Query(ctx, q)
	}); err != nil {
		return err
	}
	if err := registerReportTool(s, "data.reports.save", "Create or edit a report. Set publish.enabled and publish.menu_parent to publish a menu page. Set refresh.mode to scheduled for recurring snapshots.", "data.report.create", "report.tool.save", tool.Write, func(ctx context.Context, in aiSave) (aiSaveOutput, error) {
		r, err := s.Save(ctx, in.ID, in.Definition)
		if err != nil {
			return aiSaveOutput{}, err
		}
		return aiSaveOutput{r.ID, r.Slug, "/data/reports/v/" + r.Slug}, nil
	}); err != nil {
		return err
	}
	return registerReportTool(s, "data.reports.export", "Queue an XLSX, CSV or JSON export of a saved report or an ad hoc dataset query.", "data.export.create", "report.tool.export", tool.Write, func(ctx context.Context, in aiExport) (*model.ReportExport, error) {
		row, _, err := s.Export(ctx, ExportInput{QueryInput: in.input(), Format: in.Format, Async: true})
		return row, err
	})
}
