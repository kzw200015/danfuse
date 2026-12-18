# 目录：同步、海报与搜索

从目录源（目前只有 Jellyfin，`catalog/jellyfin` 实现 `catalog.Source`；剧详情也用它生成跳回目录源的链接）同步出剧、季、集，同步在 `catalog.SyncService`（`internal/catalog/service/sync.go`，按剧写入目录的同步核心在同目录的 `sync_write.go`）。术语见 `GLOSSARY.md`。

## 同步与海报

- 剧的身份见 ADR 0007：`sync_write.go` 的 `upsertSeries` 分三步，有 TMDB ID 先按（类型，TMDB ID）更新（`UpdateSeriesByTMDBID`，标题、年份、原名、首播日期都覆盖），没找到再按自然键在 `tmdb_id IS NULL` 的剧里找并补上 TMDB ID（`AdoptSeriesByNaturalKey`），都没有才 `InsertSeries`。不用一条 ON CONFLICT：同步持有租约，没有并发的写入者。表上按 `(tmdb_id, type) WHERE tmdb_id IS NOT NULL` 建部分唯一索引（兼顾按 TMDB ID 精确查找），自然键的唯一索引是 `WHERE tmdb_id IS NULL` 的部分索引（迁移 00005）。季、集仍按季号、集号 upsert（一季的集一条语句写完，标题、时长没变的集不重写；搜索列同样只写变了的）。
- Jellyfin 适配器只同步刮削过的剧和电影：列清单时带上 `Fields=ProviderIds`（Jellyfin 默认不返回），有任意一个非空的外部 id 才算刮削过；没刮削的产出 `Series` 为 nil 的 Item 和一条警告，不取季和集、不下载海报。没刮削的剧标题、年份取自文件夹名，刮削后会变，没有 TMDB ID 的剧按自然键（类型、标题、年份）对应就对不上，同步就会多出一部剧。文件夹名里的 `[tmdbid-123]` 这类 id 也会进 ProviderIds，同样算刮削过。这是 Jellyfin 适配器的规则，目录核心不知道"刮削"。
- TMDB ID 由 `mapping.go` 的 `tmdbID` 取 ProviderIds 里键为 `Tmdb` 的值（剧和电影都是这个键，电影的 `TmdbCollection` 不算），只认正整数；不合法的（手写 NFO 写错）当作没有，并给这部剧记一条警告，剧照常同步。列里有 `CHECK (tmdb_id > 0)`，核心的 `Validate` 也拒绝非正数的 TMDB ID，都是防御，Jellyfin 适配器交出的值不会触发。
- 目录源 ID（`series.catalog_source_id`，Jellyfin 适配器给条目 Id）不参与身份：`upsertSeries` 三步都随目录源覆盖它，同一个身份出现多次时与标题一样后写的覆盖先写的。它只用来生成剧详情里的 `sourceLink`：`catalog.Service` 持有目录源，调用 `Source.Link`（纯计算，Jellyfin 优先用配置的 `public_url`，为空时沿用 `url`，保留子路径后拼 `/web/#/details?id=<Id>`；不带 serverId，网页客户端用当前登录的服务器）；没有目录源 ID 或未配置目录源时为 null。目录源里已经删掉的剧留着旧 ID，链接打开是目录源的"找不到"，不处理。
- Jellyfin 的同步和海报请求始终用 `url`，`public_url` 只用于浏览器链接。两个地址在配置加载时分别整理、校验（http(s)、可带子路径、不能含查询串或片段）；设置接口分别返回 `url` 和 `publicUrl`，后者为空表示未配置。链接在读剧详情时生成，不入库，修改公网地址并重启后，已有目录源 ID 的剧无需重新同步。
- 首播日期（`series.premiere_date`，`date`）与目录源 ID 一样不参与身份，`upsertSeries` 三步都随目录源覆盖，目录源没给时写 null。Jellyfin 适配器取 `PremiereDate`（默认返回，不用请求 `Fields`）开头的年月日：Jellyfin 毫秒为 0 时写成带 `Z` 的 7 位小数，否则按 .NET 的默认格式，没标时区时末尾没有 `Z`，所以不按 `time.Time` 解析整个值。接口里输出成 `2019-04-06` 这样的字符串（`pgtype.Date` 的 JSON）。剧列表的排序在前端（`catalog.ts` 的 `filterSeries`）：按首播日期倒序，没有首播日期的按年份排在那一年有日期的剧后面。
- 目录源返回 `*catalog.Error`：同步页上的失败原因和海报警告只显示它的 Message。
- 海报内联在 `series` 表（`poster_content_type`、`poster_data`、`poster_sha256`、`poster_tag`，同表 `CHECK` 守住有图/无图列一致，删剧自动一起删除、无孤儿图）：同步换图为单条 `UPDATE series` 覆盖；同时在 `series.poster_tag` 缓存目录源海报版本标识（如 Jellyfin `ImageTags.Primary`），tag 未变且本地图仍存在时直接跳过重复下载。列表与详情查询显式列举不含 `poster_data` 的列，仅读 `poster_sha256` 算出前 16 位 hex 作为 `posterHash`。
- 海报接口 `GET /api/series/:id/poster[?v=<hash>]` 是统一响应的例外：成功时直接返回原始字节和存下的 content-type；查询参数 `v` 与当前 `posterHash` 一致时加 `Cache-Control: public, max-age=31536000, immutable`，否则返回 `Cache-Control: no-cache`；出错时照常 return error，由 errorHandler 输出统一结构。前端用 `src/api/poster.ts` 的 `seriesPosterUrl(seriesId, posterHash)` 交给 `<img>` 加载，不经过 `request()`。

