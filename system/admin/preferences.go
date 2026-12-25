package admin

import (
	"context"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
)

// systemSections are the system's own sections of the settings page. They
// are added like any module's, through kit.AddSettingsSection.
func systemSections(kit *aula.Kit) []aula.SettingsSection {
	title := "Aula"
	if kit.Config() != nil {
		title = kit.Config().GetString("app.admin.login.title", title)
	}
	return []aula.SettingsSection{
		{
			Name: "site", Label: "Site", LabelKey: "system.preferences.site", DescriptionKey: "system.preferences.siteSection",
			Icon: "global", Sort: 0, Page: "settings/site.json",
			Settings: []aula.SettingDefinition{
				{Key: "site.title", Label: "Site name", Default: title},
				{Key: "site.home", Label: "Home page"},
				{Key: "site.brand", Label: "Brand color"},
				{Key: "site.logo", Label: "Logo", Type: aula.SettingImage},
				{Key: "site.copyright", Label: "Copyright"},
				{Key: "login.badge", Label: "Sign-in badge"},
				{Key: "login.hero_image", Label: "Illustration", Type: aula.SettingImage},
				{Key: "login.hero_image_dark", Label: "Dark illustration", Type: aula.SettingImage},
				{Key: "login.form_title", Label: "Form heading"},
				{Key: "login.subtitle", Label: "Form subtitle"},
				{Key: service.NoticeRetentionKey, Label: "Days notices are kept", Default: strconv.Itoa(service.DefaultNoticeRetention), Type: aula.SettingNumber},
			},
		},
		// Uploads edit the storage configuration through system/config.
		{Name: "upload", Label: "Uploads", LabelKey: "system.preferences.upload", DescriptionKey: "system.preferences.uploadSection", Icon: "cloud-upload", Sort: 10, Page: "settings/upload.json"},
	}
}

