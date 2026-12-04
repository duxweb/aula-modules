package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/duxweb/aula"
)

// settingsFragment is a module's part of the settings page: its state, its
// elements, and the ids of the cards shown while its section is chosen.
type settingsFragment struct {
	State    map[string]any            `json:"state"`
	Elements map[string]map[string]any `json:"elements"`
	Children []string                  `json:"children"`
}

// registerSettingsSections assembles the settings page, an empty frame, from
// the sections every module adds with kit.AddSettingsSection, the system's
// own included. They are collected by event, so plugins add theirs too. Each
// adds an entry to the section list and its cards, shown while it is chosen.
func registerSettingsSections(kit *aula.Kit) error {
	return kit.TransformPage("pages/settings.json", func(ctx context.Context, page []byte, can func(string) bool) ([]byte, error) {
		sections, err := kit.CollectSettingsSections(ctx)
		if err != nil {
			return nil, err
		}
		var document struct {
			Root     string                    `json:"root"`
			State    map[string]any            `json:"state"`
			Elements map[string]map[string]any `json:"elements"`
		}
		if err := json.Unmarshal(page, &document); err != nil {
			return nil, err
		}
		root := document.Elements[document.Root]
		props, _ := root["props"].(map[string]any)
		if root == nil || props == nil {
			return page, nil
		}
		list, _ := props["sections"].([]any)
		children, _ := root["children"].([]any)
		for _, section := range sections {
			if section.Permission != "" && !can(section.Permission) {
				continue
			}
			fragment, err := readFragment(kit, section)
			if err != nil {
				// One broken module section leaves the rest of the page working.
				kit.Logger().Warn("settings section skipped", "section", section.Name, "error", err)
				continue
			}
			clash := false
			for id := range fragment.Elements {
				if _, exists := document.Elements[id]; exists {
					clash = true
				}
			}
			if clash {
				kit.Logger().Warn("settings section skipped: element ids clash", "section", section.Name)
				continue
			}
			entry := map[string]any{"value": section.Name, "label": sectionText(section.Label, section.LabelKey), "layout": "rows", "showHeader": false}
			if section.Icon != "" {
				entry["icon"] = section.Icon
			}
			if section.Description != "" || section.DescriptionKey != "" {
				entry["description"] = sectionText(section.Description, section.DescriptionKey)
			}
			list = append(list, entry)
			for key, value := range fragment.State {
				if _, exists := document.State[key]; !exists {
					document.State[key] = value
				}
			}
			for id, element := range fragment.Elements {
				document.Elements[id] = element
			}
			for _, child := range fragment.Children {
				element := document.Elements[child]
				if element == nil {
					continue
				}
				// A card shows while its section is chosen.
				element["visible"] = map[string]any{"$state": "/section", "eq": section.Name}
				children = append(children, child)
			}
		}
		props["sections"] = list
		root["children"] = children
		// The first section the reader may see opens first.
		if current, _ := document.State["section"].(string); current == "" && len(list) > 0 {
			if first, ok := list[0].(map[string]any); ok {
				document.State["section"] = first["value"]
			}
		}
		return json.Marshal(document)
	})
}

func readFragment(kit *aula.Kit, section aula.SettingsSection) (settingsFragment, error) {
	var fragment settingsFragment
	if len(section.Fragment) > 0 {
		if err := json.Unmarshal(section.Fragment, &fragment); err != nil {
			return fragment, fmt.Errorf("%s fragment: %w", section.Name, err)
		}
		if fragment.State == nil {
			fragment.State = map[string]any{}
		}
		return fragment, nil
	}
	file, err := kit.AssetRegistry().Open(section.Module, section.Page)
	if err != nil {
		return fragment, err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return fragment, err
	}
	if err := json.Unmarshal(data, &fragment); err != nil {
		return fragment, fmt.Errorf("%s: %w", section.Page, err)
	}
	if fragment.State == nil {
		fragment.State = map[string]any{}
	}
	return fragment, nil
}

// sectionText is a label as the page writes it: translated when it has a key.
func sectionText(fallback, key string) any {
	if key == "" {
		return fallback
	}
	return map[string]any{"$t": key}
}
