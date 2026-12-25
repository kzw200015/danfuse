# 弹弹 API

弹弹play 协议的接口，供 jellyfin-danmaku 插件和支持自定义弹幕 API 的播放器使用。只查本地目录，不做上游聚合（ADR 0006）；播放时不向平台现取（ADR 0002）。

## 接口与分工

- 实现从识别、搜索到取弹幕的接口：`match` 按文件名识别到集；`search/episodes` 一步搜到季和集；`search/anime` 搜到季，再用 `bangumi/{bangumiId}` 取集；`comment` 取弹幕；`related` 是给插件的空兼容接口。对外的作品（animeId、bangumiId）就是季，episodeId 就是集。
- `dandan` 是一个领域，分三层：`handler/`（`handler.go` 是入口，`middleware.go` 放 token 校验与 CORS 中间件，路由集中在 `internal/app/routes.go` 注册；`protocol.go` 放各接口共用的协议部分，每个接口一个文件：`search.go`、`bangumi.go`、`comment.go`、`match.go`、`related.go`，请求与响应的结构、转换成协议结构的函数都在里面）只做协议参数转换和响应格式化（type、typeDescription、"第N话"、p、cid、平台前缀）；识别、搜索、取季与取弹幕交给 `service/` 的 `dandan.Service`，它的查询（搜索季、取季和集）在 `dao/queries.sql`，读的是目录的表。
- `dandan.Service` 返回的类型（`dandan.Season`、`SearchResult`、`MatchResult` 等，季的名称与类别由同包 `season.go` 的 `SeasonName`/`kindOf` 算出）是内部结构，不含任何协议格式。
- `Match` 按文件名识别一集：先经同包 `filename.go` 的 `parseFileName`（参考 Anitomy/Anitogo 5 阶段 Token 流架构 + 常见中文字幕组写法）剥离视频扩展名、字幕组标签与媒体发布参数并认出季号、集号与年份；认出集号时按搜索找有这一集的季，未认出集号且未指定季号时尝试匹配电影（固定第 1 季第 1 集）；支持 `" / "` 双语标题拆段与年份消歧，候选唯一且标题（含去末尾季号/年份后的有效查询变体）与剧名或原名规范化后一致时才算确定（`isMatched`）。
- 搜索关键词按 `naming.Parse`（`internal/naming`）认出季号（`S01`、`Season 2`、`2nd Season`、`第2季`、`第二季`、`特别篇`/`Specials`）、集号（`S01E11`、`第11话/集`、`第十一话`、`EP11`）和括号年份，并经 `catalog.NormalizeSearchText` 做 NFKC + 日文新字体/繁转简字形归一 + 小写 + 切词；查询完全在 PostgreSQL 中执行（依托内置 `pg_trgm` 扩展与 `series.search_title`/`search_original_title`、`seasons.search_title` 及对应表达式 GIN 索引）：主路径 `SearchSeasonsMain` 按精确/前缀/子串（带词边界与数字边界守卫）/多词全命中检索并排序（年份命中 → 匹配等级 → 字段档位 → 整词边界 → 覆盖率 → 字段长度 → 剧级绑定优先 → 年份降序 → 剧 ID → 同剧季号升序、特别篇最后）；主路径 0 命中且存在无空格 ≥ 4 字符变体时由 `SearchSeasonsFuzzy` 直接调用 `pg_trgm` 原生 `%`/`<%` 运算符做容错兜底（按整串相似度、滑窗相似度降序排序，并守卫数字序列一致）。`search/episodes` 与 `search/anime` 共用此搜索，`search/anime` 支持 `type`（`tvseries`/`tv`/`web`、`tvspecial`/`ova`、`movie`）与 `tmdbId` 过滤，`search/episodes` 的 `episode` 参数优先于关键词里的集号；按集号过滤时只返回有这一集的季，每季只带这一集（`Season.EpisodeCount` 仍是总集数）。
- 取弹幕时 `dandan.Service.Comments` 同时（errgroup）向 `binding.Service.EpisodeTracks` 要这一集各绑定的弹幕（`[]danmaku.Track`，每条 `danmaku.Danmaku` 自带 `Platform` 与 `SourceID`，没有额外的 `danmaku.Item` 包装）、向 `blockword.Service.Blocklist` 要一份编译好的屏蔽词（`danmaku.Blocklist`）；随后交给 `danmaku.Merge` 先去掉正文命中屏蔽词的，再做校正、按 `(platform, source_id)` 精确去重，以及按 `(归一化繁转简比较键, 位置组)` 的跨源 1 对 1 窗口配对去重（按原生平台 > 聚合平台 > 弹幕文件、同级按 `BindingID` 升序依次合入，位置分滚动组/顶部/底部三组，有效字符 ≤ 3 为 2.5 秒、其余 5 秒，保留胜出方原字形，见 ADR 0017）；合并完成后直接无锁同步读 `settings.Service.Current().ChConvert`（原 `chconvert` 持久化层已收口至 `settings` 领域、`/api/ch-convert` 已下线，见 ADR 0018），结合客户端 `chConvert` 参数算出最终模式（`follow` 遵循客户端，未传/非法时不转换；`none`/`simplified`/`traditional` 强制覆盖客户端参数），按纯 Go OpenCC `t2s`/`s2t` 字形映射（见 ADR 0014）对正文转换。校正是 `danmaku.Correct`，与导出共用同一条规则（见 [`export.md`](export.md)）。`EpisodeTracks` 用一条查询直接从 `danmaku` 行读出这一集所有绑定落库的弹幕及其逐条 `platform`（不再反查源适配器注册表；弹幕文件一律为无平台）。`Blocklist` 每次都读表，内容与上次编译时相同就复用编译结果（`atomic.Pointer`），否则重新编译，所以改了屏蔽词（包括在别的实例上改的）下次取弹幕就生效；输出时 `dandan/handler/comment.go` 按每条弹幕的 `Platform` 映出协议用户前缀（`bilibili` → `[BiliBili]`、`bahamut` → `[Gamer]`、`animeko` → `[Animeko]`，`dandanplay` 与无平台均不加前缀，由下游插件归入"弹弹"），并用统一算法现算 `cid`（对 `platform || 0x00 || UTF-8(source_id)` 取 SHA-256 前 8 字节大端并保留低 53 位，为 0 时取 1；因此 `dandanplay` 与无平台弹幕文件的 `cid` 天然隔离），不存储。
- 屏蔽词的匹配规则在 `danmaku/blocklist.go`：关键词与正文都按基础文本归一化（NFKC、去掉所有空白、ASCII 小写，不做简繁转换）后看是否包含，全部正则合成一条、对原始正文匹配。屏蔽只作用于弹弹 API 与合并导出的输出，保存的弹幕、原始导出和管理界面查看绑定的弹幕都不受影响。

