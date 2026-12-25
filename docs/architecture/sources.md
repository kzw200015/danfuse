# 弹幕源与绑定

源适配器、合集与集号规则、弹幕文件、弹幕存储，以及管理界面的绑定卡片。术语见 `GLOSSARY.md`，相关决策见 ADR 0004、0005、0012、0013、0016、0018。

## 源适配器

- 绑定存的是适配器 ID 加适配器自己的 ref（jsonb），ref 只交给适配器解析：绑定 JSON 里的 `sourceUrl`/`sourceLabel` 一律经适配器的 `Describe` 生成（`binding.Service` 的 `describe`），原始 ref 不对外输出（例外：季绑定条目覆盖中的 `entryKey` 作为不透明表单键对外透出，仅用于前端回传覆盖关系，前端不得解析其内部结构）。
- 源适配器拆分为最小核心接口与按需实现的可选能力接口（`internal/source`），所有能力探测与链接分发都收口在 `source.Registry`，业务代码不做裸类型断言：
  - 核心接口 `source.Adapter`（6 个必选方法）：`ID()`、`Name()`、`Describe(ref)`（`Display.URL` 允许为空串，此时接口输出 `sourceUrl: null`）、`EncodeTarget(ref)` 与 `ResolveTarget(target)`（单集规范 `Ref` 与不透明短字符串目标之间的无状态双向编解码，非法目标返回 `InvalidLink`，原始 JSON `Ref` 绝不对外输出）、`Fetch(ctx, ref)`（`Fetched.Duration` 为 `*int`，`nil` 表示无视频时长；每条 `danmaku.Danmaku` 自带 `Platform` 与字符串 `SourceID`）。没有 `Adapter.Platform()`。
  - 可选能力接口（均嵌入 `Adapter`）：
    - `source.EpisodeLinker`：`ParseEpisodeLink(ctx, link)`（集面板贴链接得到弹幕源 ref）。
    - `source.Collector`：`ParseCollectionLink(ctx, link)`（识别季面板或作品页的链接给出候选）、`ListCollection(ctx, ref)`（按合集 ref 列出条目）、`DescribeCollection(ref)`（生成展示的链接和标签，允许 `Display.URL` 为空串）。
    - `source.SharedLinkMatcher`（嵌入 `Collector`）：`MatchCollectionLink(link)`，无网络本地预认领共享链接，用于多源共享同一链接（如 `bgm.tv/subject/{id}`）时的零请求消歧。
    - `source.Searcher`：`SearchWorks(ctx, keyword)`（按关键词搜索主库作品）、`WorkCollections(ctx, workID)`（按作品展开合集候选供无链接季绑定使用）、`WorkEpisodes(ctx, workID)`（按作品列出可选分集与不透明单集 `Target`）。
    - `source.Authenticator`：`AuthStatus() *AuthStatus` 与 `CheckAuth(ctx) (*AuthStatus, error)`，统一承载凭据三态上报（返回 `nil` 表示无需凭据，否则返回 `Configured`、可选 `Detail` 以及内存态健康状态 `Health`（`""` / `"valid"` / `"invalid"`）与 `CheckedAt`）和经 `POST /api/sources/{id}/auth-check` 的按需探活（纯内存态，不入库）。
  - `source.Registry` 与通知驱动热重载：`Registry` 内置 `atomic.Pointer[[]Adapter]`（读路径纯同步无锁零分配）并提供写时复制的 `Replace(next Adapter) Adapter`：`Get(id)` 取适配器，`GetCollector(id)` 取支持合集的适配器，`GetSearcher(id)` 取支持搜索的适配器，`Descriptors()` 汇总所有已注册适配器的能力清单（`link`/`collectionLink`/`search`）与凭据状态供设置接口使用（均无 `ctx`，`Descriptors` 无 `error`）；`ParseEpisodeLink(ctx, link)` 依次询问实现 `EpisodeLinker` 的适配器，`ResolveCollectionLink(ctx, link, adapterID)` 支持显式指定 `adapterID` 直达该适配器，未指定时先经所有实现 `SharedLinkMatcher` 的适配器无网络预认领（仅纳入无需凭据或凭据已配置的可用源）：命中多个可用源时直接返回 `Adapters` 候选清单（不发上游请求），命中 1 个可用源直达该源，全部认领源均未配置凭据时返回 `AuthRequired`，均未预认领时再走原有逐个询问与分享文本提取 URL 回退；`ResolveLink(ctx, link, adapterID)` 收口集面板统一只读链接解析（未指定 `adapterID` 时优先走 `ParseEpisodeLink` 返回 `episode`，仅在 `InvalidLink` 时回退 `ResolveCollectionLink` 返回 `adapters` 或展开 `collection` 分组，非 `InvalidLink` 错误直接透传；显式指定 `adapterID` 时直达该源展开合集分组）；`CheckAuth(ctx, id)` 收口按需凭据探测。
  - 运行期动态装配（`internal/app/source_manager.go`）：`newSourceRegistry` 启动时直接由初始内存快照构造全部 4 个有状态的远端源适配器（B 站、动画疯、Animeko、弹弹play，零数据库/网络 IO）并注册进 `source.Registry`，随后分别订阅 `settings.Service` 对应配置组（`GroupSourceBilibili` / `GroupSourceBahamut` / `GroupSourceAnimeko` / `GroupSourceDandanplay`）的变更通知：当本机保存或 `settings:refresh` 发现某源配置变化时，同步重建新实例并经 `Registry.Replace` 原地原子替换（重置该源 `AuthTracker`，并对旧实例调用 `CloseIdleConnections()` 释放空闲连接），未变源完全不受影响（保留令牌桶、连接池与健康态），正在进行的在途请求继续持有旧引用平稳完成；同包内通过 `sourceAdapterFactory` 供测试注入假适配器。
  - 源适配器只适用于按 ref 能重新拉取的远端弹幕源，弹幕文件不实现它。
