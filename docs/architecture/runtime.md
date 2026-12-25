# 启动、后台任务与前端托管

## 启动流程

- `cmd/server/main.go` 区分两种启动模式：
  - **正常启动**：默认日志初始化 → `config.Load`（`UnmarshalExact` 拒绝未知键，对**启动配置** `server`、`log`、`database` 做加载期 fail-fast 校验，同时兼容解析旧 7 组业务配置并探测非空外部残留）→ 构造日志与内存环形缓冲 → 连接数据库（`database.Connect`）→ 按 `database.auto_migrate` 自动迁移（带 `database.migrate_timeout`）→ `settings.Service.Bootstrap(ctx, cfg)` → `app.New` 组装 → `App.Run` 运行，启动全程不连目录源和远端弹幕源。
  - **`-migrate-only`**：走 `config.LoadDatabase` 仅加载并校验 `database` 配置 → 连库 → 执行数据库迁移后直接退出，不走 `config.Load` 也不执行 `Bootstrap`，避免独立迁移容器提前写满默认系统设置行而破坏随后带旧环境变量启动的主容器的自动迁移。
- `App.Run` 使用中心后台任务管理器（`internal/infra/background.Manager`），启动时依次注册后台定时同步（`catalog.SyncService.Start`）、季绑定追更（`seasonbinding.Service.Start`）与定时拉取（`binding.ScheduledFetchService.Start`，见 [`scheduled-fetch.md`](scheduled-fetch.md)），并运行 HTTP 服务；收到退出信号或 HTTP 服务出错后，先排空 HTTP 在途请求（期间后台管理器仍可受理新的 `Add` 请求），再调用 `Manager.Shutdown` 取消全部子任务并等它们彻底退出。
- `background.Manager` 用互斥锁保护任务注册表，支持按具名 ID `Add`（同名正在运行返回 `ErrTaskExists`）与 `Remove`（取消目标子任务并等待其真正结束，支持调用方 `ctx` 超时）；每个子任务拥有从管理器根 `ctx` 派生的独立生命周期，定时任务写作内部自带循环的普通后台任务（固定间隔可用 `background.Periodic`）。
- **后台调度配置热生效**：定时同步、季绑定追更与定时拉取均将单次执行体投递为独立子任务与常驻调度循环解耦；本机通过管理 API 保存对应系统设置落库后，经 `app` 装配层注入的非阻塞 `wake` 回调（`OnCatalogSourceChanged` / `OnSyncChanged` / `OnFollowUpdated` / `OnScheduledFetchUpdated`，零跨领域反向依赖）立即唤醒调度循环重算节拍，多实例场景通过最长 1 分钟的兜底复核自动收敛，且不打断在途同步、补建与定时拉取。
  - 定时同步的时间从同步记录算（最近一次同步的开始时间加实时读取的 `sync_settings.interval_ms`，开始时间取自应用的时钟），不从进程启动算：重启不会推迟，启动时已经到期就立即同步，手动同步也会把下一次推后；目录源停用或间隔为 0 时安全休眠不报错。多实例同时到点时只有拿到同步租约的那个同步，拿到租约之后还会再确认一次仍然到期（同追更的扫描），不会接连同步两次。
  - 追更按季绑定的上次检查时间与实时读取的 `follow_settings.check_interval_ms` 判断到期，调度循环按实时 `scan_interval_ms` 推进并在检查周期缩短时即时触发扫描。
- `App.Run` 等进行中的同步写完最终状态、补建、按季重拉与定时拉取全部停下才返回，之后 main 才关闭连接池（`defer pool.Close()`）。

## 系统设置与自动迁移（ADR 0018）

