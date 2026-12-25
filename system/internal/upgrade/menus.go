// Package upgrade holds the system module's versioned data corrections.
package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
)

// Register adds the module's upgrades. A fresh installation skips them: its
// menus are seeded when each module is first installed.
func Register(kit *aula.Kit, menus *service.Menus) error {
	if err := kit.Upgrade("20261117-stored-menus", func(ctx context.Context, tx *oro.DB) error {
		return storedMenus(ctx, tx, kit, menus)
	}); err != nil {
		return err
	}
	if err := kit.Upgrade("20261118-dictionaries", func(ctx context.Context, tx *oro.DB) error {
		return dictionaries(ctx, tx, kit)
	}); err != nil {
		return err
	}
	if err := kit.Upgrade("20261212-stat-samples", func(ctx context.Context, tx *oro.DB) error {
		// Legacy API hits always measured latency. Other domains can only
		// prove a sample existed if a stored aggregate was nonzero.
		_, err := tx.Use[model.StatBucket]().Where(oro.Or(
			oro.Field("Domain").Eq("api"), oro.Field("MinValue").NotEq(0),
			oro.Field("MaxValue").NotEq(0), oro.Field("SumValue").NotEq(0),
		)).Update(ctx, oro.Map{"ValuePresent": true})
		return err
	}); err != nil {
		return err
	}
	return kit.Upgrade("20261217-knowledge-search-menu", func(ctx context.Context, tx *oro.DB) error {
		if err := knowledgeSearchMenu(ctx, tx); err != nil {
			return err
		}
		if menus != nil {
			part := kit.Partition(ctx)
			menus.InvalidatePartition(part)
			_ = tx.OnCommit(func() { menus.InvalidatePartition(part) })
		}
		return nil
	})
}

// knowledgeSearchMenu moves the original search entry out of a retired
// directory. Leave renamed, hidden or repurposed directories alone.
func knowledgeSearchMenu(ctx context.Context, tx *oro.DB) error {
	groups, err := tx.Use[model.Menu]().SelectHidden("Translations").Where("Source", "knowledge").Where("Kind", string(menu.Group)).Get(ctx)
	if err != nil {
		return err
	}
	var legacy, content *model.Menu
	for _, group := range groups {
		switch group.PresetKey {
		case "knowledge.tools":
			legacy = group
		case "knowledge.content":
			content = group
		}
	}
	if legacy == nil || content == nil || legacy.Hidden || legacy.Title != "" || legacy.Icon != "" || len(legacy.Translations) > 0 || legacy.ParentID != content.ParentID {
		return nil
	}
	children, err := tx.Use[model.Menu]().Where("ParentID", legacy.ID).Get(ctx)
	if err != nil {
		return err
	}
	if len(children) > 1 {
		return nil
	}
	if len(children) == 1 {
		search := children[0]
		if search.Source != "knowledge" || search.Kind != string(menu.Route) || search.Route != "knowledge.search" {
			return nil
		}
		last, err := tx.Use[model.Menu]().Where("ParentID", content.ID).OrderByDesc("Sort").First(ctx)
		if err != nil {
			return err
		}
		position := 30
		if last != nil {
			position = max(position, last.Sort+10)
		}
		if _, err := tx.Use[model.Menu]().Where("ID", search.ID).Update(ctx, oro.Map{"ParentID": content.ID, "Sort": position}); err != nil {
			return err
		}
	}
	_, err = tx.Use[model.Menu]().Where("ID", legacy.ID).Delete(ctx)
	return err
}

// storedMenus moves an installation from code-defined menus with saved
// overrides to the stored navigation tree.
//
// Every loaded module is recorded as installed and its preset menus are
// seeded. Titles, icons, positions and visibility an administrator changed
// are carried over; a title becomes the entered title in every language,
// because an override held one text for all of them. Role permissions lose
// names that no longer exist and gain the list permission their other
// actions imply. The override table is then dropped.
func storedMenus(ctx context.Context, tx *oro.DB, kit *aula.Kit, menus *service.Menus) error {
	if err := menus.InstallIn(ctx, tx); err != nil {
		return err
	}
	// An installation that never had the table has nothing to carry over.
	// The nested transaction keeps that failure from aborting this one.
	var overrides []oro.Map
	_ = tx.Transaction(ctx, func(inner *oro.DB) error {
		rows, err := inner.Table("system_menu_overrides").Get(ctx)
		if err == nil {
			overrides = rows
		}
		return err
	})
	if len(overrides) > 0 {
		rows, err := tx.Use[model.Menu]().Get(ctx)
		if err != nil {
			return err
		}
		targets := map[string]*model.Menu{}
		for _, row := range rows {
			if row.Kind == string(menu.Route) {
				targets[row.Route] = row
			} else if row.PresetKey != "" {
				targets[row.PresetKey] = row
			}
		}
		locales := kit.AssetRegistry().Locales()
		for _, override := range overrides {
			row := targets[core.Cast[string](override["alias"])]
			if row == nil {
				continue
			}
			values := oro.Map{}
			title, base := strings.TrimSpace(core.Cast[string](override["title"])), core.Cast[string](override["base_title"])
			if title != "" && title != base {
				translations := map[string]map[string]string{}
				for _, locale := range locales {
					translations[locale] = map[string]string{"Title": title}
				}
				encoded, err := json.Marshal(translations)
				if err != nil {
					return err
				}
				values["Title"], values["Translations"] = title, oro.JSONRaw(encoded)
			}
			if icon := core.Cast[string](override["icon"]); icon != core.Cast[string](override["base_icon"]) {
				values["Icon"] = icon
			}
			if sort := core.Cast[int](override["sort"]); sort != core.Cast[int](override["base_sort"]) {
				values["Sort"] = sort
			}
			if hidden := core.Cast[bool](override["hidden"]); hidden != core.Cast[bool](override["base_hidden"]) {
				values["Hidden"] = hidden
			}
			if len(values) == 0 {
				continue
			}
			if _, err := tx.Use[model.Menu]().Where("ID", row.ID).Update(ctx, values); err != nil {
				return err
			}
		}
	}
	roles, err := tx.Use[model.Role]().Get(ctx)
	if err != nil {
		return err
	}
	for _, role := range roles {
		var granted []string
		if json.Unmarshal([]byte(role.Permissions), &granted) != nil {
			continue
		}
		// A wildcard grants everything and is not a route name; leave such roles alone.
		wildcard := false
		for _, name := range granted {
			wildcard = wildcard || strings.Contains(name, "*")
		}
		if wildcard {
			continue
		}
		encoded, err := json.Marshal(kit.Permissions().Normalize(granted))
		if err != nil {
			return err
		}
		if string(encoded) == role.Permissions {
			continue
		}
		if _, err := tx.Use[model.Role]().Where("ID", role.ID).Update(ctx, oro.Map{"Permissions": string(encoded)}); err != nil {
			return err
		}
	}
	// Last: on MySQL, dropping a table commits what precedes it.
	if overrides != nil {
		if _, err := tx.Raw(fmt.Sprintf("DROP TABLE IF EXISTS %s", tx.TableName("system_menu_overrides"))).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
