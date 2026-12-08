<p align="center">
  <img src="./assets/readme/hero.svg" alt="Aula Official Modules — Six independently versioned Go business modules for Aula" width="100%" />
</p>

<p align="center">
  <a href="https://github.com/duxweb/aula">Aula Core</a> ·
  <a href="https://github.com/duxweb/aula/blob/main/docs/development.md">Development Guide</a> ·
  <a href="./docs/core-review.zh-CN.md">Performance &amp; Security Review</a>
</p>

<p align="center"><strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a></p>

---

## Official Modules & Verified Capabilities

Every directory in this repository is an independently versioned Go module under `github.com/duxweb/aula-modules/<name>` with private `internal/` models, public `contract/` interfaces, embedded Lumi Admin pages, and automated `TestModulePages` (`aulatest.CheckModule`) verification:

| Module | Admin Pages & Routes | Public Contracts | Verified Engineering Highlights |
| --- | --- | --- | --- |
| **`system`** | Dashboard, RBAC (`administrators`, `roles`, `departments`), API Authorization (`/system/api-apps`), Files (`files.js`), Menus, Dictionaries, Languages, Notices, Queues, Schedules, Storages, Logs, Settings | `system/contract/admin`, `system/contract/files` | SQL-first dashboard & queue overview (skips large payloads); AES-256-GCM API app credentials (`system_api_apps`) with automatic `/api` route-tree `TreeSelect` & universal multi-domain `system_stats` store; unified two-pane File Library (`system/ext/file-browser.js`); 30s event-invalidated RBAC & department-tree cache; distributed scheduler lock; `TestModulePages` |
| **`install`** | Standalone `/install` wizard & admin redirect (`pages/redirect.js`), `POST /api/admin/install/{database,complete}` | — | High-entropy `AULA_INSTALL_TOKEN` Bearer guard (fail-closed `403`, persisted post-install lock); `TestModulePages` |
| **`ai`** | Providers, Models, Assistants, Sessions, Skills, MCP Servers, Search Engines, API Keys, Usage Logs, Tool Audits | `ai/contract/{caller,drivers,embedding,models,search}` | `aula.Cache`-backed assistant metadata & usage router caches; SQL-first `UsageStats` window aggregation; lazy failover model initialization; atomic `used_tokens` quota accounting; `TestModulePages` |
| **`knowledge`** | Knowledge Bases (`index.js`), Documents (`documents.js`), Chunks Drawer (`chunks-drawer.js`), Search & Logs (`search.js`) | `knowledge/contract/drivers` | Bleve + GSE hybrid indexing with `ReconcileDocumentIndex`; `aula.ModuleShutdown` telemetry drain; persistent async `knowledge` queue (`?async=1`); SHA-256 deduplication, tag filtering, hit counts & scheduled URL sync; `TestModulePages` |
| **`data`** | Content Models (`/data/collections`, `/data/collections/builder`), Reports (`/data/reports`, `/data/reports/v/:slug`), Exports (`/data/exports`) | — | Custom content collections & public forms; `kit.Cache()` file tickets & thumbnails; 16-slot LRU report snapshot cache & keyset cursor exports; `TestModulePages` |
| **`extensions`** | Plugin Marketplace (`extensions/pages/index.js`) & Source Settings (`settings/sources.json`) | — | 60s TTL + `singleflight` market index cache with `?refresh=1`; SSRF-safe source fetching; `TestModulePages` |

---

## What It Is & How It Works

