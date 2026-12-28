# AGENTS.md

This file provides guidance to coding agents when working with code in this repository.

danfuse 是自托管的弹幕聚合服务：从目录源（目前只有 Jellyfin）同步出目录，在集上绑定 B 站弹幕源（或在季上绑定合集，补建出各集的绑定），通过弹弹 API（弹弹play 协议，供 jellyfin-danmaku 插件和支持自定义弹幕 API 的播放器使用）提供弹幕。代码分 `backend/`（Go · net/http + chi/v5 · pgx/v5 · sqlc · goose · viper · slog；Go 版本与 `backend/go.mod` 对齐）与 `frontend/`（React 19 · Vite · React Router · TanStack Query · shadcn/ui on Base UI · Tailwind v4）。两端各自构建，命令需在对应目录下执行；前端的构建产物由后端 embed 托管，发布时只有一个二进制。

## 先读哪里

- 术语与业务语义：`GLOSSARY.md`；架构决策：`docs/adr/`。
- 写代码、审查 diff 时对照的规则：`CODING_STANDARDS.md`（分层与路由、事务与加锁、错误与日志、配置与测试、前端反馈等）。
- 改动某个模块前读它的架构文档 `docs/architecture/`：
  - `sources.md`：源适配器、合集与集号规则、弹幕文件（含文件夹的季绑定的文件）、绑定卡片（含建出的绑定）、B 站适配器的测试
  - `season-binding.md`：表单、派生与槽位，两种季绑定的保存与补建，追更，季面板
  - `scheduled-fetch.md`：定时拉取（绑定建出后的自动重新拉取）
  - `dandan-api.md`：弹弹 API 的接口、响应格式、路由与测试
  - `export.md`：导出弹幕为 XML（接口、内容规则、命名、快照与流式输出、测试）
  - `catalog.md`：目录同步、海报与图片接口、同步状态的轮询、名称里的季号集号、Jellyfin 样本
  - `runtime.md`：启动流程、后台循环、租约、前端托管
  - `testing.md`：前后端测试的基座与写法

## 常用命令

### backend（`cd backend`）

```sh
cp configs/config.example.yaml configs/config.yaml   # 首次使用；config.yaml 已被 git 忽略，填入 database.dsn（本地可将 log 改为 debug + text）
go run ./cmd/dev run                     # 启动（-config configs/config.yaml），按 database.auto_migrate 自动执行迁移，默认 :8080
go run ./cmd/dev build                   # 编译到 bin/server
go run ./cmd/dev generate                # 改了 db/migrations 之后：重新生成 sqlc 代码和 db/schema.sql（需要 Docker）
go run ./cmd/dev sqlc                    # 只改了 dao/*.sql 时重新生成
go run ./cmd/dev schema                  # 通过临时 postgres:18 容器导出 db/schema.sql（需要 Docker）
go run ./cmd/dev migration create_xxx    # 用与 go.mod 同版本的 goose CLI 新建 db/migrations 下的迁移
go run ./cmd/dev lint / go run ./cmd/dev fmt   # golangci-lint v2 检查 / 格式化（gofumpt + goimports）
go run ./cmd/dev test -race ./...        # 共享临时 PG 容器跑完整测试（需要 Docker）
go test -short -race ./...               # 跳过数据库测试
go test ./internal/<pkg> -run <TestName> # 跑单个测试
go run ./cmd/server -config configs/config.yaml -migrate-only   # 只执行数据库迁移并退出
```

需要可连接的 PostgreSQL；所有启动配置项（`server`、`log`、`database`）可用 `DANFUSE_` 前缀的环境变量覆盖（层级用 `_` 连接，如 `DANFUSE_DATABASE_DSN`）。`-config` 默认为空：不传时只用默认值和环境变量，不读配置文件。配置加载由 `internal/config`（组合 `gokit/server`、`gokit/logger`、`gokit/database` 配置段，经 `gokit/configx` 拒绝未知 YAML 键并递归做全字段 fail-fast 校验）与 `internal/settings` 根包（10 组系统设置值类型、规整校验与遗留业务配置 `LoadLegacy` 兼容解码，供正常启动时 `settings.Bootstrap` 按行存在判定自动迁入数据库并返回初始快照）分工完成，`configs/config.example.yaml` 仅保留启动配置并与代码默认值通过 `configtest.AssertExampleSync` 强制同步；支持 `-migrate-only`（走 `config.LoadDatabase`，不执行 `Bootstrap`）与 `database.auto_migrate`、`database.migrate_timeout`。

