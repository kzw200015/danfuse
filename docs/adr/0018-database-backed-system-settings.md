# 业务配置迁入数据库，分表实时查库与源适配器惰性重建

在仅靠静态 YAML/环境变量配置业务参数的阶段，修改过期的 B 站 `SESSDATA`、调整代理、增删 Jellyfin 媒体库或变更弹弹 API 令牌都需要改宿主机配置并重启容器；新用户部署前也必须查阅并手填大量业务环境变量。同时，ADR 0014 曾因当时仅有简繁转换一项运行期可变设置，将其单独放进 `chconvert` 领域并保持 `settings` 为纯内存只读，造成系统设置分散在两套机制与接口中。

我们决定（**本决策显式替代 [ADR 0014](0014-dandan-chinese-conversion-and-runtime-settings.md) 的第 2 条边界决定；ADR 0014 第 1 条关于输出期字形简繁转换管线的决定继续有效**）：

1. **启动配置与系统设置分层，`settings` 升级为完整三层领域，`chconvert` 回归纯计算包**：
   - `server`、`log`、`database` 属于**启动配置**，留在配置文件与环境变量，加载期强制 fail-fast 校验，变更需重启。
   - 其余业务配置（弹弹 API 令牌、目录源、定时同步、季绑定追更、定时拉取、四个远端弹幕源、弹幕文件上传上限）连同既有简繁转换策略统称**系统设置**，全部收口进 `internal/settings` 完整三层领域（`dao` / `service` / `handler`），对外保留 `GET /api/settings` 统一读取，按配置组拆分为 11 个独立 `PUT /api/settings/...` 与 `POST /api/settings/catalog-source/test`，下线旧的 `/api/ch-convert`。
   - `internal/chconvert` 移除数据库三层，回归纯计算包；`dandan.Service` 改由 `settings.Service` 实时读取简繁转换策略，`export` 延续不调用其他领域服务的边界，继续通过自有 `dao` 只读查询 `ch_convert_settings`。
2. **12 张强类型分表存储，零 JSONB，按目录源主子表预留演进**：
   - 复用既有 `ch_convert_settings`（老用户策略零迁移保留），新增 5 张通用单行表（`dandanplay_settings`、`sync_settings`、`follow_settings`、`scheduled_fetch_settings`、`danmaku_file_settings`）、4 张远端源单行表（`source_bilibili_settings`、`source_bahamut_settings`、`source_animeko_settings`、`source_dandanplay_settings`），以及沿用 ADR 0012 主子表与复合外键范式的 `catalog_source_settings` + `catalog_source_jellyfin_settings`（当前以 `CHECK (id = 1)` 守住单活并预留未来多形态/多实例演进路径，以事务级咨询锁 `LockCatalogSource` 串行化启停与保存事务）。
   - 凭据在 PostgreSQL 内明文存储，不引入额外主密钥环境变量，安全边界聚焦于内网数据库访问控制、管理 API 凭据不回传明文与三态更新语义（省略/`null` 保持原值、空串显式清空、非空覆盖）以及请求与错误日志脱敏。
   - 移除 `sync.interval > 0` 与必须启用目录源的强耦合校验，允许独立保存。
3. **无状态设置实时查库，有状态远端弹幕源适配器惰性原子重建**：
   - 上传上限、简繁转换策略、弹弹 API 令牌、同步/追更/定时拉取规则以及轻量无状态的 Jellyfin 目录源，每次使用时直接主键查单行表，不设进程内缓存，天然保证多实例 0 延迟强一致。
   - 四个有状态的远端弹幕源适配器（持有全局限流令牌桶、HTTP 连接池与内存态 `AuthTracker`）由 `internal/app` 的动态管理器按源独立托管：每次通过 `source.Registry` 获取适配器或描述器时实时查库并与上次构造配置结构体值比较，配置未变直接复用原实例；配置变更时在写锁下原子重建并替换（重置该源 `AuthTracker`，锁外调用旧实例 `CloseIdleConnections()`），未变源不受影响，在途请求继续持有旧引用平稳完成。
