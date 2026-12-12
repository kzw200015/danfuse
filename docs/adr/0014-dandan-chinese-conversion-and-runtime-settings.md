# 弹弹 API 输出期做字形简繁转换，默认策略由独立领域持久化

接入动画疯后，同一集里会同时存在简体与繁体弹幕，而部分播放器请求弹弹 API 的 `comment/{episodeId}` 时不传 `chConvert`。同时，管理 API 现有的 `GET /api/settings` 承担全站只读静态配置与源能力引导（被十余个前端组件共用），屏蔽词则作为独立的 `blockword` 领域挂在 `/api/blocked-words`。

我们决定：

1. **简繁转换仅在弹弹 API 输出期执行，置于 `danmaku.Merge` 之后，且只做字形转换**：
   - 入库弹幕、管理界面查看弹幕与 XML 导出均保持原文不变。
   - 弹弹 API 按 `chConvert` 查询参数决定是否转换（`0` 不转换、`1` 转简体、`2` 转繁体）；未传、为空或非法时回退到服务端默认策略（初始为 `0`），显式传入 `0` / `1` / `2` 时尊重客户端。
   - 转换发生在 `danmaku.Merge`（屏蔽词与跨源去重）之后，对全部平台弹幕生效；采用纯 Go OpenCC 仅字形映射（`t2s` / `s2t`），保持 `CGO_ENABLED=0` 静态二进制且不替换地区习惯用词。
2. **默认简繁转换由独立的 `chconvert` 领域存库管理，不混入只读 `/api/settings`**：
   - 保持 `settings` 领域纯内存只读（`GET /api/settings` 不访问数据库），`blockword` 路由 `/api/blocked-words` 不变。
   - 新增与 `blockword` 对称的轻量领域 `internal/chconvert`（单行表 + `GET` / `PUT /api/ch-convert`），由 `dandan.Service` 读取（多实例改完即生效，无需重启），也不放进静态 YAML 配置，避免与数据库真值源冲突。

## Considered Options

- **拉取入库时直接转简体**：落库后无法还原原文，也无法满足需要繁体或原文的客户端，因此放弃。
- **在 `danmaku.Merge` 之前转换（用于简繁跨源去重与屏蔽词跨简繁命中）**：会使同一集在 `chConvert=0` 与 `chConvert=1` 下的去重结果、屏蔽结果和弹幕条数随客户端请求参数漂移，破坏 `Merge` 的确定性，因此放弃。
- **使用含地区用词替换的转换（`tw2sp` / `s2twp`）**：容易误伤动画台词、专有名词和弹幕梗，因此只做字形转换。
- **扩展 `settings` 领域承载 `PATCH /api/settings` 或取消 `/api/settings` 拆散到各领域**：前者把数据库状态混进原本纯内存的只读配置接口，并让业务领域 `dandan` 依赖非业务的 `settings`；后者会改动十余个前端组件并把首屏单次引导请求拆碎。

## Consequences

- 同一句简繁不同的弹幕跨源不会互去重，简体屏蔽词也不会命中繁体弹幕；这是为换取 `Merge` 与请求参数无关所接受的代价。
- 纯 Go OpenCC 内嵌词典会略微增加编译后的二进制体积，但不引入 CGO 或运行时外部依赖。
- 未来若新增其他仅影响运行期行为的可变全局设置，延续“静态配置归只读 `/api/settings`，可变资源按领域独立存库与路由”的边界。
