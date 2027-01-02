# 季绑定与补建

季绑定分两种，由 `season_bindings.kind` 区分：合集的季绑定（`collection`）在季上绑定一个合集，在后台补建出远端绑定（`remote`），可以追更；文件夹的季绑定（`folder`）保存上传的弹幕文件夹，当场建出文件绑定（`file`）。两种都保存一份**表单**，各集的绑定一律由表单派生，放在季绑定在那一集的**槽位**里（ADR 0010、0012）。都归 `seasonbinding.Service`，槽位里的绑定及文件集由 `binding.Service` 写入与回收。术语（表单、条目、槽位、补建、替换）见 `GLOSSARY.md`，合集与集号规则、弹幕文件见 [`sources.md`](sources.md)。

## 文件

下表是 `service/` 里的文件；`handler/` 里是入口 `handler.go`（`Handler`、`NewHandler`）和同名的 `season_binding.go`、`collection.go`、`folder.go`；`dao/` 与业务功能同名分文件（含 `override.sql`）。

| 文件 | 内容 |
| --- | --- |
| `derive.go` | 三层匹配派生函数 `Derive`（条目覆盖 > 外部 ID 精确匹配 > 自动集号对应） |
| `derive_input.go` | 派生的输入从哪里来：`collectionEntries`、`storedCollection`、`folderEntries`、`episodeSlots`、`episodeSlotsBatch` |
| `override.go` | 条目覆盖类型、格式/撞车校验 `ValidateOverrides`、保存过滤与读写（`loadOverrides`、`replaceOverrides`） |
| `collection.go` | 合集的预览、创建、保存：`listCandidates`、`resolve`、`chooseCandidate`、`saveItems` |
| `backfill.go` | 合集的后台任务、租约、追更的扫描、一轮补建 |
| `folder.go` | 文件夹的预览与事务写入（`applyFolder`、`writeEntries`、`writeFolderSlots`） |
| `folder_upload.go` | 上传文件夹的纯内存路径分组（`groupFolder`）、解析、条目比对与多文件合并 |
| `service.go` | `Service`、构造、错误、预览缓存与共用的取、锁 |
| `season_binding.go` | 不分种类的操作：详情 `Get`、剧详情里的列表 `ListBySeries`、开关追更 `SetFollow`、按种类分派的立即补建 `Backfill`、批量改偏移 `UpdateOffset`、删除 `Delete` |
| `view.go` | JSON：`View`（公共字段含 `overrides`，加 `*CollectionView` / `*FolderView`）、`Detail`、`ItemView`、`OverrideView`、`SlotView`、`Preview`、`Candidate`、`Summary` |

## 数据

- `season_bindings` 公共主表与形态扩展子表（ADR 0012）：
  - `season_bindings` 只保留两种共用的表单列：`season_id`、`kind`（`collection` / `folder`）、标题（`title`）、集号规则（`episode_patterns`）、集号对应（`mapping_from`/`mapping_to`）、默认偏移（`default_offset_ms`，整数毫秒，新建或替换槽位绑定时继承，亦可通过 `PATCH /api/season-bindings/{id}/offset` 批量设定或叠加）、`created_at`，并建立 `(id, kind)` 唯一约束供子表复合外键引用。
  - 没有按季、合集的唯一约束：同一个合集可以在一季绑定多次（ADR 0011），同一个文件夹也可以在一季上传多次。`season_id` 上是普通索引。
  - 合集子表 `season_binding_collections`（主键 `season_binding_id`，复合外键 `(season_binding_id, kind)` 指向 `season_bindings` 级联删除，`CHECK (kind = 'collection')`）：保存 `adapter`、`ref`、可空的 `link`（贴的链接原样保存只用来编辑时预填，空串规整为 `NULL` 以兼容未来无链接合集，合集以 `ref` 为准）、`numbered_by_rule`、`finished`（平台完结标志）、`follow`、`status`、`last_error`、`last_checked_at`、`retry_after`（补建遇限流时的 20 分钟短退避截止时间）。
