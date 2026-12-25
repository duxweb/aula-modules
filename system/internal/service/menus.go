package service

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/extensions/translation"
)

// Uncategorized is the preset key of the group that receives preset menus
// whose declared directory no longer exists.
const Uncategorized = "uncategorized"

// InstallMenus asks the module's navigation store to seed the preset menus
// of modules that were never installed. The store lives for the application's
// lifetime, so boot reaches it by request rather than through a global.
var InstallMenus = aula.RequestOf[struct{}, bool]("system.menus.install")

// MenuError reports invalid menu input against one form field.
type MenuError struct {
	Field string
	// Code selects the translation, "system.menu.error.<code>"; Message is
	// its English text.
	Code    string
	Message string
	// Missing marks a menu that does not exist, rather than invalid input.
	Missing bool
}

func (err *MenuError) Error() string { return err.Message }

func invalid(field, code, message string) error {
	return &MenuError{Field: field, Code: code, Message: message}
}

// MenuInput is what an administrator may set on a menu.
type MenuInput struct {
	Kind     string
	ParentID uint64
	Route    string
	Titles   map[string]string
	Icon     string
	URL      string
	Hidden   bool
}

const maxMenuCachePartitions = 256

// Menus stores the navigation tree. Routes and their pages stay in code; a
// route menu only names one. Preset declarations seed the tree when a module
// is installed and on a manual sync. A start adds only presets a module added
// since and removes those it dropped, so a menu an administrator deletes
// stays deleted.
type Menus struct {
	kit       *aula.Kit
	partition aula.PartitionFunc
	// mu serializes writes and guards the partitioned cached rows.
	mu     sync.Mutex
	cached map[string][]*model.Menu
	order  []string
}

// NewMenus creates the navigation store for the system module.
func NewMenus(kit *aula.Kit) *Menus {
	return &Menus{
		kit:       kit,
		partition: kitPartition(kit),
	}
}

func (menus *Menus) partitionKey(ctx context.Context) string {
	if menus == nil || menus.partition == nil {
		return ""
	}
	return menus.partition(ctx)
}

// Invalidate drops the cached tree across all database partitions.
func (menus *Menus) Invalidate() {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	clear(menus.cached)
	menus.order = nil
}

// InvalidatePartition drops the cached rows for a single database partition.
func (menus *Menus) InvalidatePartition(partition string) {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	menus.invalidatePartitionKeyLocked(partition)
}

func (menus *Menus) invalidatePartitionKeyLocked(part string) {
	if len(menus.cached) == 0 {
		return
	}
	if _, ok := menus.cached[part]; !ok {
		return
	}
	delete(menus.cached, part)
	if idx := slices.Index(menus.order, part); idx >= 0 {
		menus.order = slices.Delete(menus.order, idx, idx+1)
	}
}

// Rows returns every stored menu ordered by position among its siblings.
func (menus *Menus) Rows(ctx context.Context) ([]*model.Menu, error) {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	rows, err := menus.rows(ctx)
	if err != nil {
		return nil, err
	}
	return slices.Clone(rows), nil
}

func (menus *Menus) rows(ctx context.Context) ([]*model.Menu, error) {
	db := menus.kit.DB()
	if db != nil && oro.TxFromContext(ctx, db) != nil {
		rows, err := all(ctx, db)
		if err != nil {
			return nil, err
		}
		sortRows(rows)
		return rows, nil
	}
	part := menus.partitionKey(ctx)
	if menus.cached != nil {
		if rows, ok := menus.cached[part]; ok {
			return rows, nil
		}
	}
	rows, err := all(ctx, db)
	if err != nil {
		return nil, err
	}
	sortRows(rows)
	if menus.cached == nil {
		menus.cached = make(map[string][]*model.Menu)
	}
	if _, exists := menus.cached[part]; !exists {
		for len(menus.order) >= maxMenuCachePartitions {
			oldest := menus.order[0]
			menus.order = menus.order[1:]
			delete(menus.cached, oldest)
		}
		menus.order = append(menus.order, part)
	}
	menus.cached[part] = rows
	return rows, nil
}

