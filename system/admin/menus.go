package admin

import (
	"errors"
	"net/http"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type menuController struct {
	kit   *aula.Kit
	menus *service.Menus
}

// registerMenus mounts the navigation editor. Menus are stored; the pages
// they open and the permissions those pages need stay in code, so deleting
// or moving a menu changes neither.
func registerMenus(kit *aula.Kit, menus *service.Menus) error {
	c := &menuController{kit: kit, menus: menus}
	if err := kit.Permissions().Resource("system.menu", "Menus", "system.menus"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "system.menu.list", Path: "/system/menus", Module: "pages/menus.js", Title: "Menus", TitleKey: "system.menus"}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("system.menu.list").Icon("menu-01").Parent("system.config")); err != nil {
		return err
	}
	resource := kit.Admin().Resource("/system/menus").Name("system.menu")
	resource.Get("list", "/tree", c.tree).Summary("Read the menu tree").Schema(route.TypedSchema[emptyInput, core.Map]())
	// The form's choices share the editor's permissions rather than needing their own.
	resource.Get("routes", "/routes", c.routes).Summary("List pages a menu can open").SkipPermission().Schema(route.TypedSchema[emptyInput, core.Map]())
	resource.Get("actions", "/routes/{name}/actions", c.actions).Summary("List the permissions of a page's resource").SkipPermission().Schema(route.TypedSchema[menuRouteNameInput, core.Map]())
	resource.Post("create", "", c.create).Summary("Create a menu").Use(audited(kit)).Schema(route.TypedSchema[menuInput, core.Map]())
	resource.Put("edit", "/{id}", c.update).Summary("Edit a menu").Use(audited(kit)).Schema(route.TypedSchema[menuUpdateInput, core.Map]())
	// Dragging and restoring defaults are edits.
	resource.Post("move", "/move", c.move).Summary("Move a menu").SkipPermission().Use(audited(kit)).Schema(route.TypedSchema[menuMoveInput, core.Map]())
	resource.Post("reset", "/{id}/reset", c.reset).Summary("Restore a menu's default title and icon").SkipPermission().Use(audited(kit)).Schema(route.TypedSchema[menuIDInput, core.Map]())
	resource.Delete("delete", "/{id}", c.remove).Summary("Delete a menu and everything inside it").Use(audited(kit)).Schema(route.TypedSchema[menuIDInput, core.Map]())
	resource.Post("sync", "/sync", c.sync).Summary("Add missing preset menus").Meta("labelKey", "system.action.menuSync").Use(audited(kit)).Schema(route.TypedSchema[emptyInput, core.Map]())
	return nil
}

type menuNode struct {
	ID        uint64 `json:"id"`
	ParentID  uint64 `json:"parent_id"`
	Kind      string `json:"kind"`
	Source    string `json:"source"`
	Custom    bool   `json:"custom"`
	PresetKey string `json:"preset_key,omitempty"`
	Route     string `json:"route,omitempty"`
	Path      string `json:"path,omitempty"`
	URL       string `json:"url,omitempty"`
	Hidden    bool   `json:"hidden"`
	Sort      int    `json:"sort"`
	Title     string `json:"title"`
	// Translations holds the entered titles as {locale: {"title": text}},
	// the shape a localized form field reads and writes.
	Translations map[string]map[string]string `json:"translations"`
	// DefaultTitle is what the menu shows when no title is entered.
	DefaultTitle string `json:"default_title"`
	// DefaultTitles is that default in every language, for the form's placeholders.
	DefaultTitles map[string]string `json:"default_titles"`
	Icon          string            `json:"icon"`
	IconCustom    string            `json:"icon_custom"`
	DefaultIcon   string            `json:"default_icon"`
	// Available is false for a page whose module is stopped; it is kept, and
	// returns to navigation when the module starts again.
	Available bool        `json:"available"`
	Children  []*menuNode `json:"children"`
}