- 合集条目与文件夹条目各自按 `(season_binding_id, "position")` 唯一。约束采用 `DEFERRABLE INITIALLY IMMEDIATE`，允许一条批量更新语句内交换位置，语句结束时检查唯一性。
- `season_binding_collection_items` 是合集上次列出的结果，不是表单。外键指向 `season_binding_collections (season_binding_id) ON DELETE CASCADE`，主键 `(season_binding_id, ref)`。`saveItems` 每次列出成功后按规范化的 ref 去重、增改，删掉不在了的。`number` 只存平台给的集号，按规则编号的合集为空，读取时再按季绑定现在的集号规则编号；`bangumi_episode_id`（可空正整数，`CHECK (bangumi_episode_id > 0)`）与目录表 `episodes.bangumi_episode_id` 对称存储，用于详情与编辑态本地离线预览还原精确匹配。`last_error`、`last_error_at` 是条目上次补建失败的原因，补建成功、撞上同源约束跳过，以及保存表单或补建派生后条目已转为无需新建/替换状态（如显式忽略、起始集之前、对不上、目录无对应集）时自动清掉。条目的状态读取时现算，不存储。
- 条目覆盖子表 `season_binding_overrides`（ADR 0015）：归入季绑定表单，外键 `season_binding_id` 指向 `season_bindings (id) ON DELETE CASCADE`，主键 `(season_binding_id, entry_key)`，联合 `CHECK` 守住 `entry_key <> ''` 且 `action = 'pin'` 必带 `episode_number >= 0`、`action = 'ignore'` 必为 `episode_number IS NULL`，并建立部分唯一索引 `UNIQUE (season_binding_id, episode_number) WHERE action = 'pin'` 防止同一季绑定内两个手动指定指向同一本地集号。`entry_key` 为稳定条目身份（合集为规范化 `ref`，文件夹为不含文件夹前缀的条目名称），目标保存为本地集号而非内部集 ID。仅在创建或保存表单时自动清理已不在当前有效条目中的过期覆盖（先删后插避免交换目标集号时撞唯一索引）；后台补建与追更只读不删，防止上游临时抖动丢失手工配置。
- 文件夹的表单是 `season_binding_folder_entries`（复合外键 `(season_binding_id, kind)` 指向 `season_bindings` 级联删除，`CHECK (kind = 'folder')`）与统一文件集 `file_sets` / `file_set_files`：
  - 条目名称 `label` 不带文件夹名（子目录名，或去掉扩展名的文件名），唯一约束 `(season_binding_id, label)`。
  - 每个条目独占一个 `file_set`（`file_set_id` 非空且 `UNIQUE`，外键指向 `file_sets` 默认 `RESTRICT`），原始文件由 `binding.Service.CreateFileSetInTx(ctx, tx, files, nil)` 写入 `file_sets` / `file_set_files`（文件按 `(file_set_id, sha256)` 去重，没有加入时间，`uploaded_at` 为 `NULL`）。
- 槽位绑定在 `bindings` 与子表上的列和约束：
  - `bindings.season_binding_id` 外键级联删除，保留槽位唯一约束 `(season_binding_id, episode_id)`。
  - 远端槽位绑定在 `binding_remotes` 建立同源唯一约束 `(episode_id, adapter, ref)`。两步插入写 `bindings` 后写 `binding_remotes`（`ON CONFLICT (episode_id, adapter, ref) DO NOTHING`），撞上时立刻删除刚插入的 `bindings` 行再返回 `ErrSourceBound`；撞上槽位约束是程序错误。
  - 文件槽位绑定彻底取消 `entry_id`，在 `binding_file_sources` 中直接引用对应文件夹条目的 `file_set_id`（外键 `ON DELETE RESTRICT`），标题是条目名称。文件列表、重新解析、卡片上的份数全部由 `binding` 领域经 `file_sets` / `file_set_files` 统一读取（不再跨表读取 `season_binding_folder_entries`）。
- 约束表达不了的跨表规则（远端绑定只由合集的季绑定建出、文件绑定只由文件夹的季绑定建出且 `file_set_id` 属于同一季绑定的某个条目等）由事务代码保证、`testenv.AssertInvariants` 检查（见 [`testing.md`](testing.md)）。

## 派生（三层匹配，ADR 0015）

`Derive(entries, mapping, episodes, overrides)` 是纯函数，全平台合集与文件夹上传共用同一套三层优先级派生。`seasonbinding.ParseItems` / `ParseLabels` 只做去重规范化与基础集号解析、不提前判重，把第 3 层自动集号判重留到 `Derive` 中仅对前两层未消费的条目执行。

- 输入：
  - `Entry.Key` 是用于匹配条目覆盖的稳定条目身份：合集为 `source.CanonicalRef(ref)`；文件夹为不含文件夹前缀的条目名称 `label`。
  - `Entry.Source` 是弹幕源的身份：合集为 `source.CanonicalRef(ref)`；文件夹为 `strconv.FormatInt(fileSetID, 10)`（换文件夹时未对上保存条目的新条目用临时身份 `"new:" + label`，不会与任何槽位相同）。
  - `Entry.BangumiEpisodeID`（可选正整数）与 `Episode.BangumiEpisodeID`（可选正整数）用于第 2 层外部 ID 精确匹配。
  - `Episode.Slot` 是这个季绑定在那一集建出的绑定（`Slot.Source` 对远端绑定为 `source.CanonicalRef(ref)`，对文件绑定为 `file_set_id`）。
  - `Episode.Occupied` 是那一集上别的绑定占用的、这个适配器的弹幕源；只对合集，文件夹为 nil。
  - `overrides` 按 `Entry.Key` 索引，值为 `pin`（指定目标本地集号 `>= 0`）或 `ignore`（显式忽略）；不在当前 `entries` 中的过期覆盖不参与判重也不占用集。
