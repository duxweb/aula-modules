<p align="center">
  <img src="./assets/readme/hero-zh.svg" alt="Aula 官方业务模块集 — 六个独立版本的 Go 业务模块" width="100%" />
</p>

<p align="center">
  <a href="https://github.com/duxweb/aula">Aula 核心框架</a> ·
  <a href="https://github.com/duxweb/aula/blob/main/docs/development.md">开发指南</a> ·
  <a href="./docs/core-review.zh-CN.md">性能与安全复核</a>
</p>

<p align="center"><a href="./README.md">English</a> · <strong>简体中文</strong></p>

---

## 官方模块与能力矩阵

本仓库中的每个顶级目录都是独立维护 `go.mod` 与版本号的 Go 模块（`github.com/duxweb/aula-modules/<name>`）。数据模型严格私有在 `internal/` 下，跨模块通过公开 `contract/` 契约协作，全部 6 个模块均内置 Lumi 管理端页面并通过 `TestModulePages`（`aulatest.CheckModule`）自动校验：

| 模块 | 管理端页面与路由 | 公开契约 | 核心工程能力 |
| --- | --- | --- | --- |
| **`system`** | 仪表盘、RBAC（管理员/角色/部门）、接口授权（`/system/api-apps`）、文件库（`files.js`）、菜单、字典、多语言、通知、队列、定时任务、存储、日志、系统设置 | `system/contract/admin`、`system/contract/files` | SQL 聚合仪表盘与队列总览（跳过大字段载荷）；AES-256-GCM 接口应用密钥管理（`system_api_apps`）+ `/api` 路由树 `TreeSelect` 授权 + 通用多域统计表（`system_stats`）；统一双栏文件库（`system/ext/file-browser.js`）；30s 事件失效 RBAC 与部门树缓存；分布式定时任务锁；`TestModulePages` |
| **`install`** | 独立 `/install` 安装向导与后台跳转页（`pages/redirect.js`）、`POST /api/admin/install/{database,complete}` | — | 高熵 `AULA_INSTALL_TOKEN` Bearer 令牌守卫（默认拒绝 `403`，安装完成持久化锁定）；`TestModulePages` |
| **`ai`** | 服务商、模型目录、助手、会话、技能、MCP 服务、搜索引擎、API Keys、用量日志、工具审计 | `ai/contract/{caller,drivers,embedding,models,search}` | `aula.Cache` 驱动的助手元数据与路由用量缓存；SQL 窗口聚合 `UsageStats`；懒加载 Failover 客户端；原子 SQL `used_tokens` 配额计数；`TestModulePages` |
| **`knowledge`** | 知识库列表（`index.js`）、文档管理（`documents.js`）、分片抽屉（`chunks-drawer.js`）、检索与日志（`search.js`） | `knowledge/contract/drivers` | Bleve + GSE 混合检索与 `ReconcileDocumentIndex` 索引对账；`aula.ModuleShutdown` 遥测优雅排空；持久化异步 `knowledge` 队列（`?async=1`）；SHA-256 去重、标签过滤、命中计数与定时网页同步；`TestModulePages` |
| **`data`** | 自定义内容模型（`/data/collections`、`/data/collections/builder`）、报表（`/data/reports`、`/data/reports/v/:slug`）、导出任务（`/data/exports`） | — | 自定义内容集合与公开表单；基于 `kit.Cache()` 的文件票据与缩略图缓存；16 槽位 LRU 报表快照缓存与游标分页导出；`TestModulePages` |
| **`extensions`** | 插件市场（`extensions/pages/index.js`）与源配置（`settings/sources.json`） | — | 60s TTL + `singleflight` 市场索引缓存（支持 `?refresh=1`）；SSRF 安全源拉取；`TestModulePages` |

---

## 项目定位与核心机制