- 合集 ref（`source.CollectionRef`）与弹幕源 ref 是两种类型；合集条目的弹幕源 ref 与单集绑定同一套格式，所以手动绑过的同一个弹幕源能被认出来。
- 集号对应（`seasonbinding.Mapping`）、集号规则（`seasonbinding.EpisodeRule`）、条目的整理（`seasonbinding.ParseItems`）是 `internal/seasonbinding` 根包里的纯计算，不在适配器或 `source` 包里做：
  - 集号规则（ADR 0005）：投稿合集与多 P 投稿的适配器只给出展开到分 P 的条目和标签、标明 `Collection.NumberedByRule`，序号由季绑定上的规则从标签认出。规则是一组正则，取标签里结束得最靠后的集号、一样靠后时取排在前面的正则（`naming.Parse` 仍按表的优先级认，两者只共用正则），季绑定存它的副本；默认规则取自 `naming.EpisodePatterns`（`internal/naming`），即 `naming.Parse` 那张表里带 `episode` 组的写法，再加上认结尾 `/ N` 的一条和认 `/ N 标题`（下级标题以集号开头、隔着空白接标题）的一条，两条分开，便于只删其中一条：标签有两级标题时用 `source.LabelSeparator`（` / `）拼成"上级 / 下级"，越靠后越具体（见 `CollectionItem.Label`），新的源适配器拼标签也要照这个约定。
  - `ParseItems` 先按规范化的 ref 去重（`UniqueRefs`，保存合集的条目时也用它），按规则编号的合集再认出序号；`ParseLabels` 只接收名称、认序号、不去重，结果与名称一一对应（文件夹的季绑定用它，名称为"季绑定标题 / 条目名称"）。两者都不提前标重号，自动集号重复统一由季绑定派生（`Derive`）第 3 层在消费条目覆盖与外部 ID 精确匹配后判定。