- 三层优先级与让位：
  1. **第 1 层 — 条目覆盖（最高，`matchSource = "override"`）**：
     - `ignore`：直接输出专属状态 `ignored`，不占集、不建绑定；
     - `pin`：同层若有两个及以上不同条目指定同一本地集号，全部撞车条目均标 `unmatched`（原因 `"手动指定的集号重复"`）并置 `HasPinConflict = true`（预览用于标红并禁用保存，创建/保存由请求校验直接返 400）；否则锁定目标本地集号 `N`。
  2. **第 2 层 — 外部 ID 精确匹配（中，`matchSource = "bangumiId"`）**：
     - 仅处理未被第 1 层决定且 `Entry.BangumiEpisodeID > 0` 的条目。
     - 若本季没有任何集带有该 `BangumiEpisodeID`，自然流转至第 3 层（兼容部分集刮削、部分集未刮削的场景）；
     - 若本季目录中有多集拥有同一 `BangumiEpisodeID`，标 `unmatched`（`"目录中有多集使用相同的 Bangumi ID"`），不回退第 3 层；
     - 若合集内有多个未覆盖条目拥有同一 `BangumiEpisodeID`，标 `unmatched`（`"Bangumi ID 重复"`），不回退第 3 层；
     - 若命中唯一本地集号 `N` 但已被第 1 层占用，标 `unmatched`（`"第 N 集已被手动指定"`）；否则锁定 `N`。
  3. **第 3 层 — 自动集号对应（兜底，`matchSource = "auto"`）**：
     - 仅处理前两层未决定的条目（已被第 1 层忽略/手动指定或第 2 层精确匹配消费的条目不再与剩余条目互判自动集号重复）；
     - 无有效整数集号 → `unmatched`（原因原样输出）；剩余条目同序号重复 → `unmatched`（`"集号重复"`）；序号在起点之前 → `beforeStart`；
     - 按 `Mapping` 算出本地集号 `N` 后，若已被第 1 层或第 2 层占用，标 `unmatched`（`"第 N 集已被手动指定"` / `"第 N 集已被 Bangumi 匹配"`）；否则锁定 `N`。
  4. **统一槽位比对**：所有锁定目标本地集号 `N` 的条目统一判断：目录里没有该集 → `noEpisode`；`Occupied` 含该弹幕源 → `alreadyBound`（槽位不动，不算空）；槽位空 → `create`；同源 → `keep`；不同源 → `replace`（`Item.Replaces` 为原槽位）。
- `Result.Empty` 是没有条目对到的槽位，按集号排列：保存表单时删除，补建时留着。
- 汇总（新建、替换、删除、保留各几个）由 `newCandidate` 从 `Items` 和 `Empty` 数出。
- 进入派生的 ref 都经过 `source.CanonicalRef`（键排序、紧凑、数字原样）：适配器列出的条目、`season_binding_collection_items.ref`、`binding_remotes.ref`。否则从 jsonb 读出的文本带空格、键会重排，所有槽位都会被判成替换。规范化的 ref 是合法的 JSON，补建时原样交给适配器的 `Fetch`。
- 输入从哪里来（`derive_input.go`）：
  - 合集的预览、保存、补建用这次列出的合集 `seasonbinding.ParseItems(col, 规则)`；详情与本地编辑预览用 `storedCollection` 把 `season_binding_collection_items`（含 `bangumi_episode_id`）拼回 `source.Collection` 再解析，番剧条目的 `number` 为空时原因写"平台没有给出整数集号"。
  - 文件夹的条目按"季绑定标题 / 条目名称"（`source.LabelSeparator`，和多 P 投稿的"稿件标题 / 分 P 标题"一致）用 `seasonbinding.ParseLabels` 认集号（`folderEntries`），`Entry.Key` 保留不含文件夹前缀的条目名称。API 里文件夹条目的 `label` 也是拼好的名称；库里只存条目名称。新建、换文件夹时标题取这次的文件夹名。
  - `episodeSlots` / `episodeSlotsBatch` 单条查询读出一季（或多季）的全部集（含 `episodes.bangumi_episode_id`）及其绑定（`ListSeasonEpisodeBindings` / `ListSeasonEpisodeBindingsBySeasons`），在同一次 MVCC 快照内同时装配当前季绑定槽位与同适配器其他绑定的占用源。预览和详情在读取时查，保存和补建在写入事务里查。

## 写入

三种写入场景：

| 场景 | 新建 | 替换 | 删除没有条目的槽位 |
| --- | --- | --- | --- |
| 保存表单（包括创建） | ✓ | ✓ | ✓ |
| 补建（合集在后台；文件夹当场完成，即立即补建） | ✓ | ✓ | ✗ |

- 合集保存时，事务里只做删除，新建和替换交给紧接着的后台补建。
- 替换是删掉旧的绑定、新建一个，同一个事务里先 `DeleteSlotsInTx` 再 `CreateRemoteSlotInTx` / `CreateFileSlotInTx`，不挪动原来的绑定，新绑定的偏移归零。
- 加锁：业务短写事务统一使用 `gokit/database` 的语义化事务级咨询锁（命名空间集中在 `internal/locks`），遵循全项目唯一偏序 `Structure (Shared / Exclusive) → SeasonBinding(id) → Binding(id)`：
  - 创建季绑定、批量改偏移、合集补建保存列表或新建槽位持 `LockStructureShared`（日常写入彼此完全并发），再按需持 `LockSeasonBinding(id)`；
  - 保存合集/文件夹表单、文件夹立即补建、删除季绑定、合集补建替换已有槽位（涉及删槽位或级联删绑定及回收 `file_sets`）持 `LockStructureExclusive` → `LockSeasonBinding(id)`，排空在途子写入并与目录删除统一排队，杜绝死锁。
