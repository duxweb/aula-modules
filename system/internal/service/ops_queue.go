package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/queue"
)

// QueueJobQuery filters persisted queue job records.
type QueueJobQuery struct {
	Queue    string
	Worker   string
	Status   string
	Keyword  string
	Page     int
	PageSize int
}

// QueueItemView merges event-declared metadata with live runa/queue counts.
type QueueItemView struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	LabelKey    string   `json:"label_key,omitempty"`
	Description string   `json:"description,omitempty"`
	Driver      string   `json:"driver"`
	Workers     []string `json:"workers"`
	Pending     int64    `json:"pending"`
	Delayed     int64    `json:"delayed"`
	Reserved    int64    `json:"reserved"`
	Failed      int64    `json:"failed"`
	Module      string   `json:"module,omitempty"`
}

// WorkerItemView merges event-declared metadata with live runa/queue worker stats.
type WorkerItemView struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	LabelKey    string   `json:"label_key,omitempty"`
	Description string   `json:"description,omitempty"`
	Queues      []string `json:"queues"`
	Concurrency int      `json:"concurrency"`
	Instances   int      `json:"instances"`
	Status      string   `json:"status"`
	Processed   int64    `json:"processed"`
	Succeeded   int64    `json:"succeeded"`
	Failed      int64    `json:"failed"`
	Retried     int64    `json:"retried"`
	Module      string   `json:"module,omitempty"`
}

// QueueSummaryView summarizes queue backlog, worker capacity, and 24h DB throughput.
type QueueSummaryView struct {
	TotalPending     int64   `json:"total_pending"`
	TotalDelayed     int64   `json:"total_delayed"`
	TotalReserved    int64   `json:"total_reserved"`
	TotalFailed      int64   `json:"total_failed"`
	WorkerGroups     int     `json:"worker_groups"`
	OnlineWorkers    int     `json:"online_workers"`
	TotalConcurrency int     `json:"total_concurrency"`
	Last1hTotal      int64   `json:"last_1h_total"`
	Last24hTotal     int64   `json:"last_24h_total"`
	Last24hSucceeded int64   `json:"last_24h_succeeded"`
	Last24hFailed    int64   `json:"last_24h_failed"`
	SuccessRate      float64 `json:"success_rate"`
	JobsPerMinute    float64 `json:"jobs_per_minute"`
	AvgDurationMs    int64   `json:"avg_duration_ms"`
	P95DurationMs    int64   `json:"p95_duration_ms"`
	HourlyProcessed  []int64 `json:"hourly_processed"`
	HourlyFailed     []int64 `json:"hourly_failed"`
}

// QueueOverview aggregates live queue/worker views with summary metrics.
type QueueOverview struct {
	Queues  []QueueItemView  `json:"queues"`
	Workers []WorkerItemView `json:"workers"`
	Summary QueueSummaryView `json:"summary"`
}

