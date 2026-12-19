# 启动、后台任务与前端托管

## 启动流程

- `cmd/server/main.go` 依次做默认日志初始化 → 配置加载（`UnmarshalExact`）→ 日志 → 连接数据库（`database.Connect`）→ 按需自动迁移（`-migrate-only` 或 `database.auto_migrate`，带 `database.migrate_timeout`），再用 `app.New` 组装、`App.Run` 运行，不连目录源和 B 站。
- `App.Run` 在独立的后台 context 下启动后台同步（`catalog.SyncService.Run`）、季绑定的补建（`seasonbinding.Service.Run`）与定时拉取（`binding.ScheduledFetchService.Run`，见 [`scheduled-fetch.md`](scheduled-fetch.md)），并运行 HTTP 服务；收到退出信号或 HTTP 服务出错后，先排空 HTTP 在途请求（期间后台循环保持可用），再取消后台 context 并等待后台任务全部退出。
- 同步与补建的 Run 共用 `internal/infra/background` 的 `Loop`：定时与手动触发都在循环里处理，后台任务用循环的 ctx，循环返回前等它们结束。
- 定时同步的时间从同步记录算（最近一次同步的开始时间加 `sync.interval`，开始时间取自应用的时钟），不从进程启动算：重启不会推迟，启动时已经到期就立即同步，手动同步也会把下一次推后。多实例同时到点时只有拿到同步租约的那个同步，拿到租约之后还会再确认一次仍然到期（同追更的扫描），不会接连同步两次。追更同样按季绑定的上次检查时间判断是否到期，扫描本身按 `follow.scan_interval` 从启动开始计时。
- Run 等进行中的同步写完最终状态、补建与定时拉取停下才返回，之后 main 才关闭连接池（`defer pool.Close()`）。

## 迁移锁与租约

- 迁移文件通过 `db/embed.go` embed 进二进制，用 goose 自带的表锁（`goose_lock` 表里的租约）保证多实例只有一个执行迁移。
- 应用自己的长时任务锁是 `leases` 表里的租约（ADR 0003，`database.TryLease`，键集中登记在 `internal/infra/database/lease.go`）：持锁期间不占用连接，后台每 10 秒续约、30 秒过期，丢失租约时取消 `Lease.Context()`（持锁做的事都用它），用完调用 `Release`。
- 业务短写入事务内的并发控制使用语义化事务级咨询锁（`internal/infra/database/lock.go`，`pg_advisory_xact_lock` / `pg_advisory_xact_lock_shared`），随事务提交或回滚自动释放，不跨事务占用连接。

## 前端托管

- `pnpm build` 直接输出到 `backend/web/static/dist`（不进 git），`backend/web/embed.go` 把它内嵌进二进制；没构建时内嵌的是提交进仓库的占位页 `static/placeholder/`，`go run ./cmd/dev build`、`go run ./cmd/dev run` 照常可用，管理界面只显示"前端未构建"。
- `internal/infra/server/frontend.go` 通过 `frontendHandler` 挂在 `chi` 的 `NotFound` 上：仅处理 `GET`/`HEAD`，文件存在就用 `http.ServeContent` 返回，路由和文件都没命中时回退到 `index.html`，直接刷新前端路由也能打开。
- `internal/infra/server.New` 接收 `[]server.Mount`（由 `app/routes.go` 的 `Handlers.Mounts` 提供 `/api` 与 `/dandanplay`），自动从 `mounts` 推导出不可变的 `backendPrefixes`：这些前缀下没命中的路由直接返回 404，不回退到 `index.html`。
- 缓存头：`/assets/*` 长期缓存加 immutable，不存在的直接 404、不回退；其余 `no-cache`。
- 开发时用 `pnpm dev`，Vite 把 `/api`、`/dandanplay` 代理到后端。