// describe resolves what a stored menu shows in one language. The title is
// the one entered for that language, then the translated default of a page
// or preset group, then a title entered for another language.
func (c *menuController) describe(row *model.Menu, locale string, translate aula.Translate, presets map[string]*menu.Item) *menuNode {
	titles := service.Titles(row)
	node := &menuNode{
		ID: row.ID, ParentID: row.ParentID, Kind: row.Kind, Source: row.Source, Custom: row.Source == menu.Custom,
		PresetKey: row.PresetKey, Route: row.Route, URL: row.URL, Hidden: row.Hidden, Sort: row.Sort,
		Translations: map[string]map[string]string{}, IconCustom: row.Icon, Available: true, Children: []*menuNode{},
	}
	for name, title := range titles {
		node.Translations[name] = map[string]string{"title": title}
	}
	key, fallback := "", ""
	switch menu.NodeKind(row.Kind) {
	case menu.Route:
		page, ok := c.kit.PageRegistry().Get(row.Route)
		node.Available = ok
		if ok {
			node.Path, node.DefaultIcon, key, fallback = page.Path, page.Icon, page.TitleKey, page.Title
		}
		if preset := presets[row.Route]; node.DefaultIcon == "" && preset != nil {
			node.DefaultIcon = preset.IconName
		}
	case menu.Group:
		if preset := presets[row.PresetKey]; preset != nil {
			node.DefaultIcon, key, fallback = preset.IconName, preset.TitleKey, preset.Title
		}
	}
	node.DefaultTitle = translate(key, fallback)
	node.DefaultTitles = map[string]string{}
	if fallback != "" {
		for _, name := range c.kit.AssetRegistry().Locales() {
			node.DefaultTitles[name] = c.kit.TranslatorFor(name)(key, fallback)
		}
	}
	stored := &menu.Node{Titles: titles}
	node.Title = node.DefaultTitle
	if entered, ok := stored.Title(locale); ok {
		node.Title = entered
	} else if node.Title == "" {
		node.Title = stored.AnyTitle()
	}
	if node.Title == "" {
		node.Title = row.Route + row.PresetKey
	}
	node.Icon = row.Icon
	if node.Icon == "" {
		node.Icon = node.DefaultIcon
	}
	return node
}

func (c *menuController) presets() map[string]*menu.Item {
	presets := map[string]*menu.Item{}
	var walk func([]*menu.Item)
	walk = func(items []*menu.Item) {
		for _, item := range items {
			// Directories by alias, page presets by route: both may carry the default icon.
			presets[item.Alias] = item
			walk(item.ChildItems)
		}
	}
	walk(c.kit.MenuRegistry().Items())
	return presets
}

func (c *menuController) requestLocale(ctx *route.Context) string {
	if locale := ctx.Lang(); locale != "" {
		return locale
	}
	return c.kit.Locale(ctx.Request().Header.Get("Accept-Language"))
}

func (c *menuController) tree(ctx *route.Context) error {
	rows, err := c.menus.Rows(ctx.Context())
	if err != nil {
		return err
	}
	locale := c.requestLocale(ctx)
	translate, presets := c.kit.TranslatorFor(locale), c.presets()
	nodes := make(map[uint64]*menuNode, len(rows))
	for _, row := range rows {
		nodes[row.ID] = c.describe(row, locale, translate, presets)
	}
	roots := []*menuNode{}
	for _, row := range rows {
		if row.ParentID == 0 {
			roots = append(roots, nodes[row.ID])
		} else if parent := nodes[row.ParentID]; parent != nil {
			parent.Children = append(parent.Children, nodes[row.ID])
		}
	}
	locales := []core.Map{}
	for _, name := range c.kit.AssetRegistry().Locales() {
		locales = append(locales, core.Map{"value": name, "label": c.kit.LocaleLabel(name)})
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	return ctx.JSON(core.Map{"data": roots, "meta": core.Map{"locales": locales, "locale": locale}})
}

func (c *menuController) routes(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.menu.list", "system.menu.create", "system.menu.edit") {
		return ctx.Error(http.StatusForbidden, "Menu permission is required")
	}
	rows, err := c.menus.Rows(ctx.Context())
	if err != nil {
		return err
	}
	locale := c.requestLocale(ctx)
	translate, presets := c.kit.TranslatorFor(locale), c.presets()
	used := map[string]*model.Menu{}
	for _, row := range rows {
		if row.Kind == string(menu.Route) {
			used[row.Route] = row
		}
	}
	title := func(row *model.Menu) string { return c.describe(row, locale, translate, presets).Title }
	// A module is named by its top-level preset group.
	modules := map[string]string{}
	for _, item := range c.kit.MenuRegistry().Items() {
		if item.Kind == menu.Directory && modules[item.ModuleName] == "" {
			modules[item.ModuleName] = translate(item.TitleKey, item.Title)
		}
	}
	items := []core.Map{}
	for _, page := range c.kit.PageRegistry().List() {
		if !service.Bindable(page) {
			continue
		}
		module := modules[page.Owner]
		if module == "" {
			module = translate(page.Owner+".title", page.Owner)
		}
		titles := map[string]string{}
		for _, name := range c.kit.AssetRegistry().Locales() {
			titles[name] = c.kit.TranslatorFor(name)(page.TitleKey, page.Title)
		}
		item := core.Map{"name": page.Name, "title": translate(page.TitleKey, page.Title), "titles": titles, "path": page.Path, "icon": page.Icon, "module": page.Owner, "module_title": module, "menu_id": 0, "location": ""}
		if row := used[page.Name]; row != nil {
			item["menu_id"], item["location"] = row.ID, service.Location(rows, row.ID, title)
		}
		items = append(items, item)
	}
	return ctx.JSON(core.Map{"data": items})
}

