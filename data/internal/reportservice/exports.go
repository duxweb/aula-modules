package reportservice

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	xlsx "github.com/duxweb/runa/crud/excelize"
	"github.com/duxweb/runa/storage"
	book "github.com/xuri/excelize/v2"
)

const exportLimit = 100000
const immediateLimit = 5000

var contentTypes = map[string]string{"csv": "text/csv; charset=utf-8", "json": "application/json", "xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}

type ExportInput struct {
	QueryInput
	Format string `json:"format"`
	Async  bool   `json:"async"`
}

type exportRequest struct {
	Input    QueryInput       `json:"input"`
	Query    aula.ReportQuery `json:"query"`
	Revision string           `json:"revision"`
}

type ExportFile struct {
	Reader            io.ReadCloser
	Name, ContentType string
	Size              int64
}

type temporaryExport struct{ *os.File }

func (f temporaryExport) Close() error { return errors.Join(f.File.Close(), os.Remove(f.Name())) }

func (s *Service) Export(ctx context.Context, in ExportInput) (*model.ReportExport, *ExportFile, error) {
	if !s.Kit.ReportAllowed(ctx, "data.export.create") {
		return nil, nil, aula.ReportPermissionDenied("data.export.create")
	}
	ctx, err := s.Kit.WithReportDatasets(ctx)
	if err != nil {
		return nil, nil, err
	}
	if in.Format == "" {
		in.Format = "xlsx"
	}
	if contentTypes[in.Format] == "" {
		return nil, nil, aula.FieldErrors("Unsupported export format", nil)
	}
	prep, err := s.Prepare(ctx, in.QueryInput)
	if err != nil {
		return nil, nil, err
	}
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return nil, nil, err
	}
	// Freeze the saved report reference even when selected by slug.
	if prep.Definition.ID != 0 {
		in.ReportID = prep.Definition.ID
		in.Slug = ""
	}
	in.Page, in.PageSize = 1, 200
	// Pin the same baseline the viewer would read, including for delayed jobs.
	if prep.Definition.ID != 0 && prep.Definition.Refresh.Mode == "scheduled" && in.SnapshotID == 0 && !in.Force && len(in.Filters)+len(in.Sort) == 0 && in.View == "" {
		q, e := s.snapshotQuery(prep)
		if e != nil {
			return nil, nil, e
		}
		snap, e := q.Select("ID").Where("Status", "succeeded").First(ctx)
		if e != nil {
			return nil, nil, e
		}
		if snap != nil {
			in.SnapshotID = snap.ID
		} else {
			result, e := s.Query(ctx, in.QueryInput)
			if e != nil {
				return nil, nil, e
			}
			in.SnapshotID = result.Meta.SnapshotID
		}
	}
	if !in.Async {
		queryCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
		defer cancel()
		first, lastID, hasLastID, err := s.exportFirstPage(queryCtx, prep, in.QueryInput)
		if err != nil {
			return nil, nil, err
		}
		if first.Total > exportLimit {
			return nil, nil, aula.FieldErrors("Export exceeds 100,000 rows", nil)
		}
		if first.Total <= immediateLimit {
			file, _, err := s.renderExport(queryCtx, prep, in, first, lastID, hasLastID, immediateLimit)
			return nil, file, err
		}
	}
	revision, err := prep.revision()
	if err != nil {
		return nil, nil, err
	}
	request, err := json.Marshal(exportRequest{in.QueryInput, prep.Query, revision})
	if err != nil {
		return nil, nil, err
	}
	row := &model.ReportExport{ReportName: prep.Definition.Name, ReportID: prep.Definition.ID, DatasetKey: prep.Query.DatasetKey, Format: in.Format, QuerySnapshot: string(request), ScopeKey: prep.ScopeKey, OwnerID: actor.ID, Status: "pending", ExpiresAt: time.Now().Add(7 * 24 * time.Hour)}
	if row.ReportName == "" {
		row.ReportName = row.DatasetKey
	}
	row, err = s.Kit.DB().Use[model.ReportExport]().Create(ctx, row)
	if err != nil {
		return nil, nil, err
	}
	job, err := s.enqueueExport(ctx, row.ID)
	if err != nil {
		_, updateErr := s.Kit.DB().Use[model.ReportExport]().Where("ID", row.ID).Where("Status", "pending").Update(context.WithoutCancel(ctx), oro.Map{"Status": "failed", "Error": err.Error()})
		return nil, nil, errors.Join(err, updateErr)
	}
	_, err = s.Kit.DB().Use[model.ReportExport]().Where("ID", row.ID).Update(context.WithoutCancel(ctx), oro.Map{"QueueJobID": job})
	row.QueueJobID = job
	return row, nil, err
}

