# 代码规范

写代码与审查 diff 时逐条对照的唯一规范源。包依赖方向已由 `backend/internal/arch_test.go` 自动校验（前端的 import 限制见 `frontend/.oxlintrc.jsonc`），不在此重复。各模块自己的约定见 `docs/architecture/`。

## Go 结构

- 实现接口的类型（包括测试里的假实现）在类型定义旁边写编译期断言 `var _ catalog.Source = (*Source)(nil)`；避免为断言引入跨层包依赖。只嵌入接口、不实现方法的假类型（如 `platformAdapter`）不写。
- 业务代码只依赖领域包的接口，不对适配器做类型断言；绑定、合集的 ref 只交给适配器解析，原始 ref 不出现在 JSON 输出里（例外：季绑定条目覆盖中的 `entryKey` 作为不透明表单键对外透出，仅用于前端回传覆盖关系，前端不得解析其内部结构）。
- 业务按领域分包（`catalog`、`binding`、`seasonbinding`、`dandan`、`blockword`、`export`、`settings`），完整业务领域内分 `handler/`、`service/`、`dao/` 三个子包；存活/就绪探针与内存日志接口直接复用 `gokit/health` 与 `gokit/logger/loghandler`：
  - `handler/`：只绑定与校验参数、调用本领域的 `Service`、输出响应；HTTP 中间件写成 `Handler` 的方法放在同包 `middleware.go`。
  - `service/`：业务规则、事务、后台循环与读写数据库（经本领域 `dao`）；不碰 HTTP（不依赖 `net/http`、`chi`、`httpx/request`、`httpx/response`），业务错误返回 `apierr`（`dandan` 除外，按弹弹play 协议输出错误，不依赖 `apierr`）。
  - `dao/`：`.sql` 查询和 sqlc 生成代码，不手改生成的 `.go` 文件。
