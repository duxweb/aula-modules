package service

import (
	"context"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

// StatsStore persists aula.Stats deltas into system_stats via Oro.
type StatsStore struct {
	kit *aula.Kit
}

func NewStatsStore(kit *aula.Kit) *StatsStore {
	return &StatsStore{kit: kit}
}

func (s *StatsStore) FlushStats(ctx context.Context, deltas []aula.StatDelta) error {
	if s == nil || s.kit == nil || s.kit.DB() == nil || len(deltas) == 0 {
		return nil
	}
	now := time.Now()
	return s.kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		for _, d := range deltas {
			existing, err := tx.Use[model.StatBucket]().
				Where("Domain", d.Domain).
				Where("Metric", d.Metric).
				Where("Dim", d.Dim).
				Where("DimValue", d.DimValue).
				Where("Granularity", d.Granularity).
				Where("Bucket", d.Bucket).
				First(ctx)
			if err != nil {
				return err
			}
			if existing == nil {
				row := &model.StatBucket{
					Domain:      d.Domain,
					Metric:      d.Metric,
					Dim:         d.Dim,
					DimValue:    d.DimValue,
					Granularity: d.Granularity,
					Bucket:      d.Bucket,
					PV:          d.PV,
					UV:          d.UV,
					SumValue:    d.SumValue,
					MinValue:    d.MinValue,
					MaxValue:    d.MaxValue,
					UpdatedAt:   now,
				}
				if _, err := tx.Use[model.StatBucket]().Create(ctx, row); err != nil {
					return err
				}
				continue
			}
			minVal := existing.MinValue
			maxVal := existing.MaxValue
			sumVal := existing.SumValue
			if d.HasValue {
				sumVal += d.SumValue
				if minVal == 0 || (d.MinValue > 0 && d.MinValue < minVal) {
					minVal = d.MinValue
				}
				if d.MaxValue > maxVal {
					maxVal = d.MaxValue
				}
			}
			if _, err := tx.Use[model.StatBucket]().Where("ID", existing.ID).Update(ctx, oro.Map{
				"PV":        existing.PV + d.PV,
				"UV":        existing.UV + d.UV,
				"SumValue":  sumVal,
				"MinValue":  minVal,
				"MaxValue":  maxVal,
				"UpdatedAt": now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *StatsStore) QueryStats(ctx context.Context, q aula.StatQuery) ([]aula.StatPoint, error) {
	if s == nil || s.kit == nil || s.kit.DB() == nil {
		return nil, nil
	}
	query := s.kit.DB().Use[model.StatBucket]()
	if q.Domain != "" {
		query = query.Where("Domain", q.Domain)
	}
	if q.Metric != "" {
		query = query.Where("Metric", q.Metric)
	}
	if q.Dim != "" {
		query = query.Where("Dim", q.Dim)
	}
	if q.DimValue != "" {
		query = query.Where("DimValue", q.DimValue)
	}
	gran := strings.TrimSpace(q.Granularity)
	if gran == "" {
		gran = aula.StatDay
	}
	query = query.Where("Granularity", gran)
	if q.From != "" {
		query = query.Where("Bucket", ">=", q.From)
	}
	if q.To != "" {
		query = query.Where("Bucket", "<=", q.To)
	}
	query = query.OrderBy("Bucket").OrderByDesc("PV")
	if q.Limit > 0 {
		query = query.Limit(q.Limit)
	}
	rows, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]aula.StatPoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, aula.StatPoint{
			Domain:      row.Domain,
			Metric:      row.Metric,
			Dim:         row.Dim,
			DimValue:    row.DimValue,
			Granularity: row.Granularity,
			Bucket:      row.Bucket,
			PV:          row.PV,
			UV:          row.UV,
			SumValue:    row.SumValue,
			MinValue:    row.MinValue,
			MaxValue:    row.MaxValue,
		})
	}
	return out, nil
}

func (s *StatsStore) PruneStats(ctx context.Context, granularity, beforeBucket string) (int64, error) {
	if s == nil || s.kit == nil || s.kit.DB() == nil {
		return 0, nil
	}
	return s.kit.DB().Use[model.StatBucket]().
		Where("Granularity", granularity).
		Where("Bucket", "<", beforeBucket).
		Delete(ctx)
}