**Aula 官方模块集** 为 [Aula](https://github.com/duxweb/aula) 应用提供开箱即用、可自由组合的业务模块，统一通过 `aula.Kit` 接入：

- **严格模块边界。** 各模块数据表模型均隔离在 `internal/model` 下，避免跨模块直接耦合数据库表结构；跨模块调用统一通过 `contract/` 公开接口与 `aula.Kit` 服务注册表完成。
- **统一缓存与 SQL 优先聚合。** 全面接入 `aula.Cache`（如 AI 助手的 Skills/KB/MCP 元数据与路由用量缓存、`data` 模块的文件票据与缩略图缓存），并将筛选、分页与 `GROUP BY` / `COUNT` / `SUM` 统计下推至 SQL。
- **页面与路由自动化校验。** 6 个模块均具备 `TestModulePages` 测试，利用 `aulatest.CheckModule` 在 `go test` 阶段校验嵌入的 Lumi JSON/JS 页面、路由与菜单配置。
- **安全网络与优雅生命周期。** `knowledge`、`ai`、`data` 与 `extensions` 统一复用 `aula.SafeHTTPClient` 防护 SSRF；`knowledge.Module` 实现 `aula.ModuleShutdown` 在关闭时排空遥测写入，并提供 `ReconcileDocumentIndex` 从 SQL 确定性重建单文档 Bleve 索引。

---

## 模块拓扑与契约关系

<p align="center">
  <img src="./assets/readme/modules-map.svg" alt="Aula 模块架构图：system、install、ai、knowledge、data、extensions 通过契约接入 aula.Kit" width="100%" />
</p>

---

## 快速开始

### 1. 在 Aula 应用中按需注册模块

按业务需要引入并注册对应模块：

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

### 2. 运行各模块测试与 `TestModulePages`

在各模块独立目录下执行测试（或在 Starter 工作区统一运行）：

```sh
cd system && go test -race -count=1 ./...
cd ../ai && go test -race -count=1 ./...
cd ../knowledge && go test -race -count=1 ./...
cd ../data && go test -race -count=1 ./...
cd ../extensions && go test -race -count=1 ./...
cd ../install && go test -race -count=1 ./...
```

### 3. 版本发布约定

- 每个模块独立维护 `go.mod`，发布时使用目录前缀标签，例如 `system/v0.1.0`、`ai/v0.1.0`、`knowledge/v0.1.0`。
- 若变更涉及底层 `aula`、`oro` 或 `runa`，请先发布底层依赖再为模块打标。
- 公开模块的 `go.mod` 不得包含本地路径 `replace`；跨仓库联合开发请参考 [Aula 开发指南](https://github.com/duxweb/aula/blob/main/docs/development.md)。

---

## 模块索引

| 目录 | Go 模块路径 | 主要子包 |
| --- | --- | --- |
| [`system/`](./system/) | `github.com/duxweb/aula-modules/system` | `admin`、`contract`、`event`、`ext/file-browser.js`、`pages` |
| [`install/`](./install/) | `github.com/duxweb/aula-modules/install` | `admin`、`web`、`pages`（详见 [`install/README.md`](./install/README.md)） |
| [`ai/`](./ai/) | `github.com/duxweb/aula-modules/ai` | `admin`、`api`、`contract`、`event`、`pages` |
| [`knowledge/`](./knowledge/) | `github.com/duxweb/aula-modules/knowledge` | `admin`、`contract`、`event`、`pages` |
| [`data/`](./data/) | `github.com/duxweb/aula-modules/data` | `admin`、`api`、`pages/cms`、`pages/report` |
| [`extensions/`](./extensions/) | `github.com/duxweb/aula-modules/extensions` | `admin`、`pages`、`settings` |

---

## 文档与许可证

- [安装凭证与安全说明](./install/README.md) — 首次部署时配置 `AULA_INSTALL_TOKEN` 的安全规范
- [核心性能与安全复核](./docs/core-review.zh-CN.md) — 本机基准测试、RBAC 缓存、SQL 下推与知识库治理记录
- [Aula 开发指南](https://github.com/duxweb/aula/blob/main/docs/development.md) — 跨仓库联调与模块测试说明
- AI Agent Skills：运行 `npx skills add duxweb/aula` 一键安装完整 Aula Skills 链路（`aula`、`aula-ui`、`lumi`、`oro`、`runa`）

MIT 许可证 · DuxWeb
