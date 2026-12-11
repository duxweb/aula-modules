package admin

import (
	"errors"
	"net/http"
	"sort"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type dictionaryController struct {
	kit   *aula.Kit
	dicts *service.Dictionaries
}

// registerDictionaries mounts the dictionary editor. Pages read a
// dictionary's options from Aula's own endpoint, which every signed-in
// administrator may use; this editor needs the dictionary permissions.
func registerDictionaries(kit *aula.Kit, dicts *service.Dictionaries) error {
	c := &dictionaryController{kit: kit, dicts: dicts}
	if err := kit.Permissions().Resource("system.dictionary", "Dictionaries", "system.dictionaries"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "system.dictionary.list", Path: "/system/dictionaries", Module: "pages/dictionaries.js", Title: "Dictionaries", TitleKey: "system.dictionaries"}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("system.dictionary.list").Icon("book-02").Parent("system.config")); err != nil {
		return err
	}
	resource := kit.Admin().Resource("/system/dictionaries").Name("system.dictionary")
	resource.Get("list", "", c.list).Summary("List dictionaries").Schema(route.TypedSchema[emptyInput, core.Map]())
	resource.Post("create", "", c.create).Summary("Add a dictionary").Use(audited(kit)).Schema(route.TypedSchema[dictionaryPayloadInput, core.Map]())
	resource.Put("edit", "/{code}", c.update).Summary("Rename an added dictionary").Use(audited(kit)).Schema(route.TypedSchema[dictionaryUpdateInput, core.Map]())
	resource.Delete("delete", "/{code}", c.remove).Summary("Delete an added dictionary and its entries").Use(audited(kit)).Schema(route.TypedSchema[dictionaryCodeInput, core.Map]())
	// The entries belong to their dictionary: reading them is listing, changing them is editing.
	resource.Get("items", "/{code}/items", c.items).Summary("List the entries of a dictionary").SkipPermission().Schema(route.TypedSchema[dictionaryCodeInput, core.Map]())
	resource.Post("itemCreate", "/{code}/items", c.createItem).Summary("Add an entry").SkipPermission().Use(audited(kit)).Schema(route.TypedSchema[dictionaryItemCreateInput, core.Map]())
	resource.Post("itemOrder", "/{code}/items/order", c.order).Summary("Reorder the entries").SkipPermission().Use(audited(kit)).Schema(route.TypedSchema[dictionaryItemOrderInput, core.Map]())
	resource.Put("itemEdit", "/{code}/items/{value}", c.updateItem).Summary("Change an entry").SkipPermission().Use(audited(kit)).Schema(route.TypedSchema[dictionaryItemUpdateInput, core.Map]())
	resource.Post("itemReset", "/{code}/items/{value}/reset", c.resetItem).Summary("Restore a declared entry's defaults").SkipPermission().Use(audited(kit)).Schema(route.TypedSchema[dictionaryItemPathInput, core.Map]())
	resource.Delete("itemDelete", "/{code}/items/{value}", c.removeItem).Summary("Delete an added entry").SkipPermission().Use(audited(kit)).Schema(route.TypedSchema[dictionaryItemPathInput, core.Map]())
	return nil
}

// dictionaryInfo is one dictionary as the editor lists it.
type dictionaryInfo struct {
	Code string `json:"code"`
	Name string `json:"name"`
	// Translations holds the entered name as {locale: {"name": text}}, the
	// shape a localized form field reads and writes. Declared dictionaries have none.
	Translations map[string]map[string]string `json:"translations"`
	Remark       string                       `json:"remark"`
	Builtin      bool                         `json:"builtin"`
	// Module names the declaring module; empty for an added dictionary.
	Module      string `json:"module"`
	ModuleTitle string `json:"module_title"`
	Count       int    `json:"count"`
}

// dictionaryItem is one entry as the editor shows it.
type dictionaryItem struct {
	Value string `json:"value"`
	Label string `json:"label"`
	// Translations holds the entered label as {locale: {"label": text}}.
	Translations map[string]map[string]string `json:"translations"`
	// DefaultLabels is a declared entry's label in every language, for placeholders.
	DefaultLabels map[string]string `json:"default_labels"`
	Tone          string            `json:"tone"`
	DefaultTone   string            `json:"default_tone"`
	Sort          int               `json:"sort"`
	Enabled       bool              `json:"enabled"`
	Builtin       bool              `json:"builtin"`
	// Changed marks a declared entry an administrator changed.
	Changed bool `json:"changed"`
}