- B 站适配器（`internal/source/bilibili`）实现 `source.EpisodeLinker`、`source.Collector` 与 `source.Authenticator`（`Name()` 返回 `"B 站"`；未配置 `sessdata` 时仍照常注册，以未登录身份拉取，并在 `AuthStatus` 给出提示）。链接解析（`bilibili/link.go`）只做字符串分类（短链先跳转一次再分类），集面板与季面板各自决定接受哪些（集面板遇到合集的链接时提示到季面板）。
- 动画疯适配器（`internal/source/bahamut`）实现 `source.EpisodeLinker`、`source.Collector` 与 `source.Searcher`（`ID()` 为 `"bahamut"`、`Name()` 为 `"动画疯"`；免登录，不实现 `Authenticator`，因此 `GET /api/settings` 输出 `auth: null`；默认始终注册）。单集、合集与搜索共用 `api.gamer.com.tw` 的结构化 JSON 接口（支持可选的按源代理 `sources.bahamut.proxy`）：集面板接受 `animeVideo.php?sn=...`、遇到 `animeRef.php?sn=...` 提示去季面板；季面板两种链接都接受，按作品非空分组（本篇、电影、特别篇、中文配音等）拆出候选合集（贴单集链接时把该单集所在分组排首位），由平台直接给整数集号（`NumberedByRule: false`）；搜索调用 `/anime/v1/search.php?kw=<q>`，因上游不识别简体中文且强转日文新字体会失效，不含假名且简转繁有变化时先搜繁体、为空再回退原词（含假名或无变化时直接搜原词），作品标识为十进制 `animeSn`、单集目标为十进制 `videoSn`，作品展开复用 `/anime/v1/video.php?animeSn=...`。弹幕优先使用原生 `sn` 作为 `SourceID`、缺失时回退 `danmaku.Fingerprinter`，`Duration` 为 `nil`（上游仅提供整分钟精度），403 / 拦截页 / 非 JSON / 地区提示归为 `Upstream` 或 `RateLimited`，仅元数据接口明确报告无此动画或授权到期才返回 `NotFound`。
- Animeko 适配器（`internal/source/animeko`）实现 `source.EpisodeLinker`、`source.Collector` 与 `source.SharedLinkMatcher`（`ID()` 为 `"animeko"`、`Name()` 为 `"Animeko"`；免登录，不实现 `Authenticator`，`GET /api/settings` 输出 `auth: null`；默认始终注册）。配置在 `sources.animeko` 下支持 `base_url`（默认 `https://api.animeko.org`）、`rate_limit`（全局请求最小间隔，默认 `200ms`）与可选独立代理 `proxy`。认领 `bgm.tv`、`bangumi.tv`、`chii.in`（含 `www.`）的 `/ep/{episodeId}` 与 `/subject/{subjectId}` 链接：集面板仅接收 `/ep/`（遇到 `/subject/` 返回 `InvalidLink` 提示去季面板）；季面板两种链接都接收（贴 `/ep/` 先经 `/v2/episodes/{id}` 反查所属作品与分组并将该分组排首位），请求 `/v2/subjects/{subjectId}` 仅拆出非空的 `MAIN`（本篇）与 `SPECIAL`（特别篇）候选并忽略 `OP`/`ED`/`MAD`/`OTHER`（均为空归为 `Upstream`），`NumberedByRule` 与 `Finished` 均为 `false`，平台集号优先解析 `ep`、空回退 `sort`、非整数标 `source.NotInteger`，并给每条 `source.CollectionItem` 填 `BangumiEpisodeID`；单集 `Fetch` 先经 `/v2/episodes/{episodeId}` 确认存在性（仅此元数据接口 404 返回 `NotFound`）并解析标题与 `HH:MM:SS`/`MM:SS` 时长，再经 `/v2/danmaku/episodes/{episodeId}/ani` 仅拉取 Animeko 自有弹幕（校验 `status == "READY"`，不接弹弹play 第三方池），原生 UUID 作 `SourceID`（空回退指纹）、`color & 0xFFFFFF` 兼容 `-1` 等 32 位有符号 ARGB、`NORMAL`/`TOP`/`BOTTOM` 映为 `1`/`5`/`4`、全量保留 `quality` 并清洗正文。依 ADR 0016，`Describe` 与 `DescribeCollection` 的 `Display.URL` 均留空（接口输出 `sourceUrl: null`），卡片展示纯文本来源标签，Bangumi 外链统一由目录侧提供。
- 弹弹play 适配器（`internal/source/dandanplay`）实现 `source.Collector`、`source.SharedLinkMatcher`、`source.Searcher` 与 `source.Authenticator`，**不实现 `source.EpisodeLinker`**（`ID()` 为 `"dandanplay"`、`Name()` 为 `"弹弹play"`；始终注册）。配置在 `sources.dandanplay` 下支持 `app_id`、`app_secret`、`with_related`（默认 `true`）、`base_url`（默认 `https://api.dandanplay.net`）、`rate_limit`（默认 `200ms`）与可选独立代理 `proxy`。采用签名模式鉴权（`X-AppId`、`X-Timestamp`、`X-Signature = Base64(SHA256(appId + timestamp + path + appSecret))`），未配置凭据时发起任何上游请求前返回 `AuthRequired`；运行期 HTTP 403 自动置内存健康态 `invalid`，`CheckAuth` 请求 `GET /api/v2/search/adv/config` 探活。合集链接仅认领 Bangumi `/subject/{subjectId}`（忽略 `/ep/`），经 `/api/v2/bangumi/bgmtv/{subjectId}` 反查作品；搜索调用 `/api/v2/search/anime?keyword=<q>`（精准模式，剔除 TMDB 类型），作品展开与单集存在性校验走 `/api/v2/bangumi/{animeId}`（`errorCode == 7` 或缺少分集返回 `NotFound`），按 `episodeNumber` 拆出非空 `MAIN`（纯正整数）与 `SPECIAL`（`S`/`s` 前缀正整数）并过滤 `C` 等其他字母前缀，`NumberedByRule` 为 `false`、`Finished = !isOnAir`；单集 `Fetch` 经 `/api/v2/comment/{episodeId}?chConvert=0&withRelated=<cfg>` 拉取原文弹幕（`PlatformDandanplay`，原生 `cid` 作 `SourceID`，异常回退指纹，`Duration` 恒为 `nil`）；`Describe` 与 `DescribeCollection` 的 `Display.URL` 均留空。
- 只读源辅助与凭据检测接口挂在 `/api/sources` 下（由独立的 `source/handler` 提供，底层经动态 `source.Registry` 无锁获取当前最新适配器实例）：`POST /api/sources/resolve-link`（`{link, adapter?}`）用于集面板统一只读解析单集链接（`kind: "episode"`）、多源共享链接消歧（`kind: "adapters"`）或作品/合集分集展开（`kind: "collection"`）；`POST /api/sources/{id}/auth-check` 按需探测指定源凭据健康状态；`GET /api/sources/{id}/search?q=<keyword>` 返回作品列表，`GET /api/sources/{id}/search/{workId}/episodes` 返回按分组有序的可选分集及不透明单集 `target`；单集绑定创建 `POST /api/episodes/{id}/bindings` 互斥支持 `{url}` 与 `{adapter, target}` 两种形态（所有已注册远端适配器均可按 `{adapter, target}` 创建普通绑定）。
- 源适配器返回 `*source.Error`（带 Kind）：补建、定时拉取、标为失效都按 Kind 分支；管理 API 由各领域 service 内的 `sourceAPIError` 按 Kind 转成 400/422/502，只包装 Err，日志里提示不重复。