func (s *Service) enqueueExport(ctx context.Context, id uint64) (string, error) {
	return s.Kit.DispatchScheduledTask(ctx, "data.report.generate_export", map[string]any{"export_id": strconv.FormatUint(id, 10)}, "data", "queue")
}

// Recover the database-to-queue handoff across a crash, including when the host uses the in-memory queue.
func (s *Service) recoverExports(ctx context.Context, now time.Time) error {
	if s.Kit.DB() == nil {
		return nil
	}
	stale := oro.And(oro.Field("Status").In("pending", "running"), oro.Field("UpdatedAt").Lt(now.Add(-15*time.Minute)), oro.Field("ExpiresAt").Gt(now))
	q := s.Kit.DB().Use[model.ReportExport]().UsePrimary().Where(stale)
	rows, err := q.Select("ID").OrderBy("UpdatedAt").Limit(100).Get(ctx)
	if err != nil {
		return err
	}
	var failures error
	for _, row := range rows {
		record := q.Where("ID", row.ID)
		n, e := record.Update(ctx, oro.Map{"Status": "pending", "UpdatedAt": now})
		if e != nil || n == 0 {
			failures = errors.Join(failures, e)
			continue
		}
		job, e := s.enqueueExport(ctx, row.ID)
		if e == nil {
			_, e = s.Kit.DB().Use[model.ReportExport]().Where("ID", row.ID).Where("Status", "pending").Update(ctx, oro.Map{"QueueJobID": job})
		}
		failures = errors.Join(failures, e)
	}
	return failures
}

// keysetExportOrder reports whether an ungrouped detail export can paginate by
// primary key (`id > lastID` or `id < lastID`) without altering row ordering.
func keysetExportOrder(p *PreparedQuery) (string, bool) {
	if p == nil || p.Query.Mode != "detail" || len(p.Query.GroupBy) > 0 {
		return "", false
	}
	var op string
	switch len(p.Query.Sort) {
	case 0:
		switch p.dataset.DefaultSort {
		case "", "id":
			op = "gt"
		case "-id":
			op = "lt"
		default:
			return "", false
		}
	case 1:
		switch p.Query.Sort[0] {
		case "id":
			op = "gt"
		case "-id":
			op = "lt"
		default:
			return "", false
		}
	default:
		return "", false
	}
	for _, f := range p.dataset.Fields {
		if f.Name == "id" {
			if !f.Filterable || f.Type != "number" {
				return "", false
			}
			if len(f.Operators) > 0 && !slices.Contains(f.Operators, op) {
				return "", false
			}
			return op, true
		}
	}
	return "", false
}

