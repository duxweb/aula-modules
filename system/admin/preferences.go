package admin

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
)

// preferenceGroups lists the keys the settings page edits, per section. Each
// value is stored as a system setting named "<group>.<field>".
var preferenceGroups = map[string][]string{
	"site":  {"title", "copyright"},
	"login": {"badge", "hero_title", "hero_description"},
}

// PreferenceKeys are the persisted setting keys behind the settings page.
func PreferenceKeys() []aula.SettingDefinition {
	return []aula.SettingDefinition{
		{Key: "site.title", Label: "Site name", Default: "Aula"},
		{Key: "site.copyright", Label: "Copyright"},
		{Key: "login.badge", Label: "Sign-in badge"},
		{Key: "login.hero_title", Label: "Sign-in headline"},
		{Key: "login.hero_description", Label: "Sign-in description"},
	}
}

// registerPreferences mounts the per-section endpoints the settings page reads
// and saves (GET/PUT /system/preferences/{group}) and returns its menu entry.
func registerPreferences(kit *aula.Kit) error {
	if err := kit.Settings().Register(PreferenceKeys()...); err != nil {
		return err
	}
	admin := kit.Admin()
	admin.Get("/system/preferences/{group}", func(ctx *route.Context) error {
		fields, ok := preferenceGroups[ctx.Param[string]("group")]
		if !ok {
			return ctx.Error(http.StatusNotFound, "Unknown settings group")
		}
		values, err := readPreferences(ctx.Context(), kit, ctx.Param[string]("group"), fields)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": values})
	}).Name("system.preference.show").Summary("Read a settings group")
	admin.Put("/system/preferences/{group}", func(ctx *route.Context) error {
		group := ctx.Param[string]("group")
		fields, ok := preferenceGroups[group]
		if !ok {
			return ctx.Error(http.StatusNotFound, "Unknown settings group")
		}
		var request struct {
			Values map[string]any `body:"json"`
		}
		if err := ctx.Bind(&request); err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		input := request.Values
		if group == "site" {
			title, ok := input["title"].(string)
			if !ok || strings.TrimSpace(title) == "" {
				return &preferenceFieldError{fields: map[string]string{"title": "Site name is required"}}
			}
		}
		updates := make([]service.PreferenceValue, 0, len(fields))
		for _, field := range fields {
			value, present := input[field]
			if !present {
				continue
			}
			text, ok := value.(string)
			if !ok {
				return &preferenceFieldError{fields: map[string]string{field: "A text value is required"}}
			}
			updates = append(updates, service.PreferenceValue{Key: group + "." + field, Value: strings.TrimSpace(text)})
		}
		if err := service.SavePreferences(ctx.Context(), kit.DB(), updates); err != nil {
			return err
		}
		kit.InvalidateBranding()
		values, err := readPreferences(ctx.Context(), kit, group, fields)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": values})
	}).Name("system.preference.edit").Summary("Save a settings group")

	return kit.Menus().AddTo("system.config", menu.Page("system.preference.show", "Settings").LabelKey("system.settings").Sort(-10).Path("/system/settings").Page("pages/settings.json"))
}

func readPreferences(ctx context.Context, kit *aula.Kit, group string, fields []string) (map[string]string, error) {
	keys := make([]string, len(fields))
	for i, field := range fields {
		keys[i] = group + "." + field
	}
	saved, err := kit.Settings().Get(ctx, keys...)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string, len(fields))
	for _, field := range fields {
		values[field] = saved[group+"."+field]
	}
	return values, nil
}

type preferenceFieldError struct{ fields map[string]string }

func (err *preferenceFieldError) Error() string     { return "Invalid settings" }
func (err *preferenceFieldError) ErrorStatus() int  { return http.StatusUnprocessableEntity }
func (err *preferenceFieldError) ErrorCode() string { return "validation_error" }
func (err *preferenceFieldError) ErrorFields() any {
	keys := make([]string, 0, len(err.fields))
	for key := range err.fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	fields := make([]map[string]string, 0, len(keys))
	for _, key := range keys {
		fields = append(fields, map[string]string{"path": key, "message": err.fields[key]})
	}
	return fields
}