## 弹幕存储、表结构与配置

- **绑定主表与形态子表（ADR 0012）**：
  - `bindings` 只保留公共列（`id`、`episode_id`、`season_binding_id`、`kind`、`title`、`offset`、`danmaku_count`、`max_time_ms`、`content_version`、`created_at`），`kind` 区分 `'remote'` 与 `'file'`（不再有 `'link'` 或 `entry_id`），建有 `(id, kind)`、`(id, episode_id, kind)`、`(season_binding_id, episode_id)` 唯一约束、`bindings_episode_id_idx` 与部分索引 `bindings_remote_created_at_idx`（`ON (created_at) WHERE kind = 'remote'`）。
  - `binding_remotes`（主键 `binding_id`）存放远端专属列：`episode_id`、`kind`（`CHECK (kind = 'remote')`）、`adapter`、`ref`、可空的 `duration`、`status`（`active` / `dead`）、非空的 `last_fetched_at` 与 `fetch_attempted_at`；通过复合外键 `(binding_id, episode_id, kind)` 指向 `bindings`（级联删除），并在本表建立同源唯一约束 `(episode_id, adapter, ref)`。两步插入时若第二步撞上同源约束返回 0 行，立即删除刚插入的 `bindings` 主表行再返回 `ErrSourceBound`，不留孤儿主表行。
  - `binding_file_sources`（主键 `binding_id`）存放 `kind`（`CHECK (kind = 'file')`）与 `file_set_id`（外键指向 `file_sets`，`ON DELETE RESTRICT`，建有 `binding_file_sources_file_set_id_idx`），通过复合外键 `(binding_id, kind)` 指向 `bindings`（级联删除）。