// QueueOverview combines live runa/queue QueueInfo + WorkerInfo, event definitions, and 24h DB metrics.
func (s *OpsService) QueueOverview(ctx context.Context) (*QueueOverview, error) {
	defs, err := s.kit.CollectQueueDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	qMeta := make(map[string]aula.QueueDefinition, len(defs.Queues))
	for _, q := range defs.Queues {
		qMeta[q.Name] = q
	}
	wMeta := make(map[string]aula.WorkerDefinition, len(defs.Workers))
	for _, w := range defs.Workers {
		wMeta[w.Name] = w
	}

	overview := &QueueOverview{
		Summary: QueueSummaryView{
			HourlyProcessed: make([]int64, 24),
			HourlyFailed:    make([]int64, 24),
		},
	}
	if s.kit.Queues() != nil {
		for _, info := range s.kit.Queues().QueueInfo(ctx) {
			meta := qMeta[info.Name]
			label := meta.Label
			if label == "" {
				label = info.Name
			}
			overview.Queues = append(overview.Queues, QueueItemView{
				Name:        info.Name,
				Label:       label,
				LabelKey:    meta.LabelKey,
				Description: meta.Description,
				Driver:      info.Driver,
				Workers:     info.Workers,
				Pending:     info.Pending,
				Delayed:     info.Delayed,
				Reserved:    info.Reserved,
				Failed:      info.Failed,
				Module:      meta.Module,
			})
			overview.Summary.TotalPending += info.Pending
			overview.Summary.TotalDelayed += info.Delayed
			overview.Summary.TotalReserved += info.Reserved
			overview.Summary.TotalFailed += info.Failed
		}
		for _, info := range s.kit.Queues().WorkerInfo(ctx) {
			meta := wMeta[info.Name]
			label := meta.Label
			if label == "" {
				label = info.Name
			}
			overview.Workers = append(overview.Workers, WorkerItemView{
				Name:        info.Name,
				Label:       label,
				LabelKey:    meta.LabelKey,
				Description: meta.Description,
				Queues:      info.Queues,
				Concurrency: info.Concurrency,
				Instances:   info.Instances,
				Status:      info.Status,
				Processed:   info.Processed,
				Succeeded:   info.Succeeded,
				Failed:      info.Failed,
				Retried:     info.Retried,
				Module:      meta.Module,
			})
			overview.Summary.WorkerGroups++
			overview.Summary.OnlineWorkers += info.Instances
			overview.Summary.TotalConcurrency += info.Concurrency
		}
	}
	if s.kit.DB() != nil {
		const (
			overviewChunkSize  = 1000
			maxDurationSamples = 4096
		)
		now := time.Now()
		since := now.Add(-24 * time.Hour)
		hourAgo := now.Add(-time.Hour)
		var durSum int64
		var durCount int64
		durations := make([]int64, 0, 256)
		for chunk, err := range s.kit.DB().Use[model.QueueJobRecord]().
			Select("ID", "Status", "QueuedAt", "DurationMs").
			Where(oro.Field("QueuedAt").Gte(since)).
			Where(oro.Field("QueuedAt").Lte(now)).
			ChunkByIDSeq(ctx, overviewChunkSize) {
			if err != nil {
				return nil, err
			}
			for _, rec := range chunk {
				if rec == nil {
					continue
				}
				overview.Summary.Last24hTotal++
				if rec.QueuedAt.After(hourAgo) {
					overview.Summary.Last1hTotal++
				}
				hourOffset := int(now.Sub(rec.QueuedAt) / time.Hour)
				if hourOffset < 0 {
					hourOffset = 0
				} else if hourOffset > 23 {
					hourOffset = 23
				}
				bucket := 23 - hourOffset
				overview.Summary.HourlyProcessed[bucket]++
				switch rec.Status {
				case "succeeded":
					overview.Summary.Last24hSucceeded++
				case "failed":
					overview.Summary.Last24hFailed++
					overview.Summary.HourlyFailed[bucket]++
				}
				if rec.DurationMs > 0 {
					durSum += rec.DurationMs
					durCount++
					if len(durations) < maxDurationSamples {
						durations = append(durations, rec.DurationMs)
					} else {
						durations[int(durCount-1)%maxDurationSamples] = rec.DurationMs
					}
				}
			}
		}

		if durCount > 0 {
			overview.Summary.AvgDurationMs = durSum / durCount
		}
		if len(durations) > 0 {
			sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
			p95Idx := (95*len(durations)+99)/100 - 1
			overview.Summary.P95DurationMs = durations[p95Idx]
		}
		if finished := overview.Summary.Last24hSucceeded + overview.Summary.Last24hFailed; finished > 0 {
			overview.Summary.SuccessRate = math.Round(float64(overview.Summary.Last24hSucceeded)*1000/float64(finished)) / 10
		} else {
			overview.Summary.SuccessRate = 100
		}
		if overview.Summary.Last1hTotal > 0 {
			overview.Summary.JobsPerMinute = math.Round(float64(overview.Summary.Last1hTotal)*10/60.0) / 10
		} else if overview.Summary.Last24hTotal > 0 {
			overview.Summary.JobsPerMinute = math.Round(float64(overview.Summary.Last24hTotal)*10/1440.0) / 10
		}
	}
	return overview, nil
}

// ListQueueJobs returns filtered, paginated queue job records.
func (s *OpsService) ListQueueJobs(ctx context.Context, query QueueJobQuery) ([]model.QueueJobRecord, int64, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 || query.PageSize > 100 {
		query.PageSize = 20
	}
	_, _, offset, err := (aula.PageQuery{Page: query.Page, PageSize: query.PageSize}).Checked()
	if err != nil {
		return nil, 0, err
	}
	q := s.kit.DB().Use[model.QueueJobRecord]()
	if v := strings.TrimSpace(query.Queue); v != "" {
		q = q.Where(oro.Field("Queue").Eq(v))
	}
	if v := strings.TrimSpace(query.Worker); v != "" {
		q = q.Where(oro.Field("Worker").Eq(v))
	}
	if v := strings.TrimSpace(query.Status); v != "" {
		q = q.Where(oro.Field("Status").Eq(v))
	}
	if kw := strings.TrimSpace(query.Keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where(oro.Or(
			oro.Field("JobID").Like(like),
			oro.Field("TaskName").Like(like),
			oro.Field("JobName").Like(like),
			oro.Field("Error").Like(like),
		))
	}
	total, err := q.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.OrderByDesc("QueuedAt").OrderByDesc("ID").Limit(query.PageSize).Offset(offset).Get(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.QueueJobRecord, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			out = append(out, *row)
		}
	}
	return out, total, nil
}

