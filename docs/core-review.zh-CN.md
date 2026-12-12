# Aula 官方模块性能与安全复核

2026 年 12 月 5 日，以 `816cdd4` 为基线。复核覆盖 `knowledge`、`ai`、`data`、`system`、`extensions`、`install` 六个官方模块，全部对外导出 API 保持向后兼容。按仓库内非测试 Go 源文件计数：基线 38,307 行，当前 38,483 行，净增 176 行（新增安全校验、原子 SQL 事务与复用连接池逻辑，同时删减了重复的 XLSX 共享字符串解析与管理端错误映射代码）。

## 本机性能

Apple M4 Pro，Go 1.27.4，单个 Go 逻辑处理器（`-cpu=1`），`-benchtime=250ms -count=5`，表中耗时与内存分配均为五次运行的中位数。SQLite 运行在本地临时文件，Bleve 使用内存索引，HTTP 分页基准关闭访问日志输出。

| 场景 | 基线耗时 | 改动后耗时 | 加速 | 内存分配变化 |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkGseTokenize`（中文与英文混合段落分词） | 12.58 µs | 11.49 µs | 1.09× | 12,744 → 12,744 B/op |
| `BenchmarkBleveIndexChunks_2000`（2,000 分片建索引） | 488.52 ms | 248.59 ms | 1.97× | 578.19 → 316.16 MB/op |
| `BenchmarkFinalizePreview_2000Chunks`（2,000 分片入库） | 63.84 ms | 24.12 ms | 2.65× | 21.73 → 2.27 MB/op |
| `BenchmarkListChunksPage`（2,000 分片取第 2 页 30 条） | 3,684.61 µs | 582.18 µs | 6.33× | 1,080,306 → 46,621 B/op |
| `BenchmarkUsageStats`（3,000 条 360 天记录查近 7 天） | 5,724.11 µs | 675.73 µs | 8.47× | 1,798,543 → 131,479 B/op |

在 `aula-starter` 工作区执行以下基准命令复现上述数据：

```sh
go test -run '^$' -bench 'Benchmark(FinalizePreview_2000Chunks|BleveIndexChunks_2000|GseTokenize)$' -benchmem -benchtime=250ms -count=5 -cpu=1 github.com/duxweb/aula-modules/knowledge/internal/service
go test -run '^$' -bench 'BenchmarkListChunksPage$' -benchmem -benchtime=250ms -count=5 -cpu=1 github.com/duxweb/aula-modules/knowledge/admin
go test -run '^$' -bench 'BenchmarkUsageStats$' -benchmem -benchtime=250ms -count=5 -cpu=1 github.com/duxweb/aula-modules/ai/internal/service
```

上述结果反映单机本地 SQLite 与内存索引开销。真实生产环境中还包含远端 MySQL/PostgreSQL 往返、磁盘持久化 Bleve I/O 与外部模型推理延迟，仍需在线上或预发环境独立采样。

## 优化与架构调整

- **批量 SQL 与 Bleve 索引**。`knowledge` 分片入库改为按 300 条一批调用 Oro `CreateMany`；文档统计更新改为 SQL `COUNT` / `SUM` 聚合，不再全量拉取分片。Bleve 映射关闭动态字段与 `_all` 字段索引，`title` 关闭存储与词向量，分词器循环外提前计算小写原文，批量写入阈值提升至 2,000。
- **查询下推与列裁剪**。`knowledge/admin` 的文档列表与分片列表将关键字匹配、`LIMIT`、`OFFSET` 与总数统计全部下推至 SQL。`ai` 用量统计按请求时间窗口及对比期查询并裁剪列，不再每次拉取 364 天明细。`system` 仪表盘消除最近活动中的管理员 N+1 查询，队列总览仅查询状态、入队时间与耗时列，跳过 16 KiB `Payload` 与 4 KiB `Error` 大字段。
- **导出与索引写入**。`data` 报表 JSON 导出改为 64 KiB `bufio.Writer` 与复用 `json.Encoder`；CMS 投影索引 `EntryIndex` 改为 `CreateMany` 批量写入，仅在唯一约束冲突时回退逐行写入以精确定位冲突字段。
- **代码去重**。`knowledge` 问答 XLSX 解析复用 `tabular.go` 的 `tabularBudget` 与流式共享字符串解析；`knowledge/admin` 重复的 `WriteError` / 404 错误映射收敛到 `writeServiceError`。

## 安全、数据一致性与并发修复

- **压缩包与上传防护**。`knowledge` 问答 XLSX 解析补齐 `len(zr.File) <= 4096` 与 64 MiB 解压预算；`uploadQAFile` 增加 `http.MaxBytesReader` 与 `defer req.MultipartForm.RemoveAll()`。`ai` 技能归档导入增加 4,096 条目上限，并在解压前检查 `MaxSkillFiles` 与总字节预算。
- **密钥隔离与防外泄**。`SearchEngine.APIKeyCiphertext` 在 Schema 中标记 `.Hidden()`，所有解密与回填路径显式调用 `SelectHidden("APIKeyCiphertext")`；`TestSearchEngineDraft` 在目标 `BaseURL` 变更 origin 时禁止复用旧密钥，必须重新输入。MCP 客户端在跨 origin 重定向时清除自定义请求头与鉴权头。
- **流式错误与配额并发**。`ai/api` 的 `collectAgentText` 区分 `io.EOF` 与中途流错误，不再把流中断误报为 `finish_reason: "stop"`。`RecordAPIKeyUsage` 改用原子 SQL 增量更新 `used_tokens`，消除并发丢更新；`model.Usage` 记录 `APIKeyID`，确保携带 `X-Aula-User-Id` 或 OpenAI `user` 字段时 `DailyTokenLimit` 仍按 API Key 生效。
- **权限与原子性**。`knowledge` 的 `ReadDocument` 与 `GetTOC(DocumentID)` 校验文档与知识库启用状态；`RechunkDocument` 在单事务内原子替换分片并在提交后更新 Bleve，避免空结果或失败清空已有内容；`RemoveDocument` 先提交 SQL 删除再清理索引和私有文件；`OpenBleveEngine` 仅在索引路径不存在时创建，不再因打开错误执行 `os.RemoveAll`。
- **排序、连接复用与运维健壮性**。修复 `pdf_md.go` 非传递比较器；`knowledge/fetcher`、`ai/skill_import`、`ai/mcp_client` 与 `extensions/market` 改为复用单例 `http.Transport`/`http.Client`，消除连接池与 FD 泄漏。`data` 过期导出清理在单条存储删除失败时继续推进游标而非永久中断；`system` 队列 `truncateString` 改为 UTF-8 rune 安全截断，且 `RetryQueueJob` 拒绝重新入队已被截断的载荷。

## 验证范围

在 `aula-starter` 工作区完整通过 `go test -race -count=1 github.com/duxweb/aula-modules/...` 与 `go vet github.com/duxweb/aula-modules/...`，所有新增回归测试均通过。实测覆盖本地 SQLite 与内存队列，未在本次覆盖多节点 MySQL/PostgreSQL 主从延迟及真实外部模型网络抖动场景。

## 架构深度重构

本轮在保持全部对外导出 API 向后兼容的前提下，完成三项跨模块架构深化：

1. **统一 SSRF 安全 HTTP 客户端（Arch #4b）**：将 `knowledge/internal/service/fetcher.go`、`ai/internal/service/skill_import.go`、`ai/internal/service/mcp_client.go`、`data/internal/cmsservice/jobs.go`、`extensions/internal/service/market.go` 中各自维护的私网 IP 段表、DNS 防重绑定拨号器与重定向校验统一收敛到 `aula.ValidatePublicURL`、`aula.SafeHTTPTransport()`、`aula.SafeHTTPClient()`、`aula.NewSafeHTTPClient` 与 `aula.StripSensitiveHeaders`，累计删除约 168 行重复 SSRF 样板代码，同时保留 `AllowPrivateMCP` 及测试桩覆盖能力。
2. **事件驱动失效的短 TTL RBAC 与部门树缓存（Arch #4c）**：在 `system/internal/service/auth_cache.go` 中为 `Session`、`Administrator`、`Role`（预解析权限列表与数据范围规则）及完整 `Department` 树引入 30 秒短 TTL 线程安全缓存，并结合 `oro.DB` 生命周期事件（`AfterCreate`/`AfterUpdate`/`AfterDelete`/`AfterRestore`）与 `system/admin` CRUD `After` 钩子在同一进程内处理角色权限撤销、管理员停用、会话注销及部门调整时的缓存失效。
3. **知识库重任务持久化异步队列（Arch #2）**：在 `knowledge/module.go` 与 `knowledge/internal/service/jobs.go` 注册 `knowledge` 队列（`Concurrency: 2, Retry: 2, TimeoutSec: 300`）与四项内部持久化任务（`knowledge.document.rechunk`、`knowledge.base.rebuild`、`knowledge.document.ingest_file`、`knowledge.document.ingest_url`），提供 `QueueRechunkDocument`、`QueueRebuildBase`、`QueueIngestFile`、`QueueIngestURL` 与启动期 `RecoverStalledDocuments`。管理端上传、网页导入、重新切片与重建索引支持 `?async=1` 或 JSON `async: true` 立即返回 `202 Accepted`（`status: "processing"`），默认同步路径保持 100% 兼容；`knowledge/pages/documents.js` 的「重新切片」已切换为异步触发并在存在 `processing` 文档时按 2.5s 静默轮询刷新（组件卸载自动清理）。

### RBAC 与数据范围基准测试

> **历史测量条件**。下表保留 2026 年 12 月 5 日的结果。旧版的「缓存后」数据来自单进程、预热后的 30 秒本地缓存命中，未测量跨进程撤销或接口应用解析。表中加速比不适用于当前默认配置。
>
> **当前部署方式**。管理员鉴权、部门数据范围和接口应用解析默认读取主库。多实例升级时，在所有进程关闭 `app.system.local_auth_cache`，重启并排空旧进程的流量，再验证跨实例登出、禁用和密钥轮换。仅当所有操作都由同一进程通过系统模块完成时，才可在 `config/app.toml` 的 `[system]` 下显式设置 `local_auth_cache = true`。会话、管理员、角色与部门树缓存 30 秒，接口应用已知键缓存 60 秒，未找到的键缓存 10 秒。使用 Oro `TransactionContext` 提供的上下文时，事务内查询不读取或填充进程缓存，相关写入在外层提交后触发失效，回滚保留原有缓存。

Apple M4 Pro，`-benchmem -benchtime=250ms -count=5 -cpu=1`（26 节点三层部门树，五次运行中位数）：

| 场景 | 基线（无缓存） | 缓存后 | 加速 | 内存与分配变化 |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkAuthenticateRequest` | 30.03 µs | 0.78 µs | 38.6× | 17,750 → 952 B/op（253 → 13 allocs） |
| `BenchmarkResolveDataScope` | 40.33 µs | 1.45 µs | 27.8× | 22,711 → 1,680 B/op（290 → 13 allocs） |

