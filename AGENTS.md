# Repository Guide for AI Agents

`aula-modules` is the official multi-module workspace for Aula (`ai`, `system`, `knowledge`, `data`, `install`, `extensions`). Requires **Go 1.27+**.

## Build, Format & Test

Use tiered verification to avoid slow unnecessary full-suite `-race` runs:

- **Routine changes (default)**: Run inside **each modified module directory only**:
  - `gofmt -l .` (must be empty)
  - `go vet ./...`
  - `go test -count=1 ./...`
- **Targeted `-race`**: Run `go test -race -count=1 ./<pkg>` (or with `-run '<Pattern>'`) **only** on packages where concurrency, locks, caches, queues, or transactions changed.
- **Full workspace `-race`**: Reserve for release prep, large cross-module refactors, or explicit user requests.
- For JS admin pages: `node --check pages/<file>.js`.
- Every modified module must pass `aulatest.CheckModule` (`admin/pages_test.go`), which verifies directory structure, permissions, JSON page contracts, `lumi-check` Catalog schema, and `en-US.json` / `zh-CN.json` parity.

## Global English-First Code Standard

Aula is a global software framework:

- **All source code (Go/JS), comments, built-in system prompts, assistant presets, tool names/descriptions, error messages, and test names/fixtures MUST be written in English.**
- Non-English UI strings belong strictly in locale files (`locales/<locale>.json`, e.g. `locales/zh-CN.json`) or localized documentation (`*.zh-CN.md`, `docs/zh-cn/`).
- AI tool display names in the admin chat timeline resolve via `lumi.agent.tool.<toolName>` (and automatically fall back to `aula.ToolMeta{Label, LabelKey}`), so register `Label` + `LabelKey` on every tool instead of hardcoding localized names in Go code.
