# 目录：同步、海报与搜索

从目录源（目前只有 Jellyfin，`catalog/jellyfin` 实现 `catalog.Source`；剧详情也用它生成跳回目录源的链接）同步出剧、季、集，同步在 `catalog.SyncService`（`internal/catalog/service/sync.go`，按剧写入目录的同步核心在同目录的 `sync_write.go`）。目录源与定时同步设置持久化于 `settings` 领域并支持运行期热生效（ADR 0018），术语见 `GLOSSARY.md`。

## 动态目录源、连接测试与定时同步热生效

- `catalog.Service` 与 `catalog.SyncService` 注入纯同步无错的 `catalog.SourceProvider`（`func() catalog.Source`，由 `internal/app/catalog_source.go` 的 `NewCatalogSourceProvider` 装配）：内部以 `atomic.Pointer[catalog.Source]` 按启动期初始快照构造，并订阅 `settings.Service` 的 `GroupCatalogSource` 变更通知原地原子重建（`kind == "jellyfin"`）或置空（`kind == ""`），运行期零查库、零分配开销。单次同步在入口处取出并持有本次同步的 `catalog.Source` 实例贯穿全程，同步途中修改或停用目录源不影响在途同步；停用后手动触发同步立即返回 409 `"未配置目录源"`。
- `POST /api/settings/catalog-source/test`（`settings/handler/catalog_source.go`）支持在保存前一键探测 Jellyfin 连通性与可用媒体库列表：接收表单当前 `url`、可选 `apiKey`（省略或 `null` 时自动复用数据库中已保存的 `api_key`）与可选 `listTimeoutMs`，经 `app.NewJellyfinTester` 直接注入 `jellyfin.ListLibraries` 请求 `/Library/VirtualFolders`，返回 `[]catalog.Library`（各媒体库的名称、类型与是否兼容：`tvshows` / `movies` / 混合类型 `""` 为适用）供前端勾选。
- `catalog.SyncService` 注入纯同步的 `SyncSettingsProvider`（`settings.Service.Sync`），`ListRuns`、`createRun` 与定时调度循环均无锁同步读取当前内存快照中的 `sync` 设置；允许在未配置或停用目录源时独立保存 `interval > 0`：调度循环启动先执行 `cleanupStale`，目录源停用或 `interval == 0` 时彻底休眠直到 `Wake()` 唤醒，启用且 `interval > 0` 时直接按 `untilDue` 等待并监听 `Wake()` 信号（通过订阅 `GroupCatalogSource` 与 `GroupSync`，本机保存即时重算到期时间，多实例经 `settings:refresh` 最迟 1 分钟自动收敛）。

## 同步与海报

- 剧的身份见 ADR 0007：`sync_write.go` 的 `upsertSeries` 分三步，有 TMDB ID 先按（类型，TMDB ID）更新（`UpdateSeriesByTMDBID`，标题、年份、原名、首播日期都覆盖），没找到再按自然键在 `tmdb_id IS NULL` 的剧里找并补上 TMDB ID（`AdoptSeriesByNaturalKey`），都没有才 `InsertSeries`。不用一条 ON CONFLICT：同步持有租约，没有并发的写入者。表上按 `(tmdb_id, type) WHERE tmdb_id IS NOT NULL` 建部分唯一索引（兼顾按 TMDB ID 精确查找），自然键的唯一索引是 `WHERE tmdb_id IS NULL` 的部分索引（迁移 00005）。季、集仍按季号、集号 upsert（一季的集一条语句写完，标题、时长、Bangumi ID 都没变的集不重写）。
- Jellyfin 适配器只同步刮削过的剧和电影：列清单时带上 `Fields=ProviderIds`（Jellyfin 默认不返回），有任意一个非空的外部 id 才算刮削过；没刮削的产出 `Series` 为 nil 的 Item 和一条警告，不取季和集、不下载海报。没刮削的剧标题、年份取自文件夹名，刮削后会变，没有 TMDB ID 的剧按自然键（类型、标题、年份）对应就对不上，同步就会多出一部剧。文件夹名里的 `[tmdbid-123]` 这类 id 也会进 ProviderIds，同样算刮削过。这是 Jellyfin 适配器的规则，目录核心不知道"刮削"。
- TMDB ID 由 `mapping.go` 的 `tmdbID` 取 ProviderIds 里键为 `Tmdb` 的值（剧和电影都是这个键，电影的 `TmdbCollection` 不算），只认正整数；不合法的（手写 NFO 写错）当作没有，并给这部剧记一条警告，剧照常同步。列里有 `CHECK (tmdb_id > 0)`，核心的 `Validate` 也拒绝非正数的 TMDB ID，都是防御，Jellyfin 适配器交出的值不会触发。
- Bangumi ID（`seasons.bangumi_subject_id` 与 `episodes.bangumi_episode_id`，迁移 00021，均 `bigint`、`CHECK (> 0)` 且不建唯一约束）不参与剧的身份，随目录同步单向覆盖，不提供手动编辑接口或表单：
  - Jellyfin 适配器拉取剧的 `Season,Episode` 子条目时在 `Fields` 中追加 `ProviderIds`（零额外 HTTP 请求），读取键名 `"Bangumi"` 并按正整数校验；非正整数置空并记入该剧同步警告，不中断同步。
  - 季映射：TV 季取同季号 `Season` 条目（同季号按 Id 最小）的 `Bangumi` ID，仅第 1 季缺失时回退取 `Series` 的值（第 0 季与其他季不回退）；电影将 `Movie` 的 `Bangumi` ID 写入其唯一第 1 季。
  - 集映射：TV 单集写入 `Episode` 的 `Bangumi` ID；多集展开文件（`IndexNumberEnd != nil && *end != first`，含范围异常）与电影唯一集一律置空不写集 ID。
  - 同步写入：`UpsertSeason` 直接覆盖 `bangumi_subject_id`，`UpsertEpisodes` 将 `bangumi_episode_id` 纳入 `IS DISTINCT FROM` 判断（未变化不重写行）。剧详情接口 `GET /api/series/{id}` 在每季返回 `bangumiSubjectId`、每集返回 `bangumiEpisodeId`。管理界面在剧头搜索外链区提供 `Bangumi` 动画搜索外链，在季面板与集面板按对应 ID 展示直达 `bgm.tv` 外链及一键预填链接到绑定表单的快捷按钮（仍由用户手动确认创建）。
