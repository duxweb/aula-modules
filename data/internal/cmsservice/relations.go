package cmsservice

import (
	"context"

	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
)

// renameRelationTargets keeps relation pickers and validation bound to the same
// collection when its public slug changes. It runs inside the rename transaction.
func renameRelationTargets(ctx context.Context, tx *oro.DB, oldSlug, newSlug string) error {
	oldResource := "data/" + oldSlug + "/entries"
	newResource := "data/" + newSlug + "/entries"
	collections := tx.Use[model.Collection]()
	var cursor uint64
	for {
		rows, err := collections.Select("ID", "Fields").
			Where(oro.Field("ID").Gt(cursor)).
			Where(oro.Field("Fields").Like("%" + oldSlug + "%")).
			OrderBy("ID").Limit(100).LockForUpdate().Get(ctx)
		if err != nil || len(rows) == 0 {
			return err
		}
		for _, col := range rows {
			cursor = col.ID
			changed := false
			for _, field := range col.Fields {
				target := field.Relation
				if field.Type != "relation" || target == nil {
					continue
				}
				switch {
				case target.Collection == oldSlug:
					target.Collection = newSlug
				case target.Resource == oldResource:
					target.Resource = newResource
				default:
					continue
				}
				changed = true
			}
			if changed {
				if _, err = collections.Where("ID", col.ID).Update(ctx, oro.Map{"Fields": col.Fields}); err != nil {
					return err
				}
			}
		}
	}
}
