# 测试的写法

各功能自己的测试环境写在对应的架构文档里（季绑定见 [`season-binding.md`](season-binding.md)，弹弹 API 见 [`dandan-api.md`](dandan-api.md)，导出见 [`export.md`](export.md)，外部系统的样本见 [`sources.md`](sources.md)、[`catalog.md`](catalog.md)）。

## 后端

### 数据库

- 数据库测试用真实的 PostgreSQL，基座是 `gokit/database/dbtest`（由 `internal/testpg.Config` 配置并在 `internal/testenv.DB` 实例化）：测试包的 `TestMain` 里调用 `testenv.DB.Main(m)`；推荐用 `go run ./cmd/dev test -race ./...` 起一个共享的 `postgres:18` 容器（经 `DANFUSE_TEST_PG_DSN` 传给测试进程并预先迁好模板库），单独跑 `go test` 时则由 `dbtest` 首次用到数据库才懒启动容器。测试里 `pool := testenv.DB.Pool(t)` 拿到从模板复制出的独立库，测试之间互不干扰，可以 `t.Parallel()`。
- `-short` 时 `testenv.DB.Pool` 跳过当前测试。要在别处创建连接池时（例如 synctest 的气泡里），先在外面用 `testenv.DB.Config(t)` 建好库、登记删库，拿到连接配置，再用 `dbtest.Open(t, cfg)` 新建连接池。
- `internal/testenv` 是各领域的测试共用的环境：`testenv.New(t, adapters...)`（自动取 `testenv.DB.Pool(t)`）与 `testenv.NewWithPool(t, pool, adapters...)`（用于 synctest 气泡等自定义连接池）按 `app.New` 的依赖关系组装各领域的 service（构造时以默认配置执行一次幂等的 `settingssvc.Bootstrap` 并用返回的初始快照零 IO 构造 `settings.Service`；常驻后台任务默认未注册，测试结束时自动 `Shutdown` 后台管理器；目录源默认由 `testutil.Static[catalog.Source](&FakeCatalog{})` 提供，剧详情的链接是 `https://catalog.test/<目录源 ID>`），另有准备数据的辅助函数（`SeedEpisodes`、`InTx`、`InsertCollectionSeasonBinding`、`InsertFolderSeasonBinding` 等，弹幕文件的 `XMLFile`、两份快照 `Snapshot1`/`Snapshot2` 和 `FileNames`）、假目录源 `FakeCatalog`（连同 `StartSync`、`SyncOnce`）和多种能力组合的假源适配器（`source.go`：`FakeCollector` 实现 `Collector`，`FakeLinkAdapter` 仅实现 `EpisodeLinker` 并支持配置多平台、空时长、空 `URL` 与非整数 `SourceID`，`FakeSearcher` 实现 `Collector` + `SharedLinkMatcher` + `Searcher` + `Authenticator`）。
- 远端弹幕源适配器的通知驱动热重载由 `internal/app/source_manager_test.go` 通过 `app.SourceAdapterFactory` 注入带构造计数的假适配器工厂确定性验证（启动用初始快照构造，配置未变复用原实例与 `AuthTracker`，单源变更通知同步重建该源并调用旧实例 `CloseIdleConnections()`，在途请求持旧引用平稳完成，数据库刷新失败保留原实例继续服务）。
- 与业务无关的断言与通用测试辅助在 `gokit/testutil`（基于 `go-cmp` 的 `AssertJSON`、`AssertAppError`、`LockedBuffer`、`Logger`/`SlogTo`、`StartBackground`、`Static`）与 `gokit/database/dbtest`（`QueryInt`、并发锁辅助），结构体、切片和 map 比较直接使用 `cmp.Diff`（不引入 `testify`）。

### HTTP

