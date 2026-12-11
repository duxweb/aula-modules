package reportservice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/formula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/robfig/cron/v3"
)

type Service struct {
	Kit           *aula.Kit
	snapCacheOnce sync.Once
	snapCache     *snapshotLRUCache
}

func New(kit *aula.Kit) *Service {
	return &Service{
		Kit:       kit,
		snapCache: newSnapshotLRUCache(maxSnapshotCacheEntries),
	}
}

func (s *Service) snapshotCache() *snapshotLRUCache {
	if s.snapCache != nil {
		return s.snapCache
	}
	s.snapCacheOnce.Do(func() {
		if s.snapCache == nil {
			s.snapCache = newSnapshotLRUCache(maxSnapshotCacheEntries)
		}
	})
	return s.snapCache
}

type DatasetsOutput struct {
	Items     []aula.ReportDataset `json:"items"`
	Functions []string             `json:"functions"`
}

func (s *Service) Datasets(ctx context.Context) (DatasetsOutput, error) {
	items, err := s.Kit.CollectReportDatasets(ctx)
	return DatasetsOutput{Items: items, Functions: formula.Functions()}, err
}

type ListInput struct {
	Keyword    string `json:"keyword,omitempty" query:"keyword"`
	Category   string `json:"category,omitempty" query:"category"`
	DatasetKey string `json:"dataset_key,omitempty" query:"dataset_key"`
	Mode       string `json:"mode,omitempty" query:"mode"`
	Page       int    `json:"page,omitempty" query:"page"`
	PageSize   int    `json:"page_size,omitempty" query:"page_size"`
}