### frontend（`cd frontend`，pnpm，版本由 `packageManager` 固定）

```sh
pnpm dev                         # /api、/dandanplay 代理到 http://localhost:8080，可在 .env.local 用 API_PROXY_TARGET 覆盖
pnpm build                       # tsc -b 类型检查 + vite build，产物直接输出到 backend/web/static/dist
pnpm test:unit --run             # Vitest（不加 --run 为监听模式）
pnpm test:unit --run <path/to/xxx.spec.ts>   # 跑单个文件；用 -t "<用例名>" 过滤用例
pnpm lint / pnpm lint:fix        # oxlint
pnpm format / pnpm format:check  # oxfmt（无分号、单引号）
pnpm dlx shadcn@latest add <component>   # 添加 shadcn/ui 组件到 src/components/ui
```

### 镜像（仓库根目录）

```sh
docker build -t danfuse .        # 多阶段 Dockerfile：Node 构建前端 → Go 编译 → distroless 运行镜像（nonroot，不传 -config）
docker compose up -d             # compose.yaml 是部署示例（danfuse + postgres:18），敏感值放旁边的 .env
```

`compose.yaml` 默认拉 ghcr 上的镜像；验证本地改动时按它的注释改成 `build: .`。

## 后端架构

- **按领域分包，领域内分层与守护**：`internal/catalog`（浏览、删除、海报、同步）、`binding`（绑定、弹幕文件、查看弹幕、定时拉取）、`seasonbinding`（合集与文件夹的季绑定、补建、追更）、`dandan`（弹弹 API）、`export`（导出弹幕为 XML）、`blockword`（屏蔽词）、`settings`（系统设置：12 张强类型分表管理、启动自动迁移、中心化只读内存快照缓存与单一 `1m` 兜底刷新 `settings:refresh`、统一按组订阅通知 `Subscribe`、统一读取与 11 组独立保存、Jellyfin 连接测试），以及无业务持久化的 `source/handler`（`/api/sources/*` 远端源搜索/解析/凭据检测辅助接口）；存活/就绪探针（`/api/livez`、`/api/readyz`）与内存日志接口（`/api/logs`）直接复用第一方基础库 `github.com/kzw200015/gokit` 的 `gokit/health` 与 `gokit/logger/loghandler`。完整业务领域下分三个子包：`handler/`（HTTP：绑定与校验参数、调用 service、输出响应）→ `service/`（业务规则、事务、后台循环）→ `dao/`（`.sql` 查询和 sqlc 生成的代码）→ PostgreSQL。依赖方向由 `backend/internal/arch_test.go`（调用 `gokit/archtest`）自动守护（守住三层单向隔离、禁止在 `internal/infra` 自建基础设施副本、`dandan` 不依赖 `apierr`、生产代码外部适配器仅由 `internal/app` 装配、纯计算包与适配器不依赖 `database`/`httpx`/`chi` 与领域三层，以及 `db/migrations` 不依赖业务三层与适配器）。领域之间只有 service 调用对方的 `Service`（依赖 catalog → seasonbinding → binding，dandan → binding、blockword；export 不调用其他领域，全部自己查），不引用对方的 `dao`；要查别的领域的表时在自己的 `dao` 里写查询；`handler` 仍禁止跨领域导入其他领域的 `service`（各领域读取内存系统设置均由 `app` 注入纯同步无错回调）。各领域的子包都叫 `handler`、`service`、`dao`，在领域外引用时起别名 `<领域>svc`、`<领域>handler`（如 `bindingsvc`、`settingssvc`、`sourcehandler`）；文档和注释里写 `binding.Service`，指 binding 领域 service 包里的 `Service`。
- **HTTP、集中路由与关闭顺序**：业务 handler 签名为 `func(w http.ResponseWriter, r *http.Request) error`（经 `(*server.Server).Handle` 适配），Path/Query 显式解析（`request.PathID`、`request.PathParam`、`request.QueryInt`），JSON 请求体用 `request.BindJSON`，multipart 弹幕文件上传用 `request.ReadFiles`/`request.ReadOptionalFiles`（流式校验份数、单份与合计大小，合计超限返回 413，上限无锁同步读取内存快照）。全部路由集中在 `internal/app/routes.go` 的 `Handlers.Mounts(maxBodyBytes)` 声明为显式 `[]server.Mount{Prefix, Register}`（`RegisterFunc` 签名为 `func(r chi.Router, s *server.Server)`，`/api` 与 `/dandanplay`；`chi.Route` 仅划分前缀、中间件放内层 `r.Group` 且平铺叶路由，确保未命中子路径返回 404），传给 `gokit/server.New(cfg, logger, mounts []server.Mount, opts server.Options)`。`gokit/server` 不依赖业务包或 `web`（前端 `fs.FS` 经 `opts.UI` 传入，托管挂在 `chi` 的 `NotFound`），也不硬编码 `/api`，直接从 `mounts` 推导出不可变的 `backendPrefixes`（用于 SPA 404 边界与请求日志范围），通过扁平结构 `server.Options{UI, SkipLogPaths, PathRedactor}`（`SkipLogPaths` 由 `app.SkipLogPaths()` 给出；`PathRedactor` 签名为 `func(string) string`，由 `dandan/handler` 的 `PathRedactor` 独立实现并经 `settings.DandanplayToken` 无锁读取）跳过探针与高频轮询日志、脱敏弹弹 API 路径中的 token，并提供 `(*server.Server).BodyLimit(maxBytes)` 中间件由 `app/routes.go` 挂在非上传路由组上（探针与 4 个自带流式限额的 multipart 上传接口不挂 `BodyLimit`）。`server.read_timeout` 与 `server.write_timeout` 默认为 `0`（不限，适配大文件上传与耗时较长的拉取/流式导出）。正常启动时在数据库迁移后执行 `settings.Bootstrap(ctx, pool, cfg, log)` 完成按行自动迁移并返回初始 `Snapshot`，再在 `internal/app/app.go` 的 `app.New(cfg, log, logBuf, pool, initialSettings)` 中纯内存零 IO 手写组装全部组件（不用 DI 框架）；`app.Run` 的关闭顺序固定为先排空 HTTP 在途请求，再取消后台循环并等待退出，最后由调用方关闭连接池。
- **适配器与纯计算包**：外部系统的接口和交换类型放在不访问数据库的包里，适配器放在它的子包里（`catalog/jellyfin` 实现 `catalog.Source`，它在 catalog 的根包，根包放目录源接口、交换类型含 `catalog.Library` 与搜索文本规范化，`source/<adapter>` 实现 `source.Adapter`），由 `app` 装配（目录源经 `app/catalog_source.go` 的 `NewCatalogSourceProvider` 按初始快照构造、订阅 `GroupCatalogSource` 变更通知原地原子重建或置空，对外暴露无锁同步 `func() catalog.Source`；四个有状态的远端源适配器经 `app/source_manager.go` 的 `newSourceRegistry` 按初始快照构造并注册进纯同步无锁 `source.Registry`，订阅各自配置组变更通知经 `Registry.Replace` 原地原子替换并释放旧实例空闲连接）。`seasonbinding` 根包以及 `chconvert`（纯 Go 字形简繁转换与策略枚举）、`source`、`danmaku`、`danmakufile`、`naming`（剧类型与名称里的季号集号）只放接口、类型和纯计算，不访问数据库。
- **数据库访问**：连接池统一启用 `database.ScanTimesInUTC`（UTC 解码 `timestamptz`）。service 持有 `pool` 和本领域的 `q *dao.Queries`（具体类型，没有 `Querier` 接口）。单条查询直接调用、自动提交；需要原子性时 `pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { q := s.q.WithTx(tx); ... })`；跨领域的事务把 `tx` 传给对方的 `XxxInTx` 方法（如季绑定补建时的 `binding.Service.CreateRemoteSlotInTx`、创建与回收文件集时的 `CreateFileSetInTx` / `ReclaimOrphanFileSetsInTx`）。业务时间戳（含 `updated_at` 等）由应用侧 `time.Now()` 传入 SQL，仅分布式租约（`database.TryLease`，`leases` 表）按数据库 `now()` 判断过期。列名 `offset`、`position` 是保留字，SQL 里加双引号。
- **生成代码**：不手改 `dao/*.go` 与 `db/schema.sql`。`sqlc.yaml` 每个领域一组，都直接读 `db/migrations`（goose 迁移文件）作为 schema，只生成本组用到的模型；**不生成 JSON tag 也不开启 `emit_empty_slices`**，service 统一返回自有视图类型并在视图映射时确保空切片输出 `[]`；仅保留 `timestamptz` -> `time.Time`/`*time.Time` 及个别业务列覆盖（`sync_runs.warnings`）。改表结构 = 新增迁移，再 `go run ./cmd/dev generate`（同步 sqlc 代码与 `db/schema.sql`，CI 检查两者同步）。
- **基础设施与测试**：通用基础设施统一由第一方基础库 `github.com/kzw200015/gokit` 提供：`server`（HTTP 管道、请求日志与脱敏、错误出口、前端托管）、`httpx`（`apierr` 纯标准库 API 错误、`response` 统一响应与 `LogServerError`、`request` 显式解析与流式文件上传校验）、`background`（中心化 `Manager` / `Periodic` / `Waker`）、`configx` / `configx/configtest`（启动配置加载、未知键校验与模板同步断言）、`logger` / `logger/loghandler`（`NewContextHandler`、`WithAttrs`、内存日志缓冲与接口）、`health`（探针）、`testutil`（基于 `go-cmp` 的 `AssertJSON`、HTTP 契约辅助、回放桩与并发辅助）、`database` / `database/pgcontainer` / `database/dbtest`（连接池、UTC 解码、表锁迁移、租约、事务级咨询锁与测试套件）、`devcmd`（开发任务 CLI）、`archtest`（架构边界守护）。danfuse 自身仅保留极薄的项目胶水：`db/migrate.go`（注册本地 SQL 与 Go 迁移）、`internal/config`（组合启动配置）、`internal/locks`（集中登记租约键与咨询锁命名空间）、`internal/testpg`（测试 PG 容器配置）。业务 HTTP 契约测试在 `internal/apitest`；测试组装与假适配器在 `internal/testenv`。
- **文件划分**：`handler/handler.go` 是领域 handler 包的入口（包文档、`Handler`、构造；HTTP 中间件可放同包 `middleware.go`），`service/service.go` 是 service 包的骨架（包文档并列出各文件、`Service`、构造、包内共用的错误与取/锁）；其余文件都是并列的功能，按领域里的概念划分、不拆到十几行一个文件，handler 与 service 里同一功能的文件同名（如季绑定的 `season_binding.go`、`collection.go`、`folder.go`），请求结构挨着用它的接口，测试为 `<功能>_test.go`。`dao/` 的查询也按功能分文件、与 service 的功能文件同名（如 `binding/dao/remote.sql`，sqlc 生成同名的 `remote.sql.go`），service.go 里共用的取、锁归入领域同名的文件（`binding.sql`、`season_binding.sql`），几个功能共用的一组查询按表单独成文件（catalog 的 `image.sql`），查询少的领域（dandan、blockword）只有一个 `queries.sql`。
- **错误出口与日志**：`gokit/server` 的全局 `(*Server).Error` 统一转换：`*apierr.Error` 按其状态码/业务码输出；其他未知错误一律 500，不暴露细节；响应头已经输出（如边读边写的导出中途出错）时改不成错误响应，5xx 照常记日志后 `panic(http.ErrAbortHandler)` 中止连接。`code` 为 `0` 成功、`1`（`CodeFail`）通用失败，目前没有业务码。`gokit/server` 负责注入 `request_id` 到上下文（`logger.WithAttrs`）、记录脱敏后的后端请求日志（跳过静态资源与 `Options.SkipLogPaths`，并经 `Options.PathRedactor` 脱敏）、panic recover、`MultipartForm.RemoveAll()` 清理，并提供 `(*Server).BodyLimit(maxBytes)` 中间件供路由组按需挂载；5xx 经 `response.LogServerError(log, r, err)` 显式传入 logger 记录完整错误链，请求 ctx 已取消时改记 info 级别的 `request canceled`。默认日志格式为 `json`（stdout），本地开发可在 `configs/config.yaml` 改为 `text`。
- **Go 版本与工具约定**：Go 版本与 `backend/go.mod` 对齐（`1.27.1`，使用标准库 `errors.AsType`、`strings.SplitSeq` 等）；`goimports` 本地前缀为 `github.com/kzw200015/danfuse`。