- **逐条平台与文本 ID（ADR 0013）**：
  - `danmaku` 表含 `platform text NOT NULL DEFAULT ''` 与 `source_id text NOT NULL`，主键为 `(binding_id, platform, source_id)`，并建有 `danmaku_binding_id_time_ms_idx`（`ON (binding_id, time_ms)`）支撑弹幕游标分页与导出有序读取。单平台适配器统一填入对应 `danmaku.Platform`（如 B 站为 `danmaku.PlatformBilibili`），多平台外部弹幕库按每条来源分别填写，上传的弹幕文件一律为 `danmaku.PlatformNone`（`""`）。
  - 对于没有原生 ID 的平台或文件格式，使用 `danmaku.Fingerprint` / `danmaku.Fingerprinter` 按 `(timeMs, mode, color, text, 同批同位出现序号)` 计算 `"fp:" + hex` 确定性内容指纹，与正整数原生 ID 隔离（禁止使用行号）。
- **配置与设置接口（ADR 0018）**：
  - 四个远端源配置分别持久化于 `source_bilibili_settings`、`source_bahamut_settings`、`source_animeko_settings`、`source_dandanplay_settings`，由 `PUT /api/settings/sources/{bilibili|bahamut|animeko|dandanplay}` 独立保存并经 `settings.Service` 按组订阅通知驱动 `source.Registry.Replace` 同步原子替换热生效；`infra/config` 仅保留遗留 `sources.*` 键的兼容解析供老用户首次启动自动迁库（继续拒绝旧顶层 `bilibili:` YAML 键及非空 `DANFUSE_BILIBILI_*` 环境变量）。
  - `GET /api/settings` 直接查库统一返回各已注册源的 `id`、`name`、`capabilities`、三态 `auth` 以及对应源的非敏感配置（凭据仅输出 `*Configured` 布尔值，代理地址隐藏账密并附带 `proxyHasCredentials` 标记），以及 `danmakuFile`（`extensions` 来自 `danmakufile.Extensions()`，外加 5 项上传上限），并顺手同步本机内存缓存。

## 弹幕文件（ADR 0004、0012、0013）