type ListOutput struct {
	Items    []*model.Report `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
}

func reportMissing() error {
	return &aula.HTTPError{Status: 404, Code: "report_missing", Message: "Report not found"}
}

func invalid(message string, args ...any) error {
	return &aula.HTTPError{Status: 422, Code: "report_invalid", Message: fmt.Sprintf(message, args...)}
}

func visible(row *model.Report, a aula.ReportActor) bool {
	if a.Super || row.OwnerID == a.ID {
		return true
	}
	switch row.Visibility {
	case "all":
		return true
	case "roles":
		for _, id := range a.RoleIDs {
			if slices.Contains(row.RoleIDs, id) {
				return true
			}
		}
	}
	return false
}

// dataset returns the visible dataset expanded with the enabled relations.
func (s *Service) dataset(ctx context.Context, key string, joins []string) (aula.ReportDataset, error) {
	items, err := s.Kit.CollectReportDatasets(ctx)
	if err != nil {
		return aula.ReportDataset{}, err
	}
	for _, d := range items {
		if d.Key == key && s.Kit.ReportAllowed(ctx, d.Permission) {
			return aula.ExpandReportDataset(d, joins, items)
		}
	}
	return aula.ReportDataset{}, &aula.HTTPError{Status: 403, Code: "dataset_unavailable", Message: "Dataset is unavailable"}
}

func (s *Service) Get(ctx context.Context, id uint64, slug string) (*model.Report, error) {
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return nil, err
	}
	q := s.Kit.DB().Use[model.Report]().UsePrimary()
	if id > 0 {
		q = q.Where("ID", id)
	} else {
		q = q.Where("Slug", slug)
	}
	row, err := q.First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil || !visible(row, actor) {
		return nil, reportMissing()
	}
	if _, err = s.dataset(ctx, row.DatasetKey, row.Joins); err != nil {
		return nil, err
	}
	if !row.IsEnabled() && !s.Kit.ReportAllowed(ctx, "data.report.edit") {
		return nil, reportMissing()
	}
	return row, nil
}

func (s *Service) listVisible(ctx context.Context, in ListInput, published bool) ([]*model.Report, map[string]aula.ReportDataset, error) {
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return nil, nil, err
	}
	items, err := s.Kit.CollectReportDatasets(ctx)
	if err != nil {
		return nil, nil, err
	}
	datasets := map[string]aula.ReportDataset{}
	for _, d := range items {
		datasets[d.Key] = d
	}
	q := s.Kit.DB().Use[model.Report]().UsePrimary().OrderByDesc("ID")
	if published {
		q = q.Select("ID", "Name", "Slug", "Icon", "Publish", "DatasetKey", "Visibility", "OwnerID", "RoleIDs")
	} else {
		q = q.Select("ID", "DatasetKey", "Visibility", "OwnerID", "RoleIDs")
	}
	if published || !s.Kit.ReportAllowed(ctx, "data.report.edit") {
		q = q.Where("Enabled", true)
	}
	if in.Category != "" {
		q = q.Where("Category", in.Category)
	}
	if in.DatasetKey != "" {
		q = q.Where("DatasetKey", in.DatasetKey)
	}
	if in.Mode != "" {
		q = q.Where("Mode", in.Mode)
	}
	if key := strings.TrimSpace(in.Keyword); key != "" {
		q = q.Where(oro.Or(oro.Field("Name").Like("%"+key+"%"), oro.Field("Slug").Like("%"+key+"%")))
	}
	rows, err := q.Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	result := make([]*model.Report, 0)
	for _, row := range rows {
		if _, ok := datasets[row.DatasetKey]; ok && visible(row, actor) && (!published || row.Publish.Enabled) {
			result = append(result, row)
		}
	}
	return result, datasets, nil
}

func pageBounds(page, size, length int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if (page - 1) > length/size {
		return length, length
	}
	start := (page - 1) * size
	return start, min(length, start+size)
}

func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	rows, _, err := s.listVisible(ctx, in, false)
	if err != nil {
		return ListOutput{}, err
	}
	page, size := max(1, in.Page), in.PageSize
	if size < 1 {
		size = 20
	}
	size = min(size, 100)
	start, end := pageBounds(page, size, len(rows))
	pageRows := rows[start:end]
	if len(pageRows) == 0 {
		return ListOutput{[]*model.Report{}, int64(len(rows)), page, size}, nil
	}
	ids := make([]any, len(pageRows))
	for i, row := range pageRows {
		ids[i] = row.ID
	}
	fullRows, err := s.Kit.DB().Use[model.Report]().UsePrimary().Where(oro.Field("ID").In(ids...)).Get(ctx)
	if err != nil {
		return ListOutput{}, err
	}
	byID := make(map[uint64]*model.Report, len(fullRows))
	for _, row := range fullRows {
		if row != nil {
			byID[row.ID] = row
		}
	}
	items := make([]*model.Report, 0, len(pageRows))
	for _, row := range pageRows {
		if full := byID[row.ID]; full != nil {
			items = append(items, full)
		}
	}
	return ListOutput{items, int64(len(rows)), page, size}, nil
}

func (s *Service) PublishedPages(ctx context.Context) ([]aula.DynamicPage, error) {
	rows, ds, err := s.listVisible(ctx, ListInput{}, true)
	if err != nil {
		return nil, err
	}
	const moduleURL = "/admin/assets/data/pages/report/view.js"
	pages := make([]aula.DynamicPage, 0, len(rows))
	for _, row := range rows {
		if len(row.Slug) > 96 || !slugPattern.MatchString(row.Slug) {
			continue
		}
		parent := row.Publish.MenuParent
		if parent == "" {
			parent = "data.reports"
		}
		pages = append(pages, aula.DynamicPage{
			Name:       "data.report.published." + row.Slug,
			Path:       "/data/reports/v/" + row.Slug,
			Title:      row.Name,
			Icon:       row.Icon,
			Owner:      "data",
			ModuleURL:  moduleURL,
			Permission: ds[row.DatasetKey].Permission,
			InMenu:     true,
			MenuParent: parent,
			MenuSort:   row.Publish.MenuSort,
		})
	}
	return pages, nil
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
var columnName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func normalize(d *model.Definition) {
	d.Name = strings.TrimSpace(d.Name)
	d.Slug = strings.TrimSpace(d.Slug)
	if d.Mode == "" {
		d.Mode = "detail"
	}
	if d.Visibility == "" {
		d.Visibility = "all"
	}
	if d.Icon == "" {
		d.Icon = "chart-column"
	}
	if d.Enabled == nil {
		enabled := true
		d.Enabled = &enabled
	}
	if d.Refresh.Mode == "" {
		d.Refresh.Mode = "realtime"
	}
	if d.Refresh.CacheTTLSec == 0 {
		d.Refresh.CacheTTLSec = 60
	}
	if d.Refresh.RetainSnapshots == 0 {
		d.Refresh.RetainSnapshots = 7
	}
	if d.Refresh.Mode == "scheduled" && d.Refresh.CronExpr == "" {
		d.Refresh.CronExpr = "0 0 * * *"
	}
	if d.FilterMode == "" {
		d.FilterMode = "and"
	}
}

// parseReportSchedule also accepts timezone-prefixed cron expressions from API clients.
func parseReportSchedule(refresh model.RefreshConfig) (cron.Schedule, error) {
	expr := strings.TrimSpace(refresh.CronExpr)
	if strings.HasPrefix(expr, "TZ=") || strings.HasPrefix(expr, "CRON_TZ=") {
		prefix, body, ok := strings.Cut(expr, " ")
		if !ok || strings.TrimSpace(body) == "" {
			return nil, errors.New("expected a schedule after the timezone")
		}
		_, zone, _ := strings.Cut(prefix, "=")
		if zone == "" || refresh.Timezone != "" && refresh.Timezone != zone {
			return nil, errors.New("expected one schedule timezone")
		}
		refresh.Timezone, expr = zone, strings.TrimSpace(body)
	}
	if refresh.Timezone != "" {
		if _, err := time.LoadLocation(refresh.Timezone); err != nil {
			return nil, err
		}
		expr = "CRON_TZ=" + refresh.Timezone + " " + expr
	}
	return cron.ParseStandard(expr)
}

func validateSettings(d model.Definition) error {
	if d.Name == "" || utf8.RuneCountInString(d.Name) > 128 || len(d.Slug) > 96 || !slugPattern.MatchString(d.Slug) {
		return invalid("A name and a valid report slug are required")
	}
	if utf8.RuneCountInString(d.Description) > 255 || utf8.RuneCountInString(d.Category) > 64 || len(d.Icon) > 64 {
		return invalid("Description, category or icon exceeds the maximum length")
	}
	if !slices.Contains([]string{"all", "private", "roles"}, d.Visibility) || (d.Visibility == "roles" && (len(d.RoleIDs) == 0 || slices.Contains(d.RoleIDs, 0))) {
		return invalid("Invalid visibility or role IDs")
	}
	switch d.Refresh.Mode {
	case "cached":
		if d.Refresh.CacheTTLSec < 30 || d.Refresh.CacheTTLSec > 3600 {
			return invalid("Cache TTL must be 30–3600 seconds")
		}
	case "scheduled":
		if _, err := parseReportSchedule(d.Refresh); err != nil {
			return invalid("Invalid cron: %v", err)
		}
		if d.Refresh.RetainSnapshots < 1 || d.Refresh.RetainSnapshots > 1000 {
			return invalid("Snapshot retention must be 1–1000")
		}
	case "realtime":
	default:
		return invalid("Invalid refresh mode")
	}
	return nil
}

func updateValues(d model.Definition) oro.Map {
	return oro.Map{
		"Name": d.Name, "Slug": d.Slug, "Category": d.Category, "DatasetKey": d.DatasetKey,
		"Mode": d.Mode, "Description": d.Description, "Icon": d.Icon, "Columns": d.Columns,
		"Filters": d.Filters, "FilterMode": d.FilterMode, "RuntimeFilters": d.RuntimeFilters,
		"Views": d.Views, "Summary": d.Summary, "Chart": d.Chart, "Refresh": d.Refresh,
		"RoleIDs": d.RoleIDs, "Visibility": d.Visibility, "Publish": d.Publish, "Enabled": *d.Enabled,
	}
}

func (s *Service) Save(ctx context.Context, id uint64, d model.Definition) (*model.Report, error) {
	permission := "data.report.create"
	if id != 0 {
		permission = "data.report.edit"
	}
	if !s.Kit.ReportAllowed(ctx, permission) {
		return nil, aula.ReportPermissionDenied(permission)
	}
	normalize(&d)
	if err := validateSettings(d); err != nil {
		return nil, err
	}
	ds, err := s.dataset(ctx, d.DatasetKey, d.Joins)
	if err != nil {
		return nil, err
	}
	if _, err = compileDefinition(&model.Report{Definition: d}, ds); err != nil {
		return nil, err
	}
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return nil, err
	}
	row := &model.Report{Definition: d, OwnerID: actor.ID}
	if id != 0 {
		row, err = s.Get(ctx, id, "")
		if err != nil {
			return nil, err
		}
	}
	err = s.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		var err error
		if id == 0 {
			row, err = tx.Use[model.Report]().Create(ctx, row)
			return err
		}
		values := updateValues(d)
		if row.Refresh != d.Refresh {
			if d.Refresh.Mode == "scheduled" {
				baseline := time.Now().UTC().Truncate(time.Second)
				values["LastScheduledAt"] = &baseline
			} else {
				values["LastScheduledAt"] = nil
			}
		}
		n, err := tx.Use[model.Report]().Where("ID", id).Where("UpdatedAt", row.UpdatedAt).Update(ctx, values)
		if err != nil {
			return err
		}
		if n != 1 {
			return &aula.HTTPError{Status: 409, Code: "report_changed", Message: "Report changed; reload before saving"}
		}
		row, err = tx.Use[model.Report]().Where("ID", id).First(ctx)
		return err
	})
	if err != nil {
		if errors.Is(err, oro.ErrConflict) || errors.Is(err, oro.ErrConstraint) {
			other, lookupErr := s.Kit.DB().Use[model.Report]().Where("Slug", d.Slug).Select("ID").First(ctx)
			if lookupErr == nil && other != nil && other.ID != id {
				return nil, aula.FieldErrors("Report slug is already in use", map[string]string{"slug": "Choose a unique report slug"})
			}
		}
		return nil, err
	}
	if err := s.syncReportSchedule(ctx, row); err != nil {
		return row, err
	}
	return row, nil
}

func (s *Service) Delete(ctx context.Context, id uint64) error {
	if !s.Kit.ReportAllowed(ctx, "data.report.delete") {
		return aula.ReportPermissionDenied("data.report.delete")
	}
	row, err := s.Get(ctx, id, "")
	if err != nil {
		return err
	}
	if err := s.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		n, err := tx.Use[model.Report]().Where("ID", id).Where("UpdatedAt", row.UpdatedAt).Delete(ctx)
		if err != nil {
			return err
		}
		if n != 1 {
			return reportMissing()
		}
		_, err = tx.Use[model.ReportSnapshot]().Where("ReportID", id).Delete(ctx)
		return err
	}); err != nil {
		return err
	}
	return s.deleteReportSchedule(ctx, id)
}

func (s *Service) Duplicate(ctx context.Context, id uint64) (*model.Report, error) {
	if !s.Kit.ReportAllowed(ctx, "data.report.duplicate") {
		return nil, aula.ReportPermissionDenied("data.report.duplicate")
	}
	row, err := s.Get(ctx, id, "")
	if err != nil {
		return nil, err
	}
	d := row.Definition
	d.Name = string([]rune(d.Name)[:min(120, len([]rune(d.Name)))]) + " (copy)"
	d.Slug = strings.TrimRight(d.Slug[:min(len(d.Slug), 81)], "-") + "-copy-" + rand.Text()[:8]
	d.Slug = strings.ToLower(d.Slug)
	d.Publish.Enabled = false
	d.Visibility = "private"
	// Duplicating is a separate permission. The source is already visible and validated.
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return nil, err
	}
	created, err := s.Kit.DB().Use[model.Report]().Create(ctx, &model.Report{Definition: d, OwnerID: actor.ID})
	if err != nil {
		return nil, err
	}
	if err := s.syncReportSchedule(ctx, created); err != nil {
		return created, err
	}
	return created, nil
}

func hashOf(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Service) ScopeKey(ctx context.Context, key string, joins ...string) (string, error) {
	ds, err := s.dataset(ctx, key, joins)
	if err != nil {
		return "", err
	}
	return s.scope(ctx, ds)
}

// scope identifies whose rows a result may contain: the dataset's own data
// scope plus the scope of every joined dataset, since a joined target hides the
// attributes of rows outside its scope.
func (s *Service) scope(ctx context.Context, ds aula.ReportDataset) (string, error) {
	key, err := s.scopeOf(ctx, ds.DataScopeResource)
	if err != nil {
		return "", err
	}
	if ds.ViewerKey != "" {
		if key, err = hashOf([]string{key, ds.ViewerKey}); err != nil {
			return "", err
		}
	}
	joined := map[string]bool{}
	for _, f := range ds.Fields {
		if f.Relation != "" {
			joined[f.Relation] = true
		}
	}
	if len(joined) == 0 {
		return key, nil
	}
	items, err := s.Kit.CollectReportDatasets(ctx)
	if err != nil {
		return "", err
	}
	parts := []string{key}
	for _, rel := range ds.Relations {
		if !joined[rel.Key] {
			continue
		}
		resource, viewer := "", ""
		for _, item := range items {
			if item.Key == rel.Target {
				resource, viewer = item.DataScopeResource, item.ViewerKey
			}
		}
		target, err := s.scopeOf(ctx, resource)
		if err != nil {
			return "", err
		}
		parts = append(parts, rel.Key+"="+target+"|"+viewer)
	}
	return hashOf(parts)
}

func (s *Service) scopeOf(ctx context.Context, resource string) (string, error) {
	ds := aula.ReportDataset{DataScopeResource: resource}
	if ds.DataScopeResource == "" {
		return "all", nil
	}
	actorCtx, err := s.Kit.ReportContext(ctx)
	if err != nil {
		return "", err
	}
	grant, err := s.Kit.ResolveDataScope(actorCtx, ds.DataScopeResource)
	if err != nil {
		return "", err
	}
	if grant.Read == aula.ScopeAll {
		return "all", nil
	}
	type readGrant struct {
		Read          aula.DataScope `json:"read"`
		ActorID       uint64         `json:"actor_id,omitempty"`
		DepartmentID  uint64         `json:"department_id,omitempty"`
		DepartmentIDs []uint64       `json:"department_ids,omitempty"`
	}
	depts := slices.Clone(grant.DepartmentIDs)
	slices.Sort(depts)
	canonical := readGrant{
		Read:          grant.Read,
		ActorID:       grant.ActorID,
		DepartmentID:  grant.DepartmentID,
		DepartmentIDs: slices.Compact(depts),
	}
	return hashOf(canonical)
}
