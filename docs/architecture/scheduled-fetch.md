# 定时拉取

能重新拉取的绑定在建出后的一段时间内自动重新拉取（`binding.ScheduledFetchService`）。术语见 `GLOSSARY.md`：定时拉取以绑定为单位，不论绑定是手动建的还是补建出的，与追更无关；追更只管补建（[`season-binding.md`](season-binding.md)）。

## 规则

- 时间规则持久化于 `scheduled_fetch_settings` 表（`interval` 默认 12 小时、`window` 默认 1440 小时即 60 天，窗口为 0 时关闭），经 `binding.NewScheduledFetchService` 注入的纯同步 `loadRule`（`settings.Service.ScheduledFetch`）无锁读取内存快照；通过 `PUT /api/settings/scheduled-fetch` 在线修改并免重启热生效，设置接口返回当前规则，前端在设置页折叠卡片与目录绑定提示文案里按最新规则展示。
- 窗口内按绑定年龄（`now - bindings.created_at`）实行 4 段前密后疏阶梯间隔：`0–3 天` `1×`、`3–7 天` `2×`、`7–14 天` `4×`、`14 天` 至窗口结束 `8×`。
- **自动收敛**：`binding_remotes.consecutive_empty_fetches` 记录连续无新增次数。定时拉取成功且 `added == 0`（以及定时拉取返回 `NotFound` 标为失效）时递增 1；拉取成功且 `added > 0`（含手动重新拉取有新增）时归零；达到 `3` 次时退出 `ListDueScheduledFetches` 扫描范围，避免老番或失效源在 60 天窗口内空转。
- **限流短退避与失败记录**：`binding_remotes` 持久化 `last_error`（成功时清空）与 `retry_after`。定时拉取遇 `source.RateLimited` 时写入约 20 分钟后的 `retry_after`（不递增 `consecutive_empty_fetches`、不污染 `fetch_attempted_at` 的常规历史），短退避到期后由 `ListDueScheduledFetches` 优先拾取重试；其他上游错误记录 `last_error` 与 `fetch_attempted_at`，按当前阶梯间隔重试。
- `fetch_attempted_at` 由所有拉取写入（除限流短退避外），成功失败都算：创建、补建、拉取成功时与 `last_fetched_at` 一起写（`RecordRemoteFetch`），标为失效时同样（`MarkBindingRemoteDead`），其余上游错误只写它（`RecordRemoteFetchAttempt`）。服务器内部错误、关闭服务打断的拉取不算一次尝试。
- 与定时拉取比较的时间（建出时间、上次尝试拉取的时间、退避截止时间）都取自应用的时钟，不用数据库的 `now()`。

## 运行

- `Start` 由 `App.Run` 向中心后台任务管理器（见 [`runtime.md`](runtime.md)）常驻注册调度循环（任务 ID `binding:scheduled-fetch`，即使初始 `window == 0` 也常驻以便后续在线开启）：订阅 `settings.GroupScheduledFetch` 变更通知调用 `Wake()`；`window == 0` 时彻底休眠不启定时器，等待配置变更唤醒；`window > 0` 时每隔固定 `scheduledFetchScanInterval`（1 分钟）扫描到期绑定，并将单轮实际拉取以固定 ID `binding:scheduled-fetch:run` 投递为独立子任务执行——同实例靠 `background.Manager` 的 `ErrTaskExists` 天然防重入不重叠，配置热重载不打断正在执行的拉取，服务停机时由 `Manager.Shutdown` 统一取消并等待收尾（多实例配置变更统一由 `settings:refresh` 驱动通知收敛）。
- 单轮 `scan` 先按本次快照规则列出到期的绑定，有到期的才拿全局的租约 `scheduled_fetch`（`database.LeaseScheduledFetch`，同追更的扫描、定时同步：先判断到期再拿租约），其他实例正在拉取时拿不到，跳过这次扫描；没有到期的绑定时不写租约表。
- 一轮里一个接一个地复用 `binding.Service.refetch`（只增不删），对平台的请求不并发；每个绑定拉取之前用同一条查询按 ID 再确认一次仍然到期（列出之后可能刚被手动重新拉取过、或已被删除），时间规则只写在 SQL 里。限流按适配器隔离：某个适配器触发 `RateLimited` 后只跳过该适配器本轮剩余的绑定，另一平台的到期绑定照常拉完，下一次扫描再继续被跳过适配器的剩余绑定。
- 手动重新拉取不经过租约：两边同时拉同一个绑定时各拉一次，写入由 `lockBinding` 排队，只增不删所以结果仍然正确。
- 有到期的绑定时，一轮结束记一条 `scheduled fetch finished`（到期几个、成功、失败、标为失效、新增弹幕条数、是否因限流结束），限流或出错时为 warn 级别；每个绑定的拉取另有 `danmaku fetched`。管理界面不显示进行中的状态。

## 测试

- 定时拉取的测试在 synctest 气泡里（`newFetchEnv`：两集，`ScheduledFetchService.Start` 注册到后台管理器运行），用 SQL 写入绑定的建出与尝试拉取的时间，`time.Sleep` 推进扫描（`binding.ScheduledFetchScanInterval`，由 `export_test.go` 导出）和 12 小时、14 天的边界（时间规则用 `testScheduledFetch`，与配置的默认值一致）。适配器与季绑定的测试共用 `testenv.FakeCollector`，按名字记下拉取的顺序。
