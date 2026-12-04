package service

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestParseSkillMarkdownYAML(t *testing.T) {
	raw := `---
name: PR Reviewer
slug: pr-reviewer
description: |
  Review pull requests with structured feedback
  and checklist coverage.
version: "1.2.0"
inject_mode: on_demand
---

# PR Reviewer

Follow the checklist.
`
	parsed := ParseSkillMarkdown(raw)
	if parsed.Slug != "pr-reviewer" || parsed.Name != "PR Reviewer" || parsed.Version != "1.2.0" {
		t.Fatalf("unexpected metadata: %+v", parsed)
	}
	if !strings.Contains(parsed.Description, "checklist coverage") {
		t.Fatalf("multiline description not parsed: %q", parsed.Description)
	}
	if !strings.Contains(parsed.Content, "Follow the checklist.") {
		t.Fatalf("body missing: %q", parsed.Content)
	}
}

func TestParseSkillArchiveFiltersScripts(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := map[string]string{
		"repo-main/skills/writer/SKILL.md":            "---\nname: Writer\nslug: writer\ndescription: Clean copy\n---\nWrite clearly.",
		"repo-main/skills/writer/references/tone.md":  "# Tone\nKeep it concise.",
		"repo-main/skills/writer/scripts/helper.py":   "print('blocked')",
		"repo-main/skills/writer/run.sh":              "#!/bin/sh\necho blocked",
		"repo-main/skills/writer/templates/draft.txt": "Hello {{name}}",
	}
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	parsed, err := ParseSkillArchive(&buf, "skills/writer")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Slug != "writer" || parsed.Name != "Writer" {
		t.Fatalf("unexpected parsed skill: %+v", parsed)
	}
	if len(parsed.Files) != 2 {
		t.Fatalf("expected 2 pure-text files, got %+v", parsed.Files)
	}
	if len(parsed.SkippedScripts) != 2 {
		t.Fatalf("expected 2 skipped scripts, got %+v", parsed.SkippedScripts)
	}
}

func TestParseMCPConfigJSON(t *testing.T) {
	raw := `{
		"mcpServers": {
			"remote-docs": {"url": "https://docs.example.com/mcp", "transport": "streamable_http", "headers": {"Authorization": "Bearer test"}},
			"remote-sse": {"url": "https://sse.example.com/events", "type": "sse"},
			"local-desktop": {"command": "npx", "args": ["-y", "some-mcp"]}
		}
	}`
	parsed, err := ParseMCPConfigJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Servers) != 2 {
		t.Fatalf("expected 2 remote servers, got %+v", parsed.Servers)
	}
	if len(parsed.Skipped) != 1 || parsed.Skipped[0].Name != "local-desktop" {
		t.Fatalf("expected local-desktop skipped, got %+v", parsed.Skipped)
	}
}