### 新增业务模块的步骤

1. `go run ./cmd/dev migration create_xxx`，编写建表 SQL（`-- +goose Up` / `-- +goose Down`）
2. 新建领域目录 `internal/xxx`，在 `internal/xxx/dao/` 下写查询（`.sql`）；在 `sqlc.yaml` 里照样加一组；运行 `go run ./cmd/dev generate`（包依赖方向由 `internal/arch_test.go` 自动守护，无需修改 `.golangci.yml`）
3. 写 `xxx/service/service.go`（`NewService(pool, ...)`，持有 `dao.New(pool)`）和功能文件，`xxx/handler/handler.go`（`Handler`、`NewHandler`）和同名的功能文件（业务方法签名为 `func(w http.ResponseWriter, r *http.Request) error`）；要对接外部系统时，接口与交换类型放在领域的根包（如 `catalog.Source`），适配器放在领域的子包；多个领域共用的接口放顶层的纯计算包（如 `source.Adapter`，binding 与 seasonbinding 都用）
4. 在 `internal/app/app.go` 的 `app.New` 里构造 service、handler（适配器也在这里装配；有后台循环的 service 加入后台 runner），并在 `internal/app/routes.go` 的 `Handlers` 与 `Mounts` 中集中登记路由（测试需要时同步加入 `internal/testenv` 与 `internal/apitest`）