func tone(value string) string {
	if value == "" {
		return "neutral"
	}
	return value
}

func localized(labels map[string]string, field string) map[string]map[string]string {
	result := map[string]map[string]string{}
	for locale, text := range labels {
		result[locale] = map[string]string{field: text}
	}
	return result
}

func unlocalized(values map[string]map[string]string, field string) map[string]string {
	result := map[string]string{}
	for locale, fields := range values {
		result[locale] = fields[field]
	}
	return result
}

// moduleTitles names each module by its top-level preset group.
func (c *dictionaryController) moduleTitles(translate aula.Translate) map[string]string {
	titles := map[string]string{}
	for _, item := range c.kit.MenuRegistry().Items() {
		if item.Kind == menu.Directory && titles[item.ModuleName] == "" {
			titles[item.ModuleName] = translate(item.TitleKey, item.Title)
		}
	}
	return titles
}

func (c *dictionaryController) declaredInfo(definition aula.DictionaryDefinition, count int, translate aula.Translate, modules map[string]string) dictionaryInfo {
	name := translate(definition.LabelKey, definition.Label)
	if name == "" {
		name = definition.Code
	}
	title := modules[definition.Module]
	if title == "" {
		title = translate(definition.Module+".title", definition.Module)
	}
	return dictionaryInfo{Code: definition.Code, Name: name, Translations: map[string]map[string]string{}, Builtin: true, Module: definition.Module, ModuleTitle: title, Count: count}
}

func (c *dictionaryController) customInfo(row *model.Dictionary, count int, locale string, translate aula.Translate) dictionaryInfo {
	names := service.Labels(row.Names)
	name := aula.DictionaryEntry{Value: row.Code, Labels: names}.Text(locale, translate)
	return dictionaryInfo{Code: row.Code, Name: name, Translations: localized(names, "name"), Remark: row.Remark, Count: count}
}

func (c *dictionaryController) locales() []core.Map {
	locales := []core.Map{}
	for _, name := range c.kit.AssetRegistry().Locales() {
		locales = append(locales, core.Map{"value": name, "label": c.kit.LocaleLabel(name)})
	}
	return locales
}

func (c *dictionaryController) requestLocale(ctx *route.Context) string {
	if locale := ctx.Lang(); locale != "" {
		return locale
	}
	return c.kit.Locale(ctx.Request().Header.Get("Accept-Language"))
}

func (c *dictionaryController) list(ctx *route.Context) error {
	locale := c.requestLocale(ctx)
	translate := c.kit.TranslatorFor(locale)
	stored, err := c.dicts.AllItems(ctx.Context())
	if err != nil {
		return err
	}
	modules := c.moduleTitles(translate)
	items := []dictionaryInfo{}
	for _, definition := range c.kit.Dictionaries().Definitions() {
		count := len(aula.MergeDictionary(definition.Entries, service.Entries(stored[definition.Code])))
		items = append(items, c.declaredInfo(definition, count, translate, modules))
	}
	rows, err := c.dicts.Custom(ctx.Context())
	if err != nil {
		return err
	}
	for _, row := range rows {
		items = append(items, c.customInfo(row, len(stored[row.Code]), locale, translate))
	}
	// Module dictionaries first, by module and name; added ones after, by name.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Builtin != items[j].Builtin {
			return items[i].Builtin
		}
		if items[i].ModuleTitle != items[j].ModuleTitle {
			return items[i].ModuleTitle < items[j].ModuleTitle
		}
		return items[i].Name < items[j].Name
	})
	ctx.Response().Header().Set("Cache-Control", "no-store")
	return ctx.JSON(core.Map{"data": items, "meta": core.Map{"locales": c.locales(), "locale": locale, "tones": aula.DictionaryTones}})
}

