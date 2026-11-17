package seed

import (
	"context"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
)

func Apply(ctx context.Context, db *oro.DB, items []*menu.Item) error {
	for _, setting := range []model.Setting{
		{Key: "site.title", Value: "Aula"},
		{Key: "site.locale", Value: "en-US"},
	} {
		if _, err := db.Use[model.Setting]().Create(ctx, &setting); err != nil {
			return err
		}
	}
	for _, entry := range []model.Dictionary{
		{Category: "system.status", Key: "enabled", Label: "Enabled", Value: "true", Sort: 1},
		{Category: "system.status", Key: "disabled", Label: "Disabled", Value: "false", Sort: 2},
	} {
		if _, err := db.Use[model.Dictionary]().Create(ctx, &entry); err != nil {
			return err
		}
	}
	return EnsureMenus(ctx, db, items)
}

func EnsureMenus(ctx context.Context, db *oro.DB, items []*menu.Item) error {
	rows, err := db.Use[model.MenuOverride]().SelectHidden("BaseTitle", "BaseIcon", "BaseSort", "BaseHidden").Get(ctx)
	if err != nil {
		return err
	}
	existing := make(map[string]*model.MenuOverride, len(rows))
	for _, row := range rows {
		existing[row.Alias] = row
	}
	var add func([]*menu.Item) error
	add = func(items []*menu.Item) error {
		for _, item := range items {
			row, ok := existing[item.Alias]
			if !ok {
				if _, err := db.Use[model.MenuOverride]().Create(ctx, &model.MenuOverride{
					Alias: item.Alias, Title: item.Title, Icon: item.IconName, Sort: item.SortOrder, Hidden: item.HideMenu,
					BaseTitle: item.Title, BaseIcon: item.IconName, BaseSort: item.SortOrder, BaseHidden: item.HideMenu,
				}); err != nil {
					return err
				}
			} else {
				values := oro.Map{
					"BaseTitle": item.Title, "BaseIcon": item.IconName, "BaseSort": item.SortOrder, "BaseHidden": item.HideMenu,
				}
				if row.Title == row.BaseTitle {
					values["Title"] = item.Title
				}
				if row.Icon == row.BaseIcon {
					values["Icon"] = item.IconName
				}
				if row.Sort == row.BaseSort {
					values["Sort"] = item.SortOrder
				}
				if row.Hidden == row.BaseHidden {
					values["Hidden"] = item.HideMenu
				}
				if _, err := db.Use[model.MenuOverride]().Where("Alias", item.Alias).Update(ctx, values); err != nil {
					return err
				}
			}
			if err := add(item.ChildItems); err != nil {
				return err
			}
		}
		return nil
	}
	return add(items)
}