## 前端架构

- **API 层**：`src/api/request.ts` 的 `request<T>()` 基于 axios（`baseURL: '/api'`，默认 15 秒超时），自动解包统一响应返回 `data`；非 0 业务码、HTTP 错误、网络错误、非统一结构响应都转换为 `ApiError(message, code, status)`（网络错误 `status=0`、`code=CODE_FAIL`）。
- **状态管理**：TanStack Query，全局 `QueryClient`（`src/lib/query-client.ts`）设置 `retry: false`，失败直接展示 `ApiError.message`。查询键与 hook 在 `src/hooks/`（测试自动 mock `@/api/*` 时不会把它们一起替换掉）；让列表的键失效会连同已加载的详情一起刷新。
- **路由**：React Router data mode（从 `react-router` 导入），路由表在 `src/router/routes.ts`（页面用 `lazy` 动态导入 `src/views/*`）；`/` 重定向到 `/catalog`，一级页面为 `/catalog`、`/sync`、`/logs`、`/settings`（屏蔽词集成在 `/settings` 内）。`App.tsx` 是根布局：`>= md` 渲染单行顶栏（`Danfuse`、四个一级导航、最右侧深浅色切换开关），`< md` 渲染固定底部 Tab Bar；主体为文档流 `<Outlet />`（目录页 `md+`、日志页 `md+` 与同步页 `lg+` 各自启用视口限高滚动）+ `Toaster`。跨组件客户端状态（主题、布局偏好）使用 Zustand（`src/stores/`）。
- **UI**：shadcn/ui（style `base-nova`，底层是 Base UI 而非 Radix）；路径别名 `@/*` → `src/*`。