// registerPreferences adds the system's sections and mounts the shared
// endpoints every section's forms read and save (GET/PUT
// /system/preferences/{group}).
func registerPreferences(kit *aula.Kit) error {
	for _, section := range systemSections(kit) {
		if err := kit.AddSettingsSection(section); err != nil {
			return err
		}
	}
	brandHex := regexp.MustCompile("^#[0-9a-fA-F]{6}$")
	kit.ValidateSettings("site", func(_ context.Context, values map[string]string) map[string]string {
		problems := map[string]string{}
		if title, present := values["site.title"]; present && title == "" {
			problems["title"] = "Site name is required"
		}
		if brand := values["site.brand"]; brand != "" && !brandHex.MatchString(brand) {
			problems["brand"] = "Use a six-digit hex color such as #2D5BFF"
		}
		if home, present := values["site.home"]; present && home != "" {
			if !validHomePage(kit, home) {
				problems["home"] = "Select an existing admin page"
			}
		}
		if len(problems) == 0 {
			return nil
		}
		return problems
	})
	kit.ValidateSettings("notice", func(_ context.Context, values map[string]string) map[string]string {
		if value, present := values[service.NoticeRetentionKey]; present {
			if days, err := strconv.Atoi(value); err != nil || days < 1 || days > 365 {
				return map[string]string{"retention_days": "Enter a number of days from 1 to 365"}
			}
		}
		return nil
	})
	type preferenceGroupInput struct {
		Group string `param:"group" desc:"Settings group name"`
	}

	type preferenceUpdateInput struct {
		Group  string         `param:"group" desc:"Settings group name"`
		Values map[string]any `body:"json" desc:"Key-value map of preference fields to save"`
	}

	admin := kit.Admin()
	admin.Get("/system/preferences", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "system.preference.show", "system.preference.edit") {
			return ctx.Error(http.StatusForbidden, "Settings permission is required")
		}
		sections, err := kit.CollectSettingsSections(ctx.Context())
		if err != nil {
			return err
		}
		tr := kit.Translator(ctx)
		items := make([]map[string]any, 0, len(sections))
		for _, section := range sections {
			if section.Permission != "" && !aula.Allowed(kit, ctx, section.Permission) {
				continue
			}
			groupSet := map[string]struct{}{}
			groups := make([]string, 0)
			fields := make([]map[string]any, 0, len(section.Settings))
			for _, setting := range section.Settings {
				grp, field := aula.SettingGroup(setting.Key)
				if grp != "" {
					if _, ok := groupSet[grp]; !ok {
						groupSet[grp] = struct{}{}
						groups = append(groups, grp)
					}
				}
				fields = append(fields, map[string]any{
					"key":     setting.Key,
					"group":   grp,
					"field":   field,
					"label":   setting.Label,
					"type":    setting.Type,
					"default": setting.Default,
				})
			}
			sort.Strings(groups)
			secLabel := section.Label
			if section.LabelKey != "" {
				secLabel = tr(section.LabelKey, secLabel)
			}
			secDesc := section.Description
			if section.DescriptionKey != "" {
				secDesc = tr(section.DescriptionKey, secDesc)
			}
			items = append(items, map[string]any{
				"name":        section.Name,
				"label":       secLabel,
				"description": secDesc,
				"page":        section.Page,
				"groups":      groups,
				"settings":    fields,
			})
		}
		return ctx.JSON(map[string]any{"data": items})
	}).Name("system.preference.list").Summary("List all settings sections, groups, and field definitions").Meta("module", "system").Schema(route.TypedSchema[struct{}, map[string]any]()).SkipPermission()
	admin.Get("/system/preferences/home-options", func(ctx *route.Context) error {
		if !aula.Allowed(kit, ctx, "system.preference.show", "system.preference.edit") {
			return ctx.Error(http.StatusForbidden, "Settings permission is required")
		}
		return ctx.JSON(map[string]any{"data": homePageOptions(kit, ctx)})
	}).Name("system.preference.homeOptions").Summary("List selectable home pages").Meta("module", "system").Schema(route.TypedSchema[struct{}, map[string]any]()).SkipPermission()
	admin.Get("/system/preferences/{group}", func(ctx *route.Context) error {
		group := ctx.Param[string]("group")
		fields, err := preferenceGroup(ctx, kit, group)
		if err != nil {
			return err
		}
		values, err := readPreferences(ctx.Context(), kit, fields)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": values})
	}).Name("system.preference.show").Summary("Read a settings group").Meta("module", "system").Schema(route.TypedSchema[preferenceGroupInput, map[string]any]())
	admin.Put("/system/preferences/{group}", func(ctx *route.Context) error {
		group := ctx.Param[string]("group")
		fields, err := preferenceGroup(ctx, kit, group)
		if err != nil {
			return err
		}
		var request struct {
			Values map[string]any `body:"json"`
		}
		if err := ctx.Bind(&request); err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		rawValues := request.Values
		if nested, ok := rawValues["json"].(map[string]any); ok && len(rawValues) == 1 {
			rawValues = nested
		}
		values := map[string]string{}
		for _, setting := range fields {
			_, field := aula.SettingGroup(setting.Key)
			value, present := rawValues[field]
			if !present {
				continue
			}
			text, ok := encodePreference(setting.Type, value)
			if !ok {
				return aula.FieldErrors("Invalid settings", map[string]string{field: "This value has the wrong type"})
			}
			values[setting.Key] = text
		}
		problems, err := kit.CheckSettings(ctx.Context(), group, values)
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			return aula.FieldErrors("Invalid settings", problems)
		}
		updates := make([]service.PreferenceValue, 0, len(values))
		for key, value := range values {
			updates = append(updates, service.PreferenceValue{Key: key, Value: value})
		}
		if err := service.SavePreferences(ctx.Context(), kit.DB(), updates); err != nil {
			return err
		}
		kit.InvalidateBrandingContext(ctx.Context())
		saved, err := readPreferences(ctx.Context(), kit, fields)
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": saved})
	}).Name("system.preference.edit").Summary("Save a settings group (pass flat JSON object of setting field keys to values)").Meta("module", "system").Meta(aula.AdminAPIRequireApproval, true).Schema(route.TypedSchema[preferenceUpdateInput, map[string]any]())

	if err := kit.Permissions().Resource("system.preference", "Settings", "system.settings"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "system.preference.show", Path: "/system/settings", Page: "pages/settings.json", Title: "Settings", TitleKey: "system.settings"}); err != nil {
		return err
	}
	return kit.Menus().Add(menu.Preset("system.preference.show").Icon("settings-02").Parent("system.config").Sort(-10))
}

