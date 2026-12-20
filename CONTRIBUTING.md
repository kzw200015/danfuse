# 参与开发

danfuse 由 `backend/`（Go · net/http + chi/v5 · pgx/v5 · sqlc · goose · viper · slog）与 `frontend/`（React 19 · Vite · React Router · TanStack Query · shadcn/ui on Base UI · Tailwind CSS v4）两部分组成，两端各自构建，命令要在对应目录下执行。前端的构建产物内嵌进后端二进制，发布时只有一个产物。

代码规范见 [`CODING_STANDARDS.md`](CODING_STANDARDS.md)，各模块的架构与测试写法见 [`docs/architecture/`](docs/architecture/)，术语见 [`GLOSSARY.md`](GLOSSARY.md)。

## 环境要求

- Go 1.27+（具体版本见 `backend/go.mod`）
- Node.js 22.18+ 或 24.12+，pnpm 12（版本由 `frontend/package.json` 的 `packageManager` 固定，`corepack enable` 后自动使用）
- PostgreSQL 18，本地没有时用 Docker 起一个（见下文）
- Docker：后端的数据库测试、`go run ./cmd/dev schema` 和端到端环境都要用
- 修改 SQL 查询需要 [sqlc](https://docs.sqlc.dev)，代码检查与格式化需要 [golangci-lint](https://golangci-lint.run) v2；goose 不用单独安装，通过 `go run` 调用

## 项目结构

```
.
├── backend/
│   ├── cmd/dev/        # 跨平台开发任务入口（run/build/test/schema/lint 等）
│   ├── cmd/server/     # 程序入口：默认日志 → 配置 → 日志 → 连库 → 迁移 → app.New(...).Run
│   ├── configs/        # 配置模板（与代码默认值同步）
│   ├── db/             # 数据库迁移（也是 sqlc 的 schema），以及由迁移生成的全部表结构 schema.sql
│   ├── internal/       # 应用代码：
│   │   ├── arch_test.go  # 架构依赖边界测试（自动守护全部领域、适配器、纯计算包与基础设施）
│   │   ├── apitest/      # 业务 HTTP 契约测试（路由、绑定校验、状态码、响应形状）
│   │   ├── app/          # 组装各领域 service/handler、集中注册路由（routes.go），管理启动与优雅关闭顺序
│   │   ├── infra/        # 基础设施（不依赖业务包）：server、background、config、database、httpx、logger、testutil
│   │   ├── testenv/      # 测试环境：在独立数据库上组装各领域 service 与假适配器
│   │   └── ...           # 业务领域（catalog、binding、seasonbinding、dandan、export、blockword、chconvert、health、settings、logs）
│   │                     #   及纯计算包（source、danmaku、danmakufile、naming）
│   └── web/            # 内嵌的前端构建产物与占位页
├── frontend/
│   └── src/
│       ├── api/        # 接口请求与类型
│       ├── components/ # 通用组件，components/ui 下是 shadcn/ui 组件
│       ├── hooks/      # 查询键与查询 hook
│       ├── router/     # 路由
│       └── views/      # 页面
├── e2e/                # 端到端环境（Jellyfin 10.11、12.1，PostgreSQL 18 与 danfuse）
├── docs/               # 架构决策（adr/）、各模块的架构（architecture/）、文档用的图片
├── Dockerfile          # 多阶段构建镜像
└── compose.yaml        # 部署示例
```

## 本地启动

### 1. 准备数据库

本地没有 PostgreSQL 时，可以用 Docker 启动一个与配置模板匹配的实例：

```sh
docker run -d --name danfuse-postgres \
  -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=danfuse \
  -p 5432:5432 postgres:18
```

也可以直接用[端到端环境](#端到端环境)里的 PostgreSQL 和 Jellyfin。

### 2. 启动后端

```sh
cd backend
cp configs/config.example.yaml configs/config.yaml   # config.yaml 已被 git 忽略；填入 database.dsn，本地可将 log 改为 debug + text
go run ./cmd/dev run
```

服务默认监听 `:8080`，启动时按 `database.auto_migrate`（默认开启）自动执行数据库迁移。`go run ./cmd/dev run` 会传入 `-config configs/config.yaml`；不传 `-config` 时只用默认值和 `DANFUSE_` 前缀的环境变量。只执行数据库迁移（如独立迁移任务或 K8s InitContainer）可执行：

```sh
go run ./cmd/server -config configs/config.yaml -migrate-only
```

要同步目录，在配置里填上 `catalog_source`（可以连端到端环境里的 Jellyfin，见 [`e2e/README.md`](e2e/README.md) 的"连接本地运行的 danfuse"）。探针接口为 `/api/livez`（存活）与 `/api/readyz`（就绪）。

### 3. 启动前端

```sh
cd frontend
pnpm install
pnpm dev
```

打开 <http://localhost:5173>。开发服务器会把 `/api`、`/dandanplay` 请求代理到 `http://localhost:8080`；后端不在这个地址时，在 `frontend/.env.local` 里设置 `API_PROXY_TARGET=http://localhost:<端口>`。

`pnpm build` 把前端构建到 `backend/web/static/dist`，之后编译或 `go run ./cmd/dev run` 的后端就内嵌了它，直接访问 <http://localhost:8080> 即可。没构建时后端照常编译运行，管理界面只显示"前端未构建"。

## 常用命令

| 后端（`backend/`） | 说明 |
| --- | --- |
| `go run ./cmd/dev run` | 编译并启动服务（默认 `-config configs/config.yaml`） |
| `go run ./cmd/dev build` | 编译到 `bin/server` |
| `go run ./cmd/dev generate` | 改了迁移之后：重新生成 sqlc 代码和 `db/schema.sql`（需要 Docker） |
| `go run ./cmd/dev sqlc` | 只改了 `dao/*.sql` 时重新生成 sqlc 代码 |
| `go run ./cmd/dev schema` | 通过临时 `postgres:18` 容器导出 `db/schema.sql`（需要 Docker） |
| `go run ./cmd/dev migration <name>` | 用与 `go.mod` 同版本的 goose CLI 新建数据库迁移文件 |
| `go run ./cmd/dev lint` / `go run ./cmd/dev fmt` | 代码检查 / 格式化（`golangci-lint` v2：gofumpt + goimports） |
| `go run ./cmd/dev test -race ./...` | 共享临时 PG 容器运行全部测试（需要 Docker） |
| `go test -short -race ./...` | 跳过数据库测试，不需要 Docker |
| `go test ./internal/<包> -run <测试名>` | 运行单个测试 |

| 前端（`frontend/`） | 说明 |
| --- | --- |
| `pnpm dev` | 启动开发服务器 |
| `pnpm build` | 类型检查并构建，产物输出到 `backend/web/static/dist` |
| `pnpm test:unit --run` | 运行单元测试（不加 `--run` 为监听模式） |
| `pnpm lint` / `pnpm lint:fix` | 代码检查（oxlint） |
| `pnpm format` / `pnpm format:check` | 代码格式化（oxfmt） |

| 镜像（仓库根目录） | 说明 |
| --- | --- |
| `docker build -t danfuse .` | 用多阶段 Dockerfile 构建镜像（Node 构建前端 → Go 编译 → distroless 运行镜像） |

提交前请跑一遍：后端 `go run ./cmd/dev lint` 和 `go run ./cmd/dev test -race ./...`，前端 `pnpm lint`、`pnpm format:check`、`pnpm build` 和 `pnpm test:unit --run`。

CI（`.github/workflows/ci.yml`）在 PR 和推送 main 时跑同样的检查（前端的类型检查用 `tsc -b`，不打包），后端另外检查 `sqlc` 生成代码同步、`db/schema.sql` 与迁移同步，PR 也会验证 `Dockerfile` 的单平台（`linux/amd64`）构建；推送 main 时检查全部通过后，用同一份 Dockerfile 构建 `linux/amd64`、`linux/arm64` 镜像，推到 `ghcr.io/kzw200015/danfuse`，标签为 `latest` 和 `sha-<短哈希>`。

## 测试

### 数据库测试

后端的数据库测试用真实的 PostgreSQL：通过 `go run ./cmd/dev test -race ./...` 运行时，任务入口起一个共享的 `postgres:18` 容器（经 `DANFUSE_TEST_PG_DSN` 传给测试进程），统一执行一次迁移作为模板库；单独执行 `go test` 时，测试包首次用到数据库会由 [testcontainers](https://golang.testcontainers.org) 懒启动一个容器。每个测试从模板复制出自己的独立库，互不干扰。所以：

- 不加 `-short` 时需要 Docker，没有 Docker 时测试直接失败并提示，不会悄悄跳过。
- `go test -short -race ./...` 跳过所有需要数据库的测试，只跑纯逻辑测试。

### 外部系统的测试样本

外部系统的适配器平时只回放 `testdata/` 里的样本，不联网；加 `-update` 时才请求真实的服务并重新录制。`-update` 只作用于负责录制的那个用例，其他用例始终只回放。下面的命令都在 `backend/` 下执行。

**Jellyfin**：样本从[端到端环境](#端到端环境)里的 10.11 和 12.1 实例抓取，媒体库是虚构的，不用脱敏。先按 `e2e/README.md` 搭好环境，再：

```sh
go test ./internal/catalog/jellyfin -run TestListSamples -update
```

**B 站**：适配器有一个默认关闭的 live 模式，用一份固定的公开视频列表验证真实的 B 站，CI 不请求 B 站：

```sh
go test ./internal/source/bilibili -run TestLive -args -live           # 只验证
go test ./internal/source/bilibili -run TestLive -args -live -update   # 验证，并重新录制 testdata/
```

- 改动 B 站适配器之后跑一遍。全部用例约 36 次请求（结束时打印实际次数），靠适配器自己的限速，不要反复连续地跑。
- 以未登录的身份请求；港澳台限定番剧的用例要求从中国大陆的网络请求。
- `-update` 先清空 `testdata/`，把响应脱敏后写进去，原始响应不落盘：弹幕正文换成"弹幕1、弹幕2……"，发送者换成固定值，每段只留前若干条；限流、接口异常这类出错的响应不录制。
- 视频列表（集面板的单集、季面板的合集）和脱敏规则见 `internal/source/bilibili/live_test.go` 开头。列表只挑多年不变、内容中性的视频和番剧；某个视频的状态变了（被删除、开关弹幕、改标题），或者列表里连载中的番剧完结了，换一个再重新录制。

**动画疯**：同样提供默认关闭的 live 模式，CI 不联网：

```sh
go test ./internal/source/bahamut -run TestLive -args -live           # 只验证
go test ./internal/source/bahamut -run TestLive -args -live -update   # 验证，并重新录制 testdata/
```

- `-update` 会脱敏弹幕正文（替换为"彈幕1、彈幕2……"）与 `userid` 并拒绝录制异常错误响应；样本说明见 `internal/source/bahamut/live_test.go` 开头。

**Animeko**：同样提供默认关闭的 live 模式，CI 不联网：

```sh
go test -v ./internal/source/animeko -run TestLive -args -live           # 只验证
go test -v ./internal/source/animeko -run TestLive -args -live -update   # 验证，并重新录制 testdata/
```

- `-update` 会清空 `testdata/`，去掉 `senderId` 与 `origin`、脱敏弹幕正文（替换为"弹幕1、弹幕2……"）并截断样本条数，拒绝录制 404 等错误响应；样本说明见 `internal/source/animeko/live_test.go` 开头。

**弹弹play**：同样提供默认关闭的 live 模式，需通过环境变量提供开放平台 `AppId` 与 `AppSecret`，CI 不联网：

```sh
DANFUSE_SOURCES_DANDANPLAY_APP_ID=... DANFUSE_SOURCES_DANDANPLAY_APP_SECRET=... \
  go test -v ./internal/source/dandanplay -run TestLive -args -live           # 只验证
DANFUSE_SOURCES_DANDANPLAY_APP_ID=... DANFUSE_SOURCES_DANDANPLAY_APP_SECRET=... \
  go test -v ./internal/source/dandanplay -run TestLive -args -live -update   # 验证，并重新录制 testdata/
```

- `-update` 会清空 `testdata/`，脱敏弹幕正文（替换为"弹幕1、弹幕2……"）与 `p` 中用户标识并截断样本条数，不落盘任何凭据；样本说明见 `internal/source/dandanplay/live_test.go` 开头。

### 端到端环境

[`e2e/`](e2e/) 用一个虚构的测试媒体库同时起 Jellyfin 10.11 和 12.1，再加上 PostgreSQL 18 和用本地源码构建的 danfuse，用来验收同步、抓取 Jellyfin 的测试样本、手工试用插件。需要 Docker（含 compose）、ffmpeg、curl、jq：

```sh
cd e2e
./gen-media.sh                                           # 生成测试媒体库到 media/
docker compose up -d jellyfin-10-11 jellyfin-12-1 postgres
./init-jellyfin.sh                                       # 初始化两个 Jellyfin，API key 写进 e2e/.env
docker compose up -d --build danfuse                     # 构建并启动 danfuse，http://localhost:28080
```

切换同步的 Jellyfin 版本、连接本地运行的后端、安装 jellyfin-danmaku 插件、重建环境，以及测试媒体库覆盖的情况，见 [`e2e/README.md`](e2e/README.md)。

## 数据库迁移

- 迁移文件在 `backend/db/migrations`，用 `go run ./cmd/dev migration <name>` 新建（采用 goose 默认的 14 位 UTC 时间戳版本号，兼容既有 `00001`–`00022` 递增编号，且运行时开启 `AllowOutofOrder` 支持并行分支补跑迁移），写好 `-- +goose Up` 与 `-- +goose Down`。迁移内嵌进二进制，服务启动时自动执行（可通过 `database.auto_migrate` 关闭或用 `-migrate-only` 单独执行），升级只靠它。
- sqlc 直接把迁移文件当作 schema 读取：改表结构就是新增一个迁移，再 `go run ./cmd/dev generate`。全部表的最终结构看 `backend/db/schema.sql`：由 `go run ./cmd/dev schema` 把迁移执行到临时的 `postgres:18` 容器后用 `pg_dump --schema-only` 导出（跳过 `goose_db_version` 与 `goose_lock`，去掉会话 `SET` 和注释噪音）；不手改，CI 检查它与迁移同步。
- **SQL 迁移文件推到 main 之后就算已经发布，不再修改**（推送 main 会发布镜像，用户的数据库已经执行过它）；改表结构一律新增迁移。
- 已有数据需要用 Go 重新计算时，在同一目录按时间戳版本号新增 Go 迁移，经 `migrations.GoMigrations()` 传入 `goose.WithGoMigrations` 与 SQL 迁移统一按版本号执行。当后续迁移已删除某个历史 Go 数据迁移的目标列/表、依赖的旧计算包被移除时，保留同版本号的 Go 迁移占位为空操作，确保历史数据库升级序列连续。

查询写在各领域 `dao/` 下的 `.sql` 文件里，按功能分文件、与 service 里同一功能的文件同名（例如 `backend/internal/binding/dao/remote.sql`），同目录下的 `.go` 由 sqlc 生成，不要手改；改了查询之后执行 `go run ./cmd/dev sqlc`。`sqlc.yaml` 每个领域一组，新增领域时照样加一组。依赖在 `backend/internal/app/app.go` 的 `app.New` 里手写组装，路由在 `backend/internal/app/routes.go` 的 `Handlers.Mounts` 中集中登记，新增或修改模块时直接改那里。

## 文档

- README 面向使用者，只写中文。新增或修改配置项时，同步更新 README 的配置项表、`backend/configs/config.example.yaml`（`config_test` 校验它与代码默认值同步），需要时还有 `compose.yaml`。新增配置项还要在 `backend/internal/infra/config` 的 `setDefaults` 里登记默认值并在 `validate` 做校验（`config.Load` 使用 `UnmarshalExact` 拒绝未知键）。
- README 和其他文档里不写 B 站的接口地址和参数，只说"贴 B 站链接"。

## 提交约定

使用 [Conventional Commits](https://www.conventionalcommits.org/zh-hans/)，描述用中文。scope 用 `backend` 或 `frontend`，同时改了两端或只改根目录的文件时省略 scope，例如：

```
feat(backend): 绑定支持上传弹幕文件
fix(frontend): 偏移输入框失焦时校验
feat: 贴链接支持番剧单集与短链
docs: 补充反向代理的示例
```