- 目录源 ID（`series.catalog_source_id`，Jellyfin 适配器给条目 Id）不参与身份：`upsertSeries` 三步都随目录源覆盖它，同一个身份出现多次时与标题一样后写的覆盖先写的。它只用来生成剧详情里的 `sourceLink`：`catalog.Service` 经无锁 `catalog.SourceProvider` 同步取当前目录源并调用 `Source.Link`（纯计算，Jellyfin 优先用配置的 `public_url`，为空时沿用 `url`，保留子路径后拼 `/web/#/details?id=<Id>`；不带 serverId，网页客户端用当前登录的服务器）；没有目录源 ID 或未启用目录源时为 null。目录源里已经删掉的剧留着旧 ID，链接打开是目录源的"找不到"，不处理。
- Jellyfin 的同步和海报请求始终用 `url`，`public_url` 只用于浏览器链接。两个地址在保存或首次自动迁移校验时分别整理、校验（http(s)、可带子路径、不能含查询串或片段）；设置接口分别返回 `url` 和 `publicUrl`，后者为空表示未配置。链接在读剧详情时现算、不入库，在线修改 `public_url` 或 `url` 保存后立即生效，已有目录源 ID 的剧无需重新同步或重启服务。
- 首播日期（`series.premiere_date`，`date`）与目录源 ID 一样不参与身份，`upsertSeries` 三步都随目录源覆盖，目录源没给时写 null。Jellyfin 适配器取 `PremiereDate`（默认返回，不用请求 `Fields`）开头的年月日：Jellyfin 毫秒为 0 时写成带 `Z` 的 7 位小数，否则按 .NET 的默认格式，没标时区时末尾没有 `Z`，所以不按 `time.Time` 解析整个值。接口里输出成 `2019-04-06` 这样的字符串（`pgtype.Date` 的 JSON）。剧列表的排序在前端（`catalog.ts` 的 `filterSeries`）：按首播日期倒序，没有首播日期的按年份排在那一年有日期的剧后面。
- 目录源返回 `*catalog.Error`：同步页上的失败原因和海报警告只显示它的 Message。
- 海报内联在 `series` 表（`poster_content_type`、`poster_data`、`poster_sha256`、`poster_tag`，同表 `CHECK` 守住有图/无图列一致，删剧自动一起删除、无孤儿图）：同步换图为单条 `UPDATE series` 覆盖；同时在 `series.poster_tag` 缓存目录源海报版本标识（如 Jellyfin `ImageTags.Primary`），tag 未变且本地图仍存在时直接跳过重复下载。列表与详情查询显式列举不含 `poster_data` 的列，仅读 `poster_sha256` 算出前 16 位 hex 作为 `posterHash`。
- 海报接口 `GET /api/series/:id/poster[?v=<hash>]` 是统一响应的例外：成功时直接返回原始字节和存下的 content-type；查询参数 `v` 与当前 `posterHash` 一致时加 `Cache-Control: public, max-age=31536000, immutable`，否则返回 `Cache-Control: no-cache`；出错时照常 return error，由 errorHandler 输出统一结构。前端用 `src/api/poster.ts` 的 `seriesPosterUrl(seriesId, posterHash)` 交给 `<img>` 加载，不经过 `request()`。