- `binding.Service` 给季绑定与目录领域的事务内方法在 `binding/service/season_slot.go`。调用方开事务并已持对应事务级咨询锁，这些方法只做存在性检查与纯读写：
  - `CreateFileSetInTx(ctx, tx, files, uploadedAt)`：在调用方事务内创建文件集并写入文件（`files` 为空返回错误）。
  - `ReclaimOrphanFileSetsInTx(ctx, tx)`：在已持结构排他锁的删除事务内按反连接回收不再被任何文件绑定或文件夹条目引用的孤儿文件集。
  - `CreateRemoteSlotInTx(ctx, tx, RemoteSlot)`：两步插入 `bindings` + `binding_remotes`；集已被删除时返回 `ErrEpisodeGone`，集上已有同一个弹幕源时删除主表行并返回 `ErrSourceBound`。提交之后调用方调用 `LogFetched`。
  - `CreateFileSlotInTx(ctx, tx, FileSlot)`：插入文件绑定并在 `binding_file_sources` 关联条目的 `FileSetID`，写入由条目文件解析合并后的弹幕（按主键去重）。集上已有别的绑定时照常建（文件没有"同源"）。
  - `DeleteSlotsInTx(ctx, tx, 季绑定 ID, 集 ID)`：在调用方已持结构排他锁与季绑定锁的事务内直接删绑定，弹幕与子表行随之级联删除。

### 合集

- **三种互斥定位与多源消歧（ADR 0016）**：合集表单（预览、创建、保存）支持三种互斥定位方式：① 链接定位（`link` + 可选 `adapter`；编辑已有带链接季绑定且未改链接时默认沿用已保存 `adapter`，避免再次触发共享链接歧义）；② 无链接搜索定位（`link` 为空，传 `adapter` + `workId`，落库 `season_binding_collections.link = NULL`）；③ 编辑保持当前无链接合集（仅编辑预览与编辑保存，`link` 与 `workId` 均空且库中原记录无 `link`，直接复用已保存的 `adapter` + `ref`）。链接未指定 `adapter` 且命中多个可用源时，预览返回 HTTP 200 `{candidates: [], adapters: [{id, name}]}`（不发上游请求），创建与保存返回 400 提示先选择来源。
- **预览与复用**：新建预览与编辑刷新结果写入短时内存预览缓存，缓存键按定位维度隔离（`link:<adapter>:<link>`、`work:<adapter>:<workId>`、`ref:<adapter>:<canonicalRef>`），避免不同源或同一 Bangumi 链接在 Animeko 与弹弹play 之间串缓存；编辑态未要求刷新（`refresh=false`）、未更换作品、未切换适配器且链接与已保存一致（含无链接保持）时直接基于库内已保存条目本地派生；创建/保存后将本次列出的快照短时暂存供紧接的首次补建消费一次并失效对应缓存键。
- **创建**（`CreateCollection`）：
  1. 在事务之外由 `resolve` 识别链接、按 `collectionKind` 选候选（`chooseCandidate`）、列出合集，识别与列出共用 `source.FetchTimeout`。
  2. 事务里拿结构共享锁并确认季仍存在，插入季绑定（支持显式指定 `follow` 与 `defaultOffset`），保存这次列出的结果与 `finished` 状态。
  3. 触发后台补建，返回 201 和详情。补建完成且合集已完结（`finished=true`）、无错误、无限流、非失效且无本地缺集（`noEpisode=0`）时自动关闭追更（`follow=false`）。
- **保存表单**（`SaveCollection`）：
  1. 校验条目覆盖（拒绝格式非法与同层 `pin` 撞车，400）；拿这个季绑定的补建租约（`tryBackfillLease`），拿不到返回 409"正在补建或保存，稍后再试"。持有到写入提交，期间用租约的 ctx。
  2. 由 `resolve` 重新识别链接、选候选、列出合集。删除以这次列出的结果为准，不和预览核对。
  3. 事务（`saveCollectionTx`）：
     - 拿结构排他锁与季绑定锁（`lockSeasonBindingExclusive`）；
     - `SaveCollectionForm` 一步更新表单（标题、集号对应、集号规则、适配器、ref、链接、是否按规则编号，恢复正常状态；换成另一个合集时清掉上次检查时间），`saveItems` 写条目表（含 `bangumi_episode_id`），`replaceOverrides` 仅保留当前合集中有效条目的覆盖（自动清理过期覆盖）；
     - 派生，用 `DeleteSlotsInTx` 删掉 `Empty`。
  4. 释放租约，记一条 `season binding saved`（带删掉的槽位数），触发后台补建，返回详情。

  每次保存都走这一套，不比较表单改没改：没改也能保存，用来清掉补建留下的空槽位。
- **预览**：
  - `PreviewNewCollection` 与 `PreviewCollectionEdit` 按需要命中近期同链接内存预览缓存、本地已保存条目（仅编辑态 `refresh=false` 且链接未变，响应 `fromSavedItems=true`）或经 `listCandidates` 请求远端列出全部候选（`fromSavedItems=false`），各自派生成一组（`collectionPreview`）。
  - 不看 `collectionKind`，不写库。
  - 新建的预览没有槽位；编辑的预览按季绑定现在的槽位派生，`current` 标出 ref 与保存的合集相同的候选。