func sortRows(rows []*model.Menu) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Sort != rows[j].Sort {
			return rows[i].Sort < rows[j].Sort
		}
		return rows[i].ID < rows[j].ID
	})
}

// titleField is the model field whose translations a menu stores.
const titleField = "Title"

// Titles returns the titles entered for a row, by locale, dropping blank
// ones. They live in the row's Oro translations, so any reader that uses the
// translation extension resolves the same titles.
func Titles(row *model.Menu) map[string]string {
	titles := map[string]string{}
	if len(row.Translations) == 0 {
		return titles
	}
	var stored map[string]map[string]any
	if json.Unmarshal([]byte(row.Translations), &stored) != nil {
		return titles
	}
	for locale, fields := range stored {
		if title, ok := fields[titleField].(string); ok {
			if title = strings.TrimSpace(title); title != "" {
				titles[locale] = title
			}
		}
	}
	return titles
}

// titleValues encodes entered titles as the columns that hold them: the
// translations, and the base title Oro falls back to, which is the English
// title when there is one.
func titleValues(titles map[string]string) (base string, translations oro.JSONRaw) {
	stored := map[string]map[string]string{}
	for locale, title := range titles {
		if title = strings.TrimSpace(title); title != "" && strings.TrimSpace(locale) != "" {
			stored[locale] = map[string]string{titleField: title}
		}
	}
	if len(stored) == 0 {
		return "", nil
	}
	data, _ := json.Marshal(stored)
	node := &menu.Node{Titles: titles}
	return node.AnyTitle(), oro.JSONRaw(data)
}

// all reads every menu with its translations, which Oro hides by default.
func all(ctx context.Context, db *oro.DB) ([]*model.Menu, error) {
	return db.Use[model.Menu]().SelectHidden("Translations").Get(ctx)
}

// Tree returns the stored navigation for the admin manifest.
func (menus *Menus) Tree(ctx context.Context) ([]*menu.Node, error) {
	rows, err := menus.Rows(ctx)
	if err != nil {
		return nil, err
	}
	return BuildTree(rows), nil
}

// BuildTree links rows into a tree. A row whose parent is gone is dropped
// with everything below it, as deleting a group deletes its contents.
func BuildTree(rows []*model.Menu) []*menu.Node {
	nodes := make(map[uint64]*menu.Node, len(rows))
	for _, row := range rows {
		nodes[row.ID] = &menu.Node{
			ID: row.ID, Kind: menu.NodeKind(row.Kind), Route: row.Route, PresetKey: row.PresetKey, Source: row.Source,
			Titles: Titles(row), Icon: row.Icon, URL: row.URL, Sort: row.Sort, Hidden: row.Hidden,
		}
	}
	roots := []*menu.Node{}
	for _, row := range rows {
		node := nodes[row.ID]
		if row.ParentID == 0 {
			roots = append(roots, node)
		} else if parent := nodes[row.ParentID]; parent != nil {
			parent.Children = append(parent.Children, node)
		}
	}
	return roots
}

// Sync inserts the preset menus that are missing for the selected modules;
// nil selects every loaded module. Existing rows, moved or renamed or not,
// are left as they are. A preset whose directory is not stored goes to the
// Uncategorized group. It returns how many menus were added.
func (menus *Menus) Sync(ctx context.Context, modules []string) (int, error) {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	added := 0
	db := menus.kit.DB()
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		var err error
		if added, err = menus.sync(txCtx, db, modules, nil); err != nil {
			return err
		}
		return menus.remember(txCtx, db, modules)
	})
	if err == nil {
		menus.invalidateAfterTxLocked(ctx)
	}
	return added, err
}

// SyncIn is Sync inside a caller's transaction, for installation and upgrades.
func (menus *Menus) SyncIn(ctx context.Context, tx *oro.DB, modules []string) (int, error) {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	added, err := menus.sync(ctx, tx, modules, nil)
	if err != nil {
		return 0, err
	}
	if err := menus.remember(ctx, tx, modules); err != nil {
		return 0, err
	}
	part := menus.partitionKey(ctx)
	menus.invalidatePartitionKeyLocked(part)
	_ = tx.OnCommit(func() { menus.InvalidatePartition(part) })
	return added, nil
}