func (c *dictionaryController) items(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.dictionary.list") {
		return ctx.Error(http.StatusForbidden, "Dictionary permission is required")
	}
	code := ctx.Param[string]("code")
	definition, row, err := c.dicts.Find(ctx.Context(), code)
	if err != nil {
		return c.fail(ctx, err)
	}
	rows, err := c.dicts.Items(ctx.Context(), code)
	if err != nil {
		return err
	}
	locale := c.requestLocale(ctx)
	translate := c.kit.TranslatorFor(locale)
	var info dictionaryInfo
	declared := map[string]aula.DictionaryEntry{}
	var entries []aula.DictionaryEntry
	if definition != nil {
		info = c.declaredInfo(*definition, 0, translate, c.moduleTitles(translate))
		for _, entry := range definition.Entries {
			declared[entry.Value] = entry
		}
		entries = definition.Entries
	} else {
		info = c.customInfo(row, 0, locale, translate)
	}
	changed := map[string]bool{}
	entered := map[string]map[string]string{}
	for _, item := range rows {
		changed[item.Value] = true
		entered[item.Value] = service.Labels(item.Labels)
	}
	merged := aula.MergeDictionary(entries, service.Entries(rows))
	info.Count = len(merged)
	data := make([]dictionaryItem, 0, len(merged))
	for _, entry := range merged {
		base, builtin := declared[entry.Value]
		item := dictionaryItem{
			Value: entry.Value, Label: entry.Text(locale, translate), Translations: localized(entered[entry.Value], "label"),
			DefaultLabels: map[string]string{}, Tone: tone(entry.Tone), DefaultTone: tone(base.Tone),
			Sort: entry.Sort, Enabled: !entry.Disabled, Builtin: builtin, Changed: builtin && changed[entry.Value],
		}
		if builtin {
			for _, name := range c.kit.AssetRegistry().Locales() {
				item.DefaultLabels[name] = c.kit.TranslatorFor(name)(base.LabelKey, base.Label)
			}
		}
		data = append(data, item)
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	return ctx.JSON(core.Map{"data": data, "meta": core.Map{"dictionary": info}})
}

// fail turns a dictionary error into a field error, a 422 or a 404, in the requester's language.
func (c *dictionaryController) fail(ctx *route.Context, err error) error {
	var invalid *service.DictionaryError
	if !errors.As(err, &invalid) {
		return err
	}
	key := "system.dictionary.error." + invalid.Code
	if invalid.Missing {
		return ctx.Error(http.StatusNotFound, key)
	}
	if invalid.Field == "" {
		return ctx.Error(http.StatusUnprocessableEntity, key)
	}
	message := c.kit.Translator(ctx)(key, invalid.Message)
	return aula.FieldErrors(message, map[string]string{invalid.Field: message})
}

type dictionaryCodeInput struct {
	Code string `param:"code" desc:"Dictionary code"`
}

type dictionaryPayloadInput struct {
	Code         string                       `json:"code" required:"true" desc:"Unique dictionary code"`
	Translations map[string]map[string]string `json:"translations" required:"true" desc:"Localized names as {locale: {name: text}}"`
	Remark       string                       `json:"remark" desc:"Optional description"`
}

type dictionaryUpdateInput struct {
	Code string `param:"code" desc:"Dictionary code"`
	dictionaryPayloadInput
}

type dictionaryItemPathInput struct {
	Code  string `param:"code" desc:"Dictionary code"`
	Value string `param:"value" desc:"Entry value"`
}

type dictionaryItemPayload struct {
	Value        string                       `json:"value" required:"true" desc:"Entry value"`
	Translations map[string]map[string]string `json:"translations" required:"true" desc:"Localized labels as {locale: {label: text}}"`
	Tone         string                       `json:"tone" desc:"Display tone (e.g. neutral, primary, success, warning, danger)"`
	Sort         int                          `json:"sort" desc:"Sort order"`
	Enabled      bool                         `json:"enabled" desc:"Whether the entry is enabled"`
}

type dictionaryItemCreateInput struct {
	Code string `param:"code" desc:"Dictionary code"`
	dictionaryItemPayload
}

type dictionaryItemUpdateInput struct {
	Code  string `param:"code" desc:"Dictionary code"`
	Value string `param:"value" desc:"Entry value"`
	dictionaryItemPayload
}