- **开关追更**（`SetFollow`，`PATCH {follow}`）：不拿租约，不删绑定，打开时触发一次补建。
- 适配器的错误经本包 `sourceAPIError` 转成 400/422/502，选不出候选为 400。

### 后台补建与追更

- `Start` 由 `App.Run` 调用，向中心后台任务管理器（`background.Manager`，见 [`runtime.md`](runtime.md)）注册追更定时扫描任务：
  - 手动触发（创建、保存、立即补建、打开追更）经 `trigger` 向后台任务管理器提交子任务拿到租约，立即在后台开始；不同季绑定的补建互不等待。
  - 立即补建正在补建时返回 409"正在补建"，服务正在关闭时返回 503；创建、保存、打开追更后的触发（`startBackfill`）遇到这两种只记日志。
- 补建是异步的（立即补建返回 202 和详情），而创建绑定、重新拉取一个绑定是同步的：一轮补建的条目数不定、会遇到限流，放进请求里会超时，也需要租约防止同一个季绑定同时跑两轮。
- "补建中"以按季绑定的租约为准（`leases` 表里有没有没过期的 `season_backfill:<ID>`，`database.LeaseSeasonBackfill`），季绑定上不存运行状态。保存表单也持有这个租约，所以保存与补建互斥。
- 一轮补建（`backfill` → `runBackfill`）：
  1. 在事务之外列出合集。失败时不动绑定和条目表：合集不存在标为失效，限流和其他上游错误记下原因，都结束这一轮。
  2. 一个事务里先拿结构共享锁与季绑定锁，`RecordCollectionListed` 更新并读出最新表单，保存列出的条目，然后派生。
  3. 逐个处理"新建"和"替换"的条目（`backfillItem`）：
     - 在事务之外拉取；
     - `saveSlot` 的事务：按是否替换获取结构排他锁（替换）或结构共享锁（新建），再拿季绑定锁并确认季绑定仍存在（没了就结束这一轮）；替换时先 `DeleteSlotsInTx`，再 `CreateRemoteSlotInTx`；清掉条目的失败原因。

     失败的处理：
     - 集被删了（`ErrEpisodeGone`）：跳过这个条目；
     - 撞上同源约束（`ErrSourceBound`）：事务回滚，旧的绑定保留，计入已有同源绑定，另外清掉条目上次失败的原因；
     - 限流：记下原因，结束这一轮；
     - 其他拉取失败：原因记在条目的 `last_error`、`last_error_at` 上（`setItemError`），继续下一个。
  4. 正常结束或因错误、限流结束时，`FinishSeasonBindingCheck` 把上次检查时间写为这一轮的开始时间：补建期间同步进来的集仍算上次检查之后才有的。被关闭服务或丢失租约打断时不写，下一次扫描接着做。结束时记一条 `backfill finished`，记下了错误时为 warn 级别。
- 补建只建出绑定，不重新拉取已经建出的绑定：之后的重新拉取是定时拉取（[`scheduled-fetch.md`](scheduled-fetch.md)），与追更开关、季绑定的租约都无关。
- 追更的扫描调度（`runFollow`）由 `Start` 注册到后台任务管理器（任务 ID `season-binding:follow`），启动时不立即扫描；循环内经注入的纯同步 `loadFollow`（`settings.Service.Follow`）无锁读取内存快照中的追更规则（`scan_interval` 默认 1 分钟、`check_interval` 默认 12 小时），直接等待 `scan_interval` 并监听 `WakeFollow()` 信号（通过订阅 `settings.GroupFollow`，本机保存或他机改库经 `settings:refresh` 刷新时即时唤醒重算，若检测到 `check_interval` 缩短则立即触发一次扫描）；触发 `scan` 时向后台任务管理器提交独立的异步子任务（`season-binding:follow-scan:<seq>`）一次补建一个，不等上一次扫描做完（同一个季绑定靠它的租约不会重复补建），且调度重算不打断已投递的补建执行体。
  - 到期的判定见 `ListDueSeasonBindings`：联合 `season_binding_collections` 查询 `WHERE sbc.follow`（天然跳过文件夹的季绑定），满足从没检查过、满当前检查周期 `check_interval`、季里有晚于上次检查建出的集、或限流短退避已到期。新增集检测使用 `episodes (season_id, created_at)` 索引，不因旧集更新 `bangumi_episode_id` 触发追更；修改旧集 Bangumi ID 并同步后，可在季面板点击「立即补建」即时生效并替换对应槽位。
  - 补建只读取 `season_binding_overrides`，绝不删除覆盖行；被忽略（`ignored`）的条目直接跳过且不影响完结自动关追更。
  - 拿到租约之后用同一条查询按 ID 再确认一次（`scanOne`），列出之后才被检查过的跳过。
  - 文件夹的季绑定没有 `season_binding_collections` 行，扫描不会碰到它。
- 追更时间规则持久化于 `follow_settings` 表，通过 `PUT /api/settings/follow` 在线修改并经 `settings.Subscribe(GroupFollow, ...)` 即时唤醒本机调度，设置接口返回它，前端的追更说明由 `lib/follow.ts` 按它写出。与追更比较的时间（上次检查）和建出的绑定的建出时间都取自应用的时钟（`time.Now()`），不用数据库的 `now()`，测试才能用假时间推进；集的建出时间仍是数据库写入的。

