package upgrade

import (
	"context"

	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

// AssistantRoutes migrates legacy Assistant.ModelID / FallbackModelID rows into
// ai_assistant_models and fills default type/strategy/icon/color values.
func AssistantRoutes(ctx context.Context, db *oro.DB) error {
	assistants, err := db.Use[model.Assistant]().Get(ctx)
	if err != nil {
		return err
	}
	existingRoutes, err := db.Use[model.AssistantModel]().Get(ctx)
	if err != nil {
		return err
	}
	hasRoutes := map[uint64]bool{}
	for _, route := range existingRoutes {
		hasRoutes[route.AssistantID] = true
	}
	for _, item := range assistants {
		patch := oro.Map{}
		if item.Type == "" {
			patch["Type"] = "admin"
		}
		if item.ModelStrategy == "" {
			patch["ModelStrategy"] = "failover"
		}
		if item.Icon == "" {
			patch["Icon"] = "robotic"
		}
		if item.Color == "" {
			patch["Color"] = "#3b82f6"
		}
		if item.SummaryThreshold < 10 || item.SummaryThreshold > 95 {
			patch["SummaryThreshold"] = 80
		}
		if len(patch) > 0 {
			if _, err := db.Use[model.Assistant]().Where("ID", item.ID).Update(ctx, patch); err != nil {
				return err
			}
		}
		if hasRoutes[item.ID] || item.ModelID == 0 {
			continue
		}
		if _, err := db.Use[model.AssistantModel]().Create(ctx, &model.AssistantModel{
			AssistantID: item.ID,
			ModelID:     item.ModelID,
			Sort:        0,
			Weight:      1,
			Enabled:     true,
		}); err != nil {
			return err
		}
	}
	return nil
}
