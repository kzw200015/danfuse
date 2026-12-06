# 测试的写法

各功能自己的测试环境写在对应的架构文档里（季绑定见 [`season-binding.md`](season-binding.md)，弹弹 API 见 [`dandan-api.md`](dandan-api.md)，导出见 [`export.md`](export.md)，外部系统的样本见 [`sources.md`](sources.md)、[`catalog.md`](catalog.md)）。

## 后端

### 数据库

- 数据库测试用真实的 PostgreSQL，基座是 `internal/infra/database/dbtest`：测试包的 `TestMain` 里调用 `dbtest.Main(m)`；推荐用 `go run ./cmd/dev test -race ./...` 起一个共享的 `postgres:18` 容器（经 `DANFUSE_TEST_PG_DSN` 传给测试进程并预先迁好模板库），单独跑 `go test` 时则由 `dbtest` 首次用到数据库才懒启动容器。测试里 `pool := dbtest.Pool(t)` 拿到从模板复制出的独立库，测试之间互不干扰，可以 `t.Parallel()`。
- `-short` 时 `dbtest.Pool` 跳过当前测试。要在别处创建连接池时（例如 synctest 的气泡里），先在外面用 `dbtest.Config(t)` 建好库、登记删库，拿到连接配置，再用 `dbtest.Open(t, cfg)` 新建连接池。
- `internal/testenv` 是各领域的测试共用的环境：`testenv.New(t, adapters...)`（自动取 `dbtest.Pool(t)`）与 `testenv.NewWithPool(t, pool, adapters...)`（用于 synctest 气泡等自定义连接池）按 `app.New` 的依赖关系组装各领域的 service（后台循环不运行；目录源是一个空的 `FakeCatalog`，剧详情的链接是 `https://catalog.test/<目录源 ID>`），另有准备数据的辅助函数（`SeedEpisodes`、`QueryInt` 等，弹幕文件的 `XMLFile`、两份快照 `Snapshot1`/`Snapshot2` 和 `FileNames`）、假目录源 `FakeCatalog`（连同 `StartSync`、`SyncOnce`）和有合集的假源适配器 `FakeCollector`。
- 与业务无关的断言在 `internal/infra/testutil`（基于 `go-cmp` 的 `AssertJSON`、`AssertAppError`），结构体、切片和 map 比较直接使用 `cmp.Diff`（不引入 `testify`）。

### HTTP

- 业务 HTTP 契约测试放在 `internal/apitest/`，通过 `helpers_test.go` 的 `newServer(app.Handlers{...}, log)` 经 `internal/infra/server.New` 装配完整的 HTTP 管道（`h.Mounts(cfg.MaxBodyBytes)` 与 `h.ServerOptions()`），再经 `httptest.NewRequestWithContext` + `srv.ServeHTTP` 发请求；`Handlers` 中未提供的字段为 nil 时自动跳过对应路由，每个测试只需组装自己要请求的 handler。HTTP 管道自身与前端托管测试留在 `internal/infra/server/*_test.go`（替换前端文件直接传 `fstest.MapFS{...}`），不依赖业务包。
- `internal/apitest/helpers_test.go` 提供共用辅助函数：`serve`、`call` 发请求并解出统一响应，`assertAPIErrors` 逐条检查失败请求的状态码和提示，`popTime` 取走取决于当前时间的字段，`newJSONLogger` 与 `decodeLogEntry` 检查 5xx 日志；handler 连的 service 用 `testenv.New(t, ...)` 组装，按语义比较 JSON 用 `testutil.AssertJSON`。
- HTTP 测试只管路由、参数绑定与校验、状态码、响应结构和错误映射；业务规则（级联删除、计数、状态变化、进度）由 service 的测试覆盖，不在这里重复。

### service

- service 的测试写在领域包里，是外部测试包（`package service_test`），只经导出的 API 测试；少数要碰内部的（扫描间隔、定时同步的入口）由同一个包里的 `export_test.go` 导出。
- 只用真实数据库加假适配器（实现领域包的接口，如 `catalog.Source`、`source.Adapter`），不替换数据库访问。
- 并发用例让假适配器停在 channel 上（例如 `binding/service/helpers_test.go` 的 `fakeAdapter` 在 `started` 上报到、等 `release` 放行），期间直接执行 SQL（删除集等），再放行。
- `testenv.AssertInvariants` 检查约束表达不了的不变量，约束能守住的不在这里重复：
  - 每个绑定的 `danmaku_count` 等于它实际的弹幕条数，`max_time_ms` 等于它最晚一条弹幕的时间，`file_count` 等于它的 `binding_files` 份数；
  - images 表里没有孤儿图片；
  - 带 `season_binding_id` 的绑定所在的集属于那个季绑定的季；链接绑定只由合集的季绑定、文件绑定只由文件夹的季绑定建出；
  - 季绑定建出的文件绑定没有 `binding_files` 行；
  - 合集的季绑定没有条目，文件夹的季绑定没有条目表；
  - 每个文件夹的季绑定至少有一个条目，每个条目至少有一份文件。

  绑定测试由 `newBindingService` 在每个用例结束时检查，气泡里的测试由 `testenv.SyncTest` 检查。

