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
| **`system`** | Dashboard, RBAC (`administrators`, `roles`, `departments`), API Authorization (`/system/api-apps`), Files (`files.js`), Menus, Dictionaries, Languages, Notices, Queues, Schedules, Storages, Logs, Settings | [`system/contract`](./system/contract/) | SQL dashboard and queue summaries, API app route permissions and multi-domain statistics, two-pane file library, primary database reads for authorization, optional single-process caches, distributed scheduler lock, `TestModulePages` |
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

#### Deploying `system`

By default, administrator login, session checks, role permissions, department scopes and API app resolution read from the primary database. This lets a new request on another instance see a committed logout, account or app disablement, permission change or secret rotation.

**Upgrading or scaling out.** Leave `app.system.local_auth_cache` unset or false on every instance. Restart all workers and drain old processes before relying on cross-instance revocation. The caches are local to each process and do not exchange invalidations. Verify logout and API app revocation across instances and check primary database load after rollout.

**Single process only.** If one process handles all reads and writes through the system module, you can opt in before startup in `config/app.toml`.

```toml
[system]
local_auth_cache = true
```

Sessions, administrators, roles and the department tree have a 30-second TTL. The API app resolver caches known keys for 60 seconds and unknown keys for 10 seconds. Pass the context supplied by Oro's `TransactionContext` through all calls in a transaction. These reads bypass the caches and never populate them. The module invalidates affected entries on commit. A rollback keeps the previous entries. Leave caching off if another process or direct SQL can change these records.

**API secrets.** The module stores the secret in plaintext despite the historical field name `SecretCiphertext`. Normal queries omit this field. Restrict access to the database, backups and secret disclosure actions. For older deployments that used `system.key`, rotate affected secrets and update clients during migration. The current resolver cannot decrypt legacy values.

#### Schedules and queues on multiple instances

Configure a shared locker and synchronize clocks. Restart or reload every scheduler after a change, especially when adding jobs. Stop older workers before the upgrade. Use the same managed key on every replica. During startup, register managed jobs outside a caller-owned transaction or use serializable isolation and retry the entire outer transaction.

On duplicate legacy keys, the oldest row controls automatic execution, even when disabled. Inspect the warned IDs and reconcile schedules and logs before removing any duplicates. Manual jobs with blank keys remain independent. A cron callback advances the due time and records a running entry in one database transaction. Manual execution is separate. Explicitly opt tasks into AI scheduling. Editing an existing schedule through the save tool also requires `system.schedule.edit`.

The database and the queue do not share a transaction. Use idempotent handlers. After a process crash or an uncertain acknowledgement, compare running or retried entries with broker state and business records before replay. Only terminal failures are eligible for manual queue retry. Queue history records execution outcomes and is best effort. A retried status does not prove broker acceptance. Knowledge jobs now use decimal strings for document and base IDs. Old numeric JSON IDs remain supported within the exact integer range.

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
