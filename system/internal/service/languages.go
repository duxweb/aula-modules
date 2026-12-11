package service

import (
	"context"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/assets"
	"github.com/duxweb/oro"
	"golang.org/x/text/language"
)

// LoadLanguages asks the module's language store to read what administrators
// changed and hand it to the asset registry. The store lives for the
// application's lifetime, so boot reaches it by request rather than through
// a global.
var LoadLanguages = aula.RequestOf[struct{}, bool]("system.languages.load")

const (
	// maxLanguageName and maxTranslation bound what an administrator can
	// store, in characters. A translation fits a TEXT column on every driver.
	maxLanguageName = 64
	maxTranslation  = 4000
	// Translation list pages.
	defaultTranslationPage = 50
	maxTranslationPage     = 200
	// maxUnknownKeys bounds how many skipped keys an import names.
	maxUnknownKeys = 20
)

// LanguageError reports invalid language or translation input against one
// form field.
type LanguageError struct {
	Field string
	// Code selects the translation, "system.language.error.<code>"; Message
	// is its English text.
	Code    string
	Message string
	// Missing marks a language that does not exist, rather than invalid input.
	Missing bool
}

func (err *LanguageError) Error() string { return err.Message }

func invalidLanguage(field, code, message string) error {
	return &LanguageError{Field: field, Code: code, Message: message}
}

func missingLanguage() error {
	return &LanguageError{Field: "code", Code: "missing", Message: "Language not found", Missing: true}
}

// Language describes one language for the language list.
type Language struct {
	Code string `json:"code"`
	// Name is the entered name, or the default one of a built-in language.
	Name string `json:"name"`
	// DefaultName is what a built-in language is called while no name is
	// entered; it is empty for an added language.
	DefaultName string `json:"default_name"`
	Enabled     bool   `json:"enabled"`
	// Builtin marks a language at least one module ships a file for.
	Builtin bool `json:"builtin"`
	// Total counts the keys modules define in English; Translated those with
	// a text in this language; Overridden the texts entered in the admin.
	Total      int `json:"total"`
	Translated int `json:"translated"`
	Overridden int `json:"overridden"`
	// Deletable is false for built-in languages, which can only be disabled.
	Deletable bool `json:"deletable"`
	// Fallback marks English, which every other language falls back to.
	Fallback bool `json:"fallback"`
}

// TranslationQuery selects a page of one language's texts.
type TranslationQuery struct {
	Locale string
	Module string
	Search string
	// Status is "missing", "overridden" or anything else for every key.
	Status   string
	Page     int
	PageSize int
}

// Translation is one key in one language.
type Translation struct {
	Key    string `json:"key"`
	Module string `json:"module"`
	// Source is the English text modules define.
	Source string `json:"source"`
	// Default is this language's module text, empty when modules have none.
	Default string `json:"default"`
	// Value is the text in effect: the override, else Default.
	Value      string `json:"value"`
	Overridden bool   `json:"overridden"`
}

// TranslationPage is one page of a language's texts.
type TranslationPage struct {
	Rows     []Translation
	Total    int
	Page     int
	PageSize int
	// Modules lists every module that defines keys, for the filter.
	Modules []string
}

// ImportResult counts what importing a language pack did.
type ImportResult struct {
	// Imported counts overrides stored or removed.
	Imported int `json:"imported"`
	// Unchanged counts entries that already match, are empty, or repeat the
	// module text.
	Unchanged int `json:"unchanged"`
	// Unknown counts keys no module defines; UnknownKeys names the first few.
	Unknown     int      `json:"unknown"`
	UnknownKeys []string `json:"unknown_keys"`
}

// Languages stores what administrators change about languages: languages
// added in the admin, built-in ones renamed or disabled, and texts that
// replace module text. Module locale files stay the base; the store hands
// the asset registry everything layered over them, at boot and after every
// write. The registry is per process, so another instance of the application
// sees a change when it next loads.
type Languages struct {
	kit *aula.Kit
	// mu serializes writes and guards the loaded rows.
	mu     sync.Mutex
	loaded *languageRows
}

type languageRows struct {
	languages map[string]*model.Language
	// overrides holds the stored texts as locale → key → text.
	overrides map[string]map[string]string
}

// NewLanguages creates the language store for the system module.
func NewLanguages(kit *aula.Kit) *Languages { return &Languages{kit: kit} }

// Load reads the stored languages and texts and hands them to the registry.
func (languages *Languages) Load(ctx context.Context) error {
	languages.mu.Lock()
	defer languages.mu.Unlock()
	_, err := languages.load(ctx)
	return err
}