func (c *menuController) actions(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.menu.list", "system.menu.create", "system.menu.edit") {
		return ctx.Error(http.StatusForbidden, "Menu permission is required")
	}
	return ctx.JSON(core.Map{"data": c.kit.Permissions().Actions(ctx.Param[string]("name"), c.kit.Translator(ctx))})
}

type menuRouteNameInput struct {
	Name string `param:"name" desc:"Page route name"`
}

type menuIDInput struct {
	ID uint64 `param:"id" desc:"Menu ID"`
}

type menuInput struct {
	Kind         string                       `json:"kind" required:"true" desc:"Menu kind: group, route, or link"`
	ParentID     uint64                       `json:"parent_id" desc:"Parent menu ID (0 for root)"`
	Route        string                       `json:"route" desc:"Target page route name (when kind=route)"`
	Translations map[string]map[string]string `json:"translations" desc:"Localized titles as {locale: {title: text}}"`
	Icon         string                       `json:"icon" desc:"HugeIcons icon name"`
	URL          string                       `json:"url" desc:"External URL (when kind=link)"`
	Hidden       bool                         `json:"hidden" desc:"Whether the menu is hidden from navigation"`
}

type menuUpdateInput struct {
	ID uint64 `param:"id" desc:"Menu ID"`
	menuInput
}

type menuMoveInput struct {
	ID       uint64 `json:"id" required:"true" desc:"Menu ID to move"`
	ParentID uint64 `json:"parent_id" desc:"Target parent menu ID (0 for root)"`
	BeforeID uint64 `json:"before_id" desc:"Sibling menu ID to insert before (0 for end)"`
}

func (c *menuController) input(ctx *route.Context) (service.MenuInput, error) {
	var request struct {
		Values menuInput `body:"json"`
	}
	if err := ctx.Bind(&request); err != nil {
		return service.MenuInput{}, ctx.Error(http.StatusBadRequest, err)
	}
	input := request.Values
	titles := map[string]string{}
	for name, fields := range input.Translations {
		titles[name] = fields["title"]
	}
	return service.MenuInput{Kind: input.Kind, ParentID: input.ParentID, Route: input.Route, Titles: titles, Icon: input.Icon, URL: input.URL, Hidden: input.Hidden}, nil
}

// fail turns a menu validation error into a field error or a 404.
func (c *menuController) fail(ctx *route.Context, err error) error {
	var invalid *service.MenuError
	if !errors.As(err, &invalid) {
		return err
	}
	key := "system.menu.error." + invalid.Code
	if invalid.Missing {
		return ctx.Error(http.StatusNotFound, key)
	}
	message := c.kit.Translator(ctx)(key, invalid.Message)
	return aula.FieldErrors(message, map[string]string{menuField(invalid.Field): message})
}

func (c *menuController) one(ctx *route.Context, row *model.Menu) error {
	locale := c.requestLocale(ctx)
	return ctx.JSON(core.Map{"data": c.describe(row, locale, c.kit.TranslatorFor(locale), c.presets())})
}

func (c *menuController) create(ctx *route.Context) error {
	input, err := c.input(ctx)
	if err != nil {
		return err
	}
	row, err := c.menus.Create(ctx.Context(), input)
	if err != nil {
		return c.fail(ctx, err)
	}
	return c.one(ctx, row)
}

func (c *menuController) update(ctx *route.Context) error {
	input, err := c.input(ctx)
	if err != nil {
		return err
	}
	row, err := c.menus.Update(ctx.Context(), ctx.Param[uint64]("id"), input)
	if err != nil {
		return c.fail(ctx, err)
	}
	return c.one(ctx, row)
}

func (c *menuController) move(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.menu.edit") {
		return ctx.Error(http.StatusForbidden, "Menu editing permission is required")
	}
	var request struct {
		Values struct {
			ID       uint64 `json:"id"`
			ParentID uint64 `json:"parent_id"`
			BeforeID uint64 `json:"before_id"`
		} `body:"json"`
	}
	if err := ctx.Bind(&request); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	if err := c.menus.Move(ctx.Context(), request.Values.ID, request.Values.ParentID, request.Values.BeforeID); err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"ok": true}})
}

func (c *menuController) reset(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.menu.edit") {
		return ctx.Error(http.StatusForbidden, "Menu editing permission is required")
	}
	if err := c.menus.Reset(ctx.Context(), ctx.Param[uint64]("id")); err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"ok": true}})
}

func (c *menuController) remove(ctx *route.Context) error {
	removed, err := c.menus.Delete(ctx.Context(), ctx.Param[uint64]("id"))
	if err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"removed": removed}})
}

func (c *menuController) sync(ctx *route.Context) error {
	added, err := c.menus.Sync(ctx.Context(), nil)
	if err != nil {
		return err
	}
	return ctx.JSON(core.Map{"data": core.Map{"added": added}})
}

// menuField names the form field an error belongs to: titles are entered in
// the localized title field.
func menuField(field string) string {
	if field == "titles" {
		return "title"
	}
	return field
}