### 文件夹

- 四种写入当场完成，不拿租约，靠事务级咨询锁（创建拿结构共享锁，保存与补建拿结构排他锁与季绑定锁）与另一次写入排队：
  - 创建 `CreateFolder`；
  - 保存表单 `SaveFolder`，不带文件时只改集号规则、集号对应，带文件时换文件夹；
  - 立即补建 `backfillFolder`，由 `Service.Backfill` 按种类分派，返回 200 和详情。
- 有上传的文件时，先在事务之外由 `folder_upload.go` 的 `readFolder` 分成条目（`groupFolder`）、逐份解析并算哈希（`danmakufile.ParseAll`，与在集上上传弹幕文件同一套）。结构不对为 400，有一份解析失败为 422（提示带着它的相对路径），什么都不保存。分组规则与前端的 `groupFolderFiles` 相同：
  - 路径是"文件夹/x.<ext>"或"文件夹/子目录/x.<ext>"，最多两层，文件夹名都相同；
  - 只认 `danmakufile.Extensions()` 声明的扩展名（前端取自 `settings.danmakuFile.extensions`），不分大小写；
  - 子目录合成一个条目，顶层的文件各自一个条目；
  - 条目名称不能重复。
- 事务：
  1. 按偏序拿事务级咨询锁并确认目标存在；创建时插入季绑定（标题为文件夹名），保存时 `UpdateFolderSeasonBinding` 写规则和对应，换文件夹时标题改为新的文件夹名。
  2. `applyFolder` 落实表单：
     1. 定出条目：换文件夹（和创建）时为这次上传的，由 `matchEntries` 按"名称 + 文件哈希的集合"对上保存的条目，对上的沿用条目 ID 与 `fileSetID`，没对上的用临时身份 `new:<名称>`，它不会与任何槽位相同；文件夹名不参与，改名后照样对得上。不换文件夹时为保存的条目。
     2. 派生。
     3. 先用 `DeleteSlotsInTx` 删掉要替换的槽位，以及（立即补建以外）没有条目的槽位。没对上的条目建出的绑定都在这两类里。
     4. 换文件夹时由 `writeEntries` 写条目：先删掉没对上的条目，将 `DELETE ... RETURNING` 返回的文件集 ID 交给 `binding.Service.ReclaimOrphanFileSetsInTx` 回收，沿用的改位置，新的经 `binding.Service.CreateFileSetInTx(..., nil)` 创建 `file_set` 后连同 `file_set_id` 插入条目表。
     5. 新建、替换：从 `file_set_files` 读出并经 `danmakufile.Parse` 解析（这次上传的直接复用已解析结果），用 `CreateFileSlotInTx` 写入；集已被删除时跳过。
  3. 记一条 info 日志（建出、替换、删除的槽位数），返回详情：创建是 201，其余是 200。
- 对不上的条目也保存，以后改了集号规则或集号对应可能就对上了。
- 预览不上传文件，请求带文件夹名和各条目的名称与文件哈希 `{folder, entries:[{label, sha256s}]}`：
  - `PreviewNewFolder` 的条目都是新的；
  - `PreviewFolderEdit` 不换文件夹时省略这两项，按保存的条目和标题算，换文件夹时同样经 `matchEntries` 对上保存的条目。
  - 只有一组，没有合集的字段（`folderPreview`）。
