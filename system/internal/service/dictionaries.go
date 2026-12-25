package service

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

// DictionaryError is dictionary input the store refuses, or a dictionary or
// entry that does not exist.
type DictionaryError struct {
	Field string
	// Code selects the translation, "system.dictionary.error.<code>"; Message
	// is its English text.
	Code    string
	Message string
	Missing bool
}

func (err *DictionaryError) Error() string { return err.Message }

func dictionaryInvalid(field, code, message string) error {
	return &DictionaryError{Field: field, Code: code, Message: message}
}

func dictionaryMissing(code, message string) error {
	return &DictionaryError{Code: code, Message: message, Missing: true}
}

// Dictionaries stores the dictionaries administrators add and the entries
// they add to or change in any dictionary. Declared dictionaries and their
// entries stay in code (aula.Kit.Dictionaries); a stored entry with a
// declared value changes that entry.
type dictCacheKey struct {
	partition string
	code      string
}

type Dictionaries struct {
	kit       *aula.Kit
	partition aula.PartitionFunc
	cacheOnce sync.Once
	cache     *aula.Cache[dictCacheKey, []aula.DictionaryEntry]
}

func NewDictionaries(kit *aula.Kit) *Dictionaries {
	return &Dictionaries{
		kit:       kit,
		partition: kitPartition(kit),
		cache:     aula.NewCache[dictCacheKey, []aula.DictionaryEntry](dictCacheMaxEntries, dictCacheTTL),
	}
}

func (dicts *Dictionaries) partitionKey(ctx context.Context) string {
	if dicts == nil || dicts.partition == nil {
		return ""
	}
	return dicts.partition(ctx)
}

func (dicts *Dictionaries) entriesCache() *aula.Cache[dictCacheKey, []aula.DictionaryEntry] {
	dicts.cacheOnce.Do(func() {
		if dicts.cache == nil {
			dicts.cache = aula.NewCache[dictCacheKey, []aula.DictionaryEntry](dictCacheMaxEntries, dictCacheTTL)
		}
	})
	return dicts.cache
}

// DictionaryInput is what the dictionary form sends.
type DictionaryInput struct {
	Code   string
	Names  map[string]string
	Remark string
}

// ItemInput is what the entry form sends. Labels may be empty for a
// declared entry, which then keeps its own label.
type ItemInput struct {
	Value   string
	Labels  map[string]string
	Tone    string
	Sort    int
	Enabled bool
}

// Labels decodes texts stored by locale, dropping blank ones.
func Labels(raw oro.JSONRaw) map[string]string {
	labels := map[string]string{}
	if len(raw) == 0 {
		return labels
	}
	var stored map[string]string
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return labels
	}
	for locale, text := range stored {
		if text = strings.TrimSpace(text); text != "" {
			labels[locale] = text
		}
	}
	return labels
}

// encodeLabels keeps the non-blank texts; nil when there are none.
func encodeLabels(labels map[string]string) oro.JSONRaw {
	kept := map[string]string{}
	for locale, text := range labels {
		if locale, text = strings.TrimSpace(locale), strings.TrimSpace(text); locale != "" && text != "" {
			kept[locale] = text
		}
	}
	if len(kept) == 0 {
		return nil
	}
	data, _ := json.Marshal(kept)
	return oro.JSONRaw(data)
}

func longest(labels map[string]string) int {
	size := 0
	for _, text := range labels {
		size = max(size, utf8.RuneCountInString(strings.TrimSpace(text)))
	}
	return size
}

// Custom returns the dictionaries administrators added, by code.
func (dicts *Dictionaries) Custom(ctx context.Context) ([]*model.Dictionary, error) {
	rows, err := dicts.kit.DB().Use[model.Dictionary]().Get(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Code < rows[j].Code })
	return rows, nil
}

// Find returns the declared dictionary or the stored one with this code.
func (dicts *Dictionaries) Find(ctx context.Context, code string) (*aula.DictionaryDefinition, *model.Dictionary, error) {
	if definition, ok := dicts.kit.Dictionaries().Definition(code); ok {
		return &definition, nil, nil
	}
	row, err := dicts.kit.DB().Use[model.Dictionary]().Where("Code", code).First(ctx)
	if err != nil {
		return nil, nil, err
	}
	if row == nil {
		return nil, nil, dictionaryMissing("missing", "The dictionary does not exist")
	}
	return nil, row, nil
}

func sortItems(rows []*model.DictionaryItem) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Sort != rows[j].Sort {
			return rows[i].Sort < rows[j].Sort
		}
		return rows[i].ID < rows[j].ID
	})
}

