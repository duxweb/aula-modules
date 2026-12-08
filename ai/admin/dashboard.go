package admin

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
)

func registerDashboard(kit *aula.Kit) error {
	return kit.AddDashboardWidget("ai.overview", "ai.usage.list", func(ctx context.Context, days int) (*aula.DashboardWidget, error) {
		db := kit.DB()
		now := time.Now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		since := today.AddDate(0, 0, -(days - 1))

		rows, err := db.Use[model.Usage]().Select("Status", "TotalTokens").Where("CreatedAt", ">=", since).Get(ctx)
		if err != nil {
			return nil, err
		}
		var totalTokens int64
		errorCount := 0
		for _, row := range rows {
			if row == nil {
				continue
			}
			totalTokens += row.TotalTokens
			if row.Status == "error" {
				errorCount++
			}
		}
		agents, err := db.Use[model.Assistant]().Where("Enabled", true).Count(ctx)
		if err != nil {
			return nil, err
		}
		errorTone := ""
		if errorCount > 0 {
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
				{Key: "requests", LabelKey: "ai.dashboard.requests", Value: strconv.Itoa(len(rows))},
				{Key: "tokens", LabelKey: "ai.dashboard.tokens", Value: formatCompactTokens(totalTokens)},
				{Key: "agents", LabelKey: "ai.dashboard.agents", Value: strconv.FormatInt(agents, 10)},
				{Key: "errors", LabelKey: "ai.dashboard.errors", Value: strconv.Itoa(errorCount), Tone: errorTone},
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