## 剧列表统计与删除回收（ADR 0012）

- `ListSeries`（`dao/series.sql`）：统计失效源总数（`dead_source_count`，含 `binding_remotes.status = 'dead'` 的远端失效绑定与 `season_binding_collections.status = 'dead'` 的失效合集季绑定）、季绑定补建/检查失败数（`season_binding_failure_count`，仅统计条目补建失败数与 `status = 'active' AND follow AND last_error IS NOT NULL` 的合集检查失败数；不含单集临时重拉失败、已关追更的历史检查失败和任何失效状态），以及是否有开着追更的合集季绑定（`following`）。
- 删除剧、季、集（`service/series.go`）全部在显式事务内先获取全局结构排他咨询锁（`database.LockStructureExclusive`），排空并发的同步写入（持 `LockStructureShared`）、单集上传与按季上传，并在级联删除之后显式调用 `binding.Service.DeleteFileSetsInTx` 回收不再被引用的 `file_sets`（不靠数据库触发器，外键 `ON DELETE RESTRICT` 兜底）：
  - `DeleteEpisode`：持结构排他锁并确认集存在，**只收集该集上 `season_binding_id IS NULL` 的独立文件绑定的 `file_set_id`**（`ListStandaloneFileSetIDsByEpisode`，绝不回收季绑定槽位引用的文件夹条目 `file_set`），删集后回收。
  - `DeleteSeason`：持结构排他锁并确认季存在，收集本季全部独立文件绑定与本季所有文件夹条目的 `file_set_id`（`ListFileSetIDsBySeason`），删季后批量回收。
  - `DeleteSeries`：持结构排他锁并确认剧存在，收集本剧全部独立文件绑定与文件夹条目的 `file_set_id`（`ListFileSetIDsBySeries`），删剧（连同内联海报）后再批量回收。

## 管理界面的同步状态

- 根布局调用一次 `useLatestSyncRun`（`src/hooks/use-sync-runs.ts`），一直每 2 秒轮询最近一次同步（`GET /api/sync-runs/latest`），看到更新的一次同步结束后让剧列表和剧详情（`seriesKeys.list` 前缀）失效。
- 同步列表只在同步页每 2 秒轮询，选中的那次还在运行时它的详情也每 2 秒轮询。
- 手动触发同步在同步开始后返回 202 和它的 ID（toast 提示"已开始同步 #N"）；已有同步在跑时为 409"同步正在进行"，显示在按钮下方。

## 搜索文本列与名称解析

- `catalog` 根包的 `search_text.go`（`catalog.NormalizeSearchText` / `catalog.SearchTextWords`）负责纯文本规范化（NFKC + 日文新字体与 OpenCC `t2s` 繁转简字形归一 + 小写 + 按字符类别空格分词）。同步写入 `series` 与 `seasons` 时直接写入 `search_title` / `search_original_title`，并配合内置 `pg_trgm` 扩展在 `replace(..., ' ', '')` 上建 3 个表达式 GIN 索引（迁移 00019、回填迁移 00020）；改动规范化规则时新增 Go 数据迁移重算。
- 搜索关键词用 `naming.Parse`（`internal/naming`）认出写明了的季号（`S01`、`Season 2`、`2nd Season`、`第2季`、`第二季`、`特别篇`/`Specials`）、集号（`S01E11`、`第11话/集`、`第十一话`、`EP11`）和括号年份（`(2019)`、`[2019]`）；弹弹 API `match` 专用的视频文件名 Token 流解析收在 `dandan/service/filename.go`。
- 没有标注的数字（"剧名2"、"Mob Psycho 100"、"剧名 2019"）不提前拆掉，由弹弹 API 搜索层构造查询变体交给 PostgreSQL 同时匹配。
- `dandan/service` 的 `SeasonName` 输出的名称（"剧名 第2季""剧名 特别篇"）能被 `naming.Parse` 拆回剧名和季号。

## Jellyfin 适配器的测试

- 用 `httptest` 离线回放 `testdata/` 里覆盖 Jellyfin 10.11 与 12.1 的真实响应样本。
- JSON 样本按"路径 + ParentId"命名，海报样本按条目 Id 存成原始图片 `image-<Id>.jpg`/`.png`，回放时 Content-Type 按内容识别。
