package admin

import (
	"fmt"
	"sort"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/resource"
	"github.com/duxweb/runa/route"
)

func registerMenus(kit *aula.Kit) error {
	var group *resource.Resource
	return aula.Resource[model.MenuOverride](kit, "system.menu", "/menus").
		Summary("Menu").
		Label("Menus", "system.menus").
		Parent("system.config").
		FrontendPath("/system/menus").
		Page("pages/menus.json").
		Group(auditResource(kit)).
		Group(func(res *resource.Resource) { group = res }).
		CRUD(func(builder *crud.Builder[model.MenuOverride, *oro.ModelQuery[model.MenuOverride]]) {
			// CRUD edits single overrides. The list is the registered menu tree, so it is
			// served by listMenus, registered after CRUD drops its own list route.
			builder.Actions(crud.ShowAction, crud.CreateAction, crud.EditAction, crud.DeleteAction)
			group.List(func(ctx *route.Context, _ *struct{}) (*menuList, error) { return listMenus(ctx, kit) }).Summary("List menus")
			configureCRUDDocs(builder, "menu", "menus")
			builder.Format(func(ctx *crud.Context[model.MenuOverride], fields *crud.Formatter[model.MenuOverride]) {
				fields.Field("alias").To(&ctx.Model.Alias)
				fields.Field("title").To(&ctx.Model.Title)
				fields.Field("icon").To(&ctx.Model.Icon)
				fields.Field("sort").To(&ctx.Model.Sort)
				fields.Field("hidden").To(&ctx.Model.Hidden)
			}).Before(func(ctx *crud.Context[model.MenuOverride]) error {
				if !hasMenuAlias(kit.MenuRegistry().Items(), ctx.Model.Alias) {
					return fmt.Errorf("menu alias %q is not registered", ctx.Model.Alias)
				}
				return nil
			}, crud.CreateAction, crud.EditAction)

		}).Register()
}

type menuRow struct {
	ID     uint64 `json:"id"`
	Alias  string `json:"alias"`
	Label  string `json:"label"`
	Parent string `json:"parent"`
	Kind   string `json:"kind"`
	Depth  int    `json:"depth"`
	Icon   string `json:"icon"`
	Sort   int    `json:"sort"`
	Hidden bool   `json:"hidden"`
}

type menuList struct {
	Data []menuRow `json:"data"`
	Meta struct {
		Total int `json:"total"`
	} `json:"meta"`
}

// listMenus returns every registered menu in navigation order, with saved
// overrides applied. Titles that were not renamed are translated into the
// requester's language, and each row names the directories above it.
func listMenus(ctx *route.Context, kit *aula.Kit) (*menuList, error) {
	overrides, err := kit.DB().Use[model.MenuOverride]().SelectHidden("BaseTitle").Get(ctx.Context())
	if err != nil {
		return nil, err
	}
	saved := make(map[string]*model.MenuOverride, len(overrides))
	for _, override := range overrides {
		saved[override.Alias] = override
	}
	translate, err := translator(ctx, kit)
	if err != nil {
		return nil, err
	}
	result := &menuList{Data: []menuRow{}}
	var walk func(items []*menu.Item, parents []string)
	walk = func(items []*menu.Item, parents []string) {
		// Siblings follow their saved sort, as the navigation does.
		effective := func(item *menu.Item) int {
			if override := saved[item.Alias]; override != nil {
				return override.Sort
			}
			return item.SortOrder
		}
		items = append([]*menu.Item(nil), items...)
		sort.SliceStable(items, func(i, j int) bool { return effective(items[i]) < effective(items[j]) })
		for _, item := range items {
			// The installer's menu exists only until installation completes.
			if item.ModuleName == "install" {
				continue
			}
			row := menuRow{Alias: item.Alias, Label: translate(item.TitleKey, item.Title), Parent: strings.Join(parents, " / "), Kind: "page", Depth: len(parents), Icon: item.IconName, Sort: item.SortOrder, Hidden: item.HideMenu}
			if item.Kind == menu.Directory {
				row.Kind = "directory"
			}
			if override := saved[item.Alias]; override != nil {
				row.ID, row.Icon, row.Sort, row.Hidden = override.ID, override.Icon, override.Sort, override.Hidden
				if override.Title != "" && override.Title != override.BaseTitle {
					row.Label = override.Title
				}
			}
			result.Data = append(result.Data, row)
			walk(item.ChildItems, append(append([]string(nil), parents...), row.Label))
		}
	}
	walk(kit.MenuRegistry().Items(), nil)
	result.Meta.Total = len(result.Data)
	return result, nil
}

func hasMenuAlias(items []*menu.Item, alias string) bool {
	for _, item := range items {
		if item.Alias == alias || hasMenuAlias(item.ChildItems, alias) {
			return true
		}
	}
	return false
}