// Items returns the stored entries of one dictionary in order.
func (dicts *Dictionaries) Items(ctx context.Context, code string) ([]*model.DictionaryItem, error) {
	rows, err := dicts.kit.DB().Use[model.DictionaryItem]().Where("Dict", code).Get(ctx)
	if err != nil {
		return nil, err
	}
	sortItems(rows)
	return rows, nil
}

// AllItems returns every stored entry, by dictionary code.
func (dicts *Dictionaries) AllItems(ctx context.Context) (map[string][]*model.DictionaryItem, error) {
	rows, err := dicts.kit.DB().Use[model.DictionaryItem]().Get(ctx)
	if err != nil {
		return nil, err
	}
	sortItems(rows)
	result := map[string][]*model.DictionaryItem{}
	for _, row := range rows {
		result[row.Dict] = append(result[row.Dict], row)
	}
	return result, nil
}

// Entries turns stored entries into what aula.MergeDictionary lays over the declared ones.
func Entries(rows []*model.DictionaryItem) []aula.DictionaryEntry {
	entries := make([]aula.DictionaryEntry, 0, len(rows))
	for _, row := range rows {
		entry := aula.DictionaryEntry{Value: row.Value, Tone: row.Tone, Sort: row.Sort, Disabled: !row.Enabled}
		if labels := Labels(row.Labels); len(labels) > 0 {
			entry.Labels = labels
		}
		entries = append(entries, entry)
	}
	return entries
}

const (
	dictCacheTTL        = 30 * time.Second
	dictCacheMaxEntries = 512
)

func cloneDictEntries(src []aula.DictionaryEntry) []aula.DictionaryEntry {
	if len(src) == 0 {
		return nil
	}
	out := make([]aula.DictionaryEntry, len(src))
	for i, entry := range src {
		if len(entry.Labels) > 0 {
			labels := make(map[string]string, len(entry.Labels))
			for k, v := range entry.Labels {
				labels[k] = v
			}
			entry.Labels = labels
		}
		out[i] = entry
	}
	return out
}

func (dicts *Dictionaries) invalidate(ctx context.Context, code string) {
	if dicts == nil || code == "" {
		return
	}
	key := dictCacheKey{partition: dicts.partitionKey(ctx), code: code}
	if db := dicts.kit.DB(); db != nil {
		if err := db.OnCommitContext(ctx, func(context.Context) { dicts.entriesCache().Delete(key) }); err == nil {
			return
		}
	}
	dicts.entriesCache().Delete(key)
}

// Stored answers aula.DictionariesGet with a bounded, database-partitioned TTL in-memory cache.
func (dicts *Dictionaries) Stored(ctx context.Context, code string) ([]aula.DictionaryEntry, error) {
	db := dicts.kit.DB()
	if db == nil || code == "" {
		return nil, nil
	}
	if oro.TxFromContext(ctx, db) != nil {
		rows, err := dicts.Items(ctx, code)
		if err != nil {
			return nil, err
		}
		return Entries(rows), nil
	}
	key := dictCacheKey{partition: dicts.partitionKey(ctx), code: code}
	entries, err := dicts.entriesCache().GetOrLoad(ctx, key, func(ctx context.Context) ([]aula.DictionaryEntry, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		rows, err := dicts.Items(ctx, code)
		if err != nil {
			return nil, err
		}
		return cloneDictEntries(Entries(rows)), nil
	})
	if err != nil {
		return nil, err
	}
	return cloneDictEntries(entries), nil
}

func (dicts *Dictionaries) check(input DictionaryInput) (DictionaryInput, error) {
	input.Remark = strings.TrimSpace(input.Remark)
	if len(encodeLabels(input.Names)) == 0 {
		return input, dictionaryInvalid("name", "name_required", "Enter a name")
	}
	if longest(input.Names) > 64 {
		return input, dictionaryInvalid("name", "name_long", "The name is longer than 64 characters")
	}
	if utf8.RuneCountInString(input.Remark) > 255 {
		return input, dictionaryInvalid("remark", "remark_long", "The note is longer than 255 characters")
	}
	return input, nil
}

