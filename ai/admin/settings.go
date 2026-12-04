package admin

import (
	"context"
	"strconv"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
)

// registerSettings adds the AI section to the system settings page and the
// assistant panel's switch in the admin app. The section's form reads and
// saves through the settings page's shared endpoint.
func registerSettings(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := kit.AddSettingsSection(aula.SettingsSection{
		Name: "ai", Label: "AI", LabelKey: "ai.settings.section", Description: "Assistant and default agent", DescriptionKey: "ai.settings.sectionDescription",
		Icon: "sparkles", Sort: 100, Page: "settings/ai.json", Settings: service.SettingDefinitions(),
	}); err != nil {
		return err
	}
	// Validate default admin assistant and numeric runtime settings.
	kit.ValidateSettings("ai", func(ctx context.Context, values map[string]string) map[string]string {
		invalid := map[string]string{}
		if id, _ := strconv.ParseUint(values[service.SettingAssistant], 10, 64); id != 0 {
			found, err := state.Kit.DB().Use[model.Assistant]().Where("ID", id).Where("Enabled", true).First(ctx)
			if err != nil || found == nil || (found.Type != "" && found.Type != "admin") {
				invalid["assistant"] = "Choose an enabled admin agent"
			}
		}
		checkRange := func(key, field string, minVal, maxVal int) {
			raw, ok := values[key]
			if !ok || raw == "" {
				return
			}
			n, err := strconv.Atoi(raw)
			if err != nil || n < minVal || n > maxVal {
				invalid[field] = "Value is out of range"
			}
		}
		checkRange(service.SettingDefaultMaxIterations, "defaultMaxIterations", 1, 100)
		checkRange(service.SettingSummaryThreshold, "summaryThreshold", 10, 95)
		checkRange(service.SettingFailoverCooldown, "failoverCooldown", 5, 600)
		checkRange(service.SettingMCPTimeout, "mcpTimeout", 3, 180)
		checkRange(service.SettingDefaultRPM, "defaultRpm", 0, 100000)
		if len(invalid) > 0 {
			return invalid
		}
		return nil
	})
	// The assistant panel appears only while AI is on and the reader may chat.
	kit.AppConfig(func(ctx context.Context, can func(string) bool) map[string]any {
		if !can("ai.assistant.chat") || !state.Enabled(ctx) {
			return nil
		}
		assistant := map[string]any{"endpoint": "/ai/chat"}
		if mentions, err := kit.CollectAssistantMentions(ctx, can); err == nil {
			if config := aula.AssistantMentionsManifest(mentions); len(config) > 0 {
				assistant["mentions"] = config
			}
		}
		return map[string]any{"assistant": assistant}
	})
	return nil
}