- 份数与合计大小的上限在每次上传请求时经注入的纯同步提供器（`settings.Service.DanmakuFile`）无锁读取内存快照（`season_max_files` / `season_max_upload_mb`，单份仍是 `max_file_mb`，见 `Handler.folderLimits`）。multipart 由 `request.ReadFiles`（保存时 `ReadOptionalFiles`）流式读取，见 [`sources.md`](sources.md#弹幕文件adr-000400120013)。

### 删除

`Delete` 两种一样，不拿租约：一个事务里先拿结构排他锁与季绑定锁（`lockSeasonBindingExclusive`；进行中的补建写入事务先提交，之后补建再也查不到季绑定，随即结束这一轮），删掉季绑定（建出的绑定连同弹幕、合集子表、合集条目表、文件夹条目随外键级联删除），删除语句返回原文件夹条目的文件集 ID（合集为空），`binding.Service.ReclaimOrphanFileSetsInTx` 只回收其中已无引用的文件集。

## 管理 API

```
GET    /api/episode-rules/default
POST   /api/seasons/:id/season-bindings/collection/preview  {link?, adapter?, workId?, episodePatterns, mappingFrom, mappingTo, overrides?} → 预览
POST   /api/seasons/:id/season-bindings/collection          {link?, adapter?, workId?, collectionKind, episodePatterns, mappingFrom, mappingTo, overrides?, follow?, defaultOffset?} → 201 详情
POST   /api/seasons/:id/season-bindings/folder/preview      {folder, entries, episodePatterns, mappingFrom, mappingTo, overrides?} → 预览
POST   /api/seasons/:id/season-bindings/folder              multipart：files + form → 201 详情
GET    /api/season-bindings/:id                             详情
POST   /api/season-bindings/:id/collection/preview          同新建（另支持 refresh） → 预览
PUT    /api/season-bindings/:id/collection                  同新建 → 详情
POST   /api/season-bindings/:id/folder/preview              {folder?, entries?, ..., overrides?} → 预览
PUT    /api/season-bindings/:id/folder                      multipart：files（可省）+ form → 详情
PATCH  /api/season-bindings/:id                             {follow} → 详情
PATCH  /api/season-bindings/:id/offset                      {mode, value, updateDefault?, applyToSlots?} → 详情
POST   /api/season-bindings/:id/backfill                    合集 202、文件夹 200，都带详情
POST   /api/season-bindings/:id/refetch                     {scope?, clear?} → 合集批量重新拉取（归属 binding 领域）：有目标 202、无目标 200，正在重拉 409，文件夹 400
DELETE /api/season-bindings/:id
```

- 电影不支持季绑定：四个新建与新建预览服务方法（`PreviewNewCollection`、`CreateCollection`、`PreviewNewFolder`、`CreateFolder`）经 `ensureTVSeason`（`GetSeasonMeta`）在季存在性校验时一并检查 `series.type`，为 `movie` 时返回 400（`"电影不支持季绑定，请在正片直接绑定"`）；按季绑定 ID 操作的 `GET` / `DELETE` 接口不做类型拦截以兼容历史数据清理。
- multipart 里 `files` 的文件名是以文件夹名开头的相对路径，`form` 是 JSON `{episodePatterns, mappingFrom, mappingTo, overrides?}`（`parseFolderForm`）。集号规则、集号对应与条目覆盖格式由各请求嵌入的 `ruleForm` 在 `Validate` 里解析校验；预览允许同层 `pin` 撞车并标出冲突，创建/保存直接返回 400。
- 种类不符时返回 400，例如对合集的季绑定调用 `/folder`（`getKind`）。
- 剧详情里的 `seasonBindings[]` 是 `View`：两种都有的字段（含 `overrides`），加上合集的（`adapter`、`link`（可空）、`sourceUrl`（可空）、`sourceLabel`、`numberedByRule`、`finished`、`follow`、`status`、`lastError`、`lastCheckedAt`、`running`、`refetching`、`failedItemCount`、`pendingItemCount`）或文件夹的（`entryCount`）。其中 `refetching` 由 `leases` 表查询按季绑定隔离的批量重新拉取租约（`locks.LeaseSeasonBindingRefetch`）得出，与补建租约（`locks.LeaseSeasonBackfill`）相互独立、互不阻塞。
- 详情是 `View` 加 `items`（按补建的语义派生，不删除；每条带 `entryKey`、`matchSource`）和 `emptySlots`；合集的条目带 `lastError`、`lastErrorAt`，文件夹的恒为 null。详情不请求平台。
- 预览是 `{candidates, adapters?, fromSavedItems}`，链接命中多个可用源且未指定 `adapter` 时返回 `adapters` 清单与空 `candidates`；单源或无链接预览省略 `adapters`，每组带 `defaultSelected`（最多一个为 `true`：单候选直接选中、编辑优先 `current`、带分组语义的多候选按单集 `Preferred` > 季号偏好 `0→special/其余→main` > 首位，无分组语义的多候选全为 `false`）、`items`、`removed`（保存后删除的槽位）、`overrides`（本组当前生效的覆盖）、`summary`；合集的 `sourceUrl` 同样可空（适配器返回空串时输出 `null`）。

## 建出的绑定

- `bindings.season_binding_id` 非空的绑定归季绑定管：`binding.Service` 的 `Delete`、`AppendFiles` 对它返回 409（`checkNotBuilt`，提示写明季绑定的名称）；偏移照常能改，远端绑定能重新拉取，文件绑定能重新解析。
- 管理界面上的限制见 [`sources.md`](sources.md#管理界面)。

## 管理界面

- 季面板（`SeasonPanel`）右上角按 `hasSourceCapability(settings, 'collectionLink') || usableSearchSources(settings).length > 0` 控制"绑定合集"入口（加载期间默认保留以免闪烁），并与"上传弹幕文件夹"一起在卡片列表上方展开添加的表单；有 `bangumiSubjectId` 时，若 Animeko 与弹弹play 同时可用，点击「从 Bangumi 绑定」弹出二选一菜单，否则保持单步直达。
- 两种表单各一个文件：`CollectionForm.tsx`（`AddCollectionForm`、`EditCollectionForm`）、`FolderForm.tsx`（`AddFolderForm`、`EditFolderForm`）。
  - 存在可用可搜源时，合集表单顶部展示「粘贴链接 / 搜索源」切换（动画疯有原名时优先预填原名、其余源默认预填剧名，均支持一键在译名/原名间切换，点选作品直接进入合集预览）；粘贴共享链接返回 `adapters` 时在链接框下方呈现来源切换按钮，切源时通过 `previewKey` 立即清空旧源预览避免残留。
  - 编辑在卡片里内联展开，带链接季绑定预填保存的链接与原 `adapter`；无链接季绑定（`link === null`）顶部展示已选作品摘要、`刷新合集`与`更换作品`按钮（不展示空链接输入框），打开即基于已保存条目离线本地预览。合集的编辑默认选中 `current` 的候选。
  - 文件夹选好后由 `groupFolderFiles(files, extensions)`（扩展名取自 `settings.danmakuFile.extensions`）分组（条目名称不带文件夹名，文件夹名单独返回），`hashEntries` 算出各份文件的 SHA-256 发给预览。没有 `crypto.subtle`（用 http://局域网 IP 打开）时用 `@noble/hashes` 兜底。
- 共用的部分在 `SeasonBindingFormParts.tsx`，只接收预览结果和保存：
  - `RuleFields` 是集号规则与集号对应的输入框，`useRuleDraft` 同时管理集号规则、集号对应与条目覆盖（`overrides`）及同层手动指定撞车检测（`pinConflictEpisodes`），编辑态从 `binding.overrides` 回填；
  - `PreviewSection` 是汇总标签（`summaryTags`）、`PreviewTable`（展示匹配来源徽标「Bangumi 匹配」「手动指定」与「已忽略」状态，行内提供「指定集号（含本季已有集快捷选择与非负整数输入） / 忽略 / 恢复默认」控件，同层手动指定撞车行标红并禁用保存；要删的槽位接在表尾）和带确认的保存。
- `useSeasonBindingPreview`（`use-season-bindings.ts`）让预览随表单自动刷新：
  - 查询键按当前表单实例隔离并经防抖（`previewDebounce`，600ms）后请求；在当前表单挂载期间复用同来源与参数的预览缓存（避免来回切源或恢复原作品时闪烁），点「刷新合集」时清除当前前缀缓存，表单卸载时自动清理；同一前缀下重新预览时保留上一次的结果。
  - `current` 为 false（还没防抖完、正在预览、预览失败）时不能保存；保存不比较表单改没改。
  - 有删除或替换时，保存前用确认框逐条列出要删的绑定，并说明替换的集偏移归零。
- 季绑定卡片（`SeasonBindingCard`）两种共用：
  - 卡片上只读地显示集号对应，集号规则和集号对应都在"编辑"里改；`collection.sourceUrl` 为 `null` 时名称渲染为纯文本。
  - 合集另有追更开关、状态、上次检查，以及独立计秒的「补建中 Ns」与「重新拉取中 Ns」（可并行展示）。
  - 合集的季绑定在已建出至少 1 个远端绑定时，宽窄容器均直接外露统一的「重新拉取 ▾」组合按钮（`RefetchSplitButton`）：主按钮一键增量重拉全部建出远端绑定（含空槽位），下拉菜单按失效数条件显示「仅重试失效绑定（N）」与带风险确认框的「清空后重新拉取（N）」。批量重新拉取进行中仅禁用该组合按钮，不阻塞批量偏移、编辑、立即补建或删除；季面板顶部不再提供旧的整季批量重新拉取入口。
  - 删除的确认框写明建出的绑定会连同弹幕一起删除，文件夹另加"上传的文件也一起删除"。
  - `EntryTable` 用 `itemStatusText` 写出各条目的状态，上次失败的以琥珀色写出原因；表下用黄色提示列出 `emptySlots`。
- 季绑定的运行态与生命周期（`useSeasonBindingRuntime`，详情键 `['season-bindings', id]`）只在展开条目表、或合集正在补建 / 批量重新拉取时取详情，内部直读剧详情缓存时间戳并收口追更、补建、批量重拉与删除四项写操作。任一运行态（`running` / `refetching`）为 `true` 时每秒轮询，任一运行态从 `true` 变为 `false` 后自动刷新剧详情；季绑定的列表在剧详情里。
- 写入成功后用 `useWatchSeasonBinding` 把返回的详情放进缓存，合集的轮询随即开始；两种季绑定都另外重新加载剧详情（文件夹的写入当场建出绑定，合集保存时当场删除没有条目的槽位）。

## 测试

- `derive_test.go` 表驱动，不连数据库，覆盖派生的每一种判断。
- 其余季绑定的测试都在 synctest 气泡里（`helpers_test.go` 的 `newSeasonEnv`）：
  - 第 1 季的集按假时间写入建出时间，通过 `testenv.StartBackground` 调用 `seasonbinding.Service.Start` 注册追更扫描任务。
  - `synctest.Wait` 等后台的补建停下，`time.Sleep` 推进追更的扫描和 12 小时的边界（追更的时间规则用 `testFollow`，与配置的默认值一致）。
  - 读结果用 `states`（条目表）、`emptySlots`、`bindings`（库里的全部绑定）。
  - 文件夹的槽位可以由 `env.folder` 直接写入（`testenv.InsertFolderSeasonBinding` 加 `CreateFileSlotInTx`，不经过派生）。
  - 要让写入事务等锁时用 `holdRowLock` 在另一个事务里锁住行，`waitLockWaiters` 等到有连接在等锁。
- `testenv.FakeCollector` 每次拉取在 `Started` 上报弹幕源名字、从 `Release` 收到一次放行；气泡与并发用例的通用写法见 [`testing.md`](testing.md)。
- 路由、参数校验与状态码在 `internal/apitest/season_binding_test.go`。
