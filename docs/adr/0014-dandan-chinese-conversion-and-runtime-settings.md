# 弹弹 API 输出期做字形简繁转换，策略由独立领域持久化

接入动画疯后，同一集里会同时存在简体与繁体弹幕；而在实际播放场景中，部分播放器请求弹弹 API 的 `comment/{episodeId}` 时不传 `chConvert`，另一些播放器则始终显式传 `chConvert=0`，仅靠“未传时回退默认值”无法在服务端统一控制输出字形。同时，管理 API 现有的 `GET /api/settings` 承担全站只读静态配置与源能力引导（被十余个前端组件共用），屏蔽词则作为独立的 `blockword` 领域挂在 `/api/blocked-words`。

我们决定：

1. **简繁转换仅在输出期执行，置于 `danmaku.Merge` 之后，且只做字形转换**：
   - 入库弹幕、管理界面查看弹幕与默认原始导出均保持原文不变；后续扩展的显式合并导出模式（`export?merged=true`，面向本地播放器外挂单份成品 XML）复用同一条合并/屏蔽/简繁转换管线（由 `export` 自身 `dao` 只读查询 `ch_convert_settings`，不跨领域调用 `chconvert.Service`）。
   - 服务端维护四种全局策略（初始为 `follow`）：
     - `follow`（遵循客户端）：按请求的 `chConvert` 参数决定（`0` 不转换、`1` 转简体、`2` 转繁体），未传、为空或非法时不转换；
     - `none`（不转换）、`simplified`（转简体）、`traditional`（转繁体）：**强制覆盖**客户端传入的 `chConvert` 参数。
   - 转换发生在 `danmaku.Merge`（屏蔽词与跨源去重）之后，对全部平台弹幕生效；采用纯 Go OpenCC 仅字形映射（`t2s` / `s2t`），保持 `CGO_ENABLED=0` 静态二进制且不替换地区习惯用词。
2. **简繁转换策略由独立的 `chconvert` 领域存库管理，不混入只读 `/api/settings`**（**已由 [ADR 0018](0018-database-backed-system-settings.md) 替代**：后续全部业务配置迁入数据库，改为统一由升级为完整三层的 `settings` 领域管理 `ch_convert_settings` 与 `/api/settings/ch-convert`，`chconvert` 回归纯计算包，下线 `/api/ch-convert`；上方第 1 条输出期字形简繁转换管线决定继续有效）：
   - 保持 `settings` 领域纯内存只读（`GET /api/settings` 不访问数据库），`blockword` 路由 `/api/blocked-words` 不变。
   - 新增与 `blockword` 对称的轻量领域 `internal/chconvert`（单行表 + `GET` / `PUT /api/ch-convert`，字段 `mode`），由 `dandan.Service.Comments` 在 `errgroup` 中与弹幕、屏蔽词并发读取（多实例改完即生效，无需重启），也不放进静态 YAML 配置，避免与数据库真值源冲突。

## Considered Options

- **仅提供“未传 `chConvert` 时的默认值”，始终尊重客户端显式传参**：现实中不少播放器默认总是传 `chConvert=0`，导致用户在管理界面切换“转简体”后仍不生效，因此改为 `follow` + 三种强制覆盖模式。
- **拉取入库时直接转简体**：落库后无法还原原文，也无法满足需要繁体或原文的客户端，因此放弃。
- **在 `danmaku.Merge` 之前转换（用于简繁跨源去重与屏蔽词跨简繁命中）**：会使同一集在不同转换模式下的去重结果、屏蔽结果和弹幕条数漂移，破坏 `Merge` 的确定性，因此放弃。
- **使用含地区用词替换的转换（`tw2sp` / `s2twp`）**：容易误伤动画台词、专有名词和弹幕梗，因此只做字形转换。
- **扩展 `settings` 领域承载 `PATCH /api/settings` 或取消 `/api/settings` 拆散到各领域**：前者把数据库状态混进原本纯内存的只读配置接口，并让业务领域 `dandan` 依赖非业务的 `settings`；后者会改动十余个前端组件并把首屏单次引导请求拆碎。

## Consequences

- 同一句简繁不同的弹幕跨源不会互去重（**后续已由 ADR 0017 修订**：跨源去重改为在比较键中固定做字形 `t2s` 归一化、不改写输出正文，继续保持 `Merge` 与转换策略无关），简体屏蔽词仍不跨简繁命中繁体弹幕。
- 纯 Go OpenCC 内嵌词典会略微增加编译后的二进制体积，但不引入 CGO 或运行时外部依赖。
- 未来若新增其他仅影响运行期行为的可变全局设置，延续“静态配置归只读 `/api/settings`，可变资源按领域独立存库与路由”的边界。（**已由 [ADR 0018](0018-database-backed-system-settings.md) 修订**：边界已调整为“启动配置留配置文件与环境变量，业务系统设置统一归 `settings` 领域分表存库与在线管理”。）