// GetQueueJob returns a single queue job record by database ID.
func (s *OpsService) GetQueueJob(ctx context.Context, id uint64) (*model.QueueJobRecord, error) {
	row, err := s.kit.DB().Use[model.QueueJobRecord]().UsePrimary().Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errors.New("queue job not found")
	}
	return row, nil
}

var errQueueRetryState = errors.New("only failed queue jobs can be retried")

// RetryQueueJob claims one failed delivery before re-enqueuing it on Runa.
func (s *OpsService) RetryQueueJob(ctx context.Context, id uint64) (string, error) {
	if s.kit.Queues() == nil {
		return "", errors.New("queue registry is not configured")
	}
	row, err := s.GetQueueJob(ctx, id)
	if err != nil {
		return "", err
	}
	if row.Status != "failed" {
		return "", errQueueRetryState
	}
	if strings.HasSuffix(row.Payload, truncatedPayloadMarker) || len(row.Payload) > maxStoredQueuePayloadBytes {
		return "", errors.New("queue job payload was truncated and cannot be safely retried")
	}
	var meta core.Map
	if strings.HasSuffix(row.Meta, truncatedPayloadMarker) || len(row.Meta) > maxStoredQueueMetaBytes {
		return "", errors.New("queue job metadata was truncated and cannot be safely retried")
	}
	if strings.TrimSpace(row.Meta) != "" {
		if err := json.Unmarshal([]byte(row.Meta), &meta); err != nil {
			return "", errors.New("queue job metadata is corrupted and cannot be safely retried")
		}
	}
	// Claim on the primary. Never repeat the external push in a database retry.
	history := s.kit.DB().Use[model.QueueJobRecord]().Where("ID", id).Where("Attempt", row.Attempt)
	changed, err := history.Where("Status", "failed").Update(ctx, oro.Map{"Status": "retried"})
	if err != nil {
		return "", err
	}
	if changed == 0 {
		return "", errQueueRetryState
	}
	newID, err := s.kit.Queues().PushMessage(ctx, row.Queue, row.JobName, []byte(row.Payload), queue.PushOptions{Retry: row.MaxAttempt, Meta: meta})
	if err != nil && newID == "" {
		restore, cancel := context.WithTimeout(context.WithoutCancel(ctx), queueHistoryTimeout)
		defer cancel()
		_, restoreErr := history.Where("Status", "retried").Update(restore, oro.Map{"Status": "failed"})
		return "", errors.Join(err, restoreErr)
	}
	return newID, err
}

// DeleteQueueJob removes one persisted queue job record.
func (s *OpsService) DeleteQueueJob(ctx context.Context, id uint64) error {
	_, err := s.kit.DB().Use[model.QueueJobRecord]().Where(oro.Field("ID").Eq(id)).Delete(ctx)
	return err
}

// PurgeQueueJobs only deletes history. "all" explicitly includes active records.
func (s *OpsService) PurgeQueueJobs(ctx context.Context, status string, olderThanDays int) (int64, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	var match oro.Condition
	switch status {
	case "failed", "succeeded":
		match = oro.Field("Status").Eq(status)
	case "completed":
		match = oro.Field("Status").In("succeeded", "failed")
	case "all":
		match = oro.Field("ID").Gt(0)
	default:
		return 0, &aula.HTTPError{Status: 400, Code: "invalid_status", Message: "Invalid queue history status"}
	}
	now := time.Now()
	// Constrain the age before calendar arithmetic to avoid overflow.
	if olderThanDays < 0 || olderThanDays > now.Year()*366 || now.AddDate(0, 0, -olderThanDays).Year() < 1 {
		return 0, &aula.HTTPError{Status: 400, Code: "invalid_age", Message: "Invalid queue history age"}
	}
	if s.kit.DB() == nil {
		return 0, nil
	}
	q := s.kit.DB().Use[model.QueueJobRecord]().Where(match)
	if olderThanDays > 0 {
		q = q.Where(oro.Field("QueuedAt").Lt(now.AddDate(0, 0, -olderThanDays)))
	}
	return q.Delete(ctx)
}

const (
	maxStoredQueuePayloadBytes = 16384
	maxStoredQueueMetaBytes    = 16384
	truncatedPayloadMarker     = "\n...[truncated]"
)

func storeQueuePayload(raw []byte) string {
	if len(raw) <= maxStoredQueuePayloadBytes {
		return string(raw)
	}
	return truncateString(string(raw), maxStoredQueuePayloadBytes-len(truncatedPayloadMarker)) + truncatedPayloadMarker
}

func storeQueueMeta(meta core.Map) string {
	if len(meta) == 0 {
		return ""
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return truncatedPayloadMarker
	}
	if len(raw) <= maxStoredQueueMetaBytes {
		return string(raw)
	}
	return truncateString(string(raw), maxStoredQueueMetaBytes-len(truncatedPayloadMarker)) + truncatedPayloadMarker
}