type dictionaryItemOrderInput struct {
	Code  string   `param:"code" desc:"Dictionary code"`
	Order []string `json:"order" required:"true" desc:"Ordered list of entry values"`
}

type dictionaryRequest struct {
	Values struct {
		Code         string                       `json:"code"`
		Translations map[string]map[string]string `json:"translations"`
		Remark       string                       `json:"remark"`
	} `body:"json"`
}

func (c *dictionaryController) dictionaryInput(ctx *route.Context) (service.DictionaryInput, error) {
	var request dictionaryRequest
	if err := ctx.Bind(&request); err != nil {
		return service.DictionaryInput{}, ctx.Error(http.StatusBadRequest, err)
	}
	values := request.Values
	return service.DictionaryInput{Code: values.Code, Names: unlocalized(values.Translations, "name"), Remark: values.Remark}, nil
}

func (c *dictionaryController) create(ctx *route.Context) error {
	input, err := c.dictionaryInput(ctx)
	if err != nil {
		return err
	}
	row, err := c.dicts.Create(ctx.Context(), input)
	if err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"code": row.Code}})
}

func (c *dictionaryController) update(ctx *route.Context) error {
	input, err := c.dictionaryInput(ctx)
	if err != nil {
		return err
	}
	row, err := c.dicts.Update(ctx.Context(), ctx.Param[string]("code"), input)
	if err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"code": row.Code}})
}

func (c *dictionaryController) remove(ctx *route.Context) error {
	if err := c.dicts.Delete(ctx.Context(), ctx.Param[string]("code")); err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"ok": true}})
}

// editable checks the permission every change to entries needs.
func (c *dictionaryController) editable(ctx *route.Context) error {
	if !aula.Allowed(c.kit, ctx, "system.dictionary.edit") {
		return ctx.Error(http.StatusForbidden, "Dictionary editing permission is required")
	}
	return nil
}

func (c *dictionaryController) itemInput(ctx *route.Context) (service.ItemInput, error) {
	var request struct {
		Values struct {
			Value        string                       `json:"value"`
			Translations map[string]map[string]string `json:"translations"`
			Tone         string                       `json:"tone"`
			Sort         int                          `json:"sort"`
			Enabled      bool                         `json:"enabled"`
		} `body:"json"`
	}
	if err := ctx.Bind(&request); err != nil {
		return service.ItemInput{}, ctx.Error(http.StatusBadRequest, err)
	}
	values := request.Values
	return service.ItemInput{Value: values.Value, Labels: unlocalized(values.Translations, "label"), Tone: values.Tone, Sort: values.Sort, Enabled: values.Enabled}, nil
}

func (c *dictionaryController) saveItem(ctx *route.Context, value string) error {
	if err := c.editable(ctx); err != nil {
		return err
	}
	input, err := c.itemInput(ctx)
	if err != nil {
		return err
	}
	saved, err := c.dicts.SaveItem(ctx.Context(), ctx.Param[string]("code"), value, input)
	if err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"value": saved}})
}

func (c *dictionaryController) createItem(ctx *route.Context) error { return c.saveItem(ctx, "") }

func (c *dictionaryController) updateItem(ctx *route.Context) error {
	return c.saveItem(ctx, ctx.Param[string]("value"))
}

func (c *dictionaryController) resetItem(ctx *route.Context) error {
	if err := c.editable(ctx); err != nil {
		return err
	}
	if err := c.dicts.ResetItem(ctx.Context(), ctx.Param[string]("code"), ctx.Param[string]("value")); err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"ok": true}})
}

func (c *dictionaryController) removeItem(ctx *route.Context) error {
	if err := c.editable(ctx); err != nil {
		return err
	}
	if err := c.dicts.DeleteItem(ctx.Context(), ctx.Param[string]("code"), ctx.Param[string]("value")); err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"ok": true}})
}

func (c *dictionaryController) order(ctx *route.Context) error {
	if err := c.editable(ctx); err != nil {
		return err
	}
	var request struct {
		Values struct {
			Order []string `json:"order"`
		} `body:"json"`
	}
	if err := ctx.Bind(&request); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	if err := c.dicts.Order(ctx.Context(), ctx.Param[string]("code"), request.Values.Order); err != nil {
		return c.fail(ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"ok": true}})
}