### 迁移

- 迁移的测试（如 `infra/database/migration_00008_test.go`）用 `dbtest.NewMigrator(t)` 建一个空库（不从模板复制，测试结束时删掉，`-short` 时跳过），由测试自己按版本迁移：`m.UpTo(t, 7)` 迁到旧版本、用 `m.Pool` 造出老数据，`m.UpTo(t, 8)` 执行要测的迁移、核对数据，`m.DownTo(t, 7)` 回退、再核对。底下是 goose provider 的 `UpTo`/`DownTo`。
- 核对时把查询结果 `json_agg` 成数组、按语义比较 JSON（`migration_00008_test.go` 的 `assertRows`）。

### 后台 goroutine 与定时器（synctest）

- 涉及后台 goroutine、定时器的测试（`catalog.SyncService.Run`、季绑定、定时拉取）放在 `testing/synctest` 的气泡里，用 `synctest.Wait` 等后台停下、用假时间推进定时器，不靠 sleep。
- 连接池要在气泡里用 `dbtest.Open` 新建、在气泡里关闭（pgx 连接内部的 channel 不能跨气泡使用），写法见 `testenv.SyncTest`；后台循环用 `testenv.RunInBackground` 运行。
- 气泡里的定时器和 `context.WithTimeout` 都用假时间，阻塞在数据库 I/O 上时假时间不前进、超时不会触发：数据库卡住时测试会一直挂到 `go test -timeout`。

### 外部系统的样本

- 外部系统适配器的测试用 `httptest` 回放 `testdata/` 里的真实样本，不联网；加 `-update` 时重新录制，`-update` 只作用于负责录制的那个用例，其他用例始终只回放。

## 前端

- 测试文件放在各目录的 `__tests__/` 下，命名 `*.spec.ts(x)`；jsdom 环境，未开启 globals，需从 `vitest` 显式 import。测试文件被 `tsconfig.app.json` 排除，由 `tsconfig.vitest.json` 单独做类型检查。
- 组件测试用 `vi.mock('@/api/<资源>')` 自动 mock 请求函数，并为每个用例新建 `QueryClient`（`src/__tests__/utils.tsx` 的 `newQueryClient()`）；`request` 的测试通过替换 `http.defaults.adapter` 模拟响应。
- `vitest.setup.ts` 在每个用例结束后卸载组件、关掉还在显示的 toast、换回真实时间、`vi.resetAllMocks()`，测试文件不用再写这些 `afterEach`；mock 的返回值在 `beforeEach` 或用例里设置。
- 涉及路由的测试用 `src/__tests__/utils.tsx` 的 `renderRoutes(path)`（`createMemoryRouter(routes)` 加新的 `QueryClient`）。根布局会取最近一次同步和设置，所以要 mock `@/api/sync`、`@/api/settings`，再调用同一文件的 `mockRootLayout()`。
- 同一文件里还有共用的 fixture 与 mock（`settings`、`binding`、`fileBinding`、`seasonBinding`、`folderSeasonBinding`、`defaultPatterns`、`lighthouse`、`mockCatalog`、`syncRun`、`mockSyncRuns`、`seedSeries`、`card`，以及目录选择选出的文件 `picked`），新用例先找这里。
- 涉及轮询的用例用 `vi.useFakeTimers({ shouldAdvanceTime: true })`，`vi.advanceTimersByTimeAsync` 推进轮询；点按钮前先等依赖的查询取到（按钮渲染出来时查询可能还没发出）。
- jsdom 缺少的 `matchMedia`、`scrollIntoView` 在 `vitest.setup.ts` 里补上；那里还把 `findBy`/`waitFor` 的超时放宽到 3 秒（每个文件的第一个用例要现加载懒加载的页面）。
- 纯函数（`lib/`、`views/catalog/catalog.ts` 等）的分支用表格用例在单元测试里覆盖，组件测试只验证用户能看到的流程，不再逐个分支重复。
