# 业务配置迁入数据库，中心化内存快照与统一通知驱动重载

在仅靠静态 YAML/环境变量配置业务参数的阶段，修改过期的 B 站 `SESSDATA`、调整代理、增删 Jellyfin 媒体库或变更弹弹 API 令牌都需要改宿主机配置并重启容器；新用户部署前也必须查阅并手填大量业务环境变量。同时，ADR 0014 曾因当时仅有简繁转换一项运行期可变设置，将其单独放进 `chconvert` 领域并保持 `settings` 为纯内存只读，造成系统设置分散在两套机制与接口中。

我们决定（**本决策显式替代 [ADR 0014](0014-dandan-chinese-conversion-and-runtime-settings.md) 的第 2 条边界决定；ADR 0014 第 1 条关于输出期字形简繁转换管线的决定继续有效**）：

1. **启动配置与系统设置分层，`settings` 升级为完整三层领域，`chconvert` 回归纯计算包**：
   - `server`、`log`、`database` 属于**启动配置**，留在配置文件与环境变量，加载期强制 fail-fast 校验，变更需重启。
   - 其余业务配置（弹弹 API 令牌、目录源、定时同步、季绑定追更、定时拉取、四个远端弹幕源、弹幕文件上传上限）连同既有简繁转换策略统称**系统设置**，全部收口进 `internal/settings` 完整三层领域（`dao` / `service` / `handler`），对外保留 `GET /api/settings` 统一读取，按配置组拆分为 11 个独立 `PUT /api/settings/...` 与 `POST /api/settings/catalog-source/test`，所有时间字段统一使用整数毫秒（`*Ms`），下线旧的 `/api/ch-convert`；`/api/sources/*` 只读源辅助与凭据探活接口独立归属 `internal/source/handler`。
   - `internal/chconvert` 移除数据库三层，回归纯计算包；`dandan.Service` 通过 `app` 注入的无锁回调 `settings.Service.ChConvert` 读取简繁转换策略，`export` 延续不调用其他领域服务的边界，继续在只读快照事务内通过自有 `dao` 查询 `ch_convert_settings`。
2. **12 张强类型分表存储，零 JSONB，按目录源主子表预留演进**：
   - 复用既有 `ch_convert_settings`（老用户策略零迁移保留），新增 5 张通用单行表（`dandanplay_settings`、`sync_settings`、`follow_settings`、`scheduled_fetch_settings`、`danmaku_file_settings`）、4 张远端源单行表（`source_bilibili_settings`、`source_bahamut_settings`、`source_animeko_settings`、`source_dandanplay_settings`），以及沿用 ADR 0012 主子表与复合外键范式的 `catalog_source_settings` + `catalog_source_jellyfin_settings`（当前以 `CHECK (id = 1)` 守住单活并预留未来多形态/多实例演进路径，以事务级咨询锁 `LockCatalogSource` 串行化启停与保存事务）。
   - 凭据在 PostgreSQL 内明文存储，不引入额外主密钥环境变量，安全边界聚焦于内网数据库访问控制、管理 API 凭据不回传明文与三态更新语义（省略/`null` 保持原值、空串显式清空、非空覆盖）以及请求与错误日志脱敏。
   - 移除 `sync.interval > 0` 与必须启用目录源的强耦合校验，允许独立保存。
3. **中心化内存快照缓存 + 单一 `1m` 兜底刷新 + 锁外统一按组订阅通知**：
   - `settings.Service` 持有不可变内存快照 `atomic.Pointer[Snapshot]`，对外提供完全无锁的同步读 `Current() Snapshot` 及各组轻量无错读方法（不需 `ctx`、永不返回 `error`）；锁边界按职责拆分：读库（单条 SQL `GetAllSettings` 原子查 12 表）完全在锁外执行并通过 `writeGen` 乐观校验防止旧读覆盖刚落库的新写；写更新（`Update*`，远端源使用 `RETURNING` 单往返原子回读）用 `writeMu` 串行写库、用微秒级 `cacheMu` 替换内存快照；订阅通知在释放 `writeMu`/`cacheMu` 后由 `notifyMu` 串行读取最新快照派发，避免持 IO 锁或回调重入死锁。
   - 进程内仅保留唯一 1 个设置刷新后台任务（`settings:refresh`，挂在中心 `background.Manager`，周期 `1m`）：定期调用 `Refresh(ctx)` 重读数据库、按 11 个 `Group` 逐组比对（含 `CatalogSource.Jellyfin.Libraries` 切片等值比对），仅对真正发生变化的组同步触发订阅者；查库失败时记 `ERROR` 日志并保留上次成功快照继续服务。
   - `GET /api/settings` 直接经单条 SQL 查数据库（保证多实例刷新设置页永远看到最新真值），顺手同步本机内存缓存与变化组通知；各 `PUT /api/settings/*` 落库并完成同步通知后直接返回最新内存快照，避免重复全库查询；所有运行期业务路径一律无锁同步读内存快照。
   - `settings.Service` 暴露统一的 `Subscribe(group Group, fn func(Snapshot))`，彻底取代分散的 `On*` 回调，并保证本机 `PUT` 返回 200 时所有下游已完成重载与唤醒。