// sync inserts the missing preset menus of the selected modules; keys, when
// set, limits it to those presets.
func (menus *Menus) sync(ctx context.Context, tx *oro.DB, modules []string, keys map[string]bool) (int, error) {
	wanted := func(key string) bool { return keys == nil || keys[key] }
	selected := func(string) bool { return true }
	if modules != nil {
		names := map[string]bool{}
		for _, name := range modules {
			names[name] = true
		}
		selected = func(module string) bool { return names[module] }
	}
	rows, err := all(ctx, tx)
	if err != nil {
		return 0, err
	}
	groups, routes := map[string]*model.Menu{}, map[string]*model.Menu{}
	last := map[uint64]int{}
	for _, row := range rows {
		if row.PresetKey != "" {
			groups[row.PresetKey] = row
		}
		if row.Kind == string(menu.Route) && row.Route != "" {
			routes[row.Route] = row
		}
		if row.Sort > last[row.ParentID] {
			last[row.ParentID] = row.Sort
		}
	}
	added := 0
	create := func(row *model.Menu) (*model.Menu, error) {
		created, err := tx.Use[model.Menu]().Create(ctx, row)
		if err != nil {
			return nil, err
		}
		added++
		return created, nil
	}
	uncategorized := func() (uint64, error) {
		if row := groups[Uncategorized]; row != nil {
			return row.ID, nil
		}
		titles := map[string]string{}
		for _, locale := range menus.kit.AssetRegistry().Locales() {
			titles[locale] = menus.kit.TranslatorFor(locale)("system.menu.uncategorized", "Uncategorized")
		}
		if len(titles) == 0 {
			titles["en-US"] = "Uncategorized"
		}
		base, translations := titleValues(titles)
		row, err := create(&model.Menu{Fields: translation.Fields{Translations: translations}, Kind: string(menu.Group), PresetKey: Uncategorized, Source: "system", Title: base, Sort: last[0] + 10})
		if err != nil {
			return 0, err
		}
		groups[Uncategorized] = row
		return row.ID, nil
	}
	// Groups are inserted before the menus inside them. A directory that is
	// not stored, because its module is not selected or an administrator
	// deleted it, leaves its presets without a parent.
	var walk func(items []*menu.Item, parent uint64, stored bool) error
	walk = func(items []*menu.Item, parent uint64, stored bool) error {
		for _, item := range items {
			if item.Kind == menu.Directory {
				row := groups[item.Alias]
				if row == nil && stored && selected(item.ModuleName) && wanted(item.Alias) {
					if row, err = create(&model.Menu{ParentID: parent, Kind: string(menu.Group), PresetKey: item.Alias, Source: item.ModuleName, Sort: item.SortOrder}); err != nil {
						return err
					}
					groups[item.Alias] = row
				}
				var id uint64
				if row != nil {
					id = row.ID
				}
				if err := walk(item.ChildItems, id, row != nil); err != nil {
					return err
				}
				continue
			}
			if routes[item.Alias] != nil || !selected(item.ModuleName) || !wanted(item.Alias) {
				continue
			}
			target := parent
			if !stored {
				if target, err = uncategorized(); err != nil {
					return err
				}
			}
			row, err := create(&model.Menu{ParentID: target, Kind: string(menu.Route), Route: item.Alias, Source: item.ModuleName, Sort: item.SortOrder})
			if err != nil {
				return err
			}
			routes[item.Alias] = row
		}
		return nil
	}
	if err := walk(menus.kit.MenuRegistry().Items(), 0, true); err != nil {
		return 0, err
	}
	return added, nil
}

// presets lists the keys of the preset menus each loaded module declares, in
// the order modules first appear.
func (menus *Menus) presets() ([]string, map[string][]string) {
	names, keys := []string{}, map[string][]string{}
	var walk func([]*menu.Item)
	walk = func(items []*menu.Item) {
		for _, item := range items {
			if item.ModuleName != "" {
				if _, seen := keys[item.ModuleName]; !seen {
					names = append(names, item.ModuleName)
				}
				keys[item.ModuleName] = append(keys[item.ModuleName], item.Alias)
			}
			walk(item.ChildItems)
		}
	}
	walk(menus.kit.MenuRegistry().Items())
	return names, keys
}

