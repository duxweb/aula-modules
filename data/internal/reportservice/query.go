package reportservice

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/formula"
	"github.com/duxweb/aula-modules/data/internal/model"
)

type QueryInput struct {
	ReportID   uint64               `json:"report_id,omitempty"`
	Slug       string               `json:"slug,omitempty"`
	Draft      *model.Definition    `json:"draft,omitempty"`
	Query      *aula.ReportQuery    `json:"query,omitempty"`
	Columns    []model.ColumnConfig `json:"columns,omitempty"`
	Formulas   []model.ColumnConfig `json:"formulas,omitempty"`
	Filters    []aula.ReportFilter  `json:"filters,omitempty"`
	View       string               `json:"view,omitempty"`
	Page       int                  `json:"page,omitempty"`
	PageSize   int                  `json:"page_size,omitempty"`
	Sort       []string             `json:"sort,omitempty"`
	Force      bool                 `json:"force,omitempty"`
	SnapshotID uint64               `json:"snapshot_id,omitempty"`
}

type QueryMeta struct {
	SnapshotID  uint64    `json:"snapshot_id,omitempty"`
	Source      string    `json:"source"`
	GeneratedAt time.Time `json:"generated_at"`
	DurationMs  int64     `json:"duration_ms"`
	Temporary   bool      `json:"temporary,omitempty"`
}

type QueryOutput struct {
	Data *aula.ReportResult `json:"data"`
	Meta QueryMeta          `json:"meta"`
}

type PreparedQuery struct {
	Definition                *model.Report    `json:"definition"`
	Query                     aula.ReportQuery `json:"query"`
	ScopeKey                  string           `json:"scope_key"`
	dataset                   aula.ReportDataset
	columns                   []model.ColumnConfig
	rowProgram, totalsProgram formula.Program
	output                    []aula.ReportField
	drillVars                 []string
}

var drillVar = regexp.MustCompile(`\{(\w+)\}`)

func defaultColumns(d *model.Report, ds aula.ReportDataset) []model.ColumnConfig {
	var fields []string
	if d.Mode == "summary" {
		fields = slices.Clone(d.Summary.GroupBy)
		for _, m := range d.Summary.Metrics {
			fields = append(fields, m.Alias)
		}
	} else {
		for _, f := range ds.Fields {
			if f.DefaultVisible {
				fields = append(fields, f.Name)
			}
		}
		if len(fields) == 0 {
			for _, f := range ds.Fields {
				fields = append(fields, f.Name)
			}
		}
	}
	var cols []model.ColumnConfig
	for _, field := range fields {
		cols = append(cols, model.ColumnConfig{Kind: "field", Field: field, Key: field, Sortable: true})
	}
	return cols
}

