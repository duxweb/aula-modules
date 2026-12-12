package service

import (
	"context"
	"slices"
	"strings"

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
	db := s.kit.DB()
	dialect, err := db.Dialect()
	if err != nil {
		return err
	}
	conflict := statConflict(dialect, db.TableName("system_stats"))
	return db.Transaction(ctx, func(tx *oro.DB) error {
		// Keep the number of parameters below SQLite's historical limit.
		for batch := range slices.Chunk(deltas, 64) {
			rows := make([]*model.StatBucket, 0, len(batch))
			for _, d := range batch {
				rows = append(rows, &model.StatBucket{
					Domain: d.Domain, Metric: d.Metric, Dim: d.Dim, DimValue: d.DimValue,
					Granularity: d.Granularity, Bucket: d.Bucket, PV: d.PV, UV: d.UV,
					SumValue: d.SumValue, MinValue: d.MinValue, MaxValue: d.MaxValue, ValuePresent: d.HasValue,
				})
			}
			if _, err := tx.Use[model.StatBucket]().UpsertMany(ctx, rows, conflict); err != nil {
				return err
			}
		}
		return nil
	})
}

// Only conflict expressions differ between dialects. Use the stored counters
// at write time so simultaneous flushes from different nodes cannot lose hits.
func statConflict(d oro.Dialect, table string) oro.WriteOption {
	quote := d.QuoteIdent
	old := func(col string) string { return quote(table) + "." + quote(col) }
	incoming := func(col string) string {
		if oro.IsMySQL(d.Name()) {
			return "VALUES(" + quote(col) + ")"
		}
		return "excluded." + quote(col)
	}
	add := func(col string) oro.RawExpr { return oro.Raw(old(col) + " + " + incoming(col)) }
	has, added := old("value_present"), incoming("value_present")
	extreme := func(col, op string) oro.RawExpr {
		v, n := old(col), incoming(col)
		return oro.Raw("CASE WHEN " + added + " AND (NOT " + has + " OR " + n + op + v + ") THEN " + n + " ELSE " + v + " END")
	}
	// Oro orders assignments by column. value_present must follow both
	// extrema because MySQL evaluates assignments from left to right.
	return oro.ConflictBy("Domain", "Metric", "Dim", "DimValue", "Granularity", "Bucket").UpdateMap(oro.Map{
		"PV": add("pv"), "UV": add("uv"), "SumValue": add("sum_value"),
		"MinValue": extreme("min_value", " < "), "MaxValue": extreme("max_value", " > "),
		"ValuePresent": oro.Raw(has + " OR " + added), "UpdatedAt": oro.Raw(incoming("updated_at")),
	})
}

func (s *StatsStore) QueryStats(ctx context.Context, q aula.StatQuery) ([]aula.StatPoint, error) {
	return s.QueryStatDimensions(ctx, q, nil)
}

// QueryStatDimensions applies the dimension filter before the SQL limit.
func (s *StatsStore) QueryStatDimensions(ctx context.Context, q aula.StatQuery, dimensions []string) ([]aula.StatPoint, error) {
	if s == nil || s.kit == nil || s.kit.DB() == nil {
		return nil, nil
	}
	query := s.kit.DB().Use[model.StatBucket]().UsePrimary()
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
	if len(dimensions) > 0 {
		values := make([]any, len(dimensions))
		for i, v := range dimensions {
			values[i] = v
		}
		query = query.Where(oro.Field("DimValue").In(values...))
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
	query = query.OrderBy("Bucket").OrderByDesc("PV").OrderBy("DimValue").OrderBy("Domain").OrderBy("Metric").OrderBy("Dim")
	if q.Limit > 0 {
		query = query.Limit(q.Limit)
	}
	rows, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	return statPoints(rows), nil
}

// QueryStatKeys fetches only out-of-page buckets with a live delta.
func (s *StatsStore) QueryStatKeys(ctx context.Context, keys []aula.StatPoint) ([]aula.StatPoint, error) {
	var points []aula.StatPoint
	for batch := range slices.Chunk(keys, 100) {
		conds := make([]oro.Condition, 0, len(batch))
		for _, k := range batch {
			conds = append(conds, oro.And(oro.Field("Domain").Eq(k.Domain), oro.Field("Metric").Eq(k.Metric),
				oro.Field("Dim").Eq(k.Dim), oro.Field("DimValue").Eq(k.DimValue),
				oro.Field("Granularity").Eq(k.Granularity), oro.Field("Bucket").Eq(k.Bucket)))
		}
		rows, err := s.kit.DB().Use[model.StatBucket]().UsePrimary().Where(oro.Or(conds...)).Get(ctx)
		if err != nil {
			return nil, err
		}
		points = append(points, statPoints(rows)...)
	}
	return points, nil
}

func statPoints(rows []*model.StatBucket) []aula.StatPoint {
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
			HasValue:    row.ValuePresent,
		})
	}
	return out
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
