package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
)

var codeSeparators = regexp.MustCompile(`[^a-z0-9_.]+`)

// dictionaries moves entries kept in the old single table, where each row
// named its dictionary in Category, into dictionaries and their entries. An
// entry's Key becomes its value. A category that is not a valid code is
// lowercased and its other characters become underscores. The two example
// entries fresh installations used to seed are not carried over. Labels were
// one text for every language; it is kept as the Chinese text when it holds
// Chinese, the English text otherwise, and other languages fall back to it.
// The old table is then dropped.
func dictionaries(ctx context.Context, tx *oro.DB, kit *aula.Kit) error {
	var rows []oro.Map
	// The nested transaction keeps a missing table from aborting this one.
	_ = tx.Transaction(ctx, func(inner *oro.DB) error {
		found, err := inner.Table("system_dictionaries").Get(ctx)
		if err == nil {
			rows = found
		}
		return err
	})
	if rows == nil {
		return nil
	}
	chinese := slices.Contains(kit.AssetRegistry().Locales(), "zh-CN")
	labels := func(text string) oro.JSONRaw {
		text = strings.TrimSpace(text)
		if text == "" {
			return nil
		}
		locale := "en-US"
		if chinese && strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			locale = "zh-CN"
		}
		data, _ := json.Marshal(map[string]string{locale: text})
		return oro.JSONRaw(data)
	}
	known := map[string]bool{}
	for _, row := range rows {
		category := strings.TrimSpace(core.Cast[string](row["category"]))
		key := strings.TrimSpace(core.Cast[string](row["key"]))
		value := strings.TrimSpace(core.Cast[string](row["value"]))
		label := core.Cast[string](row["label"])
		if category == "system.status" && ((key == "enabled" && value == "true" && label == "Enabled") || (key == "disabled" && value == "false" && label == "Disabled")) {
			continue
		}
		code := category
		if !aula.ValidDictionaryCode(code) {
			code = strings.Trim(codeSeparators.ReplaceAllString(strings.ToLower(code), "_"), "._")
		}
		if !aula.ValidDictionaryCode(code) {
			continue
		}
		entry := key
		if !aula.ValidDictionaryValue(entry) {
			entry = value
		}
		if !aula.ValidDictionaryValue(entry) {
			continue
		}
		if !known[code] {
			known[code] = true
			if _, declared := kit.Dictionaries().Definition(code); !declared {
				existing, err := tx.Use[model.Dictionary]().Where("Code", code).First(ctx)
				if err != nil {
					return err
				}
				if existing == nil {
					if _, err := tx.Use[model.Dictionary]().Create(ctx, &model.Dictionary{Code: code, Names: labels(category)}); err != nil {
						return err
					}
				}
			}
		}
		existing, err := tx.Use[model.DictionaryItem]().Where("Dict", code).Where("Value", entry).First(ctx)
		if err != nil {
			return err
		}
		if existing != nil {
			continue
		}
		item := &model.DictionaryItem{Dict: code, Value: entry, Labels: labels(label), Tone: "neutral", Sort: core.Cast[int](row["sort"]), Enabled: true}
		if _, err := tx.Use[model.DictionaryItem]().Create(ctx, item); err != nil {
			return err
		}
	}
	// Last: on MySQL, dropping a table commits what precedes it.
	_, err := tx.Raw(fmt.Sprintf("DROP TABLE IF EXISTS %s", tx.TableName("system_dictionaries"))).Exec(ctx)
	return err
}