## 调度与知识库治理

1. **`extensions` 市场索引缓存（严格保留 Token 明文存储约定）**：在 `extensions/internal/service/market.go` 新增 60s TTL + `singleflight.Group` 市场索引缓存与 `?refresh=1` 强制刷新，在 `sources.go` 变更源配置时自动失效，**保持私有源 Token 明文存储不动**。
2. **`ai` 懒加载 Failover 与元数据缓存**：`ResolveModelRoutes` 仅预初始化主模型，备用 failover 客户端在 `GetFailoverModel` 时按需创建（`BenchmarkResolveModelRoutes_Failover` 中位数 `71.11 µs`）；`recentGlobalUsage` 改为 SQL `GROUP BY` 聚合 + `singleflight`；`chat.go` 为助手 Skills/KB/MCP 元数据新增 15s TTL 缓存并在写操作时同步失效。
3. **`data` 大快照 LRU 缓存与游标导出**：`snapshots.go` 新增 16 槽位 `(snapshotID, updatedAt)` LRU 解码缓存（5,000 行快照翻页 `BenchmarkSnapshotPageRead` 中位数 `53.21 µs`）；`collectionProjection` 按查询所需字段裁剪 JSON 投影；未分组明细导出改为 `id > lastID` 游标分页。
4. **`system` 多实例调度和队列历史**。调度周期由 Runa 解析。托管任务使用可串行化事务注册，旧版重复键只注册最早记录。同一到期时间由主库条件更新认领，运行日志与认领同时提交。进程间禁止重叠仍需要共享锁。手工重试仅接受最终失败记录，晚返回的旧尝试不能覆盖新尝试。进程崩溃后的业务结果仍需对账。
5. **`knowledge` 完整治理能力**：
   - **SHA-256 去重与覆盖策略**：`Document.ContentHash` 支持 `allow` / `skip` / `overwrite`（原地原子重建并保留 `Document.ID`）；
   - **标签与自定义元数据预过滤**：`Document.Tags` / `Metadata` 写入 Bleve `tags` 关键字字段，管理端与 `knowledge.search` AI 工具均支持按 `tags` 过滤；
   - **分片命中计数与检索日志**：`Chunk.HitCount` 检索命中增量更新，新增 `knowledge_search_logs` 表与 `GET /api/admin/knowledge/search-logs`（支持 `zero_hit=true`）；
   - **定时网页同步**：`Document.SyncInterval`（`daily`/`weekly`）+ `knowledge.url.sync` 定时任务，仅在 `ContentHash` 变化时重建切片；
   - **批量文档运维与导入切片预览**：新增 `POST /api/admin/knowledge/documents/batch`（启停/移动/删除），前端 `documents.js`、`chunks-drawer.js`、`search.js` 补齐批量操作栏、标签/去重/同步配置、导入前「切片预览」、命中计数与检索日志抽屉，中英文 170 项文案完整对齐。