func (s *Service) executeKeysetExportPage(ctx context.Context, p *PreparedQuery, op string, lastID any, hasLastID bool, size int) (*aula.ReportResult, any, bool, error) {
	q := p.Query
	q.WithTotals = false
	q.Page = 1
	q.PageSize = size
	if !slices.Contains(q.Fields, "id") {
		q.Fields = append(slices.Clone(q.Fields), "id")
	}
	if hasLastID {
		q.AndFilters = append(slices.Clone(q.AndFilters), aula.ReportFilter{
			Field:    "id",
			Operator: op,
			Value:    lastID,
		})
	}
	r, err := s.Kit.QueryReportDataset(ctx, q)
	if err != nil {
		return nil, nil, false, err
	}
	if r == nil {
		return nil, nil, false, invalid("Dataset returned no result")
	}
	var nextID any
	var hasNext bool
	if len(r.Rows) > 0 {
		if idVal, ok := r.Rows[len(r.Rows)-1]["id"]; ok && idVal != nil {
			nextID = idVal
			hasNext = true
		}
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
			return nil, nil, false, invalid("Formula evaluation: %v", err)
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
	return out, nextID, hasNext, nil
}

func (s *Service) exportFirstPage(ctx context.Context, p *PreparedQuery, in QueryInput) (*aula.ReportResult, any, bool, error) {
	if in.SnapshotID == 0 {
		if op, ok := keysetExportOrder(p); ok {
			return s.executeKeysetExportPage(ctx, p, op, nil, false, 200)
		}
	}
	res, err := s.exportPage(ctx, p, in, 1)
	return res, nil, false, err
}

func (s *Service) exportPage(ctx context.Context, p *PreparedQuery, in QueryInput, page int) (*aula.ReportResult, error) {
	if in.SnapshotID != 0 {
		if p.Definition.ID == 0 || p.Definition.Refresh.Mode != "scheduled" || len(in.Filters)+len(in.Sort) > 0 || in.View != "" {
			return nil, invalid("Historical snapshots require the saved query")
		}
		q, err := s.snapshotQuery(p)
		if err != nil {
			return nil, err
		}
		snap, err := q.Select("ID", "UpdatedAt", "GeneratedAt").Where("ID", in.SnapshotID).Where("Status", "succeeded").First(ctx)
		if err != nil {
			return nil, err
		}
		if snap == nil {
			return nil, reportMissing()
		}
		data, err := s.decodeSnapshot(ctx, snap)
		if err != nil {
			return nil, err
		}
		// Snapshot payloads contain the complete result and can be encoded in one pass.
		if data.Total != int64(len(data.Rows)) {
			return nil, invalid("Snapshot is incomplete")
		}
		return data, nil
	}
	return s.executePage(ctx, p, page, 200, false)
}

func (s *Service) renderExport(ctx context.Context, p *PreparedQuery, in ExportInput, first *aula.ReportResult, lastID any, hasLastID bool, limit int64) (out *ExportFile, count int64, err error) {
	f, err := os.CreateTemp("", "aula-report-*")
	if err != nil {
		return nil, 0, err
	}
	tmp := temporaryExport{f}
	defer func() {
		if err != nil {
			_ = tmp.Close()
		}
	}()
	writer := csv.NewWriter(f)
	var jsonBuf *bufio.Writer
	var jsonEnc *json.Encoder
	var workbook *book.File
	var sheet *book.StreamWriter
	table := crud.ExportTable{}
	for _, col := range first.Columns {
		table.Headers = append(table.Headers, col.Label)
	}
	switch in.Format {
	case "xlsx":
		if first.Total > immediateLimit {
			workbook = book.NewFile()
			defer workbook.Close()
			sheet, err = workbook.NewStreamWriter(workbook.GetSheetName(0))
			if err != nil {
				return nil, 0, err
			}
			headers := make([]any, len(table.Headers))
			for i, h := range table.Headers {
				headers[i] = crud.SafeExportText(h)
			}
			if err = sheet.SetRow("A1", headers); err != nil {
				return nil, 0, err
			}
		}
	case "csv":
		header := make([]string, len(table.Headers))
		for i, v := range table.Headers {
			header[i] = crud.SafeExportText(v)
		}
		if err = writer.Write(header); err != nil {
			return nil, 0, err
		}
	case "json":
		jsonBuf = bufio.NewWriterSize(f, 64<<10)
		jsonEnc = json.NewEncoder(jsonBuf)
		if _, err = jsonBuf.WriteString("["); err != nil {
			return nil, 0, err
		}
	}
	keysetOp, useKeyset := "", false
	if in.SnapshotID == 0 {
		keysetOp, useKeyset = keysetExportOrder(p)
	}
	batch := first
	for page := 1; ; page++ {
		if err = ctx.Err(); err != nil {
			return nil, 0, err
		}
		if first.Total > limit || count+int64(len(batch.Rows)) > limit {
			return nil, 0, aula.FieldErrors("Export row limit exceeded", nil)
		}
		for _, row := range batch.Rows {
			switch in.Format {
			case "json":
				if count > 0 {
					if err = jsonBuf.WriteByte(','); err != nil {
						return nil, 0, err
					}
				}
				if err = jsonEnc.Encode(row); err != nil {
					return nil, 0, err
				}
			case "csv":
				record := make([]string, len(first.Columns))
				for i, col := range first.Columns {
					if v := row[col.Name]; v != nil {
						record[i] = fmt.Sprint(crud.SafeExportValue(v))
					}
				}
				if err = writer.Write(record); err != nil {
					return nil, 0, err
				}
			case "xlsx":
				record := make([]any, len(first.Columns))
				for i, col := range first.Columns {
					record[i] = row[col.Name]
				}
				if sheet == nil {
					table.Rows = append(table.Rows, record)
				} else {
					for i, v := range record {
						record[i] = crud.SafeExportValue(v)
					}
					if err = sheet.SetRow("A"+strconv.FormatInt(count+2, 10), record); err != nil {
						return nil, 0, err
					}
				}
			}
			count++
		}
		if len(batch.Rows) == 0 || count >= first.Total {
			break
		}
		if useKeyset && hasLastID {
			remaining := int(first.Total - count)
			pageSize := min(200, remaining)
			batch, lastID, hasLastID, err = s.executeKeysetExportPage(ctx, p, keysetOp, lastID, true, pageSize)
		} else {
			batch, err = s.exportPage(ctx, p, in.QueryInput, page+1)
		}
		if err != nil {
			return nil, 0, err
		}
	}
	switch in.Format {
	case "json":
		if _, err = jsonBuf.WriteString("]"); err == nil {
			err = jsonBuf.Flush()
		}
	case "csv":
		writer.Flush()
		err = writer.Error()
	case "xlsx":
		if sheet != nil {
			if err = sheet.Flush(); err == nil {
				err = workbook.Write(f)
			}
			break
		}
		var data []byte
		data, _, err = xlsx.Encode(table)
		if err == nil {
			_, err = f.Write(data)
		}
	}
	if err != nil {
		return nil, 0, err
	}
	if err = ctx.Err(); err != nil {
		return nil, 0, err
	}
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, 0, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, 0, err
	}
	name := p.Definition.Slug
	if name == "" {
		name = "report"
	}
	return &ExportFile{tmp, name + "." + in.Format, contentTypes[in.Format], size}, count, nil
}