// loadedModules lists the modules that declare preset menus.
func (menus *Menus) loadedModules() []string {
	names, _ := menus.presets()
	return names
}

func presetSet(record *model.InstalledModule) map[string]bool {
	set := map[string]bool{}
	var keys []string
	if record != nil && json.Unmarshal([]byte(record.Presets), &keys) == nil {
		for _, key := range keys {
			set[key] = true
		}
	}
	return set
}

func encodePresets(keys []string) string {
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	data, _ := json.Marshal(sorted)
	return string(data)
}

// remember records the presets the selected installed modules declare now;
// nil selects every loaded module.
func (menus *Menus) remember(ctx context.Context, tx *oro.DB, modules []string) error {
	names, keys := menus.presets()
	if modules != nil {
		names = modules
	}
	for _, name := range names {
		if _, err := tx.Use[model.InstalledModule]().Where("Name", name).Update(ctx, oro.Map{"Presets": encodePresets(keys[name])}); err != nil {
			return err
		}
	}
	return nil
}

// Install seeds the preset menus of loaded modules that have never been
// installed; a module named in only limits the check to itself. For a module
// already installed it adds only the presets added since the last start and
// removes the menus of presets the module no longer declares, so menus an
// administrator deleted stay deleted.
func (menus *Menus) Install(ctx context.Context, only ...string) error {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	db := menus.kit.DB()
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		return menus.install(txCtx, db, only...)
	})
	if err == nil {
		menus.invalidateAfterTxLocked(ctx)
	}
	return err
}

// InstallIn is Install inside a caller's transaction.
func (menus *Menus) InstallIn(ctx context.Context, tx *oro.DB) error {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	if err := menus.install(ctx, tx); err != nil {
		return err
	}
	part := menus.partitionKey(ctx)
	menus.invalidatePartitionKeyLocked(part)
	_ = tx.OnCommit(func() { menus.InvalidatePartition(part) })
	return nil
}