**Aula Official Modules** provides the production business modules that plug directly into an [Aula](https://github.com/duxweb/aula) application via `aula.Kit`:

- **Strict Module Encapsulation.** Database models stay private under each module's `internal/model`. Cross-module collaboration goes strictly through exported `contract/` packages (`system/contract`, `ai/contract`, `knowledge/contract`) and `aula.Kit` registries.
- **Unified Caching & SQL-First Queries.** Modules adopt `aula.Cache` (e.g., AI assistant Skills/KB/MCP metadata and router usage windows, `data` file tickets and thumbnails) and push filtering, pagination, and `GROUP BY` / `COUNT` / `SUM` aggregations directly to SQL.
- **Page & Schema Self-Verification.** All 6 modules ship `TestModulePages` tests powered by `aulatest.CheckModule`, validating every embedded JSON/JS Lumi page, route, and menu registration in `go test`.
- **Hardened Networking & Lifecycle.** Outbound HTTP across `knowledge`, `ai`, `data`, and `extensions` shares `aula.SafeHTTPClient` SSRF protection. `knowledge.Module` implements `aula.ModuleShutdown` to cleanly drain telemetry on shutdown and `ReconcileDocumentIndex` to reconcile Bleve indices deterministically from SQL.

---

## Architecture & Module Map

<p align="center">
  <img src="./assets/readme/modules-map.svg" alt="Aula Modules topology showing system, install, ai, knowledge, data, and extensions connected to aula.Kit" width="100%" />
</p>

---

## Quick Start

### 1. Register Modules in an Aula Application

Import only the modules you need and register them with your Aula app:

```go
package main

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai"
	"github.com/duxweb/aula-modules/data"
	"github.com/duxweb/aula-modules/extensions"
	"github.com/duxweb/aula-modules/install"
	"github.com/duxweb/aula-modules/knowledge"
	"github.com/duxweb/aula-modules/system"
)

func modules() []aula.Module {
	return []aula.Module{
		system.Module{},
		install.Module{},
		ai.Module{},
		knowledge.Module{},
		data.Module{},
		extensions.Module{},
	}
}
```

### 2. Run Module Tests & `TestModulePages`

Run each module's test suite from its own module directory (or from a starter workspace):

```sh
cd system && go test -race -count=1 ./...
cd ../ai && go test -race -count=1 ./...
cd ../knowledge && go test -race -count=1 ./...
cd ../data && go test -race -count=1 ./...
cd ../extensions && go test -race -count=1 ./...
cd ../install && go test -race -count=1 ./...
```

### 3. Versioning & Publishing Convention

- Each module has its own `go.mod` and is released with a directory-prefixed Git tag, such as `system/v0.1.0`, `ai/v0.1.0`, or `knowledge/v0.1.0`.
- Publish updated `aula`, `oro`, or `runa` dependencies before tagging dependent modules.
- Public module `go.mod` files must never contain local checkout `replace` directives. For cross-repository local development, see the [Aula development guide](https://github.com/duxweb/aula/blob/main/docs/development.md).

---

## Module Reference

| Directory | Go Module Path | Key Subpackages |
| --- | --- | --- |
| [`system/`](./system/) | `github.com/duxweb/aula-modules/system` | `admin`, `contract`, `event`, `ext/file-browser.js`, `pages` |
| [`install/`](./install/) | `github.com/duxweb/aula-modules/install` | `admin`, `web`, `pages` (see [`install/README.md`](./install/README.md)) |
| [`ai/`](./ai/) | `github.com/duxweb/aula-modules/ai` | `admin`, `api`, `contract`, `event`, `pages` |
| [`knowledge/`](./knowledge/) | `github.com/duxweb/aula-modules/knowledge` | `admin`, `contract`, `event`, `pages` |
| [`data/`](./data/) | `github.com/duxweb/aula-modules/data` | `admin`, `api`, `pages/cms`, `pages/report` |
| [`extensions/`](./extensions/) | `github.com/duxweb/aula-modules/extensions` | `admin`, `pages`, `settings` |

---

## Documentation & License

- [Installation Credential & Security Guide](./install/README.md) — configuring `AULA_INSTALL_TOKEN` for fresh deployments
- [Core Performance & Security Review (中文)](./docs/core-review.zh-CN.md) — benchmarks, RBAC caching, SQL pushdown, and knowledge governance notes
- [Aula Development Guide](https://github.com/duxweb/aula/blob/main/docs/development.md) — cross-repo workflows and module testing
- AI Agent Skills: install the full Aula stack skills chain (`aula`, `aula-ui`, `lumi`, `oro`, `runa`) via `npx skills add duxweb/aula`

Licensed under MIT · DuxWeb