// preferenceGroup finds the settings a section declares for group, refusing
// a group no section declares or whose section the reader may not see.
func preferenceGroup(ctx *route.Context, kit *aula.Kit, group string) ([]aula.SettingDefinition, error) {
	sections, err := kit.CollectSettingsSections(ctx.Context())
	if err != nil {
		return nil, err
	}
	var fields []aula.SettingDefinition
	for _, section := range sections {
		for _, setting := range section.Settings {
			if name, _ := aula.SettingGroup(setting.Key); name != group {
				continue
			}
			if section.Permission != "" && !aula.Allowed(kit, ctx, section.Permission) {
				return nil, ctx.Error(http.StatusForbidden, "You may not change these settings")
			}
			fields = append(fields, setting)
		}
	}
	if len(fields) == 0 {
		return nil, ctx.Error(http.StatusNotFound, "Unknown settings group")
	}
	return fields, nil
}

// encodePreference turns a form value into its stored text by the setting's type.
func encodePreference(kind string, value any) (string, bool) {
	switch kind {
	case aula.SettingBool:
		switch value := value.(type) {
		case bool:
			return strconv.FormatBool(value), true
		case nil:
			return "false", true
		}
		return "", false
	case aula.SettingNumber:
		switch value := value.(type) {
		case nil:
			return "", true
		case float64:
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return "", false
			}
			return strconv.FormatFloat(value, 'f', -1, 64), true
		case string:
			trimmed := strings.TrimSpace(value)
			if trimmed == "" {
				return "", true
			}
			parsed, err := strconv.ParseFloat(trimmed, 64)
			if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				return "", false
			}
			return trimmed, true
		}
		return "", false
	case aula.SettingImage:
		text, ok := firstImage(value)
		return strings.TrimSpace(text), ok
	}
	switch value := value.(type) {
	case nil:
		return "", true
	case string:
		return strings.TrimSpace(value), true
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64), true
	}
	return "", false
}

// firstImage reads an image preference: a list of URLs (the first is kept), a
// bare URL, or nothing.
func firstImage(value any) (string, bool) {
	switch value := value.(type) {
	case nil:
		return "", true
	case string:
		return value, true
	case []any:
		if len(value) == 0 {
			return "", true
		}
		text, ok := value[0].(string)
		return text, ok
	}
	return "", false
}

// readPreferences returns a group's values by field, typed for its form.
// Defaults come from the declaring section, so a plugin's settings have them
// in this process too.
func readPreferences(ctx context.Context, kit *aula.Kit, fields []aula.SettingDefinition) (map[string]any, error) {
	keys := make([]string, len(fields))
	for i, setting := range fields {
		keys[i] = setting.Key
	}
	saved, err := aula.Request(ctx, kit, aula.SettingsGet, aula.SettingValuesInput{Keys: keys})
	if err != nil {
		return nil, err
	}
	values := make(map[string]any, len(fields))
	for _, setting := range fields {
		_, field := aula.SettingGroup(setting.Key)
		value, stored := saved[setting.Key]
		if !stored {
			value = setting.Default
		}
		switch setting.Type {
		case aula.SettingImage:
			images := []string{}
			if value != "" {
				images = append(images, value)
			}
			values[field] = images
		case aula.SettingBool:
			values[field] = value == "true"
		case aula.SettingNumber:
			if number, err := strconv.ParseFloat(value, 64); err == nil {
				values[field] = number
			} else {
				values[field] = nil
			}
		default:
			values[field] = value
		}
	}
	return values, nil
}

func validHomePage(kit *aula.Kit, candidate string) bool {
	for _, page := range kit.PageRegistry().List() {
		if !service.Bindable(page) {
			continue
		}
		if page.FrontendPath() == candidate || page.Name == candidate {
			return true
		}
	}
	return false
}

func homePageOptions(kit *aula.Kit, ctx *route.Context) []map[string]string {
	translate := kit.Translator(ctx)
	seen := map[string]bool{}
	options := make([]map[string]string, 0)
	for _, page := range kit.PageRegistry().List() {
		if !service.Bindable(page) {
			continue
		}
		value := page.FrontendPath()
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		label := strings.TrimSpace(translate(page.TitleKey, page.Title))
		if label == "" {
			label = page.Name
		}
		options = append(options, map[string]string{
			"label":       label,
			"value":       value,
			"description": value,
		})
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i]["value"] == "/" {
			return true
		}
		if options[j]["value"] == "/" {
			return false
		}
		return options[i]["value"] < options[j]["value"]
	})
	return options
}