- 上传的弹幕文件建绑定，不实现 `source.Adapter`。`danmakufile` 纯计算包以格式注册表（`Format` 接口与 `Registry`、`NewRegistry`）组织：每种格式声明名称、`Extensions()`（小写带前导点）与 `Parse(data)`，当前内置 `biliXMLFormat`（`"bilibili-xml"`，`.xml`，调用 `bilifmt.Decode(data, danmaku.PlatformNone)`）与 `dandanJSONFormat`（`"dandanplay-json"`，`.json`，解析弹弹play `comments` JSON，统一产出 `danmaku.PlatformNone`）。
  - `danmakufile.Extensions()` 返回去重并按首次出现顺序排列的支持扩展名清单（传给按季上传、`settings` 接口与前端）。
  - `Parse` / `ParseAll` 按文件扩展名优先将匹配格式排在前面尝试，未命中时回退尝试其余已注册格式的内容探测；第一个成功者胜出，全部失败则返回 `*danmakufile.Error`（不返回部分弹幕）；无论何种格式，解析产出的弹幕一律为 `danmaku.PlatformNone`。
  - 业务在 `internal/binding/service/file.go`（在集上上传的创建、追加文件、重新解析、文件列表）。
- 一条弹幕的字段映射与清洗是 `bilifmt.NewDanmaku`，B 站的 XML、protobuf 与 B 站 XML 弹幕文件共用：正文去掉非法的 UTF-8 字节和 NUL（PostgreSQL 的 text 存不了），以及 XML 1.0 不允许的其他字符（`\x01`–`\x08`、`\x0B`、`\x0C`、`\x0E`–`\x1F`、U+FFFE、U+FFFF，导出的 XML 要能被严格的解析器打开，见 [`export.md`](export.md)），去掉之后正文只剩空白的丢弃。库里在加上这条之前存下的弹幕不清洗。
- **统一文件集（`file_sets` / `file_set_files`）**：
  - 所有上传的原始文件统一存在 `file_sets`（仅保留主键 `id`）与 `file_set_files`（`id`、`file_set_id`、`name`、`sha256`、`size`、`content`、`uploaded_at` 可空；同一文件集内按 `(file_set_id, sha256)` 去重；删除 `file_sets` 级联删除 `file_set_files`）。`file_sets` 与 `file_set_files` 的写入和删除全部归 `binding` 领域所有（`CreateFileSetInTx`、`DeleteFileSetsInTx`）。
  - 单集上传的文件绑定独占一个 `file_set`（`uploaded_at` 写入上传时间），删除独立文件绑定时在事务里先拿结构共享锁与绑定排他咨询锁、校验非季绑定建出（409），删绑定后显式调用 `DeleteFileSetsInTx` 回收其 `file_set`。
  - `file_set_files` 不持久化格式名；重新解析（`Reparse`）时按保存的 `file_set_id` 逐份读出文件并交由 `danmakufile.Parse` 动态探测解析。
- `binding.Service` 的 `describe` 按 `kind` 组装视图：文件绑定的 `status` 恒为 `"active"`、`duration` 和 `sourceUrl` 为 `nil`，`sourceLabel` 写明该文件集的 `file_set_files` 份数；只对一种绑定有效的操作用在另一种上时返回 400。
- 上传的 handler 通过 `app` 注入的纯同步提供器（`settings.Service.DanmakuFile`）无锁读取当前上传上限（保存即生效），再调用 `request.ReadFiles(w, r, limits)`（`internal/infra/httpx/request`，单集上传和按季上传共用；文件可以省略的请求用 `request.ReadOptionalFiles`，上限经 `request.FileLimits` 传入）：它给请求体套上 `http.MaxBytesReader`，用 `MultipartReader` 逐个 part 流式读取，边读边查份数、单份和合计大小（合计或请求体超限返回 413），不落临时文件，也没有 `ParseMultipartForm` 的 1000 个 part 上限；文件以外的普通表单字段（合计最多 1 MB）一并收集成 `url.Values` 直接返回给 handler 解析。文件名取请求里原样的 filename，不像 `Part.FileName` 那样去掉目录（按季上传用它传相对路径）；单集上传由 `danmakufile.ParseAll` 统一取 base name。

### 按季上传