- 业务配置与启动配置彻底分层（术语见 `GLOSSARY.md`）：`settings` 升级为完整三层领域（`dao` / `service` / `handler`），拥有全部 12 张强类型系统设置表（复用 `ch_convert_settings`，迁移 `00023` 新增 `dandanplay_settings`、`sync_settings`、`follow_settings`、`scheduled_fetch_settings`、`danmaku_file_settings`、`catalog_source_settings`、`catalog_source_jellyfin_settings`、`source_bilibili_settings`、`source_bahamut_settings`、`source_animeko_settings`、`source_dandanplay_settings`）。
- `settings.Service.Bootstrap` 逐组以目标表是否存在 `id = 1` 行作为判据：缺行时先对所有待迁移组完成遗留配置规整与严格校验（任一组非法则 fail-fast 报错退出，不留下半迁移状态），再并发幂等写入（`ON CONFLICT DO NOTHING`，目录源在 `LockCatalogSource` 排他锁下原子写入主子表）；已有行时跳过导入、完全以数据库为准，探测到外部显式传入的非空残留配置时汇总输出一条不含敏感值的 `WARN` 日志提醒清理；`ch_convert_settings` 原样保留已有策略（空表兜底补 `follow`）。
- 管理 API 保留 `GET /api/settings` 统一读取全站设置，按配置组拆分为 11 个独立 `PUT /api/settings/...` 与 `POST /api/settings/catalog-source/test`，下线旧 `/api/ch-convert`；每次保存返回最新完整 `Settings` 响应供前端直接刷新全站缓存。敏感凭据（`jellyfin.apiKey`、`bilibili.sessdata`、`dandanplay.appId` / `appSecret`）不回传明文，代理隐藏账密返回脱敏地址与 `proxyHasCredentials` 标记；写接口支持凭据与代理三态更新（省略或 `null` 保持原值、`""` 显式清空、非空覆盖）。

## 迁移锁与租约

- 迁移文件通过 `db/embed.go` embed 进二进制，用 goose 自带的表锁（`goose_lock` 表里的租约）保证多实例只有一个执行迁移。
- 应用自己的长时任务锁是 `leases` 表里的租约（ADR 0003，`database.TryLease`，键集中登记在 `internal/infra/database/lease.go`）：持锁期间不占用连接，后台每 10 秒续约、30 秒过期，丢失租约时取消 `Lease.Context()`（持锁做的事都用它），用完调用 `Release`。
- 业务短写入事务内的并发控制使用语义化事务级咨询锁（`internal/infra/database/lock.go`，`pg_advisory_xact_lock` / `pg_advisory_xact_lock_shared`），随事务提交或回滚自动释放，不跨事务占用连接：目录与绑定写事务按 `LockStructure → LockSeasonBinding → LockBinding` 偏序取锁；目录源主子表启停、保存与初始化事务独立使用 `LockCatalogSource` 排他锁串行化。

## 前端托管

- `pnpm build` 直接输出到 `backend/web/static/dist`（不进 git），`backend/web/embed.go` 把它内嵌进二进制；没构建时内嵌的是提交进仓库的占位页 `static/placeholder/`，`go run ./cmd/dev build`、`go run ./cmd/dev run` 照常可用，管理界面只显示"前端未构建"。
- `internal/infra/server/frontend.go` 通过 `frontendHandler` 挂在 `chi` 的 `NotFound` 上：仅处理 `GET`/`HEAD`，文件存在就用 `http.ServeContent` 返回，路由和文件都没命中时回退到 `index.html`，直接刷新前端路由也能打开。
- `internal/infra/server.New` 接收 `[]server.Mount`（由 `app/routes.go` 的 `Handlers.Mounts` 提供 `/api` 与 `/dandanplay`），自动从 `mounts` 推导出不可变的 `backendPrefixes`：这些前缀下没命中的路由直接返回 404，不回退到 `index.html`。
- 缓存头：`/assets/*` 长期缓存加 immutable，不存在的直接 404、不回退；其余 `no-cache`。
- 开发时用 `pnpm dev`，Vite 把 `/api`、`/dandanplay` 代理到后端。