func safeDrill(link string) bool {
	return link == "" || (strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//") && !strings.ContainsAny(link, "\\\r\n\t"))
}

func compileDefinition(d *model.Report, ds aula.ReportDataset) (*PreparedQuery, error) {
	p := &PreparedQuery{Definition: d, dataset: ds}
	q := aula.ReportQuery{DatasetKey: ds.Key, Mode: d.Mode, FilterMode: d.FilterMode, Filters: slices.Clone(d.Filters), Joins: slices.Clone(d.Joins), WithTotals: true}
	fields := map[string]aula.ReportField{}
	for _, f := range ds.Fields {
		fields[f.Name] = f
	}
	for _, name := range d.RuntimeFilters {
		if !fields[name].Filterable {
			return nil, invalid("Unknown or non-filterable runtime field %q", name)
		}
	}
	seenViews := map[string]bool{}
	for _, v := range d.Views {
		if v.Key == "" || seenViews[v.Key] {
			return nil, invalid("View keys must be unique and non-empty")
		}
		seenViews[v.Key] = true
	}
	base := fields
	if d.Mode == "summary" {
		q.GroupBy = slices.Clone(d.Summary.GroupBy)
		q.Metrics = slices.Clone(d.Summary.Metrics)
		q.TimeBucket = d.Summary.TimeBucket
		if len(q.Metrics) == 0 {
			return nil, invalid("Summary reports require a metric")
		}
		base = map[string]aula.ReportField{}
		for _, key := range q.GroupBy {
			if f, ok := fields[key]; ok {
				base[key] = f
			}
		}
		for _, m := range q.Metrics {
			label := m.Label
			if label == "" {
				label = m.Alias
			}
			f := aula.ReportField{Name: m.Alias, Label: label, Type: "number", Role: "metric", Sortable: true}
			if m.Op != "count" && m.Op != "count_distinct" {
				f.Format = fields[m.Field].Format
			}
			base[m.Alias] = f
		}
	}
	columns := slices.Clone(d.Columns)
	if len(columns) == 0 {
		columns = defaultColumns(d, ds)
	}
	keys := map[string]bool{}
	vars := slices.Sorted(maps.Keys(base))
	totalsVars := []string{}
	var rowSpecs, totalSpecs []formula.Spec
	for i := range columns {
		c := &columns[i]
		if c.Kind == "" {
			c.Kind = "field"
		}
		if c.Key == "" {
			c.Key = c.Field
		}
		if c.Kind == "field" && c.Field == "" {
			c.Field = c.Key
		}
		if !columnName.MatchString(c.Key) || keys[c.Key] || len(c.Key) > 96 {
			return nil, invalid("Invalid or duplicate column key %q", c.Key)
		}
		if !safeDrill(c.DrillLink) {
			return nil, invalid("Drill links must use an admin path")
		}
		keys[c.Key] = true
		f, ok := base[c.Field]
		switch c.Kind {
		case "field":
			if !ok {
				return nil, invalid("Unknown field or metric %q", c.Field)
			}
			if c.Key != c.Field {
				if _, exists := base[c.Key]; exists {
					return nil, invalid("Column alias conflicts with %q", c.Key)
				}
				vars = append(vars, c.Key)
			}
			if d.Mode == "detail" && !slices.Contains(q.Fields, c.Field) {
				q.Fields = append(q.Fields, c.Field)
			}
		case "formula":
			rowSpecs = append(rowSpecs, formula.Spec{Key: c.Key, Expression: c.Formula})
			f = aula.ReportField{Label: c.Key, Type: "number", Role: "metric"}
		default:
			return nil, invalid("Unknown column kind %q", c.Kind)
		}
		f.Name = c.Key
		if c.Label != "" {
			f.Label = c.Label
			f.LabelKey = ""
		}
		if c.Format != "" {
			f.Format = c.Format
		}
		if c.DrillLink != "" {
			f.DrillLink = c.DrillLink
		}
		f.Sortable = c.Kind == "field" && f.Sortable && c.Sortable
		if c.Visible == nil || *c.Visible {
			p.output = append(p.output, f)
			if c.DrillLink != "" {
				for _, match := range drillVar.FindAllStringSubmatch(c.DrillLink, -1) {
					name := match[1]
					if !slices.Contains(p.drillVars, name) {
						p.drillVars = append(p.drillVars, name)
					}
					if d.Mode == "detail" {
						if _, ok := fields[name]; ok && !slices.Contains(q.Fields, name) {
							q.Fields = append(q.Fields, name)
						}
					}
				}
			}
		}
		switch c.SummaryOp {
		case "", "none":
		case "formula":
			totalSpecs = append(totalSpecs, formula.Spec{Key: c.Key, Expression: c.SummaryFormula})
		case "count", "sum", "avg", "min", "max":
			if c.Kind != "field" || d.Mode != "detail" {
				return nil, invalid("Column summary operations require a detail field")
			}
			q.Metrics = append(q.Metrics, aula.ReportMetricSpec{Alias: c.Key, Field: c.Field, Op: c.SummaryOp})
		default:
			return nil, invalid("Unknown summary operation %q", c.SummaryOp)
		}
	}
	if len(p.output) == 0 {
		return nil, invalid("Select at least one visible column")
	}
	if d.Chart.Enabled {
		if d.Mode != "summary" || !slices.Contains([]string{"bar", "line", "area", "pie", "funnel"}, d.Chart.Type) || !keys[d.Chart.XField] || len(d.Chart.YFields) == 0 {
			return nil, invalid("Invalid chart type or axes")
		}
		for _, y := range d.Chart.YFields {
			if !keys[y] {
				return nil, invalid("Unknown chart field %q", y)
			}
		}
	}
	for _, m := range q.Metrics {
		totalsVars = append(totalsVars, m.Alias)
	}
	// Expose display aliases for summary metrics to footer expressions.
	if d.Mode == "summary" {
		for _, c := range columns {
			if c.Kind == "field" && slices.Contains(totalsVars, c.Field) && !slices.Contains(totalsVars, c.Key) {
				totalsVars = append(totalsVars, c.Key)
			}
		}
	}
	for _, f := range d.Summary.SummaryFormulas {
		if !columnName.MatchString(f.Key) {
			return nil, invalid("Invalid summary formula key")
		}
		totalSpecs = append(totalSpecs, formula.Spec{Key: f.Key, Expression: f.Formula})
	}
	var err error
	p.rowProgram, err = formula.Compile(rowSpecs, vars)
	if err != nil {
		return nil, invalid("Invalid formula: %v", err)
	}
	p.totalsProgram, err = formula.Compile(totalSpecs, totalsVars)
	if err != nil {
		return nil, invalid("Invalid summary formula: %v", err)
	}
	if d.Mode == "detail" {
		for _, name := range p.rowProgram.Variables() {
			if _, ok := fields[name]; ok && !slices.Contains(q.Fields, name) {
				q.Fields = append(q.Fields, name)
			}
		}
	}
	if err = aula.ValidateReportQuery(ds, q); err != nil {
		return nil, invalid("%v", err)
	}
	for _, v := range d.Views {
		check := q
		check.AndFilters = v.Filters
		if err = aula.ValidateReportQuery(ds, check); err != nil {
			return nil, invalid("View %q: %v", v.Key, err)
		}
	}
	p.columns = columns
	p.Query = q
	return p, nil
}

func (s *Service) Prepare(ctx context.Context, in QueryInput) (*PreparedQuery, error) {
	var d *model.Report
	var err error
	saved := in.ReportID != 0 || in.Slug != ""
	switch {
	case saved:
		if in.Draft != nil || in.Query != nil || len(in.Columns)+len(in.Formulas) > 0 {
			return nil, invalid("Choose one report source")
		}
		d, err = s.Get(ctx, in.ReportID, in.Slug)
		if err != nil {
			return nil, err
		}
		if !d.IsEnabled() {
			return nil, reportMissing()
		}
	case in.Draft != nil:
		if in.Query != nil {
			return nil, invalid("Choose one report source")
		}
		d = &model.Report{Definition: *in.Draft}
	case in.Query != nil:
		q := in.Query
		d = &model.Report{Definition: model.Definition{DatasetKey: q.DatasetKey, Joins: q.Joins, Mode: q.Mode, Filters: q.Filters, FilterMode: q.FilterMode, Summary: model.SummaryConfig{GroupBy: q.GroupBy, Metrics: q.Metrics, TimeBucket: q.TimeBucket}}}
		if len(in.Columns) > 0 {
			d.Columns = slices.Clone(in.Columns)
		} else if len(q.Fields) > 0 {
			for _, f := range q.Fields {
				d.Columns = append(d.Columns, model.ColumnConfig{Kind: "field", Field: f, Key: f, Sortable: true})
			}
		}
	default:
		return nil, invalid("A report, draft or dataset query is required")
	}
	if !saved {
		normalize(&d.Definition)
	}
	ds, err := s.dataset(ctx, d.DatasetKey, d.Joins)
	if err != nil {
		return nil, err
	}
	if !saved && len(in.Formulas) > 0 {
		if len(d.Columns) == 0 {
			d.Columns = defaultColumns(d, ds)
		}
		d.Columns = slices.Clone(d.Columns)
		for _, f := range in.Formulas {
			f.Kind = "formula"
			d.Columns = append(d.Columns, f)
		}
	}
	p, err := compileDefinition(d, ds)
	if err != nil {
		return nil, err
	}
	q := &p.Query
	if in.Query != nil {
		if err := aula.ValidateReportQuery(ds, *in.Query); err != nil {
			return nil, invalid("%v", err)
		}
		q.AndFilters = slices.Clone(in.Query.AndFilters)
		q.Page = in.Query.Page
		q.PageSize = in.Query.PageSize
		q.MaxRows = in.Query.MaxRows
		q.Sort = slices.Clone(in.Query.Sort)
		if in.Query.Mode != "summary" && len(in.Query.Metrics) > 0 {
			q.Metrics = in.Query.Metrics
		}
	}
	for _, f := range in.Filters {
		if in.Query == nil && !slices.Contains(d.RuntimeFilters, f.Field) {
			return nil, invalid("Filter %q is not enabled for this report", f.Field)
		}
	}
	q.AndFilters = append(q.AndFilters, in.Filters...)
	if in.View != "" {
		found := false
		for _, v := range d.Views {
			if v.Key == in.View {
				q.AndFilters = append(q.AndFilters, v.Filters...)
				found = true
				break
			}
		}
		if !found {
			return nil, invalid("Unknown view %q", in.View)
		}
	}
	if len(in.Sort) > 0 {
		q.Sort = nil
		for _, ordering := range in.Sort {
			key := strings.TrimPrefix(ordering, "-")
			found := false
			for _, c := range p.columns {
				if c.Key == key && c.Kind == "field" && c.Sortable {
					q.Sort = append(q.Sort, strings.TrimSuffix(ordering, key)+c.Field)
					found = true
					break
				}
			}
			if !found {
				return nil, invalid("Column %q is not sortable", key)
			}
		}
	}
	if in.Page != 0 {
		q.Page = in.Page
	}
	if in.PageSize != 0 {
		q.PageSize = in.PageSize
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 20
	}
	if err = aula.ValidateReportQuery(ds, *q); err != nil {
		return nil, invalid("%v", err)
	}
	p.ScopeKey, err = s.scope(ctx, ds)
	return p, err
}

func (s *Service) executePage(ctx context.Context, p *PreparedQuery, page, size int, withTotals bool) (*aula.ReportResult, error) {
	q := p.Query
	q.WithTotals = withTotals
	q.Page = page
	q.PageSize = size
	r, err := s.Kit.QueryReportDataset(ctx, q)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, invalid("Dataset returned no result")
	}
	out := &aula.ReportResult{Columns: p.output, Rows: make([]map[string]any, 0, len(r.Rows)), Total: r.Total}
	for _, src := range r.Rows {
		env := maps.Clone(src)
		if env == nil {
			env = map[string]any{}
		}
		for _, c := range p.columns {
			if c.Kind == "field" {
				env[c.Key] = src[c.Field]
			}
		}
		if err = p.rowProgram.Eval(env); err != nil {
			return nil, invalid("Formula evaluation: %v", err)
		}
		row := map[string]any{}
		for _, col := range p.output {
			row[col.Name] = env[col.Name]
		}
		for _, name := range p.drillVars {
			if _, exists := row[name]; !exists {
				if val, ok := env[name]; ok {
					row[name] = val
				}
			}
		}
		out.Rows = append(out.Rows, row)
	}
	if !withTotals {
		return out, nil
	}
	totals := maps.Clone(r.Totals)
	if totals == nil {
		totals = map[string]any{}
	}
	if q.Mode == "summary" {
		for _, c := range p.columns {
			if c.Kind == "field" {
				if value, ok := r.Totals[c.Field]; ok {
					totals[c.Key] = value
				}
			}
		}
	}
	if err = p.totalsProgram.Eval(totals); err != nil {
		return nil, invalid("Summary formula evaluation: %v", err)
	}
	out.Totals = map[string]any{}
	for _, col := range p.output {
		if value, ok := totals[col.Name]; ok {
			out.Totals[col.Name] = value
		}
	}
	for _, col := range p.Definition.Summary.SummaryFormulas {
		out.Totals[col.Key] = totals[col.Key]
	}
	return out, nil
}