- 领域子包统一命名为 `handler`、`service`、`dao`，跨包引用时起别名 `<领域>svc`、`<领域>handler`（如 `bindingsvc`、`bindinghandler`）；持有 service 的变量用复数或清晰语义名。
- 领域之间只调用对方 `Service` 的方法，不引用对方的 `dao`，依赖不成环（catalog → seasonbinding → binding，dandan → binding、blockword；export 不调用其他领域；各领域读取内存系统设置统一经 `app` 注入无锁回调或订阅通知）；要查别的领域的表时在自己的 `dao` 里写查询。每张表只由一个领域写入，别的领域只读（删剧、删季时外键级联删掉的行除外）：catalog 写 `series`、`seasons`、`episodes`、`sync_runs`；seasonbinding 写 `season_bindings`、`season_binding_collections`、`season_binding_collection_items`、`season_binding_folder_entries`、`season_binding_overrides`；binding 写 `bindings`、`binding_remotes`、`binding_file_sources`、`file_sets`、`file_set_files`、`danmaku`；blockword 写 `blocked_words`；settings 写全部 12 张系统设置表（`ch_convert_settings`、`dandanplay_settings`、`sync_settings`、`follow_settings`、`scheduled_fetch_settings`、`danmaku_file_settings`、`catalog_source_settings`、`catalog_source_jellyfin_settings`、`source_bilibili_settings`、`source_bahamut_settings`、`source_animeko_settings`、`source_dandanplay_settings`）；dandan、export 只读；`leases` 由 `gokit/database` 写。新增表时写明归属。需要同一个事务时，调用方开事务，把 `pgx.Tx` 传给对方的 `XxxInTx` 方法（如季绑定补建时的 `binding.Service.CreateRemoteSlotInTx`、创建与回收文件集时的 `CreateFileSetInTx` / `ReclaimOrphanFileSetsInTx`），提交之后的收尾（如 `LogFetched`）由调用方做。
- 适配器（如 `catalog/jellyfin`、`source/*`，生产代码仅由 `internal/app` 装配）、`catalog`/`seasonbinding`/`settings` 的根包（目录源接口/交换类型/搜索文本规范化、集号规则与映射、系统设置值类型与遗留配置兼容加载）和纯计算包（`chconvert`、`source`、`danmaku`、`danmakufile`、`naming`）只放接口、类型、纯计算与外部适配，不访问数据库，也不依赖 `httpx`。
- **第一方基础库 `gokit`**：通用基础设施统一来自 `github.com/kzw200015/gokit`（`server`、`configx`、`database`、`logger`、`httpx`、`pagination`、`background`、`health`、`testutil`、`devcmd`、`archtest`）；`gokit/server` 只认 `[]server.Mount{Prefix, Register}` 与扁平配置 `server.Options{UI, SkipLogPaths, PathRedactor}`（其中 `PathRedactor` 签名为 `func(string) string`，不依赖业务包或 `web`，也不硬编码 `/api`）；`apierr` 不依赖路由库；`background` 不碰 HTTP，给用户的错误由调用它的 service 转换。把 `gokit` 当作自维护的一等源码看待：需要通用基础设施或测试辅助时先查 `gokit` 优先复用，排错、重构或发现跨项目更优实现时直接落回 `gokit` 解决，不在业务仓打补丁、另起炉灶或在 `internal/infra` 自建副本。
- service 返回自己定义的视图类型，不把 sqlc 生成的行类型直接交给 handler 输出：`sqlc.yaml` 不生成 JSON tag 也不开启 `emit_empty_slices`，JSON 形状不随查询列变化，空切片在视图层显式构造 `[]`。字段与行一一对应时直接用结构体类型转换（`SyncRun(row)`），dao 的字段变了会编译失败。
- `handler/handler.go` 是领域 handler 包的入口（包文档、`Handler`、构造），`service/service.go` 只放骨架（包文档并列出各文件管什么、`Service`、构造、包内共用的错误与取/锁）；路由统一在 `internal/app/routes.go` 集中注册。其余文件都是并列的功能，文件名就是领域里的概念（不分种类的操作也起一个与其他种类并列的名字，如 `season_binding.go`、`binding.go`），不拆到十几行一个文件；handler 与 service 里同一功能的文件同名，请求结构挨着用它的接口，测试为 `<功能>_test.go`。handler 只用 service 导出的 API，需要 service 里的常量时导出它（如季绑定的种类 `KindCollection`）。只被一个测试文件用的辅助函数放在那个测试文件里，多个测试文件共用的放 `helpers_test.go`。
- `app.New` 和各构造函数只构造对象，不做 IO、不连外部系统。`app.Run` 的关闭顺序固定为：先排空 HTTP 在途请求，再取消后台循环并等待退出，最后由调用方关闭连接池。
- 不手改 `dao/*.go` 与 `db/schema.sql`；改表结构通过新增 goose 迁移完成，再执行 `go run ./cmd/dev generate` 同步 sqlc 代码与 `db/schema.sql`。已推到 main 的 SQL 迁移文件不再修改；历史 Go 数据迁移在后续迁移已删除其目标列/表并移除旧计算包时，可保留同版本号占位为空操作以维持迁移序列连续。

## 数据库与并发

- 隔离级别保持默认的 `READ COMMITTED`，不在应用里加内存锁；跨实例互斥使用 `database.TryLease`，租约键集中登记在 `internal/locks/locks.go`，持租约后的关键数据库写入须经 `lease.InTx` / `lease.AssertInTx` 校验 fencing token 并收紧短事务超时，防止失锁后旧数据覆写。隔离级别例外只有导出：一次导出的全部读取在一个只读的 `REPEATABLE READ` 事务里，压缩包是同一时刻的快照（见 `docs/architecture/export.md`）；只读、不加锁，不与写入事务冲突。
- 外部网络请求（取目录源、拉取弹幕）放在事务之外，拿到结果再开写入事务；事务统一用 `pgx.BeginFunc(ctx, s.pool, ...)`，回调里只用 `s.q.WithTx(tx)` 得到的 `q`（以及把 `tx` 传给别的领域）。
- 写入事务开头按全局偏序获取 `gokit/database` 提供的语义化事务级咨询锁（`pg_advisory_xact_lock` / `pg_advisory_xact_lock_shared`，命名空间集中登记在 `internal/locks/locks.go`，随事务提交/回滚自动释放，兼容 PgBouncer transaction pooling），再执行普通存在性或状态查询（查不到返回对应 404，不靠捕获外键错误）；业务 DAO 不写 `FOR UPDATE` / `FOR KEY SHARE` 行锁语句。
- 全业务目录与绑定写事务的唯一加锁偏序为：`Structure (Shared / Exclusive)` → `SeasonBinding(id)` → `Binding(id)`：
  - 日常写入与目录同步写入经 `database.AdvisoryLock` 持 `LockStructure` 共享锁（彼此完全并发），涉及目录级联删除、删季绑定、保存季绑定表单、补建替换槽位等可能级联删绑定或回收 `file_sets` 的写事务持 `LockStructure` 排他锁；
  - 同季绑定写事务追加 `LockSeasonBinding`（`NewLockKey(LockSeasonBinding, id)`）排他锁，同绑定写事务追加 `LockBinding`（`NewLockKey(LockBinding, id)`）排他锁；不跨领域维护多表行锁排序协议；
  - `settings` 领域对 `catalog_source_settings` 与 `catalog_source_jellyfin_settings` 的启停、保存与首次初始化事务独立使用 `LockCatalogSource` 排他锁串行化，不与目录业务锁交叉持有。