// Create adds a dictionary.
func (dicts *Dictionaries) Create(ctx context.Context, input DictionaryInput) (*model.Dictionary, error) {
	input.Code = strings.TrimSpace(input.Code)
	if !aula.ValidDictionaryCode(input.Code) {
		return nil, dictionaryInvalid("code", "code", "Use lowercase letters, digits and underscores, with dots between parts, such as crm.customer_source")
	}
	if _, ok := dicts.kit.Dictionaries().Definition(input.Code); ok {
		return nil, dictionaryInvalid("code", "code_taken", "Another dictionary uses this code")
	}
	if existing, err := dicts.kit.DB().Use[model.Dictionary]().Where("Code", input.Code).First(ctx); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, dictionaryInvalid("code", "code_taken", "Another dictionary uses this code")
	}
	input, err := dicts.check(input)
	if err != nil {
		return nil, err
	}
	row := &model.Dictionary{Code: input.Code, Names: encodeLabels(input.Names), Remark: input.Remark}
	if _, err := dicts.kit.DB().Use[model.Dictionary]().Create(ctx, row); err != nil {
		return nil, err
	}
	dicts.invalidate(ctx, row.Code)
	return row, nil
}

// custom returns an added dictionary; a declared one cannot be changed.
func (dicts *Dictionaries) custom(ctx context.Context, code string) (*model.Dictionary, error) {
	definition, row, err := dicts.Find(ctx, code)
	if err != nil {
		return nil, err
	}
	if definition != nil {
		return nil, dictionaryInvalid("", "builtin", "A module declares this dictionary; it cannot be renamed or deleted")
	}
	return row, nil
}

// Update renames an added dictionary or changes its note. Its code stays.
func (dicts *Dictionaries) Update(ctx context.Context, code string, input DictionaryInput) (*model.Dictionary, error) {
	row, err := dicts.custom(ctx, code)
	if err != nil {
		return nil, err
	}
	if input, err = dicts.check(input); err != nil {
		return nil, err
	}
	names := encodeLabels(input.Names)
	if _, err := dicts.kit.DB().Use[model.Dictionary]().Where("ID", row.ID).Update(ctx, oro.Map{"Names": names, "Remark": input.Remark}); err != nil {
		return nil, err
	}
	row.Names, row.Remark = names, input.Remark
	dicts.invalidate(ctx, code)
	return row, nil
}

// Delete removes an added dictionary and its entries.
func (dicts *Dictionaries) Delete(ctx context.Context, code string) error {
	row, err := dicts.custom(ctx, code)
	if err != nil {
		return err
	}
	return dicts.kit.DB().TransactionContext(ctx, func(txCtx context.Context) error {
		if _, err := dicts.kit.DB().Use[model.DictionaryItem]().Where("Dict", code).Delete(txCtx); err != nil {
			return err
		}
		if _, err := dicts.kit.DB().Use[model.Dictionary]().Where("ID", row.ID).Delete(txCtx); err != nil {
			return err
		}
		dicts.invalidate(txCtx, code)
		return nil
	})
}

// declared returns the entries a module declares for a dictionary, by value.
func (dicts *Dictionaries) declared(definition *aula.DictionaryDefinition) map[string]aula.DictionaryEntry {
	entries := map[string]aula.DictionaryEntry{}
	if definition != nil {
		for _, entry := range definition.Entries {
			entries[entry.Value] = entry
		}
	}
	return entries
}

func (dicts *Dictionaries) stored(ctx context.Context, code, value string) (*model.DictionaryItem, error) {
	return dicts.kit.DB().Use[model.DictionaryItem]().Where("Dict", code).Where("Value", value).First(ctx)
}