func (languages *Languages) load(ctx context.Context) (*languageRows, error) {
	stored, err := languages.kit.DB().Use[model.Language]().Get(ctx)
	if err != nil {
		return nil, err
	}
	texts, err := languages.kit.DB().Use[model.Translation]().Get(ctx)
	if err != nil {
		return nil, err
	}
	rows := &languageRows{languages: map[string]*model.Language{}, overrides: map[string]map[string]string{}}
	snapshot := assets.Languages{Overrides: rows.overrides, Names: map[string]string{}}
	for _, row := range stored {
		rows.languages[row.Code] = row
		snapshot.Added = append(snapshot.Added, row.Code)
		if !row.Enabled {
			snapshot.Disabled = append(snapshot.Disabled, row.Code)
		}
		if row.Name != "" {
			snapshot.Names[row.Code] = row.Name
		}
	}
	for _, text := range texts {
		if text.Value == "" {
			continue
		}
		if rows.overrides[text.Locale] == nil {
			rows.overrides[text.Locale] = map[string]string{}
		}
		rows.overrides[text.Locale][text.Key] = text.Value
	}
	languages.kit.AssetRegistry().SetLanguages(snapshot)
	languages.loaded = rows
	return rows, nil
}

// rows returns what was last loaded, loading it on first use.
func (languages *Languages) rows(ctx context.Context) (*languageRows, error) {
	languages.mu.Lock()
	defer languages.mu.Unlock()
	if languages.loaded != nil {
		return languages.loaded, nil
	}
	return languages.load(ctx)
}

// write runs one change in a transaction, then reloads so the registry and
// the next read reflect it.
func (languages *Languages) write(ctx context.Context, change func(tx *oro.DB) error) error {
	languages.mu.Lock()
	defer languages.mu.Unlock()
	if err := languages.kit.DB().Transaction(ctx, change); err != nil {
		return err
	}
	_, err := languages.load(ctx)
	return err
}

// NormalizeLocale returns a language code in its usual spelling, such as
// fr, fr-FR, zh-Hant or zh-Hant-TW, and whether it names a language the
// request matcher understands.
func NormalizeLocale(code string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(code), "-")
	if len(parts) == 0 || len(parts) > 3 {
		return "", false
	}
	letters := func(value string) bool {
		for _, char := range value {
			if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') {
				return false
			}
		}
		return true
	}
	if len(parts[0]) < 2 || len(parts[0]) > 3 || !letters(parts[0]) {
		return "", false
	}
	parts[0] = strings.ToLower(parts[0])
	rest := parts[1:]
	if len(rest) > 0 && len(rest[0]) == 4 && letters(rest[0]) {
		rest[0] = strings.ToUpper(rest[0][:1]) + strings.ToLower(rest[0][1:])
		rest = rest[1:]
	}
	if len(rest) > 0 && len(rest[0]) == 2 && letters(rest[0]) {
		rest[0] = strings.ToUpper(rest[0])
		rest = rest[1:]
	}
	if len(rest) > 0 {
		return "", false
	}
	normalized := strings.Join(parts, "-")
	// The request matcher parses every locale, so it must know this one.
	if _, err := language.Parse(normalized); err != nil || !assets.ValidLocale(normalized) {
		return "", false
	}
	return normalized, true
}

// defaultLanguageName names a built-in language in its own words while an
// administrator has not entered a name. Aula keeps the one table of names,
// so the language switcher shows the same.
func defaultLanguageName(code string) string {
	return aula.NativeLocaleName(code)
}

// keyModule returns the module a key belongs to: its first segment, as
// every module prefixes its keys with its name.
func keyModule(key string) string {
	module, _, _ := strings.Cut(key, ".")
	return module
}

func (languages *Languages) known(code string) bool {
	for _, locale := range languages.kit.AssetRegistry().AllLocales() {
		if locale == code {
			return true
		}
	}
	return false
}

func (languages *Languages) describe(registry *assets.Registry, rows *languageRows, source map[string]string, code string) (Language, int, error) {
	item := Language{Code: code, Enabled: true, Builtin: registry.BuiltinLocale(code), Total: len(source), Fallback: code == assets.FallbackLocale}
	if item.Builtin {
		item.DefaultName = defaultLanguageName(code)
	}
	item.Name, item.Deletable = item.DefaultName, !item.Builtin && !item.Fallback
	sortOrder := 0
	if row := rows.languages[code]; row != nil {
		item.Enabled, sortOrder = row.Enabled || item.Fallback, row.Sort
		if row.Name != "" {
			item.Name = row.Name
		}
	}
	if item.Name == "" {
		item.Name = code
	}
	defaults, err := registry.ModuleMessages(code)
	if err != nil {
		return Language{}, 0, err
	}
	overrides := rows.overrides[code]
	for key := range source {
		if overrides[key] != "" {
			item.Overridden++
			item.Translated++
		} else if defaults[key] != "" {
			item.Translated++
		}
	}
	return item, sortOrder, nil
}