- 业务 HTTP 契约测试放在 `internal/apitest/`，通过 `helpers_test.go` 的 `newServer(app.Handlers{...}, log)` / `newServerWithOptions` 经 `gokit/server.New` 装配完整的 HTTP 管道（`h.Mounts(cfg.MaxBodyBytes)` 与 `server.Options{SkipLogPaths: app.SkipLogPaths(), ...}`），再经 `httptest.NewRequestWithContext` + `srv.ServeHTTP` 发请求；`Handlers` 中未提供的字段为 nil 时自动跳过对应路由，每个测试只需组装自己要请求的 handler。HTTP 管道自身与前端托管测试留在 `github.com/kzw200015/gokit/server`，不依赖业务包。
- `internal/apitest/helpers_test.go` 提供共用辅助函数：`serve`、`call` 发请求并解出统一响应，`assertAPIErrors` 逐条检查失败请求的状态码和提示，`popTime` 取走取决于当前时间的字段，`newJSONLogger` 与 `decodeLogEntry` 检查 5xx 日志；handler 连的 service 用 `testenv.New(t, ...)` 组装，按语义比较 JSON 用 `testutil.AssertJSON`。
- HTTP 测试只管路由、参数绑定与校验、状态码、响应结构和错误映射；业务规则（级联删除、计数、状态变化、进度）由 service 的测试覆盖，不在这里重复。

### service

- service 的测试写在领域包里，是外部测试包（`package service_test`），只经导出的 API 测试；少数要碰内部的（扫描间隔、定时同步的入口）由同一个包里的 `export_test.go` 导出。
- 只用真实数据库加假适配器（实现领域包的接口，如 `catalog.Source`、`source.Adapter`），不替换数据库访问。
- 并发用例让假适配器停在 channel 上（例如 `binding/service/helpers_test.go` 的 `fakeAdapter` 在 `started` 上报到、等 `release` 放行），期间直接执行 SQL（删除集等），再放行。
- `testenv.AssertInvariants` 检查约束表达不了的不变量，约束能守住的不在这里重复：
  1. `bindings.danmaku_count` 等于该绑定实际的 `danmaku` 条数；
  2. `bindings.max_time_ms` 等于 `GREATEST(0, max(danmaku.time_ms))`；
  3. 1:1 `bindings` ↔ `binding_remotes`（`kind = 'remote'`）或 `binding_file_sources`（`kind = 'file'`），且不存在跨 `kind` 子表行；
  4. 1:1 `season_bindings` ↔ `season_binding_collections`（`kind = 'collection'`）；`kind = 'folder'` 没有 `season_binding_collections` 行、没有 `season_binding_collection_items` 行，且至少有一个 `season_binding_folder_entries` 行；
  5. 带 `season_binding_id` 的槽位绑定：所属集属于对应季绑定的季，`(b.kind = 'remote') = (sb.kind = 'collection')`，且文件槽位在 `binding_file_sources` 中引用的 `file_set_id` 必须属于同一个 `season_binding_id` 的某个文件夹条目；
  6. 每个 `file_set` 至少包含 1 行 `file_set_files`；
  7. 不存在孤立的 `file_sets`（每条均被 `binding_file_sources` 或 `season_binding_folder_entries` 引用）；
  8. 独立文件绑定（`season_binding_id IS NULL`）的 `file_set` 不与文件夹条目或其他独立绑定共享；
  9. 目录源设置主子表形态 1:1（`catalog_source_settings.kind = 'jellyfin'` 必有且仅有 1 行 `catalog_source_jellyfin_settings`，`kind = ''` 必无子表行）。

  绑定测试由 `newBindingService` 在每个用例结束时检查，气泡里的测试由 `testenv.SyncTest` 检查。

### 后台 goroutine 与定时器（synctest）