// SaveItem adds an entry when value is empty, and otherwise changes the
// entry with that value. Changing a declared entry stores what changed; its
// value stays, as it does for every entry once saved.
func (dicts *Dictionaries) SaveItem(ctx context.Context, code, value string, input ItemInput) (string, error) {
	definition, _, err := dicts.Find(ctx, code)
	if err != nil {
		return "", err
	}
	if input.Tone == "" {
		input.Tone = "neutral"
	}
	if !slices.Contains(aula.DictionaryTones, input.Tone) {
		return "", dictionaryInvalid("tone", "tone", "Choose one of the colours")
	}
	if longest(input.Labels) > 64 {
		return "", dictionaryInvalid("label", "label_long", "The label is longer than 64 characters")
	}
	declared := dicts.declared(definition)
	labels := encodeLabels(input.Labels)
	if value == "" {
		value = strings.TrimSpace(input.Value)
		if !aula.ValidDictionaryValue(value) {
			return "", dictionaryInvalid("value", "value", "Use letters, digits and _ . : -, at most 64 characters")
		}
		existing, err := dicts.stored(ctx, code, value)
		if err != nil {
			return "", err
		}
		if _, taken := declared[value]; taken || existing != nil {
			return "", dictionaryInvalid("value", "value_taken", "Another entry has this value")
		}
		if len(labels) == 0 {
			return "", dictionaryInvalid("label", "label_required", "Enter a label")
		}
		row := &model.DictionaryItem{Dict: code, Value: value, Labels: labels, Tone: input.Tone, Sort: input.Sort, Enabled: input.Enabled}
		_, err = dicts.kit.DB().Use[model.DictionaryItem]().Create(ctx, row)
		if err == nil {
			dicts.invalidate(ctx, code)
		}
		return value, err
	}
	row, err := dicts.stored(ctx, code, value)
	if err != nil {
		return "", err
	}
	if _, builtin := declared[value]; !builtin {
		if row == nil {
			return "", dictionaryMissing("item_missing", "The entry does not exist")
		}
		if len(labels) == 0 {
			return "", dictionaryInvalid("label", "label_required", "Enter a label")
		}
	}
	if row == nil {
		row = &model.DictionaryItem{Dict: code, Value: value, Labels: labels, Tone: input.Tone, Sort: input.Sort, Enabled: input.Enabled}
		_, err = dicts.kit.DB().Use[model.DictionaryItem]().Create(ctx, row)
		if err == nil {
			dicts.invalidate(ctx, code)
		}
		return value, err
	}
	_, err = dicts.kit.DB().Use[model.DictionaryItem]().Where("ID", row.ID).Update(ctx, oro.Map{"Labels": labels, "Tone": input.Tone, "Sort": input.Sort, "Enabled": input.Enabled})
	if err == nil {
		dicts.invalidate(ctx, code)
	}
	return value, err
}

// ResetItem drops the changes made to a declared entry.
func (dicts *Dictionaries) ResetItem(ctx context.Context, code, value string) error {
	definition, _, err := dicts.Find(ctx, code)
	if err != nil {
		return err
	}
	if _, builtin := dicts.declared(definition)[value]; !builtin {
		return dictionaryInvalid("", "not_builtin", "Only an entry a module declares has a default to restore")
	}
	_, err = dicts.kit.DB().Use[model.DictionaryItem]().Where("Dict", code).Where("Value", value).Delete(ctx)
	if err == nil {
		dicts.invalidate(ctx, code)
	}
	return err
}

// DeleteItem removes an entry an administrator added. A declared entry is
// disabled instead, since the module's code relies on it.
func (dicts *Dictionaries) DeleteItem(ctx context.Context, code, value string) error {
	definition, _, err := dicts.Find(ctx, code)
	if err != nil {
		return err
	}
	if _, builtin := dicts.declared(definition)[value]; builtin {
		return dictionaryInvalid("", "builtin_item", "A module declares this entry; disable it instead of deleting it")
	}
	row, err := dicts.stored(ctx, code, value)
	if err != nil {
		return err
	}
	if row == nil {
		return dictionaryMissing("item_missing", "The entry does not exist")
	}
	_, err = dicts.kit.DB().Use[model.DictionaryItem]().Where("ID", row.ID).Delete(ctx)
	if err == nil {
		dicts.invalidate(ctx, code)
	}
	return err
}

// Order numbers the entries in the order given, ten apart. A declared entry
// not yet changed gets a stored row for its new place.
func (dicts *Dictionaries) Order(ctx context.Context, code string, values []string) error {
	definition, _, err := dicts.Find(ctx, code)
	if err != nil {
		return err
	}
	declared := dicts.declared(definition)
	rows, err := dicts.Items(ctx, code)
	if err != nil {
		return err
	}
	byValue := map[string]*model.DictionaryItem{}
	for _, row := range rows {
		byValue[row.Value] = row
	}
	return dicts.kit.DB().TransactionContext(ctx, func(txCtx context.Context) error {
		for index, value := range values {
			sort := (index + 1) * 10
			if row := byValue[value]; row != nil {
				if row.Sort == sort {
					continue
				}
				if _, err := dicts.kit.DB().Use[model.DictionaryItem]().Where("ID", row.ID).Update(txCtx, oro.Map{"Sort": sort}); err != nil {
					return err
				}
				continue
			}
			entry, builtin := declared[value]
			if !builtin || entry.Sort == sort {
				continue
			}
			if _, err := dicts.kit.DB().Use[model.DictionaryItem]().Create(txCtx, &model.DictionaryItem{Dict: code, Value: value, Sort: sort, Enabled: !entry.Disabled}); err != nil {
				return err
			}
		}
		dicts.invalidate(txCtx, code)
		return nil
	})
}
