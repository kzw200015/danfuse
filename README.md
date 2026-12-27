# <img src="frontend/public/favicon.svg" width="32" height="32" align="absmiddle" alt="danfuse" /> danfuse

自托管的弹幕聚合服务：从 Jellyfin 同步媒体目录，为单集或整季绑定多平台弹幕源并将弹幕保存在本地 PostgreSQL，通过兼容弹弹play 协议的 API 供 [jellyfin-danmaku](https://github.com/Izumiko/jellyfin-danmaku) 插件及其他播放器加载弹幕。

![管理界面的目录页](docs/images/catalog.png)

## 特点

- **目录解耦**：单向同步 Jellyfin 已刮削元数据的剧、季、集；后续改文件名或换片源时集 ID 保持稳定，不影响已绑定的弹幕和播放器缓存。
- **多源聚合与本地保存**：支持 B 站、巴哈姆特动画疯、Animeko、弹弹play 开放网络，以及本地 `.xml`/`.json` 弹幕文件上传；支持单集绑定、整季批量绑定与追更，弹幕落库长期保存并可按阶梯自动补充拉取。
- **合并播放与整理**：单集支持挂多个弹幕源，播放时自动做时间偏移校正、跨源去重、关键词/正则屏蔽和简繁转换；支持导出原始或合并后的 B 站 XML。
- **开箱兼容弹弹play 协议**：内置弹弹 API（可选路径 token），直接对接 `jellyfin-danmaku` 与支持自定义弹幕 API 的播放器。
- **部署轻量，在线配置**：单镜像 + PostgreSQL 18（amd64/arm64）；只需提供数据库连接即可启动，目录源、弹幕源凭据/代理与任务参数均在管理界面「设置」页在线生效，无需重启。

## 工作原理

```mermaid
flowchart LR
    jellyfin["Jellyfin"] -->|"① 同步目录"| danfuse["danfuse<br/>目录 · 绑定 · 弹幕"]
    admin["管理界面"] -->|"② 单集/整季绑定弹幕源"| danfuse
    danfuse -->|"拉取并保存弹幕"| sources["B 站 / 动画疯 / Animeko / 弹弹play"]
    plugin["jellyfin-danmaku<br/>或其他播放器"] -->|"③ 弹弹 API 取弹幕"| danfuse
```

1. **同步**：单向读取 Jellyfin 媒体库并写入本地目录（只增改、不删除），平时浏览与播放不再访问 Jellyfin。
2. **绑定**：在管理界面为单集或整季绑定远端弹幕源（贴链接或搜索）或上传本地弹幕文件，弹幕保存在本地数据库。
3. **播放**：播放器或插件通过弹弹 API 搜索作品与分集，获取该集所有绑定合并处理后的弹幕。

## 快速开始

环境要求：Jellyfin 10.11+、PostgreSQL 18。

### Docker Compose（推荐）

1. 下载根目录的 [`compose.yaml`](compose.yaml) 放到独立目录并启动：

   ```sh
   docker compose up -d
   ```

2. 打开 `http://<本机地址>:8080/settings`，在「目录源」中启用 Jellyfin，填入容器可访问的 Jellyfin 地址与 API 密钥，测试连接并勾选媒体库后保存。
3. 前往「同步」页点击「立即同步」，完成后即可在「目录」页为剧集绑定弹幕。

镜像为 `ghcr.io/kzw200015/danfuse:latest`（同时提供 `sha-<短哈希>` 标签用于固定版本）。升级时直接拉取并重启，数据库迁移会在启动时自动执行：

```sh
docker compose pull && docker compose up -d
```

所有目录、绑定、弹幕和在线设置均存储在 PostgreSQL（compose 的 `postgres-data` 卷）中，danfuse 自身不落盘文件。管理界面没有登录认证，**请勿将 `8080` 端口直接暴露到公网**。

### 自行编译

需要 Go 1.27+、Node.js 22.18+（或 24.12+）与 PostgreSQL 18：

```sh
git clone https://github.com/kzw200015/danfuse.git
cd danfuse

cd frontend && corepack enable && pnpm install --frozen-lockfile && pnpm build
cd ../backend && go run ./cmd/dev build

export DANFUSE_DATABASE_DSN="postgres://danfuse:password@localhost:5432/danfuse?sslmode=disable"
./bin/server
```

也可复制 [`backend/configs/config.example.yaml`](backend/configs/config.example.yaml) 后通过 `./bin/server -config <路径>` 启动；传入 `-migrate-only` 仅执行数据库迁移并退出。

## 配置

danfuse 的配置分为两层：

- **启动配置**：仅包含服务监听、日志和数据库连接，通过 `-config` 或 `DANFUSE_*` 环境变量设置（环境变量优先），修改后需重启。
- **在线设置**：目录源（Jellyfin）、弹弹 API 令牌、简繁转换、定时同步、各远端弹幕源凭据/代理、屏蔽词及后台任务参数，全部在管理界面「设置」页在线管理，保存即生效。

### 启动配置项

| YAML 键 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `server.addr` | `DANFUSE_SERVER_ADDR` | `:8080` | 监听地址 |
| `server.graceful_timeout` | `DANFUSE_SERVER_GRACEFUL_TIMEOUT` | `10s` | 优雅退出等待上限 |
| `server.read_timeout` | `DANFUSE_SERVER_READ_TIMEOUT` | `0` | 读取完整请求超时（`0` 为不限） |
| `server.read_header_timeout` | `DANFUSE_SERVER_READ_HEADER_TIMEOUT` | `5s` | 读取请求头超时 |
| `server.write_timeout` | `DANFUSE_SERVER_WRITE_TIMEOUT` | `0` | 写回响应超时（`0` 为不限） |
| `server.idle_timeout` | `DANFUSE_SERVER_IDLE_TIMEOUT` | `2m` | keep-alive 空闲超时 |
| `server.max_body_bytes` | `DANFUSE_SERVER_MAX_BODY_BYTES` | `1048576` | 普通接口请求体上限（`0` 为不限） |
| `log.level` | `DANFUSE_LOG_LEVEL` | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `log.format` | `DANFUSE_LOG_FORMAT` | `json` | 日志格式：`text` / `json` |
| `log.buffer_size` | `DANFUSE_LOG_BUFFER_SIZE` | `1000` | 内存日志条数上限（供「日志」页查看） |
| `database.dsn` | `DANFUSE_DATABASE_DSN` | 必填 | PostgreSQL 连接串 |
| `database.max_conns` | `DANFUSE_DATABASE_MAX_CONNS` | `10` | 最大连接数（`0` 用 pgx 默认值） |
| `database.min_conns` | `DANFUSE_DATABASE_MIN_CONNS` | `1` | 最小连接数 |
| `database.max_conn_lifetime` | `DANFUSE_DATABASE_MAX_CONN_LIFETIME` | `1h` | 连接最大存活时间 |
| `database.max_conn_idle_time` | `DANFUSE_DATABASE_MAX_CONN_IDLE_TIME` | `30m` | 连接最大空闲时间 |
| `database.connect_timeout` | `DANFUSE_DATABASE_CONNECT_TIMEOUT` | `10s` | 启动连库超时 |
| `database.auto_migrate` | `DANFUSE_DATABASE_AUTO_MIGRATE` | `true` | 启动时是否自动执行迁移 |
| `database.migrate_timeout` | `DANFUSE_DATABASE_MIGRATE_TIMEOUT` | `5m` | 迁移总超时 |

## 连接播放器与反向代理

### 弹弹 API 地址

地址格式为 `http(s)://<服务地址>/dandanplay`（在「设置」页配置访问令牌后为 `/dandanplay/<token>`，末尾不带 `/`）。管理界面「设置」页可直接复制该地址。

- **jellyfin-danmaku**：在插件设置的「配置第三方弹幕库 → API」中填入该地址，**CORS 代理**留空，并保持「使用本地 xml 弹幕」关闭。
- **其他播放器**：在自定义弹幕 API 设置中填入同一地址即可。

可用 `curl` 自检连通性：

```sh
curl -G --data-urlencode 'anime=剧名' https://danmaku.example.com/dandanplay/<token>/api/v2/search/episodes
```

### 反向代理

外网播放时，反向代理应**仅转发 `/dandanplay/`**（不剥离前缀），将管理界面与 `/api/` 留在内网访问；弹弹 API 已自带 CORS 响应头，反代不要重复添加。

Nginx 示例：

```nginx
server {
    listen 443 ssl;
    server_name danmaku.example.com;

    ssl_certificate     /etc/letsencrypt/live/danmaku.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/danmaku.example.com/privkey.pem;

    location /dandanplay/ {
        proxy_pass http://192.168.1.20:8080;
    }

    location / {
        return 404;
    }
}
```

Caddy 示例：

```caddyfile
danmaku.example.com {
	handle /dandanplay/* {
		reverse_proxy 192.168.1.20:8080
	}
	handle {
		respond 404
	}
}
```

也可以将 `location /dandanplay/` / `handle /dandanplay/*` 直接挂在 Jellyfin 同域名的反代下。若 Jellyfin 使用公网 HTTPS，请为 danfuse 配置公开可信的 HTTPS 证书（浏览器会拦截 HTTPS 页面请求内网 HTTP 或自签证书）；不支持挂在自定义子路径（如 `/danfuse/`）下。

## 使用说明

- **元数据要求**：只同步在 Jellyfin 中已刮削外部 ID（如 TMDB/TVDB/IMDb/AniDB）的剧与电影；有 TMDB ID 时改标题/语言仍能稳定匹配为同一部剧。
- **绑定与整理**：单集与整季均支持贴链接、直接搜索远端源或上传本地弹幕文件（含整季文件夹上传）；多源绑定会在播放时自动合并、校正偏移并跨源去重。
- **凭据安全**：如需以 B 站登录身份拉取更全弹幕，建议在「设置」页使用小号 `SESSDATA`；公开暴露 `/dandanplay/` 时建议设置访问令牌。

## 开发

开发环境、常用命令、测试与提交约定见 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 免责声明

- 本项目仅供个人在自建媒体库观看视频时显示弹幕使用。
- 弹幕内容版权归属对应平台与发送者，请遵守各平台用户协议，勿公开传播保存的弹幕。
- 本项目与 B 站、巴哈姆特动画疯、Animeko、弹弹play、Jellyfin、jellyfin-danmaku 均无关联。

## 许可证

[MIT](LICENSE)