4. **动态弹弹 API 令牌路由与上下文快照脱敏**：
   - `/dandanplay/api/v2/*` 与 `/dandanplay/{token}/api/v2/*` 统一常驻挂载，每次请求实时查询 `dandanplay_settings.token` 放行或返回 404（均携带 CORS 头），并将当次令牌快照经 `server.SetRedactionHint` 写入请求上下文，供升级后的 `server.Options.PathRedactor(ctx, path)` 复用（未经过中间件的 `/dandanplay/*` 404 路径按需查库，查库故障时保守脱敏非 `api` 首段）。
5. **按行存在判定自动迁移与 `-migrate-only` 隔离**：
   - 建表迁移（`00023`）不在 SQL 中插入默认行，而是由正常启动路径在数据库迁移之后执行 `settings.Service.Bootstrap` 逐组判定目标表是否存在 `id = 1` 行：缺行时对遗留业务配置完成规整与严格校验（非法即 fail-fast 退出）并并发幂等写入（`ON CONFLICT DO NOTHING` / `LockCatalogSource`）；已有行时以数据库为准，不因残留或残缺旧配置阻断启动，仅汇总输出不含敏感值的 `WARN` 日志提醒清理。
   - `-migrate-only` 通过 `config.LoadDatabase` 仅加载数据库配置并执行结构迁移后退出，不提前写入默认行，确保先跑独立迁移容器再启动带旧环境变量主容器的部署方式同样完成无感自动迁移。
6. **后台调度热生效与执行体解耦**：
   - 定时同步、季绑定追更与定时拉取继续复用中心 `background.Manager`，将单次同步、补建与单轮定时拉取投递为独立子任务与常驻调度循环解耦；本机保存相关设置后经装配层注入的非阻塞 `wake` 回调毫秒级重算调度，多实例场景通过最长 1 分钟的兜底复核自动收敛，且不打断在途执行体。

## Considered Options

- **延续 ADR 0014 第 2 条，按领域各自建设置表并分散挂接口**：会导致业务配置散落在 6–7 个领域与接口中，难以统一首屏读取、自动迁移与设置页缓存联动，因此放弃。
- **使用单张 `key-value` / `JSONB` 通用配置表**：会失去 PostgreSQL 列级类型与 `CHECK` 约束、破坏项目一贯的强类型 schema 风格，也不利于按组独立自动迁移和单组查询，因此放弃。
- **在进程内做定时轮询缓存或用 PostgreSQL `LISTEN/NOTIFY` 推送变更**：单行主键读取开销极低（< 1 ms），额外维护缓存失效或监听连接会引入复杂度与多实例一致性盲区，因此放弃；仅对有状态的四个远端源适配器保留按配置结构体值比对的惰性重建。
- **在数据库内对凭据做应用层加密**：要求用户额外管理主密钥环境变量，违背“零额外配置开箱即用”与“老用户无感自动迁移”的目标，因此放弃。
- **在 SQL 迁移中写入默认设置行**：会导致独立 `-migrate-only` 容器提前写满默认行，随后带着旧环境变量启动的主容器误判为已迁移而静默丢失老用户配置，因此改在正常启动的 `Bootstrap` 阶段按行存在判定写入。

## Consequences

- `settings` 成为标准业务领域，允许 `dandan.Service` 调用其读取简繁转换策略；`handler` 仍禁止跨领域导入其他领域 `service`，跨领域读实时设置（上传上限、弹弹 API 令牌）统一经 `internal/app` 注入轻量回调。
- `source.Registry` 的读方法均接收 `context.Context` 以传播数据库查询取消与超时；`server.Options.PathRedactor` 接收 `context.Context` 以复用请求级令牌快照。
- 旧 7 组 YAML 键与 `DANFUSE_*` 环境变量的兼容解析在 `infra/config` 中长期保留以保障老用户跨版本无感升级，同时配置模板 `config.example.yaml` 与部署示例 `compose.yaml` 精简为仅包含启动配置。
- `AuthTracker` 仍保持纯内存态不入库，仅在对应源配置真正变化触发重建时重置。
