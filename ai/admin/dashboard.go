package admin

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

func registerDashboard(kit *aula.Kit) error {
	return kit.AddDashboardWidget("ai.overview", "ai.usage.list", func(ctx context.Context, days int) (*aula.DashboardWidget, error) {
		db := kit.DB()
		now := time.Now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		since := today.AddDate(0, 0, -(days - 1))

		type usageTotals struct {
			Requests    int64
			TotalTokens int64
			ErrorCount  int64
		}
		row, err := db.Table("ai_usage").
			Select(
				oro.Raw("COUNT(*) AS requests"),
				oro.Raw("COALESCE(SUM(total_tokens), 0) AS total_tokens"),
				oro.Raw("COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END), 0) AS error_count"),
			).
			Where(oro.Field("created_at").Gte(since)).
			MapTo[usageTotals]().First(ctx)
		if err != nil {
			return nil, err
		}
		agents, err := db.Use[model.Assistant]().Where("Enabled", true).Count(ctx)
		if err != nil {
			return nil, err
		}
		errorTone := ""
		if row.ErrorCount > 0 {
			errorTone = "warning"
		}
		return &aula.DashboardWidget{
			ID:             "ai.overview",
			TitleKey:       "ai.dashboard.title",
			DescriptionKey: "ai.dashboard.description",
			Icon:           "sparkles",
			Sort:           10,
			Href:           "/ai/usage",
			ActionLabelKey: "ai.dashboard.viewUsage",
			Items: []aula.DashboardWidgetItem{
				{Key: "requests", LabelKey: "ai.dashboard.requests", Value: strconv.FormatInt(row.Requests, 10)},
				{Key: "tokens", LabelKey: "ai.dashboard.tokens", Value: formatCompactTokens(row.TotalTokens)},
				{Key: "agents", LabelKey: "ai.dashboard.agents", Value: strconv.FormatInt(agents, 10)},
				{Key: "errors", LabelKey: "ai.dashboard.errors", Value: strconv.FormatInt(row.ErrorCount, 10), Tone: errorTone},
			},
		}, nil
	})
}

func formatCompactTokens(total int64) string {
	switch {
	case total >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(total)/1_000_000)
	case total >= 1_000:
		return fmt.Sprintf("%.1fK", float64(total)/1_000)
	default:
		return strconv.FormatInt(total, 10)
	}
}