- 拉取前的查重只为省一次请求，并发唯一性以数据库唯一约束为准（`database.IsUniqueViolation`）；查无记录比较 `pgx.ErrNoRows`。
- 写回时只更新自己负责的列（例如拉取不覆盖 offset）。
- 批量写/删使用数组参数（`ANY(@ids::bigint[])` 或 `unnest`）在单条 SQL 内完成，需要去重时用 `ON CONFLICT DO NOTHING`、`:execrows` 返回实际插入条数；`danmaku_count` 这类大表计数在同一个事务里按插入条数维护，读取时不 COUNT。
- 业务时间戳（含 `updated_at`、追更、定时拉取等）一律由应用侧 `time.Now()` 作为参数传入 SQL，便于 `testing/synctest` 控制时间；分布式租约（`leases`）例外，按数据库 `now()` 判断过期以统一多实例时钟。
- 从数据库读出的 `timestamptz` 统一经 `database.ScanTimesInUTC` 按 UTC 解码输出，前端按本地时区展示。
- 列名是 SQL 保留字时加双引号（如 `"position"`）。

## 错误与日志

- 管理 API 统一返回 `{code, message, data}`，同时保留 REST 语义的 HTTP 状态码。例外只有探针（`/api/livez`、`/api/readyz` 纯文本）、图片接口、导出和弹弹 API（见 `docs/architecture/catalog.md`、`export.md`、`dandan-api.md`）。
- handler/service 出错直接 `return apierr.ErrXxx`，按需 `.WithMessage()` 改写提示、`.Wrap(err)` 附带底层原因；非业务错误用 `fmt.Errorf("...: %w", err)` 包装，由 `errorHandler` 统一当作 500 处理。
- 业务码只在前端需要分支处理时才定义，按模块分段（每个模块 1000 个号段），在业务错误码包（如 `internal/errcode`）用 `apierr.New` 定义并与前端 `src/api/errcode.ts` 同步新增，其余统一用 `apierr.CodeFail`。
- 外部系统的错误由领域包自己定义类型（`*source.Error`、`*catalog.Error`），Message 给用户看，Err 只进日志。后台任务存给管理界面看的原因遇到其他错误时一律为 `internalErrorMessage`，完整的错误进日志。
- 错误与 `panic` 语言约定：面向用户的错误提示统一用中文（`apierr`、`*source.Error.Message`、`*catalog.Error.Message`、`*danmakufile.Error.Message`、弹弹 API 与前端界面提示）；面向开发/运维的内部错误（`fmt.Errorf`、`errors.New`、适配器内部 `Err` 字段、CLI 与测试辅助工具）与 `panic` 统一用英文。
- 请求上下文经 `logger.WithAttrs` 自动注入 `request_id`（由 `NewContextHandler` 随带 `ctx` 日志输出）；`gokit/server` 记录后端请求日志（跳过静态资源与 `Options.SkipLogPaths`，敏感路径经 `Options.PathRedactor` 脱敏）。自行输出 5xx 响应而不经过 `errorHandler` 的 handler 必须显式注入 `*slog.Logger` 并调用 `response.LogServerError(log, r, err)` 记日志；4xx 不记错误日志。

## handler、API 范式与配置