4. **下游全面回归纯同步无错读取与通知驱动对象重载**：
   - **远端弹幕源适配器（`app/source_manager.go`）**：`source.Registry` 内置 `atomic.Pointer[[]Adapter]`（读路径无锁零分配）与 `Replace(next Adapter) Adapter`（写时复制替换并返回旧实例），`Get(id)`、`GetCollector(id)`、`GetSearcher(id)`、`Descriptors()` 保持纯同步形态（无 `ctx`、`Descriptors` 无 `error`）。`app/source_manager.go` 的 `newSourceRegistry` 启动时直接用初始快照构造全部 4 个适配器注册进 `source.Registry`（零网络 IO），订阅 `GroupSourceBilibili` / `GroupSourceBahamut` / `GroupSourceAnimeko` / `GroupSourceDandanplay` 变更通知，在通知到来时经 `Registry.Replace` 原地原子替换变更源（重置其 `AuthTracker` 并对旧实例调用 `CloseIdleConnections()`），未变源完全不受影响，在途请求持旧引用平稳完成。
   - **目录源（`app/catalog_source.go`）**：由 `app.NewCatalogSourceProvider` 维护 `atomic.Pointer[catalog.Source]`，按初始快照构造并订阅 `GroupCatalogSource` 变更通知原地原子重建或置空，对外暴露纯同步无错 `catalog.SourceProvider`（`func() catalog.Source`）；连接测试媒体库类型 `catalog.Library` 下沉至 `catalog` 根包供适配器与设置层共用。
   - **无状态参数**：`dandan/handler` 令牌校验退化为 `func() string`（零 500 分支），`dandan/service` 简繁策略退化为 `func() chconvert.Policy`，`binding/handler` 与 `seasonbinding/handler` 上传上限退化为 `func() settings.DanmakuFile`，全部业务领域不再直接依赖 `settings/service`。
5. **动态弹弹 API 令牌路由与独立路径脱敏组件**：
   - `/dandanplay/api/v2/*` 与 `/dandanplay/{token}/api/v2/*` 统一常驻挂载，每次请求无锁比对内存快照中的令牌放行或返回 404（均携带 CORS 头）。
   - 路径脱敏由 `dandan/handler` 内的独立组件 `PathRedactor`（接收无锁 `func() string` 令牌回调）实现，保留 `/dandanplay/api/...` 在 `token != "api"` 时不脱敏的边界；`infra/server` 保持纯标准 HTTP 管道语义，`server.New(cfg, logger, mounts, opts)` 由 `app.New` 直接通过 `server.Options{UI, SkipLogPaths, PathRedactor}` 完整组装。
6. **按行存在判定自动迁移与 `-migrate-only` 隔离**：
   - 建表迁移（`00023`）不在 SQL 中插入默认行，而是由正常启动路径在数据库迁移之后执行 `settings.Bootstrap(ctx, pool, cfg, log)` 逐组判定目标表是否存在 `id = 1` 行：缺行时对遗留业务配置完成规整与严格校验（非法即 fail-fast 退出）并并发幂等写入（`ON CONFLICT DO NOTHING` / `LockCatalogSource`）；已有行时以数据库为准，不因残留或残缺旧配置阻断启动，仅汇总输出不含敏感值的 `WARN` 日志提醒清理；最后读取并返回初始完整 `Snapshot` 传入 `app.New`，守住 `app.New` 100% 零 IO 且彻底消除冷启动空快照窗口。
   - `-migrate-only` 通过 `config.LoadDatabase` 仅加载数据库配置并执行结构迁移后退出，不提前写入默认行，确保先跑独立迁移容器再启动带旧环境变量主容器的部署方式同样完成无感自动迁移。