## 响应格式

- 按官方 Swagger 的结构输出，不用 `response` 包：`comment` 只有 `{count, comments}`，其余为 ResponseBase 加数据字段。
- Swagger 里的字段一个不少，目录里没有的信息输出零值：不可空的为 false、0，列表任何时候都是 `[]`，其余为 null。
- 业务上的空返回 200 加空列表；`bangumi` 找不到作品时返回 200、`success:false`、`errorCode:404`、`bangumi:null`。
- 服务端故障时 `dandan` 的 handler 自己返回 500 和弹弹play 结构的响应体（`comment` 为 `{"count":0,"comments":[]}`，不加 `success`、`errorCode`），不交给 errorHandler，并调用 `response.LogServerError` 记日志；前缀下路由不匹配的 404、405 仍走全局处理。

## 路由与实时令牌脱敏

在 `internal/app/routes.go` 的 `registerDandan` 里挂在 `/dandanplay` 下，由 `app` 注入纯同步无锁读取函数 `settings.Service.DandanplayToken`（`func() string`）给 `dandanhandler.NewHandler`（遵守 `handler` 不跨领域导入其他领域 `service` 的边界）：

- 同时常驻挂载 `/dandanplay/api/v2`（挂 `RequireNoToken` 中间件）与 `/dandanplay/{token}/api/v2`（挂 `RequireToken` 中间件），每次请求无锁比对内存快照中的令牌（零数据库查询、零 500 错误分支）：
  - 当前令牌为空时仅放行 `/dandanplay/api/v2/*`，带令牌段路径交由 `server.NotFound` 返回 404；
  - 当前令牌非空时仅放行 `/dandanplay/{token}/api/v2/*` 且与路径段常数时间比对一致，无令牌路径或错误令牌路径均交由 `server.NotFound` 返回 404；
  - 本机在线保存新令牌后立即切换生效、旧地址立即返回 404，无需重启；多实例经 `settings:refresh` 最迟 1 分钟自动收敛。
- `CORS`（带 Origin 的请求回 `Access-Control-Allow-Origin: *`，允许 GET、POST（`match`），预检回显请求头）挂在 `/dandanplay` 外层，保证未命中子路径与令牌不匹配的 404 也携带 CORS 头；Gzip 仅挂在两个 `api/v2` 子路由组上，管理 API 不加。
- 路径脱敏独立于 `dandan/handler`，由 `internal/app/redactor.go` 的 `DandanPathRedactor` 实现并经 `Handlers.PathRedactor` 装配进 `server.Options.PathRedactor`（签名 `func(string) string`）：无锁读取 `settings.Current().Dandanplay.Token`，非 `/dandanplay/` 路径零开销原样返回；配置了令牌时脱敏 `/dandanplay/<token>/...` 首段（`/dandanplay/api/...` 在 `token != "api"` 时保留原样，字面量 `token == "api"` 时同样脱敏首段），确保请求日志在任何状态（包括数据库短时不可用期间）下都不泄露令牌。

## 测试

HTTP 测试在 `internal/apitest/dandan_test.go`（搜索、识别、取季的规则由 `internal/dandan/service/service_test.go` 覆盖，合并弹幕由 `internal/binding/service/danmaku_read_test.go` 覆盖）：

- 插件不调用的 `search/anime`、`bangumi`、`match` 按官方 Swagger 的结构断言完整 JSON；`TestSearchAnimeBangumiComment` 检查三步的 ID 前后衔接、两条搜索路径列出的集相同（`dandanPost` 发 `match` 的 POST；名称的解析规则在 `naming` 包的 `TestParse` 单独测）。
- 插件契约测试按 jellyfin-danmaku 插件实际的调用方式重放请求（`pluginGet` 跨域、带 `Accept-Encoding`，关键词不做 URL 编码、按浏览器的规则转义），按插件的读法断言（`pluginMatch` 取 `animes[0]`，按"集号 − 首集标题里第N话的 N"取集；`pluginComments` 把 `p` 按逗号拆成时间、模式、颜色、用户，按用户名前缀分来源）。
- 目录用 `syncCatalog` 经一次真实的同步写入，绑定与弹幕在同步之外用 SQL 补写（`newCommentServer`）。