- 涉及后台 goroutine、定时器的测试（`settings.Service.Start`、`catalog.SyncService.Start`、季绑定、定时拉取）放在 `testing/synctest` 的气泡里，用 `synctest.Wait` 等后台停下、用假时间推进定时器，不靠 sleep；验证多实例配置收敛时将 `settings.Service` 一并传给 `testutil.StartBackground`，直接 SQL 改库后推进 `1m` 验证 `settings:refresh` 驱动通知收敛。
- 连接池要在气泡里用 `dbtest.Open` 新建、在气泡里关闭（pgx 连接内部的 channel 不能跨气泡使用），写法见 `testenv.SyncTest`；常驻后台任务用 `testutil.StartBackground` 注册并在测试结束时关闭后台管理器。
- 气泡里的定时器和 `context.WithTimeout` 都用假时间，阻塞在数据库 I/O 上时假时间不前进、超时不会触发：数据库卡住时测试会一直挂到 `go test -timeout`。

### 外部系统的样本

- 外部系统适配器的测试用 `httptest` 回放 `testdata/` 里的真实样本，不联网；加 `-update` 时重新录制，`-update` 只作用于负责录制的那个用例，其他用例始终只回放。

## 前端

- 测试文件放在各目录的 `__tests__/` 下，命名 `*.spec.ts(x)`；jsdom 环境，未开启 globals，需从 `vitest` 显式 import。测试文件被 `tsconfig.app.json` 排除，由 `tsconfig.vitest.json` 单独做类型检查。
- 组件测试用 `vi.mock('@/api/<资源>')` 自动 mock 请求函数，并为每个用例新建 `QueryClient`（`src/__tests__/utils.tsx` 的 `newQueryClient()`）；`request` 的测试通过替换 `http.defaults.adapter` 模拟响应。
- `vitest.setup.ts` 在每个用例结束后卸载组件、关掉还在显示的 toast、执行 `localStorage.clear()` 并调用 `initLayout()` 重置布局偏好状态、换回真实时间、`vi.resetAllMocks()`，测试文件不用再写这些 `afterEach`；mock 的返回值在 `beforeEach` 或用例里设置。
- 涉及路由的测试用 `src/__tests__/utils.tsx` 的 `renderRoutes(path)`（`createMemoryRouter(routes)` 加新的 `QueryClient`）。根布局会取最近一次同步和设置，所以要 mock `@/api/sync`、`@/api/settings`，再调用同一文件的 `mockRootLayout()`。
- 同一文件里还有共用的 fixture 与 mock（`settings`（含 `chConvert`、`sync`、`catalogSource`、`follow`、`scheduledFetch`、`sources` 与 `danmakuFile`）、`binding`（`RemoteBinding`）、`fileBinding`、`seasonBinding`、`folderSeasonBinding`、`defaultPatterns`、`lighthouse`、`mockCatalog`、`syncRun`、`mockSyncRuns`、`seedSeries`、`card`，以及目录选择选出的文件 `picked`），新用例先找这里。
- 涉及轮询的用例用 `vi.useFakeTimers({ shouldAdvanceTime: true })`，`vi.advanceTimersByTimeAsync` 推进轮询；点按钮前先等依赖的查询取到（按钮渲染出来时查询可能还没发出）。
- jsdom 缺少的 `matchMedia`、`scrollIntoView` 在 `vitest.setup.ts` 里补上，其中 `matchMedia` 默认按宽屏桌面（1440px）求值宽度媒体查询，避免未显式模拟视口的用例退化为窄屏；需要覆盖断点分支或动态切换视口时，使用 `src/__tests__/utils.tsx` 的 `mockViewport`（支持 `mobile`/`tablet`/`laptop`/`desktop` 语义档位或像素宽度，与 `vitest.setup.ts` 共用 `src/__tests__/media-query.ts` 的宽度查询求值，用例结束时自动还原）。`vitest.setup.ts` 还将 `findBy`/`waitFor` 的超时放宽到 3 秒（每个文件的第一个用例要现加载懒加载的页面）。
- 纯函数（`lib/`、`views/catalog/catalog.ts` 等）的分支用表格用例在单元测试里覆盖，组件测试只验证用户能看到的流程，不再逐个分支重复。
