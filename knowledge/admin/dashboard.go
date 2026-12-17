package admin

import (
	"context"
	"strconv"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
)

func registerDashboard(kit *aula.Kit) error {
	return kit.AddDashboardWidget("knowledge.overview", "knowledge.base.list", func(ctx context.Context, _ int) (*aula.DashboardWidget, error) {
		db := kit.DB()
		bases, err := db.Use[model.KnowledgeBase]().Count(ctx)
		if err != nil {
			return nil, err
		}
		docs, err := db.Use[model.Document]().Count(ctx)
		if err != nil {
			return nil, err
		}
		failedDocs, err := db.Use[model.Document]().Where("Status", "failed").Count(ctx)
		if err != nil {
			return nil, err
		}
		chunks, err := db.Use[model.Chunk]().Count(ctx)
		if err != nil {
			return nil, err
		}
		failTone := ""
		if failedDocs > 0 {
			failTone = "warning"
		}
		return &aula.DashboardWidget{
			ID:             "knowledge.overview",
			TitleKey:       "knowledge.dashboard.title",
			DescriptionKey: "knowledge.dashboard.description",
			Icon:           "book-open-01",
			Sort:           20,
			Href:           "/knowledge/bases",
			ActionLabelKey: "knowledge.dashboard.viewBases",
			Items: []aula.DashboardWidgetItem{
				{Key: "bases", LabelKey: "knowledge.dashboard.bases", Value: strconv.FormatInt(bases, 10)},
				{Key: "documents", LabelKey: "knowledge.dashboard.documents", Value: strconv.FormatInt(docs, 10)},
				{Key: "chunks", LabelKey: "knowledge.dashboard.chunks", Value: strconv.FormatInt(chunks, 10)},
				{Key: "failed", LabelKey: "knowledge.dashboard.failed", Value: strconv.FormatInt(failedDocs, 10), Tone: failTone},
			},
		}, nil
	})
}