## 剧列表统计与删除回收（ADR 0012）

- `ListSeries`（`dao/series.sql`）：通过 `LEFT JOIN binding_remotes` 统计远端失效绑定数（`dead_binding_count`，`br.status = 'dead'`），统计季绑定异常数（`season_binding_error_count`，合集失效、`last_error` 非空或存在补建失败条目），并通过 `EXISTS` 查询 `season_binding_collections`（`sbc.follow`）判断是否有开着追更的合集季绑定（`following`）。
- 删除剧、季、集（`service/series.go`）全部在显式事务内按自顶向下顺序 `FOR UPDATE` 加锁，阻塞并发的同步写入、单集上传与按季上传，并在级联删除之后显式调用 `binding.Service.DeleteFileSetsInTx` 回收不再被引用的 `file_sets`（不靠数据库触发器，外键 `ON DELETE RESTRICT` 兜底）：
  - `DeleteEpisode`：锁 `episode`（`FOR UPDATE`），**只收集该集上 `season_binding_id IS NULL` 的独立文件绑定的 `file_set_id`**（`ListStandaloneFileSetIDsByEpisode`，绝不回收季绑定槽位引用的文件夹条目 `file_set`），删集后回收。
  - `DeleteSeason`：锁 `season` → 按 `id` 升序锁本季全部 `episodes`（`FOR UPDATE`），收集本季全部独立文件绑定与本季所有文件夹条目的 `file_set_id`（`ListFileSetIDsBySeason`），删季后批量回收。
  - `DeleteSeries`：按 `series` → `seasons (ORDER BY id)` → `episodes (ORDER BY id)` 自顶向下 `FOR UPDATE` 加锁，收集本剧全部独立文件绑定与文件夹条目的 `file_set_id`（`ListFileSetIDsBySeries`），删剧（连同内联海报）后再批量回收。

## 管理界面的同步状态

- 根布局调用一次 `useLatestSyncRun`（`src/hooks/use-sync-runs.ts`），一直每 2 秒轮询最近一次同步（`GET /api/sync-runs/latest`），看到更新的一次同步结束后让剧列表和剧详情（`seriesKeys.list` 前缀）失效。
- 同步列表只在同步页每 2 秒轮询，选中的那次还在运行时它的详情也每 2 秒轮询。
- 手动触发同步在同步开始后返回 202 和它的 ID（toast 提示"已开始同步 #N"）；已有同步在跑时为 409"同步正在进行"，显示在按钮下方。

## 搜索列

- `fulltext` 包在 Go 里生成 tsvector、tsquery 的文本（NFKC + 繁体到简体字形归一 + 小写，中日韩字符串二元切分），不经过 PostgreSQL 的分词器。
- `fulltext.SearchVector` 拼出一季的搜索列，同步写入一部剧时在同一个事务里重算它所有季的搜索列。搜索列里季号只以数字出现在最后，不挪动剧名、原名的位置。
- 分词规则或搜索列的组成改变时，已有的搜索列靠 goose 的 Go 迁移重算，不设版本列：在 `backend/db/migrations` 下编写 Go 数据迁移（如 `00017_rebuild_search_vector.go`），通过 `migrations.GoMigrations()` 传入 `goose.WithGoMigrations`，在 `database.Migrate` 中与 SQL 迁移按版本号统一顺序执行。

## 名称里的季号、集号

- 搜索关键词和弹弹 API `match` 的文件名都用 `naming.Parse`（`internal/naming`）按一张按优先级排列的正则表（`namePatterns`，命名捕获组 `season`、`episode`）认出写明了的季号、集号（`S01E11`、`S01`、`第2季`、`特别篇`、`第11话`、`EP11`），按季号、集号在 SQL 里精确过滤。
- 没有标注的数字（"剧名2"、"Mob Psycho 100"）分不出是标题的一部分还是季号，不拆，交给全文搜索。
- `dandan/service` 的 `SeasonName` 输出的名称（"剧名 第2季""剧名 特别篇"）能被 `naming.Parse` 拆回剧名和季号。

## Jellyfin 适配器的测试

- 用 `httptest` 回放 `testdata/` 里的真实样本；加 `-update` 时从 `e2e/` 环境重新抓取：`go test ./internal/catalog/jellyfin -run TestListSamples -update`（需要先按 `e2e/README.md` 搭好环境）。
- JSON 样本按"路径 + ParentId"命名，海报样本按条目 Id 存成原始图片 `image-<Id>.jpg`/`.png`，回放时 Content-Type 按内容识别。
