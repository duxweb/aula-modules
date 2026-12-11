package reportservice

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/lock"
)

const (
	snapshotLimit           = 100000
	maxSnapshotCacheEntries = 16
)

type snapshotCacheKey struct {
	id        uint64
	updatedAt int64
}

type snapshotCacheItem struct {
	key  snapshotCacheKey
	data *aula.ReportResult
}

type snapshotLRUCache struct {
	mu      sync.Mutex
	maxSize int
	items   map[snapshotCacheKey]*list.Element
	order   *list.List
}

func newSnapshotLRUCache(maxSize int) *snapshotLRUCache {
	if maxSize <= 0 {
		maxSize = maxSnapshotCacheEntries
	}
	return &snapshotLRUCache{
		maxSize: maxSize,
		items:   make(map[snapshotCacheKey]*list.Element, maxSize),
		order:   list.New(),
	}
}

func (c *snapshotLRUCache) get(key snapshotCacheKey) (*aula.ReportResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(elem)
	return elem.Value.(*snapshotCacheItem).data, true
}

func (c *snapshotLRUCache) put(key snapshotCacheKey, data *aula.ReportResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.items[key]; ok {
		c.order.MoveToFront(elem)
		elem.Value.(*snapshotCacheItem).data = data
		return
	}
	elem := c.order.PushFront(&snapshotCacheItem{key: key, data: data})
	c.items[key] = elem
	for c.order.Len() > c.maxSize {
		tail := c.order.Back()
		if tail == nil {
			break
		}
		c.order.Remove(tail)
		delete(c.items, tail.Value.(*snapshotCacheItem).key)
	}
}

func (s *Service) decodeSnapshot(ctx context.Context, snap *model.ReportSnapshot) (*aula.ReportResult, error) {
	key := snapshotCacheKey{id: snap.ID, updatedAt: snap.UpdatedAt.UnixNano()}
	if cached, ok := s.snapshotCache().get(key); ok {
		return cached, nil
	}
	payload := snap.Payload
	if len(payload) == 0 {
		row, err := s.Kit.DB().Use[model.ReportSnapshot]().UsePrimary().Select("Payload", "UpdatedAt").Where("ID", snap.ID).First(ctx)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, reportMissing()
		}
		payload = row.Payload
		if !row.UpdatedAt.IsZero() {
			key.updatedAt = row.UpdatedAt.UnixNano()
		}
	}
	var data aula.ReportResult
	if err := json.Unmarshal(payload, &data); err != nil {
		return nil, err
	}
	s.snapshotCache().put(key, &data)
	return &data, nil
}

// revision includes dataset metadata so a removed field cannot survive in cached data.
func (p *PreparedQuery) revision() (string, error) {
	return hashOf([]any{p.Definition.Definition, p.dataset})
}

func (s *Service) snapshotQuery(p *PreparedQuery) (*oro.ModelQuery[model.ReportSnapshot], error) {
	rev, err := p.revision()
	if err != nil {
		return nil, err
	}
	return s.Kit.DB().Use[model.ReportSnapshot]().UsePrimary().Where("ReportID", p.Definition.ID).Where("Revision", rev).Where("ScopeKey", p.ScopeKey).OrderByDesc("ID"), nil
}