- **集中路由注册**：全部业务路由在 `internal/app/routes.go` 的 `Handlers.Mounts(maxBodyBytes)`（规模增大时可按界面面拆为 `routes_*.go`）集中声明为 `[]server.Mount{Prefix, Register}`（例如 `/api` 与 `/dandanplay`）并交给 `gokit/server.New(cfg, logger, mounts []server.Mount, opts server.Options)`（其中 `opts.UI` 传入前端 `fs.FS`），领域 `handler/` 只提供处理函数与中间件、不各自注册路由。业务 handler 签名为 `func(w http.ResponseWriter, r *http.Request) error`（在 `RegisterFunc(r chi.Router, s *server.Server)` 中经 `s.Handle` 适配）。使用原生 `chi.Route` + `chi.Group` 时，外层 `Route` 只划分路径前缀（每个前缀只挂载一次、严禁直接挂鉴权中间件），鉴权、请求体限额（`s.BodyLimit`）等中间件统一挂在内层 `r.Group` 上并平铺注册叶路由，确保未命中子路径返回 404 而非 401/403。
- **显式解析与请求绑定**：路径参数与查询参数采用显式解析（`request.PathID`、`request.PathParam`、`request.QueryInt`），不依赖反射 tag；JSON 请求体结构体使用 `json` tag 并实现 `Validate() error`（可在其中 trim、填默认值、规整到未导出字段），经 `request.BindJSON[xxxRequest](r)` 解码并校验（拒绝多余尾部内容、超限返回 413）；multipart 弹幕文件上传经 `request.ReadFiles`/`request.ReadOptionalFiles` 流式限额（合计超限返回 413，对应 4 个上传路由在 `app/routes.go` 中置于 `s.BodyLimit` 路由组之外）；校验失败返回 `request.InvalidParam("提示语")`。只看请求本身即可判断的格式校验放 `Validate()` 或显式解析阶段；依赖数据库状态的业务规则放 `service`（因为 `service` 会被其他领域直接调用）。
- **部分更新（`PATCH`）**：请求字段用指针（`*string` 等）区分"未传"与"空值"，`Validate()` 校验至少提供一个字段；SQL 用 `COALESCE(sqlc.narg('field'), field)` 保持未传字段不变。
- **配置与系统设置分层**：`internal/config.Load` 通过 `gokit/configx.Load` 仅加载并 fail-fast 校验启动配置（`server`、`log`、`database`），拒绝未知 YAML 键（正常启动时由 `cmd/server` 传入 `settings.LegacyKeys()` 放行遗留业务键）；所有启动配置项必须在 `Defaults()` 提供默认值并在各段 `Normalize`/`Validate` 做加载期校验（禁止在下游静默回退非法配置），并同步更新 `configs/config.example.yaml`（`config_test` 经 `configtest.AssertExampleSync` 强制校验与代码启动配置默认值同步）和 README 的启动配置项表（需要时还有 `compose.yaml`）。遗留业务配置段的值类型、校验与 `LoadLegacy` 兼容解码/非空残留探测归属 `internal/settings` 根包，供正常启动时的 `settings.Bootstrap` 按行存在判定自动迁库并读取初始快照（缺行时按组严格校验，已有行时跳过并记 `WARN`）。支持 `-migrate-only`（走 `config.LoadDatabase`，不执行 `Bootstrap`）与 `database.auto_migrate`。danfuse 中 `server.read_timeout` 与 `server.write_timeout` 默认为 `0`（不限，适配大文件按季上传与耗时较长的拉取/流式导出）。
- **后端前缀声明**：`gokit/server.New` 直接从传入的 `mounts []server.Mount` 推导出不可变的 `backendPrefixes`，因此新增 `/api` 以外的后端前缀（如 `/dandanplay`）只需在 `app/routes.go` 的 `Handlers.Mounts` 中追加一项 `server.Mount{Prefix: "/xxx", Register: ...}`，未命中子路径即自动返回 404（不回退到 SPA `index.html`）并纳入请求日志范围。

## 前端