## 文档

`README.md` 面向使用者，只写中文；开发相关的内容（环境、命令、测试、迁移规则、提交约定）放在 `CONTRIBUTING.md`。

## 提交约定

Conventional Commits，scope 用 `backend` / `frontend`（同时改了两端或只改根目录的文件时省略 scope），描述用中文，例如 `feat(backend): 绑定支持上传弹幕文件`。

## 第一方基础库 `gokit`

把 `github.com/kzw200015/gokit` 视为本项目自己维护的一等源码，而不是只能绕行的第三方黑盒。需要通用基础设施或测试辅助（HTTP、分页、配置、日志、数据库/锁/租约、后台任务、测试桩等）时，先查 `gokit` 源码优先复用（在 `backend/` 下用 `go list -m -f '{{.Dir}}' github.com/kzw200015/gokit` 定位），避免在业务仓另起炉灶；遇到缺陷、能力缺口或更优实现时，同样把根因与跨项目通用的改进一并纳入 `gokit` 考量，不要在业务仓里打补丁、套包装层或复制重写（与本项目强绑定的平台能力则留在业务仓）。

- **本地可写（如已通过 `go.work` 挂载本地 `gokit` 仓）**：可像本仓代码一样直接联动修改（遵守 `gokit` 仓的 `AGENTS.md`：保持跨项目通用、跑通其测试与 lint）；涉及破坏性 API 变更、或业务仓准备提交前需要发版升 `go.mod` 时，先与用户确认。
- **仅模块缓存只读（无本地 `go.work`）**：同样直接定位到 `gokit` 具体文件与改法并告知用户，由用户决定是否启用 `go.work` 联调或单独修改发版，不在业务仓凑合绕行。

## Agent skills

### Issue tracker

Issue 以本地 Markdown 文件形式存放在 `.scratch/<feature>/` 下。详见 `docs/agents/issue-tracker.md`。

### Triage labels

使用默认的五个分诊标签：`needs-triage`、`needs-info`、`ready-for-agent`、`ready-for-human`、`wontfix`。详见 `docs/agents/triage-labels.md`。

### Domain docs

single-context：根目录一个 `GLOSSARY.md` 加 `docs/adr/`。详见 `docs/agents/domain.md`。
