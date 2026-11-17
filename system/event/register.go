package event

import (
	"context"
	"sort"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/menu"
)

func Register(kit *aula.Kit) error {
	if err := aula.Handle(kit, aula.SettingsGet, func(ctx context.Context, input aula.SettingValuesInput) (map[string]string, error) {
		rows, err := kit.DB().Use[model.Setting]().Get(ctx)
		if err != nil {
			return nil, err
		}
		selected := make(map[string]struct{}, len(input.Keys))
		for _, key := range input.Keys {
			selected[key] = struct{}{}
		}
		values := make(map[string]string)
		for _, row := range rows {
			if len(selected) > 0 {
				if _, exists := selected[row.Key]; !exists {
					continue
				}
			}
			values[row.Key] = row.Value
		}
		return values, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.DictionariesGet, func(ctx context.Context, category string) ([]aula.DictionaryEntry, error) {
		rows, err := kit.DB().Use[model.Dictionary]().Where("Category", category).Get(ctx)
		if err != nil {
			return nil, err
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Sort < rows[j].Sort })
		values := make([]aula.DictionaryEntry, 0, len(rows))
		for _, row := range rows {
			values = append(values, aula.DictionaryEntry{Key: row.Key, Label: row.Label, Value: row.Value, Sort: row.Sort})
		}
		return values, nil
	}); err != nil {
		return err
	}
	if err := aula.Handle(kit, aula.MenuOverrides, func(ctx context.Context, _ struct{}) ([]menu.Override, error) {
		rows, err := kit.DB().Use[model.MenuOverride]().SelectHidden("BaseTitle", "BaseIcon", "BaseSort", "BaseHidden").Get(ctx)
		if err != nil {
			return nil, err
		}
		result := make([]menu.Override, 0, len(rows))
		for _, row := range rows {
			item := menu.Override{Alias: row.Alias}
			if row.Title != row.BaseTitle {
				item.Title = &row.Title
			}
			if row.Icon != row.BaseIcon {
				item.Icon = &row.Icon
			}
			if row.Sort != row.BaseSort {
				item.Sort = &row.Sort
			}
			if row.Hidden != row.BaseHidden {
				item.Hidden = &row.Hidden
			}
			result = append(result, item)
		}
		return result, nil
	}); err != nil {
		return err
	}

	return nil
}