func (menus *Menus) install(ctx context.Context, tx *oro.DB, only ...string) error {
	records, err := tx.Use[model.InstalledModule]().Get(ctx)
	if err != nil {
		return err
	}
	installed := map[string]*model.InstalledModule{}
	for _, record := range records {
		installed[record.Name] = record
	}
	limit := map[string]bool{}
	for _, name := range only {
		limit[name] = true
	}
	names, keys := menus.presets()
	inNames := map[string]bool{}
	for _, name := range names {
		inNames[name] = true
	}
	active := map[string]bool{}
	for _, name := range only {
		active[name] = true
	}
	for _, page := range menus.kit.PageRegistry().List() {
		active[page.Owner] = true
	}
	for _, resource := range menus.kit.Permissions().Resources() {
		active[resource.Module] = true
	}
	for _, resource := range menus.kit.Resources() {
		active[resource.Module] = true
	}
	extra := make([]string, 0)
	for name := range installed {
		if active[name] && !inNames[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	names = append(names, extra...)
	fresh := []string{}
	for _, name := range names {
		if len(limit) > 0 && !limit[name] {
			continue
		}
		record := installed[name]
		if record == nil {
			fresh = append(fresh, name)
			continue
		}
		seen, current := presetSet(record), map[string]bool{}
		added := map[string]bool{}
		for _, key := range keys[name] {
			current[key] = true
			if !seen[key] {
				added[key] = true
			}
		}
		dropped := map[string]bool{}
		for key := range seen {
			if !current[key] {
				dropped[key] = true
			}
		}
		if len(added) == 0 && len(dropped) == 0 {
			continue
		}
		if len(added) > 0 {
			if _, err := menus.sync(ctx, tx, []string{name}, added); err != nil {
				return err
			}
		}
		if err := menus.prune(ctx, tx, name, dropped); err != nil {
			return err
		}
		if _, err := tx.Use[model.InstalledModule]().Where("ID", record.ID).Update(ctx, oro.Map{"Presets": encodePresets(keys[name])}); err != nil {
			return err
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	if _, err := menus.sync(ctx, tx, fresh, nil); err != nil {
		return err
	}
	for _, name := range fresh {
		if _, err := tx.Use[model.InstalledModule]().Create(ctx, &model.InstalledModule{Name: name, Presets: encodePresets(keys[name])}); err != nil {
			return err
		}
	}
	return nil
}

// prune removes a module's menus for presets it no longer declares: route
// menus outright, groups only once nothing else is left in them, so what an
// administrator put there stays.
func (menus *Menus) prune(ctx context.Context, tx *oro.DB, module string, dropped map[string]bool) error {
	if len(dropped) == 0 {
		return nil
	}
	rows, err := all(ctx, tx)
	if err != nil {
		return err
	}
	remove := map[uint64]bool{}
	for _, row := range rows {
		if row.Source == module && row.Kind == string(menu.Route) && dropped[row.Route] {
			remove[row.ID] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, row := range rows {
			if row.Source != module || row.Kind != string(menu.Group) || !dropped[row.PresetKey] || remove[row.ID] {
				continue
			}
			empty := true
			for _, child := range children(rows, row.ID) {
				empty = empty && remove[child.ID]
			}
			if empty {
				remove[row.ID], changed = true, true
			}
		}
	}
	for id := range remove {
		if _, err := tx.Use[model.Menu]().Where("ID", id).Delete(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (menus *Menus) invalidateAfterTxLocked(ctx context.Context) {
	part := menus.partitionKey(ctx)
	menus.invalidatePartitionKeyLocked(part)
	if db := menus.kit.DB(); db != nil {
		_ = db.OnCommitContext(ctx, func(context.Context) { menus.InvalidatePartition(part) })
	}
}

// Uninstall deletes a removed module's menus and its installation record, so
// installing it again seeds its menus afresh.
func (menus *Menus) Uninstall(ctx context.Context, module string) error {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	db := menus.kit.DB()
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		rows, err := all(txCtx, db)
		if err != nil {
			return err
		}
		remove := map[uint64]bool{}
		for _, row := range rows {
			if row.Source == module && row.Kind != string(menu.Group) {
				remove[row.ID] = true
			}
		}
		// A group goes once it is empty; it stays while it still holds what
		// administrators or other modules put in it.
		for changed := true; changed; {
			changed = false
			for _, row := range rows {
				if row.Source != module || row.Kind != string(menu.Group) || remove[row.ID] {
					continue
				}
				empty := true
				for _, child := range children(rows, row.ID) {
					empty = empty && remove[child.ID]
				}
				if empty {
					remove[row.ID], changed = true, true
				}
			}
		}
		for id := range remove {
			if _, err := db.Use[model.Menu]().Where("ID", id).Delete(txCtx); err != nil {
				return err
			}
		}
		_, err = db.Use[model.InstalledModule]().Where("Name", module).Delete(txCtx)
		return err
	})
	if err == nil {
		menus.invalidateAfterTxLocked(ctx)
	}
	return err
}

func children(rows []*model.Menu, parent uint64) []*model.Menu {
	result := []*model.Menu{}
	for _, row := range rows {
		if row.ParentID == parent {
			result = append(result, row)
		}
	}
	return result
}

func find(rows []*model.Menu, id uint64) *model.Menu {
	for _, row := range rows {
		if row.ID == id {
			return row
		}
	}
	return nil
}

// descendants returns id and every menu below it.
func descendants(rows []*model.Menu, id uint64) map[uint64]bool {
	result := map[uint64]bool{id: true}
	for changed := true; changed; {
		changed = false
		for _, row := range rows {
			if result[row.ParentID] && !result[row.ID] {
				result[row.ID], changed = true, true
			}
		}
	}
	return result
}

// Bindable reports whether a page route can be offered to a route menu:
// its address has no parameters and it is not the installer's.
func Bindable(page menu.PageRoute) bool { return !page.HasParams() && page.Owner != "install" }

func (menus *Menus) validate(rows []*model.Menu, current *model.Menu, input *MenuInput) error {
	kind := menu.NodeKind(input.Kind)
	if current != nil {
		kind = menu.NodeKind(current.Kind)
	}
	switch kind {
	case menu.Group, menu.Route, menu.Link, menu.Iframe:
	default:
		return invalid("kind", "kind", "Choose a menu type")
	}
	input.Kind = string(kind)
	if input.ParentID != 0 {
		parent := find(rows, input.ParentID)
		if parent == nil || parent.Kind != string(menu.Group) {
			return invalid("parent_id", "parent", "The parent must be a group")
		}
		if current != nil && descendants(rows, current.ID)[input.ParentID] {
			return invalid("parent_id", "cycle", "A menu cannot be moved into itself")
		}
	}
	input.Icon, input.URL, input.Route = strings.TrimSpace(input.Icon), strings.TrimSpace(input.URL), strings.TrimSpace(input.Route)
	_, entered := titleValues(input.Titles)
	titled := entered != nil
	switch kind {
	case menu.Route:
		input.URL = ""
		page, ok := menus.kit.PageRegistry().Get(input.Route)
		// The route already bound stays valid while its module is stopped.
		if (!ok || !Bindable(page)) && (current == nil || current.Route != input.Route) {
			return invalid("route", "route", "Choose a registered page")
		}
		for _, row := range rows {
			if row.Kind == string(menu.Route) && row.Route == input.Route && (current == nil || row.ID != current.ID) {
				return invalid("route", "routeUsed", "This page already has a menu")
			}
		}
	case menu.Group:
		input.URL, input.Route = "", ""
		// A preset group inherits its title; any other group needs its own.
		if !titled && (current == nil || current.PresetKey == "") {
			return invalid("titles", "title", "Enter a title in at least one language")
		}
	default:
		input.Route = ""
		if !titled {
			return invalid("titles", "title", "Enter a title in at least one language")
		}
		target, err := url.Parse(input.URL)
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
			return invalid("url", "url", "Enter a full http or https address")
		}
	}
	return nil
}

// Create adds a custom menu at the end of its parent.
func (menus *Menus) Create(ctx context.Context, input MenuInput) (*model.Menu, error) {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	var created *model.Menu
	db := menus.kit.DB()
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		rows, err := all(txCtx, db)
		if err != nil {
			return err
		}
		if err := menus.validate(rows, nil, &input); err != nil {
			return err
		}
		position := 0
		for _, row := range children(rows, input.ParentID) {
			if row.Sort > position {
				position = row.Sort
			}
		}
		base, translations := titleValues(input.Titles)
		created, err = db.Use[model.Menu]().Create(txCtx, &model.Menu{
			Fields:   translation.Fields{Translations: translations},
			ParentID: input.ParentID, Kind: input.Kind, Route: input.Route, Source: menu.Custom,
			Title: base, Icon: input.Icon, URL: input.URL, Sort: position + 10, Hidden: input.Hidden,
		})
		if err == nil {
			created.Translations = translations
		}
		return err
	})
	if err == nil {
		menus.invalidateAfterTxLocked(ctx)
	}
	return created, err
}

// Update changes a menu. Its type is fixed; a new parent places it last there.
func (menus *Menus) Update(ctx context.Context, id uint64, input MenuInput) (*model.Menu, error) {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	var updated *model.Menu
	db := menus.kit.DB()
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		rows, err := all(txCtx, db)
		if err != nil {
			return err
		}
		current := find(rows, id)
		if current == nil {
			return &MenuError{Code: "missing", Message: "Menu not found", Missing: true}
		}
		if err := menus.validate(rows, current, &input); err != nil {
			return err
		}
		// The entered titles replace the stored ones as a whole, so clearing
		// a language's title returns it to the inherited default.
		base, translations := titleValues(input.Titles)
		values := oro.Map{"Route": input.Route, "Title": base, "Translations": translations, "Icon": input.Icon, "URL": input.URL, "Hidden": input.Hidden}
		if input.ParentID != current.ParentID {
			position := 0
			for _, row := range children(rows, input.ParentID) {
				if row.Sort > position {
					position = row.Sort
				}
			}
			values["ParentID"], values["Sort"] = input.ParentID, position+10
		}
		if _, err := db.Use[model.Menu]().Where("ID", id).Update(txCtx, values); err != nil {
			return err
		}
		updated, err = db.Use[model.Menu]().SelectHidden("Translations").Where("ID", id).First(txCtx)
		return err
	})
	if err == nil {
		menus.invalidateAfterTxLocked(ctx)
	}
	return updated, err
}

// Reset clears the entered title and icon, so both are inherited again.
func (menus *Menus) Reset(ctx context.Context, id uint64) error {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	rows, err := menus.kit.DB().Use[model.Menu]().Where("ID", id).Get(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return &MenuError{Code: "missing", Message: "Menu not found", Missing: true}
	}
	if rows[0].Kind != string(menu.Route) && rows[0].PresetKey == "" {
		return invalid("titles", "reset", "Only a page menu or a preset group has a default title")
	}
	if _, err = menus.kit.DB().Use[model.Menu]().Where("ID", id).Update(ctx, oro.Map{"Title": "", "Translations": oro.JSONRaw(nil), "Icon": ""}); err != nil {
		return err
	}
	menus.invalidateAfterTxLocked(ctx)
	return nil
}

// Move places a menu in parent, before the sibling before, or last when
// before is zero. Siblings are renumbered so the order survives a restart.
func (menus *Menus) Move(ctx context.Context, id, parent, before uint64) error {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	db := menus.kit.DB()
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		rows, err := all(txCtx, db)
		if err != nil {
			return err
		}
		sortRows(rows)
		current := find(rows, id)
		if current == nil {
			return &MenuError{Code: "missing", Message: "Menu not found", Missing: true}
		}
		if parent != 0 {
			target := find(rows, parent)
			if target == nil || target.Kind != string(menu.Group) {
				return invalid("parent_id", "parent", "The parent must be a group")
			}
			if descendants(rows, id)[parent] {
				return invalid("parent_id", "cycle", "A menu cannot be moved into itself")
			}
		}
		siblings := []*model.Menu{}
		placed := false
		for _, row := range children(rows, parent) {
			if row.ID == id {
				continue
			}
			if row.ID == before {
				siblings, placed = append(siblings, current), true
			}
			siblings = append(siblings, row)
		}
		if before != 0 && !placed {
			return invalid("before_id", "before", "The menu to place before is not in that group")
		}
		if !placed {
			siblings = append(siblings, current)
		}
		for index, row := range siblings {
			position := (index + 1) * 10
			if row.Sort == position && (row.ID != id || row.ParentID == parent) {
				continue
			}
			if _, err := db.Use[model.Menu]().Where("ID", row.ID).Update(txCtx, oro.Map{"ParentID": parent, "Sort": position}); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		menus.invalidateAfterTxLocked(ctx)
	}
	return err
}

// Delete removes a menu and everything below it. Only the navigation entry
// goes: the page and its permission are untouched.
func (menus *Menus) Delete(ctx context.Context, id uint64) (int, error) {
	menus.mu.Lock()
	defer menus.mu.Unlock()
	removed := 0
	db := menus.kit.DB()
	err := db.TransactionContext(ctx, func(txCtx context.Context) error {
		rows, err := all(txCtx, db)
		if err != nil {
			return err
		}
		if find(rows, id) == nil {
			return &MenuError{Code: "missing", Message: "Menu not found", Missing: true}
		}
		for target := range descendants(rows, id) {
			if _, err := db.Use[model.Menu]().Where("ID", target).Delete(txCtx); err != nil {
				return err
			}
			removed++
		}
		return nil
	})
	if err == nil {
		menus.invalidateAfterTxLocked(ctx)
	}
	return removed, err
}

// Location names where a menu sits, for telling an administrator which menu
// already uses a page.
func Location(rows []*model.Menu, id uint64, title func(*model.Menu) string) string {
	parts := []string{}
	for row := find(rows, id); row != nil; row = find(rows, row.ParentID) {
		parts = append([]string{title(row)}, parts...)
		if len(parts) > 16 {
			break
		}
	}
	return strings.Join(parts, " / ")
}