func (s *Service) reopenExport(ctx context.Context, row *model.ReportExport) (*PreparedQuery, QueryInput, error) {
	var req exportRequest
	if err := json.Unmarshal([]byte(row.QuerySnapshot), &req); err != nil {
		return nil, req.Input, err
	}
	p, err := s.Prepare(ctx, req.Input)
	if err != nil {
		return nil, req.Input, err
	}
	revision, err := p.revision()
	if err != nil {
		return nil, req.Input, err
	}
	if p.ScopeKey != row.ScopeKey || p.Query.DatasetKey != row.DatasetKey || req.Revision != revision {
		return nil, req.Input, &aula.HTTPError{Status: 403, Message: "Report definition or data scope has changed"}
	}
	return p, req.Input, nil
}

func (s *Service) generateExport(ctx context.Context, id uint64) (err error) {
	db := s.Kit.DB()
	row, err := db.Use[model.ReportExport]().UsePrimary().Where("ID", id).First(ctx)
	if err != nil || row == nil {
		return err
	}
	if !row.ExpiresAt.After(time.Now()) {
		return nil
	}
	if row.Status == "succeeded" {
		return s.notifyExport(ctx, row)
	}
	// Each attempt has a private storage path so a delayed worker cannot overwrite the retried file.
	path := fmt.Sprintf("reports/%d/%d-%s.%s", row.OwnerID, id, rand.Text(), row.Format)
	claim := db.Use[model.ReportExport]().Where("ID", id).Where(oro.Field("Status").In("pending", "failed"))
	claimed, err := claim.Update(ctx, oro.Map{"Status": "running", "FilePath": path, "Error": ""})
	if err != nil || claimed == 0 {
		return err
	}
	attempt := db.Use[model.ReportExport]().Where("ID", id).Where("Status", "running").Where("FilePath", path)
	started := time.Now()
	defer func() {
		if err != nil {
			_, saveErr := attempt.Update(context.WithoutCancel(ctx), oro.Map{"Status": "failed", "Error": err.Error(), "DurationMs": time.Since(started).Milliseconds()})
			err = errors.Join(err, saveErr)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	authorized, err := s.Kit.WithReportActor(ctx, row.OwnerID)
	if err != nil {
		return err
	}
	if !s.Kit.ReportAllowed(authorized, "data.export.create") {
		return aula.ReportPermissionDenied("data.export.create")
	}
	prep, input, err := s.reopenExport(authorized, row)
	if err != nil {
		return err
	}
	first, lastID, hasLastID, err := s.exportFirstPage(authorized, prep, input)
	if err != nil {
		return err
	}
	f, count, err := s.renderExport(authorized, prep, ExportInput{QueryInput: input, Format: row.Format}, first, lastID, hasLastID, exportLimit)
	if err != nil {
		return err
	}
	defer f.Reader.Close()
	disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return err
	}
	if row.FilePath != "" {
		if err = disk.Delete(ctx, row.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err = disk.Put(ctx, path, f.Reader, storage.ContentType(f.ContentType)); err != nil {
		return errors.Join(err, disk.Delete(context.WithoutCancel(ctx), path))
	}
	n, err := attempt.Update(ctx, oro.Map{"Status": "succeeded", "FileSize": f.Size, "RowCount": count, "DurationMs": time.Since(started).Milliseconds()})
	if n == 0 || err != nil {
		return errors.Join(err, disk.Delete(context.WithoutCancel(ctx), path))
	}
	return s.notifyExport(ctx, row)
}

func (s *Service) notifyExport(ctx context.Context, row *model.ReportExport) error {
	return s.Kit.Notify(ctx, aula.Notice{Recipients: []string{strconv.FormatUint(row.OwnerID, 10)}, Kind: aula.NoticeSuccess, Title: "Report export ready", TitleKey: "report.notice.exportReady", Body: row.ReportName, BodyKey: "report.notice.exportBody", Params: map[string]string{"name": row.ReportName}, Key: fmt.Sprintf("report-export-%d", row.ID), Link: fmt.Sprintf("/data/exports?id=%d", row.ID)})
}

type ExportList struct {
	Items    []*model.ReportExport `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
}

func (s *Service) Exports(ctx context.Context, page, size int, id uint64) (ExportList, error) {
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return ExportList{}, err
	}
	if size < 1 || size > 200 {
		size = 20
	}
	page = max(1, min(page, 10000000))
	q := s.Kit.DB().Use[model.ReportExport]().Where("OwnerID", actor.ID)
	if id != 0 {
		q = q.Where("ID", id)
	}
	total, err := q.Count(ctx)
	if err != nil {
		return ExportList{}, err
	}
	rows, err := q.OrderByDesc("ID").Offset((page - 1) * size).Limit(size).Get(ctx)
	return ExportList{rows, total, page, size}, err
}

func (s *Service) ownedExport(ctx context.Context, id uint64) (*model.ReportExport, error) {
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.Kit.DB().Use[model.ReportExport]().UsePrimary().Where("ID", id).Where("OwnerID", actor.ID).First(ctx)
	if row == nil && err == nil {
		err = &aula.HTTPError{Status: 404, Message: "Export not found"}
	}
	return row, err
}

func (s *Service) Download(ctx context.Context, id uint64) (*ExportFile, error) {
	row, err := s.ownedExport(ctx, id)
	if err != nil {
		return nil, err
	}
	if row.Status != "succeeded" || !row.ExpiresAt.After(time.Now()) {
		return nil, &aula.HTTPError{Status: 410, Message: "Export is unavailable"}
	}
	if !s.Kit.ReportAllowed(ctx, "data.export.create") {
		return nil, aula.ReportPermissionDenied("data.export.create")
	}
	if _, _, err = s.reopenExport(ctx, row); err != nil {
		return nil, err
	}
	disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return nil, err
	}
	r, _, err := disk.Get(ctx, row.FilePath)
	if err != nil {
		return nil, err
	}
	return &ExportFile{r, fmt.Sprintf("report-%d.%s", row.ID, row.Format), contentTypes[row.Format], row.FileSize}, nil
}

func (s *Service) removeExport(ctx context.Context, row *model.ReportExport) error {
	if row.FilePath != "" {
		disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
		if err != nil {
			return err
		}
		if err = disk.Delete(ctx, row.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	_, err := s.Kit.DB().Use[model.ReportExport]().Where("ID", row.ID).Delete(ctx)
	return err
}

func (s *Service) DeleteExport(ctx context.Context, id uint64) error {
	row, err := s.ownedExport(ctx, id)
	if err != nil {
		return err
	}
	// Claim the record before removing the object. A worker finishing an already
	// cancelled export deletes its unpublished file after its conditional update.
	q := s.Kit.DB().Use[model.ReportExport]().Where("ID", id).Where("OwnerID", row.OwnerID)
	if _, err = q.Update(ctx, oro.Map{"Status": "deleting"}); err != nil {
		return err
	}
	row, err = q.First(ctx)
	if err != nil || row == nil {
		return err
	}
	return s.removeExport(ctx, row)
}

func (s *Service) cleanupExports(ctx context.Context) error {
	var cursor uint64
	var errs []error
	now := time.Now()
	for {
		rows, err := s.Kit.DB().Use[model.ReportExport]().
			Where(oro.Field("ExpiresAt").Lte(now)).
			Where(oro.Field("ID").Gt(cursor)).
			OrderBy("ID").
			Limit(100).
			Get(ctx)
		if err != nil {
			errs = append(errs, err)
			break
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			cursor = row.ID
			if err = s.removeExport(ctx, row); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