// List returns every language, built-in ones first stored or not, with how
// far each is translated.
func (languages *Languages) List(ctx context.Context) ([]Language, error) {
	rows, err := languages.rows(ctx)
	if err != nil {
		return nil, err
	}
	registry := languages.kit.AssetRegistry()
	source, err := registry.ModuleMessages(assets.FallbackLocale)
	if err != nil {
		return nil, err
	}
	type ranked struct {
		Language
		sort int
	}
	items := []ranked{}
	for _, code := range registry.AllLocales() {
		item, sortOrder, err := languages.describe(registry, rows, source, code)
		if err != nil {
			return nil, err
		}
		items = append(items, ranked{Language: item, sort: sortOrder})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Builtin != items[j].Builtin {
			return items[i].Builtin
		}
		if items[i].sort != items[j].sort {
			return items[i].sort < items[j].sort
		}
		return items[i].Code < items[j].Code
	})
	result := make([]Language, 0, len(items))
	for _, item := range items {
		result = append(result, item.Language)
	}
	return result, nil
}

// Get returns one language as List describes it.
func (languages *Languages) Get(ctx context.Context, code string) (Language, error) {
	rows, err := languages.rows(ctx)
	if err != nil {
		return Language{}, err
	}
	if !languages.known(code) {
		return Language{}, missingLanguage()
	}
	registry := languages.kit.AssetRegistry()
	source, err := registry.ModuleMessages(assets.FallbackLocale)
	if err != nil {
		return Language{}, err
	}
	item, _, err := languages.describe(registry, rows, source, code)
	if err != nil {
		return Language{}, err
	}
	return item, nil
}

func languageName(name string, required bool) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" && required {
		return "", invalidLanguage("name", "name", "Enter a name for the language")
	}
	if utf8.RuneCountInString(name) > maxLanguageName {
		return "", invalidLanguage("name", "nameLong", "The name is too long")
	}
	return name, nil
}

// Create adds a language that exists only in the admin. Its texts arrive
// through the translation editor or an imported language pack.
func (languages *Languages) Create(ctx context.Context, code, name string) (Language, error) {
	normalized, ok := NormalizeLocale(code)
	if !ok {
		return Language{}, invalidLanguage("code", "code", "Enter a language code such as fr or fr-FR")
	}
	name, err := languageName(name, true)
	if err != nil {
		return Language{}, err
	}
	err = languages.write(ctx, func(tx *oro.DB) error {
		for _, locale := range languages.kit.AssetRegistry().AllLocales() {
			if strings.EqualFold(locale, normalized) {
				return invalidLanguage("code", "exists", "This language already exists")
			}
		}
		stored, err := tx.Use[model.Language]().Get(ctx)
		if err != nil {
			return err
		}
		position := 0
		for _, row := range stored {
			if strings.EqualFold(row.Code, normalized) {
				return invalidLanguage("code", "exists", "This language already exists")
			}
			if row.Sort > position {
				position = row.Sort
			}
		}
		_, err = tx.Use[model.Language]().Create(ctx, &model.Language{Code: normalized, Name: name, Enabled: true, Sort: position + 10})
		return err
	})
	if err != nil {
		return Language{}, err
	}
	return languages.Get(ctx, normalized)
}

// Update renames a language, enables it or disables it; a nil value is left
// as it is. A built-in language gets a row the first time it is changed, and
// loses it again once nothing differs from its defaults.
func (languages *Languages) Update(ctx context.Context, code string, name *string, enabled *bool) (Language, error) {
	err := languages.write(ctx, func(tx *oro.DB) error {
		if !languages.known(code) {
			return missingLanguage()
		}
		builtin := languages.kit.AssetRegistry().BuiltinLocale(code)
		stored, err := tx.Use[model.Language]().Where("Code", code).Get(ctx)
		if err != nil {
			return err
		}
		next := model.Language{Code: code, Enabled: true}
		if len(stored) > 0 {
			next = *stored[0]
		}
		if name != nil {
			if next.Name, err = languageName(*name, !builtin); err != nil {
				return err
			}
			// Entering the default name is the same as entering none.
			if builtin && next.Name == defaultLanguageName(code) {
				next.Name = ""
			}
		}
		if enabled != nil {
			if !*enabled && code == assets.FallbackLocale {
				return invalidLanguage("enabled", "fallback", "English is the fallback language and cannot be disabled")
			}
			next.Enabled = *enabled
		}
		switch {
		case len(stored) == 0 && builtin && next.Name == "" && next.Enabled:
			return nil
		case len(stored) == 0:
			_, err = tx.Use[model.Language]().Create(ctx, &next)
		case builtin && next.Name == "" && next.Enabled:
			_, err = tx.Use[model.Language]().Where("ID", next.ID).Delete(ctx)
		default:
			_, err = tx.Use[model.Language]().Where("ID", next.ID).Update(ctx, oro.Map{"Name": next.Name, "Enabled": next.Enabled})
		}
		return err
	})
	if err != nil {
		return Language{}, err
	}
	return languages.Get(ctx, code)
}