按季上传创建、保存的是文件夹的季绑定，流程、事务和预览见 [`season-binding.md`](season-binding.md#文件夹)（ADR 0010、0012）。这里只说弹幕文件的部分：

- 上传的文件夹由 `seasonbinding`（`folder.go`）按 `danmakufile.Extensions()`（不区分大小写）分组校验、经 `danmakufile.ParseAll` 统一解析并算哈希，在事务内通过 `binding.Service.CreateFileSetInTx(ctx, tx, files, nil)` 创建 `file_sets` 与 `file_set_files`（文件名取 base name，条目内按 sha256 去重，`uploaded_at` 为 NULL），再把 `file_set_id` 存入 `season_binding_folder_entries`。与单集上传共用 `danmakufile.File`、`danmakufile.ParsedFile` 与 `danmakufile.ParseAll`（按季上传时 `File.Name` 是相对路径）。
- 建出的文件绑定由 `binding.Service.CreateFileSlotInTx` 写入：带 `season_binding_id` 并在 `binding_file_sources` 中直接关联条目的 `file_set_id`（彻底取消 `entry_id`），标题是条目名称，弹幕是条目的各份文件合并后的；`binding` 领域不再感知 `season_binding_folder_entries`。
- 文件列表（`ListFiles`）、重新解析（`Reparse`）与卡片上的份数均统一按 `binding_file_sources.file_set_id` 读 `file_sets` / `file_set_files`（`ListFileSetFiles`、`GetFileSetFileContent`）。文件列表里条目的文件没有加入时间，`uploadedAt` 为 null。
- 写入是同步的：带文件的请求前端不设超时（`uploadRequestTimeout`，单集上传、追加文件也是），不带文件的保存用 `slowRequestTimeout`；HTTP 服务也不限整个请求的读写时长，只限制读请求头和空闲连接（见 `server.go`）。

## 管理界面

- 创建绑定、重新拉取由后端当场拉取（最长约 25 秒），`bindings.ts` 里用 `slowRequestTimeout` 放宽超时，界面上用 `useElapsed` 显示已用秒数。
- 集面板（`EpisodePanel`）与独立设置页（`SettingsView`，`/settings`）由 `GET /api/settings` 驱动：设置页按配置组呈现 13 张独立卡片（外观、屏蔽词、弹弹 API、简繁转换、目录源、定时同步与四个远端弹幕源默认展开，定时拉取、季绑定追更与弹幕文件上传上限默认折叠），每张系统设置卡片各自维护脏状态并独立保存、成功后直接刷新全站 `settings` Query 缓存，凭据与代理按三态语义提交；集面板按 `hasSourceCapability(settings, 'link') || hasSourceCapability(settings, 'collectionLink') || usableSearchSources(settings).length > 0` 控制"绑定链接"入口，存在可用可搜源时表单顶部展示「粘贴链接 / 搜索源」切换（动画疯有原名时优先预填原名、其余源默认预填剧名，均支持一键在译名/原名间切换、展开分集点选即绑定）；粘贴链接统一经 `POST /api/sources/resolve-link` 解析——单集链接一步直达拉取绑定，作品/合集链接原地展开可滚动分组列表（共享链接先选源并支持切换、超过 12 条展示本地过滤框、剧集单集附带前往季面板轻提示）。电影正片在 `EpisodePanel` 信息区展示 `BangumiQuickLink`（复用第 1 季 `bangumiSubjectId`，剧头不再重复外链；点「从 Bangumi 绑定」按单源/多源自动只读展开分集），且在正片远端绑定数 `>= 2` 时复用季面板同款「批量重新拉取」组件（`BatchRefetchButton.tsx`，调 `POST /api/seasons/{id}/refetch`）；单集上传与追加文件的 `accept` 取自 `settings.danmakuFile.extensions`。
- 绑定卡片（`BindingCard`）经 `useBindingSourceActions`（`BindingSourceActions.tsx`）持有远端与文件两种弹幕源的写操作状态与命令，由 `BindingCard` 统一负责宽容器平铺按钮与窄容器「更多操作」菜单的渲染；`sourceUrl` 为 `null` 时渲染纯文本，`duration` 为 `null` 时省略时长对比；一个绑定上改动弹幕的变更都带 `bindingKeys.write(id)` 前缀（`use-bindings.ts`），卡片用 `useIsMutating` 在任何一个进行中时禁用其他操作。
- 季绑定建出的绑定（`seasonBindingId` 不为空）和手动的排在同一个列表里，归季绑定管（后端的限制见 [`season-binding.md`](season-binding.md#建出的绑定)）：
  - 卡片右上角是带锁的标签，只写季绑定的名称，点它跳到季面板。集面板把剧详情里这一季的 `seasonBindings` 交给 `BindingCard`，由 `seasonBindingTag`（`season-binding.ts`）按 ID 查出季绑定，给出文字、悬停提示（全名和来源）和季面板的路径；名称取法与季绑定卡片一致（`seasonBindingName`：文件夹的季绑定为文件夹名，合集的季绑定为合集标题、为空时用合集的标签），过长时截断；查不到时只写"季绑定"。
  - 删除按钮的位置换成"在季绑定里改 →"，同样跳到季面板，悬停时说明为什么不能单独删除。
  - 偏移照常能改；远端槽位绑定照常重新拉取、清空后重新拉取；文件槽位绑定只能重新解析，没有追加文件，弹出层里的文件列表是文件集里的文件、只读，没有加入时间（`BindingFilesPopover`）。
- 弹幕文件列表的键 `['binding-files', id]`，弹出层打开时才取。
- 查看绑定的弹幕（`BindingDanmakuDialog`，点卡片上的弹幕条数打开）：`GET /api/bindings/:id/danmaku?fromMs=&after=` 按 `(time_ms, platform, source_id)` 升序分页，每页 200 条，时间未校正，不输出原始 ID（可能超出 JS 的安全整数）；游标为 `{t, p, s}` JSON 三元组经 `base64.RawURLEncoding` 编码的结果，解码时严格校验字段、拒绝未知字段和空 `s`（非法游标返回 400）；`fromMs` 用于跳转，翻页时照传。绑定 JSON 带着 `contentVersion`（插入了新弹幕或替换全部弹幕时加 1）和 `maxTimeMs`（最晚一条弹幕的时间，拖动条的长度），两者与 `danmaku_count` 一样在写入弹幕的事务里维护。前端的无限查询键是 `['binding-danmaku', id, contentVersion, fromMs]`：不论弹幕怎么变的，剧详情重新加载后版本一变就换一份数据，同一个键不会过时，不重新请求。

## B 站适配器的测试

- 平时只回放 `internal/source/bilibili/testdata/` 里脱敏后的样本。测试里假 B 站换掉的是适配器 `http.Client` 的 Transport：各个域名（API、XML 弹幕、短链）的请求都转给它，按 Host 区分接口。
- live 模式请求真实的 B 站，默认关闭，CI 不请求：`go test ./internal/source/bilibili -run TestLive -args -live` 只验证；再加 `-update` 时先清空 `testdata/`，把响应脱敏后写进去（原始响应不落盘，限流、接口异常这类出错的响应不录制）。
- 在改动 B 站适配器之后和里程碑验收时各跑一遍，全部用例约 36 次请求（结束时打印实际次数），靠适配器自己的令牌桶限速；以未登录的身份请求，港澳台限定番剧的用例要求从大陆的网络请求。
- 固定的公开视频列表（集面板的单集、季面板的合集）、脱敏规则见 `live_test.go` 开头，列表只挑内容中性的视频和番剧，状态变了（包括列表里连载中的番剧完结了）就换一个再重新录制。
- 动画疯适配器（`internal/source/bahamut`）、Animeko 适配器（`internal/source/animeko`）与弹弹play 适配器（`internal/source/dandanplay`）均沿用同样的样本回放与 `-live` / `-update` 录制机制（`go test ./internal/source/bahamut -run TestLive -args -live [-update]`、`go test ./internal/source/animeko -run TestLive -args -live [-update]`、`go test ./internal/source/dandanplay -run TestLive -args -live [-update]`）。