func (s *Service) Query(ctx context.Context, in QueryInput) (QueryOutput, error) {
	started := time.Now()
	ctx, err := s.Kit.WithReportDatasets(ctx)
	if err != nil {
		return QueryOutput{}, err
	}
	p, err := s.Prepare(ctx, in)
	if err != nil {
		return QueryOutput{}, err
	}
	mode := p.Definition.Refresh.Mode
	if p.Definition.ID == 0 {
		mode = "realtime"
	}
	temporary := mode == "scheduled" && (len(in.Filters) > 0 || in.View != "" || len(in.Sort) > 0)
	if in.SnapshotID != 0 && (mode != "scheduled" || temporary) {
		return QueryOutput{}, invalid("Historical snapshots require the saved query")
	}
	if mode == "scheduled" && !temporary && (!in.Force || in.SnapshotID != 0) {
		q, err := s.snapshotQuery(p)
		if err != nil {
			return QueryOutput{}, err
		}
		q = q.Select("ID", "UpdatedAt", "GeneratedAt").Where("Status", "succeeded")
		if in.SnapshotID != 0 {
			q = q.Where("ID", in.SnapshotID)
		}
		snapshot, err := q.First(ctx)
		if err != nil {
			return QueryOutput{}, err
		}
		if snapshot == nil && in.SnapshotID == 0 {
			// Materialize the first baseline for this reader's grant. Later cron
			// runs can resolve the same administrator and refresh their partition.
			key := fmt.Sprintf("report:snapshot:%d:%s", p.Definition.ID, p.ScopeKey)
			err = s.Kit.Locker().With(ctx, key, func(locked context.Context) error {
				var loadErr error
				snapshot, loadErr = q.First(locked)
				if snapshot != nil || loadErr != nil {
					return loadErr
				}
				snapshot, loadErr = s.writeSnapshot(locked, p, "manual")
				return loadErr
			}, lock.Wait(180*time.Second), lock.AutoRenew(true))
			if err != nil {
				return QueryOutput{}, err
			}
		}
		if snapshot != nil {
			decoded, err := s.decodeSnapshot(ctx, snapshot)
			if err != nil {
				return QueryOutput{}, err
			}
			start, end := pageBounds(p.Query.Page, p.Query.PageSize, len(decoded.Rows))
			paged := *decoded
			paged.Rows = slices.Clone(decoded.Rows[start:end])
			return QueryOutput{&paged, QueryMeta{Source: "snapshot", SnapshotID: snapshot.ID, GeneratedAt: snapshot.GeneratedAt, DurationMs: time.Since(started).Milliseconds()}}, nil
		}
		if in.SnapshotID != 0 {
			return QueryOutput{}, reportMissing()
		}
	}
	var cacheKey string
	if mode == "cached" {
		rev, err := p.revision()
		if err != nil {
			return QueryOutput{}, err
		}
		key, err := hashOf([]any{p.Definition.ID, p.ScopeKey, rev, p.Query})
		if err != nil {
			return QueryOutput{}, err
		}
		cacheKey = "report:" + key
		if !in.Force {
			pool, err := s.Kit.Cache().Of[QueryOutput]("")
			if err != nil {
				return QueryOutput{}, err
			}
			stored, ok, err := pool.Get(ctx, cacheKey)
			if err != nil {
				return QueryOutput{}, err
			}
			if ok {
				stored.Meta.Source = "cache"
				stored.Meta.DurationMs = time.Since(started).Milliseconds()
				return stored, nil
			}
		}
	}
	data, err := s.executePage(ctx, p, p.Query.Page, p.Query.PageSize, p.Query.WithTotals)
	if err != nil {
		return QueryOutput{}, err
	}
	result := QueryOutput{Data: data, Meta: QueryMeta{Source: "realtime", GeneratedAt: time.Now().UTC(), DurationMs: time.Since(started).Milliseconds(), Temporary: temporary}}
	if cacheKey != "" {
		pool, err := s.Kit.Cache().Of[QueryOutput]("")
		if err != nil {
			return QueryOutput{}, err
		}
		if err = pool.Set(ctx, cacheKey, result, time.Second*time.Duration(p.Definition.Refresh.CacheTTLSec)); err != nil {
			return QueryOutput{}, err
		}
	}
	return result, nil
}

func (s *Service) Snapshot(ctx context.Context, id uint64, trigger string) (*model.ReportSnapshot, error) {
	p, err := s.Prepare(ctx, QueryInput{ReportID: id})
	if err != nil {
		return nil, err
	}
	if p.Definition.Refresh.Mode != "scheduled" {
		return nil, invalid("Report does not use scheduled snapshots")
	}
	if !slices.Contains([]string{"manual", "cron", "ai"}, trigger) {
		return nil, invalid("Unknown snapshot trigger")
	}
	snapshot, err := s.writeSnapshot(ctx, p, trigger)
	// Readers may see other rows through the data scope, the viewer key or a
	// related dataset's scope; each of their partitions is refreshed as well.
	if err == nil && (trigger == "cron" || trigger == "manual") {
		err = s.refreshReaderSnapshots(ctx, p, trigger)
	}
	return snapshot, err
}

// refreshReaderSnapshots resolves each previously materialized reader with current permissions.
// An expired or changed grant cannot refresh a former partition.
func (s *Service) refreshReaderSnapshots(ctx context.Context, owner *PreparedQuery, trigger string) error {
	rows, err := s.Kit.DB().Use[model.ReportSnapshot]().UsePrimary().
		Select("ActorID", "ScopeKey").Where("ReportID", owner.Definition.ID).Where("Status", "succeeded").
		GroupBy("ActorID", "ScopeKey").Get(ctx)
	if err != nil {
		return err
	}
	refreshed := map[string]bool{owner.ScopeKey: true}
	var failures error
	for _, row := range rows {
		if row.ActorID == 0 || refreshed[row.ScopeKey] {
			continue
		}
		reader, err := s.Kit.WithReportActor(ctx, row.ActorID)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		plan, err := s.Prepare(reader, QueryInput{ReportID: owner.Definition.ID})
		if err != nil || plan.ScopeKey != row.ScopeKey || plan.Definition.Refresh.Mode != "scheduled" {
			continue
		}
		if _, err = s.writeSnapshot(reader, plan, trigger); err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		refreshed[row.ScopeKey] = true
	}
	return failures
}