// Delete removes an added language with every text entered for it. A
// built-in language comes from module files and can only be disabled.
func (languages *Languages) Delete(ctx context.Context, code string) error {
	return languages.write(ctx, func(tx *oro.DB) error {
		if !languages.known(code) {
			return missingLanguage()
		}
		if code == assets.FallbackLocale || languages.kit.AssetRegistry().BuiltinLocale(code) {
			return invalidLanguage("code", "builtin", "A built-in language cannot be deleted; disable it instead")
		}
		if _, err := tx.Use[model.Translation]().Where("Locale", code).Delete(ctx); err != nil {
			return err
		}
		_, err := tx.Use[model.Language]().Where("Code", code).Delete(ctx)
		return err
	})
}

// tables returns what the translation editor compares for a language: the
// English module text, the language's own module text and its overrides.
func (languages *Languages) tables(ctx context.Context, locale string) (source, defaults, overrides map[string]string, err error) {
	rows, err := languages.rows(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if !languages.known(locale) {
		return nil, nil, nil, missingLanguage()
	}
	registry := languages.kit.AssetRegistry()
	if source, err = registry.ModuleMessages(assets.FallbackLocale); err != nil {
		return nil, nil, nil, err
	}
	if defaults, err = registry.ModuleMessages(locale); err != nil {
		return nil, nil, nil, err
	}
	return source, defaults, rows.overrides[locale], nil
}

func describeTranslation(key string, source, defaults, overrides map[string]string) Translation {
	row := Translation{Key: key, Module: keyModule(key), Source: source[key], Default: defaults[key], Value: defaults[key]}
	if text := overrides[key]; text != "" {
		row.Value, row.Overridden = text, true
	}
	return row
}

// Translations returns one page of a language's texts in key order. Only
// keys modules define in English are listed.
func (languages *Languages) Translations(ctx context.Context, query TranslationQuery) (TranslationPage, error) {
	source, defaults, overrides, err := languages.tables(ctx, query.Locale)
	if err != nil {
		return TranslationPage{}, err
	}
	page := TranslationPage{Rows: []Translation{}, Page: query.Page, PageSize: query.PageSize, Modules: []string{}}
	if page.Page < 1 {
		page.Page = 1
	}
	if page.PageSize < 1 {
		page.PageSize = defaultTranslationPage
	}
	if page.PageSize > maxTranslationPage {
		page.PageSize = maxTranslationPage
	}
	keys := make([]string, 0, len(source))
	modules := map[string]bool{}
	for key := range source {
		keys = append(keys, key)
		if module := keyModule(key); !modules[module] {
			modules[module] = true
			page.Modules = append(page.Modules, module)
		}
	}
	sort.Strings(keys)
	sort.Strings(page.Modules)
	search := strings.ToLower(strings.TrimSpace(query.Search))
	matched := []Translation{}
	for _, key := range keys {
		row := describeTranslation(key, source, defaults, overrides)
		if query.Module != "" && row.Module != query.Module {
			continue
		}
		if query.Status == "missing" && row.Value != "" || query.Status == "overridden" && !row.Overridden {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(row.Key), search) && !strings.Contains(strings.ToLower(row.Source), search) && !strings.Contains(strings.ToLower(row.Value), search) {
			continue
		}
		matched = append(matched, row)
	}
	page.Total = len(matched)
	if start := (page.Page - 1) * page.PageSize; start < len(matched) {
		end := start + page.PageSize
		if end > len(matched) {
			end = len(matched)
		}
		page.Rows = matched[start:end]
	}
	return page, nil
}

// SetTranslation replaces one text of a language. An empty text, or the
// module's own text, removes the override instead.
func (languages *Languages) SetTranslation(ctx context.Context, locale, key, value string) (Translation, error) {
	source, defaults, _, err := languages.tables(ctx, locale)
	if err != nil {
		return Translation{}, err
	}
	if _, defined := source[key]; !defined || key == "" {
		return Translation{}, invalidLanguage("key", "key", "No module defines this key")
	}
	if utf8.RuneCountInString(value) > maxTranslation {
		return Translation{}, invalidLanguage("value", "valueLong", "The text is too long")
	}
	err = languages.write(ctx, func(tx *oro.DB) error {
		if strings.TrimSpace(value) == "" || value == defaults[key] {
			_, err := tx.Use[model.Translation]().Where("Locale", locale).Where("Key", key).Delete(ctx)
			return err
		}
		return storeTranslation(ctx, tx, locale, key, value)
	})
	if err != nil {
		return Translation{}, err
	}
	_, _, overrides, err := languages.tables(ctx, locale)
	if err != nil {
		return Translation{}, err
	}
	return describeTranslation(key, source, defaults, overrides), nil
}

// storeTranslation writes one override. The table's unique index on locale
// and key backs this up should two writers ever meet.
func storeTranslation(ctx context.Context, tx *oro.DB, locale, key, value string) error {
	updated, err := tx.Use[model.Translation]().Where("Locale", locale).Where("Key", key).Update(ctx, oro.Map{"Value": value})
	if err != nil || updated > 0 {
		return err
	}
	// Writing the same text again reports no changed row on some drivers.
	existing, err := tx.Use[model.Translation]().Where("Locale", locale).Where("Key", key).Count(ctx)
	if err != nil || existing > 0 {
		return err
	}
	_, err = tx.Use[model.Translation]().Create(ctx, &model.Translation{Locale: locale, Key: key, Value: value})
	return err
}

// Export returns a language pack: every text in effect for the language, or
// with missing set, the keys it lacks with their English text for a
// translator to replace.
func (languages *Languages) Export(ctx context.Context, locale string, missing bool) (map[string]string, error) {
	source, defaults, overrides, err := languages.tables(ctx, locale)
	if err != nil {
		return nil, err
	}
	registry := languages.kit.AssetRegistry()
	if !missing {
		return registry.Messages(locale)
	}
	// A translator works from the wording in use, edited or not.
	english, err := registry.Messages(assets.FallbackLocale)
	if err != nil {
		return nil, err
	}
	pack := map[string]string{}
	for key := range source {
		if overrides[key] == "" && defaults[key] == "" {
			pack[key] = english[key]
		}
	}
	return pack, nil
}

// Import stores a language pack as overrides in one transaction. Keys no
// module defines are skipped and counted. An entry is left out when it is
// empty or repeats the module text; so is one that repeats the English text
// where the language has no text of its own, which is what an untouched
// line of an exported template looks like. An entry that returns a text to
// the module's wording removes its override.
func (languages *Languages) Import(ctx context.Context, locale string, pack map[string]string) (ImportResult, error) {
	source, defaults, _, err := languages.tables(ctx, locale)
	if err != nil {
		return ImportResult{}, err
	}
	english, err := languages.kit.AssetRegistry().Messages(assets.FallbackLocale)
	if err != nil {
		return ImportResult{}, err
	}
	keys := make([]string, 0, len(pack))
	for key, value := range pack {
		if utf8.RuneCountInString(value) > maxTranslation {
			return ImportResult{}, invalidLanguage("file", "valueLong", "The text is too long")
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var result ImportResult
	err = languages.write(ctx, func(tx *oro.DB) error {
		result = ImportResult{UnknownKeys: []string{}}
		stored, err := tx.Use[model.Translation]().Where("Locale", locale).Get(ctx)
		if err != nil {
			return err
		}
		current := make(map[string]string, len(stored))
		for _, row := range stored {
			current[row.Key] = row.Value
		}
		for _, key := range keys {
			value := pack[key]
			if _, defined := source[key]; !defined {
				result.Unknown++
				if len(result.UnknownKeys) < maxUnknownKeys {
					result.UnknownKeys = append(result.UnknownKeys, key)
				}
				continue
			}
			existing, overridden := current[key]
			switch {
			case strings.TrimSpace(value) == "", overridden && existing == value:
				result.Unchanged++
			case value == defaults[key]:
				if !overridden {
					result.Unchanged++
					continue
				}
				if _, err := tx.Use[model.Translation]().Where("Locale", locale).Where("Key", key).Delete(ctx); err != nil {
					return err
				}
				result.Imported++
			case !overridden && defaults[key] == "" && locale != assets.FallbackLocale && (value == source[key] || value == english[key]):
				result.Unchanged++
			default:
				if err := storeTranslation(ctx, tx, locale, key, value); err != nil {
					return err
				}
				result.Imported++
			}
		}
		return nil
	})
	return result, err
}