7. **后台调度瘦身与执行体解耦**：
   - 定时同步（`SyncService`）、季绑定追更（`SeasonBinding`）与定时拉取（`ScheduledFetchService`）删掉各自独立的 1 分钟查库兜底轮询与查库错误分支，直接同步读取内存快照，并各自订阅对应配置组调用 `Wake()` / `WakeFollow()`（`SyncService` 订阅 `GroupCatalogSource` + `GroupSync`，`SeasonBinding` 订阅 `GroupFollow`，`ScheduledFetchService` 订阅 `GroupScheduledFetch`）；多实例最长 1 分钟最终一致收敛统一由 `settings:refresh` 驱动通知完成，且不打断在途执行体。

## Considered Options

- **延续 ADR 0014 第 2 条，按领域各自建设置表并分散挂接口**：会导致业务配置散落在 6–7 个领域与接口中，难以统一首屏读取、自动迁移与设置页缓存联动，因此放弃。
- **使用单张 `key-value` / `JSONB` 通用配置表**：会失去 PostgreSQL 列级类型与 `CHECK` 约束、破坏项目一贯的强类型 schema 风格，也不利于按组独立自动迁移和单组查询，因此放弃。
- **每次业务请求直接查库（零进程内缓存）**：虽然多实例 0 延迟强一致，但会把 `ctx` 与 `error` 污染进 `source.Registry`、`catalog.SourceProvider`、`server.Options.PathRedactor`（甚至需要 `redactionSlot` 回传上下文）和三个后台循环各自的 1 分钟查库兜底中，同时在每次弹弹 API 与剧详情请求上产生额外数据库查询与 500 错误分支；相比之下，中心化只读内存快照 + 单一 `1m` `settings:refresh` + 统一按组通知，在保留本机保存 0 延迟生效与 `GET /api/settings` 强一致的同时，让全部下游回归纯同步无错模型，仅付出多实例运行期最长 1 分钟最终一致的极小代价（远满足自托管场景），因此采用。
- **用 PostgreSQL `LISTEN/NOTIFY` 推送变更**：需要独占长连接、处理断线重连与 PgBouncer transaction pooling 兼容性问题，对于极低频变更的系统设置收益远不如 1 分钟轻量定时刷新，因此放弃。
- **在数据库内对凭据做应用层加密**：要求用户额外管理主密钥环境变量，违背“零额外配置开箱即用”与“老用户无感自动迁移”的目标，因此放弃。
- **在 SQL 迁移中写入默认设置行**：会导致独立 `-migrate-only` 容器提前写满默认行，随后带着旧环境变量启动的主容器误判为已迁移而静默丢失老用户配置，因此改在正常启动的 `Bootstrap` 阶段按行存在判定写入。

## Consequences

- `settings` 成为标准业务领域，且全部下游业务领域（含 `dandan.Service` 与各 `handler`）统一经 `internal/app` 注入纯同步无锁回调或通过 `Subscribe` 响应重载，无业务领域直接依赖 `settings/service`。
- 多实例部署下：本机 `PUT /api/settings/*` 即刻同步更新本机缓存并完成下游重载与唤醒；其他实例在管理界面刷新 `GET /api/settings` 时始终看到数据库真值并顺手同步本机缓存，后台路径则经 `settings:refresh` 在最长 1 分钟内自动收敛。
- 数据库短时不可用时，所有无锁读路径（令牌鉴权、日志脱敏、源适配器查找、目录源链接、简繁策略、上传上限）继续依赖上次成功内存快照平稳服务，不产生级联 500；`settings:refresh` 仅记 `ERROR` 日志等待恢复。
- `source.Registry` 与 `server.Options.PathRedactor` 保持纯同步、零 `ctx` 形态；`app.New` 通过传入启动期 `Bootstrap` 产出的初始 `Snapshot` 继续保持 100% 零 IO。
- 旧 7 组 YAML 键与 `DANFUSE_*` 环境变量的兼容解析归属 `internal/settings` 根包长期保留以保障老用户跨版本无感升级（`infra/config` 仅保留启动配置），同时配置模板 `config.example.yaml` 与部署示例 `compose.yaml` 精简为仅包含启动配置。
- `AuthTracker` 仍保持纯内存态不入库，仅在对应源配置真正变化触发重建时重置。
