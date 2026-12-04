package service

import (
	"context"
	"strconv"

	"github.com/duxweb/aula"
)

// Settings the AI section of the system settings page edits.
const (
	SettingEnabled              = "ai.enabled"
	SettingAssistant            = "ai.assistant"
	SettingDefaultMaxIterations = "ai.defaultMaxIterations"
	SettingSummaryThreshold     = "ai.summaryThreshold"
	SettingFailoverCooldown     = "ai.failoverCooldown"
	SettingMCPTimeout           = "ai.mcpTimeout"
	SettingExternalAPIEnabled   = "ai.externalApiEnabled"
	SettingDefaultRPM           = "ai.defaultRpm"
)

// SettingDefinitions declares all AI settings and their defaults.
func SettingDefinitions() []aula.SettingDefinition {
	return []aula.SettingDefinition{
		{Key: SettingEnabled, Label: "AI assistant enabled", Default: "true", Type: aula.SettingBool},
		{Key: SettingAssistant, Label: "Default agent", Type: aula.SettingNumber},
		{Key: SettingDefaultMaxIterations, Label: "Default max iterations", Default: "20", Type: aula.SettingNumber},
		{Key: SettingSummaryThreshold, Label: "Context summary threshold (%)", Default: "80", Type: aula.SettingNumber},
		{Key: SettingFailoverCooldown, Label: "Failover cooldown seconds", Default: "30", Type: aula.SettingNumber},
		{Key: SettingMCPTimeout, Label: "MCP timeout seconds", Default: "30", Type: aula.SettingNumber},
		{Key: SettingExternalAPIEnabled, Label: "External API enabled", Default: "true", Type: aula.SettingBool},
		{Key: SettingDefaultRPM, Label: "Default API RPM limit", Default: "60", Type: aula.SettingNumber},
	}
}

func (state *Service) settingInt(ctx context.Context, key string, fallback, minVal, maxVal int) int {
	values, err := state.Kit.Settings().Get(ctx, key)
	if err != nil {
		return fallback
	}
	n, err := strconv.Atoi(values[key])
	if err != nil || n < minVal || n > maxVal {
		return fallback
	}
	return n
}

func (state *Service) settingBool(ctx context.Context, key string, fallback bool) bool {
	values, err := state.Kit.Settings().Get(ctx, key)
	if err != nil {
		return fallback
	}
	raw, ok := values[key]
	if !ok || raw == "" {
		return fallback
	}
	return raw != "false"
}

// Enabled reports whether the back-office AI assistant is switched on.
func (state *Service) Enabled(ctx context.Context) bool {
	return state.settingBool(ctx, SettingEnabled, true)
}

// DefaultAssistant is the admin agent a new sidebar conversation starts with, or 0 for the first enabled admin agent.
func (state *Service) DefaultAssistant(ctx context.Context) uint64 {
	values, err := state.Kit.Settings().Get(ctx, SettingAssistant)
	if err != nil {
		return 0
	}
	id, _ := strconv.ParseUint(values[SettingAssistant], 10, 64)
	return id
}

func (state *Service) DefaultMaxIterations(ctx context.Context) int {
	return state.settingInt(ctx, SettingDefaultMaxIterations, 20, 1, 100)
}

func (state *Service) DefaultSummaryThreshold(ctx context.Context) int {
	return state.settingInt(ctx, SettingSummaryThreshold, 80, 10, 95)
}

func (state *Service) FailoverCooldownSeconds(ctx context.Context) int {
	return state.settingInt(ctx, SettingFailoverCooldown, 30, 5, 600)
}

func (state *Service) MCPTimeoutSeconds(ctx context.Context) int {
	return state.settingInt(ctx, SettingMCPTimeout, 30, 3, 180)
}

func (state *Service) ExternalAPIEnabled(ctx context.Context) bool {
	return state.settingBool(ctx, SettingExternalAPIEnabled, true)
}

func (state *Service) DefaultRPMLimit(ctx context.Context) int {
	return state.settingInt(ctx, SettingDefaultRPM, 60, 0, 100000)
}