func (s *Service) writeSnapshot(ctx context.Context, p *PreparedQuery, trigger string) (*model.ReportSnapshot, error) {
	id := p.Definition.ID
	actor, err := s.Kit.ReportActor(ctx)
	if err != nil {
		return nil, err
	}
	revision, err := p.revision()
	if err != nil {
		return nil, err
	}
	start := time.Now().UTC()
	snap := &model.ReportSnapshot{ActorID: actor.ID, ReportID: id, ScopeKey: p.ScopeKey, Revision: revision, Status: "running", Trigger: trigger, GeneratedAt: start}
	err = s.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		row, lookupErr := tx.Use[model.Report]().Where("ID", id).LockForUpdate().First(ctx)
		if lookupErr != nil {
			return lookupErr
		}
		if row == nil {
			return reportMissing()
		}
		current, lookupErr := hashOf([]any{row.Definition, p.dataset})
		if lookupErr != nil {
			return lookupErr
		}
		if current != revision {
			return invalid("Report changed before snapshot generation")
		}
		snap, lookupErr = tx.Use[model.ReportSnapshot]().Create(ctx, snap)
		return lookupErr
	})
	if err != nil {
		return nil, err
	}
	data, err := s.snapshotData(ctx, p)
	if err == nil {
		var raw []byte
		raw, err = json.Marshal(data)
		if err == nil {
			snap.Payload = json.RawMessage(raw)
			snap.RowCount = int64(len(data.Rows))
		}
	}
	snap.Status = "succeeded"
	if err != nil {
		snap.Status = "failed"
		snap.Payload = nil
		snap.Error = err.Error()
	}
	snap.DurationMs = time.Since(start).Milliseconds()
	snap.GeneratedAt = time.Now().UTC()
	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	n, updateErr := s.Kit.DB().Use[model.ReportSnapshot]().Where("ID", snap.ID).Update(finalCtx, oro.Map{"Status": snap.Status, "Error": snap.Error, "Payload": snap.Payload, "GeneratedAt": snap.GeneratedAt, "RowCount": snap.RowCount, "DurationMs": snap.DurationMs})
	if updateErr != nil {
		return nil, updateErr
	}
	if n == 0 {
		return nil, reportMissing()
	}
	if err != nil {
		return snap, err
	}
	return snap, s.prune(finalCtx, id, p.ScopeKey, p.Definition.Refresh.RetainSnapshots)
}

func (s *Service) snapshotData(ctx context.Context, p *PreparedQuery) (*aula.ReportResult, error) {
	const size = 200
	var result *aula.ReportResult
	for page := 1; ; page++ {
		r, err := s.executePage(ctx, p, page, size, page == 1)
		if err != nil {
			return nil, err
		}
		if r.Total > snapshotLimit {
			return nil, invalid("Snapshot limit is %d rows", snapshotLimit)
		}
		if page == 1 {
			result = r
		} else {
			result.Rows = append(result.Rows, r.Rows...)
		}
		if len(result.Rows) > snapshotLimit {
			return nil, invalid("Snapshot limit is %d rows", snapshotLimit)
		}
		if len(r.Rows) < size || int64(len(result.Rows)) >= r.Total {
			break
		}
	}
	result.Total = int64(len(result.Rows))
	return result, nil
}

func (s *Service) Snapshots(ctx context.Context, id uint64) ([]*model.ReportSnapshot, error) {
	p, err := s.Prepare(ctx, QueryInput{ReportID: id})
	if err != nil {
		return nil, err
	}
	q, err := s.snapshotQuery(p)
	if err != nil {
		return nil, err
	}
	return q.Select("ID", "ReportID", "Trigger", "Status", "GeneratedAt", "DurationMs", "RowCount", "Error").Where("Status", "succeeded").Get(ctx)
}

func (s *Service) prune(ctx context.Context, id uint64, scope string, retain int) error {
	if retain < 1 {
		retain = 7
	}
	q := s.Kit.DB().Use[model.ReportSnapshot]().UsePrimary().Where("ReportID", id).Where("ScopeKey", scope)
	// Keep the newest successes independently of a run of failed jobs.
	for _, status := range []string{"succeeded", "failed"} {
		cutoff, err := q.Where("Status", status).Select("ID").OrderByDesc("ID").Offset(retain).Limit(1).Get(ctx)
		if err != nil {
			return err
		}
		if len(cutoff) > 0 {
			if _, err = q.Where("Status", status).Where(oro.Field("ID").Lte(cutoff[0].ID)).Delete(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) CleanupSnapshots(ctx context.Context) error {
	// Also retire runs interrupted by a worker crash.
	_, err := s.Kit.DB().Use[model.ReportSnapshot]().Where("Status", "running").Where(oro.Field("GeneratedAt").Lt(time.Now().Add(-time.Hour))).Update(ctx, oro.Map{"Status": "failed", "Error": "Snapshot worker stopped before completion"})
	if err != nil {
		return err
	}
	reports, err := s.Kit.DB().Use[model.Report]().Select("ID", "Refresh").Get(ctx)
	if err != nil {
		return err
	}
	if len(reports) == 0 {
		return nil
	}
	retainByReport := make(map[uint64]int, len(reports))
	for _, d := range reports {
		retainByReport[d.ID] = d.Refresh.RetainSnapshots
	}
	rows, err := s.Kit.DB().Use[model.ReportSnapshot]().Select("ReportID", "ScopeKey").GroupBy("ReportID", "ScopeKey").Get(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		retain, ok := retainByReport[row.ReportID]
		if !ok {
			continue
		}
		if err = s.prune(ctx, row.ReportID, row.ScopeKey, retain); err != nil {
			return fmt.Errorf("report %d: %w", row.ReportID, err)
		}
	}
	return nil
}
