package service

import (
	"strings"
	"testing"
	"unicode"

	"github.com/duxweb/aula-modules/ai/internal/model"
)

func assertEnglishOnly(t *testing.T, label, text string) {
	t.Helper()
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("%s must be written in English only, found non-ASCII CJK rune %q", label, r)
		}
	}
}

func TestDefaultAdminBasePromptRoutingHierarchy(t *testing.T) {
	prompt := BasePromptForType("admin")
	assertEnglishOnly(t, "defaultAdminBasePrompt", prompt)

	mustContain := []string{
		"Quick Decision Rule",
		"Data Mutations & Business Writes",
		"Backend APIs First (admin.api.* / domain tools)",
		"NEVER use ui_click / ui_fill to open drawers or modals",
		"Active lists refresh automatically after backend writes finish",
		"UI Browsing, Navigation & List Filtering",
		"Direct Backend Queries & Troubleshooting",
		"references one or more rows",
		"NEVER navigate away or alter page filters",
		"Few-Shot Routing Anchors",
		"Filter Alice's credit usage records",
		"How many credits did Alice use this month, broken down by model?",
		"Why does this usage record look wrong?",
		"@Member Credits Add 10000 credits for Alice",
	}
	for _, snippet := range mustContain {
		if !strings.Contains(prompt, snippet) {
			t.Fatalf("admin base prompt missing expected routing rule %q", snippet)
		}
	}

	userPrompt := BasePromptForType("user")
	assertEnglishOnly(t, "defaultUserBasePrompt", userPrompt)
	if strings.Contains(userPrompt, "admin.api.") {
		t.Fatalf("user base prompt must not mention admin.api.* tools")
	}

	built := BuildAssistantInstruction(&model.Assistant{
		Type:        "admin",
		Name:        "Ops Helper",
		Description: "Back-office operations assistant",
		Instruction: "Focus on billing.",
	}, nil)
	assertEnglishOnly(t, "BuildAssistantInstruction", built)
	for _, expected := range []string{"## Assistant Profile", "- Name: Ops Helper", "- Description: Back-office operations assistant", "## Additional Instructions", "Focus on billing."} {
		if !strings.Contains(built, expected) {
			t.Fatalf("BuildAssistantInstruction missing %q: %q", expected, built)
		}
	}
}