type FormulaInput struct {
	Draft      *model.Definition `json:"draft,omitempty"`
	Expression string            `json:"expression,omitempty"`
	Variables  []string          `json:"variables,omitempty"`
	Layer      string            `json:"layer,omitempty"`
	Key        string            `json:"key,omitempty"`
}

type FormulaOutput struct {
	Valid bool   `json:"valid"`
	Error string `json:"error,omitempty"`
}

func (s *Service) ValidateFormula(ctx context.Context, in FormulaInput) (FormulaOutput, error) {
	vars := slices.Clone(in.Variables)
	if in.Draft != nil {
		d := *in.Draft
		normalize(&d)
		ds, err := s.dataset(ctx, d.DatasetKey, d.Joins)
		if err != nil {
			return FormulaOutput{}, err
		}
		if in.Expression == "" {
			_, err = compileDefinition(&model.Report{Definition: d}, ds)
			if err != nil {
				return FormulaOutput{Error: err.Error()}, nil
			}
			return FormulaOutput{Valid: true}, nil
		}
		baseVars := []string{}
		addVar := func(name string) {
			if name != "" && !slices.Contains(baseVars, name) {
				baseVars = append(baseVars, name)
			}
		}
		var specs []formula.Spec
		if in.Layer == "summary" {
			if d.Mode == "summary" {
				for _, m := range d.Summary.Metrics {
					addVar(m.Alias)
				}
				for _, c := range d.Columns {
					if c.Kind == "field" && c.Key != "" && slices.Contains(baseVars, c.Field) {
						addVar(c.Key)
					}
				}
			} else {
				for _, c := range d.Columns {
					if c.Kind == "field" && c.Key != "" && slices.Contains([]string{"count", "sum", "avg", "min", "max"}, c.SummaryOp) {
						addVar(c.Key)
					}
				}
			}
			for _, c := range d.Columns {
				if c.SummaryOp == "formula" && c.Key != "" && c.SummaryFormula != "" {
					specs = append(specs, formula.Spec{Key: c.Key, Expression: c.SummaryFormula})
				}
			}
			for _, f := range d.Summary.SummaryFormulas {
				if f.Key != "" && f.Formula != "" {
					specs = append(specs, formula.Spec{Key: f.Key, Expression: f.Formula})
				}
			}
		} else {
			if d.Mode == "detail" {
				for _, f := range ds.Fields {
					addVar(f.Name)
				}
			} else {
				for _, g := range d.Summary.GroupBy {
					addVar(g)
				}
				for _, m := range d.Summary.Metrics {
					addVar(m.Alias)
				}
			}
			for _, c := range d.Columns {
				if c.Kind == "field" && c.Key != "" && c.Key != c.Field {
					addVar(c.Key)
				} else if c.Kind == "formula" && c.Key != "" && c.Formula != "" {
					specs = append(specs, formula.Spec{Key: c.Key, Expression: c.Formula})
				}
			}
		}
		targetKey := in.Key
		if targetKey == "" {
			targetKey = "__draft__"
		}
		replaced := false
		for i := range specs {
			if specs[i].Key == targetKey {
				specs[i].Expression = in.Expression
				replaced = true
				break
			}
		}
		if !replaced {
			specs = append(specs, formula.Spec{Key: targetKey, Expression: in.Expression})
		}
		if _, err = formula.Compile(specs, baseVars); err != nil {
			return FormulaOutput{Error: err.Error()}, nil
		}
		return FormulaOutput{Valid: true}, nil
	}
	if err := formula.Validate(in.Expression, vars); err != nil {
		return FormulaOutput{Error: err.Error()}, nil
	}
	return FormulaOutput{Valid: true}, nil
}
