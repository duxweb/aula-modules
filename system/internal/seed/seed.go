package seed

import (
	"context"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

// Apply writes the data a fresh installation starts with. Preset menus are
// seeded separately, when each module is first installed.
func Apply(ctx context.Context, db *oro.DB) error {
	for _, setting := range []model.Setting{
		{Key: "site.title", Value: "Aula"},
		{Key: "site.locale", Value: "en-US"},
	} {
		if _, err := db.Use[model.Setting]().Create(ctx, &setting); err != nil {
			return err
		}
	}
	return nil
}
