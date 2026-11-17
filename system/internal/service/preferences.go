package service

import (
	"context"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

// PreferenceValue is one validated setting in a grouped save.
type PreferenceValue struct {
	Key   string
	Value string
}

// SavePreferences commits the entire group or leaves every setting unchanged.
func SavePreferences(ctx context.Context, db *oro.DB, values []PreferenceValue) error {
	return db.Transaction(ctx, func(tx *oro.DB) error {
		settings := make([]*model.Setting, 0, len(values))
		for _, value := range values {
			settings = append(settings, &model.Setting{Key: value.Key, Value: value.Value})
		}
		// A grouped save needs affected rows, not individual upsert readbacks.
		_, err := tx.Use[model.Setting]().UpsertMany(ctx, settings, oro.ConflictBy("Key").Update("Value"))
		return err
	})
}
