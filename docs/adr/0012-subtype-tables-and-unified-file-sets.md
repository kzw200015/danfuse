# 绑定与季绑定拆分子表，上传文件统一为文件集

> 替代 ADR 0004 第 2 条的表结构决定，以及 ADR 0010 中“合集条目、文件夹条目与 `binding_files` 各自独立建表、文件绑定持 `entry_id`”的存储决定；ADR 0004 第 1 条（弹幕文件一律无平台）与 ADR 0010 的表单/槽位业务语义继续保留。

随着弹幕来源向更多视频平台、外部弹幕库与多格式弹幕文件扩展，旧表结构暴露出两个核心问题：`bindings` 与 `season_bindings` 靠 `kind` + 巨型 `CHECK` 塞入两套互斥列，扩展新来源形态或调整可空性时耦合极重；用户上传的弹幕文件被拆在 `binding_files` 与 `season_binding_entry_files` 两张结构几乎相同的表里，`binding` 领域不得不借 `bindings.entry_id` 跨表读取 `seasonbinding` 的文件表。

我们决定：

1. **绑定与季绑定改为“公共主表 + 按形态拆扩展子表”**：
   - 底层来源形态收敛为**远端（`remote`，替代 `link`）**与**文件（`file`）**两种，季绑定对应**合集（`collection`）**与**文件夹（`folder`）**两种；链接、未来可能增加的搜索等只是远端源的发现方式，不引入新的 `kind`。
   - `bindings` 只保留公共列（归属集、槽位归属 `season_binding_id`、`kind`、标题、偏移、落库弹幕统计与创建时间），并单独为 `episode_id` 建索引（原 `UNIQUE (episode_id, adapter, ref)` 迁出后补齐）；远端扩展拆入 `binding_remotes`（含 `adapter`、`ref`、可空的 `duration`、状态、拉取时间、建出时间索引，以及同源唯一约束 `(episode_id, adapter, ref)`），文件扩展拆入 `binding_file_sources`（仅含 `file_set_id` 并为其建索引以支撑外键 `RESTRICT` 检查）。迁移同步清理旧索引 `bindings_link_created_at_idx`。
   - `season_bindings` 只保留公共表单（`season_id`、`kind`、标题、集号规则、集号对应）；合集扩展拆入 `season_binding_collections`（`link` 改为可空，以兼容未来无链接的搜索合集）与 `season_binding_collection_items`，文件夹条目拆入 `season_binding_folder_entries`。
   - 子表通过复合外键 `(id, kind)`（`binding_remotes` 含 `episode_id`）指向主表并在子表加 `CHECK (kind = ...)`，在数据库层守住类型一致与同源约束。
2. **上传文件统一抽象为 `file_sets` + `file_set_files`，彻底取消 `entry_id`**：
   - `file_sets` 保存文件组与份数 `file_count`，`file_set_files` 保存每份原始文件（`uploaded_at` 可空，兼容按季上传无加入时间）。
   - 单集文件绑定独占一个 `file_set`；文件夹季绑定的每个条目独占一个 `file_set`（`UNIQUE`），其槽位建出的文件绑定在 `binding_file_sources` 中直接引用该条目的 `file_set_id`。
   - `binding` 领域从此只读写 `file_sets` / `file_set_files`，不再感知 `season_binding_folder_entries`；季绑定的派生也直接以 `file_set_id` 作为文件夹条目的弹幕源身份。
3. **落库弹幕保持绑定 1:1 独占，`file_sets` 采用纯 Go 事务显式回收**：
   - 每个绑定独立持有自己的 `danmaku` 行，不跨绑定共享弹幕或拉取状态，避免引用计数与并发修改串台。
   - `file_sets` 不使用数据库触发器清理，沿用 `images` 表的做法，由 `binding` 领域统一负责写入与删除；在所有删除与替换事务（删绑定、删季绑定、换文件夹、删集/季/剧）里显式回收不再被引用的 `file_set`（`catalog` 与 `seasonbinding` 均调用 `binding` 提供的事务内方法），外键默认 `RESTRICT` 防止误删在用文件集，并由 `testenv.AssertInvariants` 守住无孤儿行。`catalog` 删集、删季、删剧及 `seasonbinding` 删季绑定/换文件夹须在事务内先获取全局结构排他咨询锁（`database.LockStructureExclusive`），排空持共享锁的并发上传与写入，避免留下孤儿 `file_set`。

## Considered Options

- **继续使用单表 + `kind` + `CHECK`（旧 ADR 0004 的做法）**：我们在旧版这样做过，但新增形态与可空约束后 `bindings` 和 `season_bindings` 迅速膨胀为难以维护的宽表，因此放弃。
- **保留单表、把专属字段塞进 JSONB**：表数量更少，但同源唯一约束、定时拉取窗口索引、状态与追更查询都会退化为表达式索引或应用层逻辑。
- **彻底拆掉 `bindings` 主表，分为 `remote_bindings` 与 `file_bindings`**：`danmaku` 无法用单一外键关联，单集排序、槽位唯一、导出与合并都会加倍复杂。
- **引入独立可共享的 `sources` 实体（N:1 跨绑定共享弹幕）**：需要管理源的生命周期、引用计数、孤儿回收以及清空重拉对多绑定的并发影响，收益远小于复杂度。
- **使用 PostgreSQL `AFTER DELETE` 触发器自动回收 `file_sets`**：虽然能覆盖所有级联删除路径，但会在纯 SQL/Go 显式事务的架构里引入隐式副作用；改为在 Go 事务里显式回收，行为更直观可控。

## Consequences

- 删集（`DeleteEpisode`）时只回收该集上**独立文件绑定**（`season_binding_id IS NULL`）拥有的 `file_set`，绝不删除槽位绑定引用的文件夹条目 `file_set`；删季、删剧时一并回收范围内的独立文件绑定与文件夹条目的 `file_set`。
- “每个主表行恰好有一条对应子表行”以及“合集季绑定只建远端绑定、文件夹季绑定只建文件绑定”等跨表不变量由事务代码保证、由 `testenv.AssertInvariants` 检验。
- 管理 API 中绑定的 `kind` 同步由 `"link"` 改为 `"remote"`，`duration` 与 `sourceUrl` 均改为可空；合集季绑定的 `link` 与 `sourceUrl` 同样改为可空。