- 请求都经 `src/api/request.ts` 的 `request<T>()`；每个后端模块对应 `src/api/<module>.ts`，只放请求函数和手写的类型（与后端 camelCase JSON 对齐）。服务端要等较久的请求在 API 模块里用 `slowRequestTimeout` 放宽超时，界面上用 `useElapsed` 显示已用秒数；上传文件用 `uploadRequestTimeout`（不设超时）。交给浏览器直接加载或下载的地址（`<img>` 的 `src/api/poster.ts`、`<a href download>` 的 `src/api/export.ts`）不经过 `request()`，模块里只放给出地址的函数。
- 服务端数据一律用 TanStack Query：查询键与查询 hook 放在 `src/hooks/use-<资源>.ts`；键为列表 `['<资源>']`、详情 `['<资源>', id]`；`useMutation` 成功后 `invalidateQueries` 刷新。跨组件共享的客户端状态用 Zustand（`src/stores/`），局部状态用 `useState`。
- 操作反馈：成功用 toast；失败用 `components/ErrorNote` 显示在出错的位置，保留到下次操作或手动关闭（例外：立即补建或季绑定批量重新拉取被拒绝的 409 用 toast；交给浏览器直接下载的导出失败时由浏览器显示为下载失败，页面上不提示，见 `docs/architecture/export.md`）。
- 删除这类不可恢复的操作先用 `components/ConfirmButton` 确认，确认框写明后果；确认后确认框随即关闭，进行中的状态和失败提示显示在页面上，不留在确认框里。
- UI 组件用 shadcn/ui（Base UI），经 `pnpm dlx shadcn@latest add` 添加到 `src/components/ui/`。

## 测试

- **测试价值准入门槛**：核心判据为**业务回归时必须失败，行为不变的重构下必须继续通过**。
  - 禁止合入低价值测试：静态常量、错误码或标签映射的逐项复述；测框架或组件库默认行为（`chi` 路由匹配、`encoding/json` 普通往返、TanStack Query / shadcn 默认交互）；假实现或 mock 返回什么就断言什么的同义反复，以及只断言透传调用、不验证业务结果的测试；单元测试里断言 SQL 文本（SQL 语义、写入列集合、锁序与唯一约束用真实 PostgreSQL 验证）；脆弱的内部实现断言（如精确 `toHaveBeenCalledTimes(n)`），改为断言外部可观测行为（数据库终态、HTTP 响应、页面 DOM 与发出请求）；在组件测试里重复逐行穷举纯函数单测已覆盖的分支。
  - 结构相同、仅入参和预期不同的分支折叠为 Go 表驱动（`t.Run`）或 Vitest `it.each`；保留守护历史 Bug、并发竞态或外部协议契约（如弹弹play API）的回归断言。
- 数据库测试使用真实 PostgreSQL：测试包在 `TestMain` 调用 `testenv.DB.Main(m)`（基于 `gokit/database/dbtest` 与 `internal/testpg`），用例通过 `testenv.New(t)` 或 `testenv.DB.Pool(t)` 获取独立库并开启 `t.Parallel()`；完整测试通过 `go run ./cmd/dev test -race ./...` 共享临时容器运行。
- **职责边界**：领域业务规则（分页/列表边界、部分更新、唯一冲突、事务原子性与回滚）在领域的 `service` 包（`package service_test`）用真实数据库加假适配器覆盖，组装在 `internal/testenv`；业务 HTTP 契约测试放在 `internal/apitest`（聚焦路由、绑定与校验、状态码、响应形状与错误映射）；HTTP 管道、配置、日志等通用基础设施测试留在 `github.com/kzw200015/gokit`，业务仓不重复测基础设施实现；包依赖边界由 `internal/arch_test.go`（`gokit/archtest`）守护。
- 比较结构体、切片和 map 用 `cmp.Diff`（动态字段用 `cmpopts.IgnoreFields`），JSON 语义比较用 `testutil.AssertJSON`，不引入 `testify`。
- 涉及后台循环、定时器的测试放进 `testing/synctest` 气泡，用假时间推进，不靠真实 `sleep`；外部系统适配器的测试只回放 `testdata/` 里的样本，不联网。写法见 `docs/architecture/testing.md`。

## 文档

- 改动用户能看到的行为、配置项或部署方式时同步更新 `README.md`（只写中文）；开发相关的内容放 `CONTRIBUTING.md`。
- README 和其他文档里不写 B 站的接口地址和参数，只说"贴 B 站链接"。
- 改了 `docs/architecture/` 里描述的行为时同步更新对应的文档；业务语义以 `GLOSSARY.md` 和 ADR 为准。
