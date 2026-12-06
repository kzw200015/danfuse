# 弹幕逐条记录平台与字符串 ID，源适配器按能力拆分

> 扩展 ADR 0004 第 1 条至多格式弹幕文件，并调整弹幕存储模型、弹弹 API 的 `cid` 算法、源适配器接口与配置组织方式。

过去 `danmaku` 表没有 `platform` 列（整条绑定硬绑 `Adapter.Platform()`），`source_id` 是 `bigint`，`source.Adapter` 是 8 个方法的单一大接口，配置文件也把 B 站直接挂在顶层。接入更多视频平台（无合集、无视频时长、非整数弹幕 ID）、外部弹幕库（单次拉取可能返回多个平台的弹幕）和多格式弹幕文件（XML / ASS / JSON 等）时，这些假设全部失效。

我们决定：

1. **`danmaku` 逐条记录 `platform`，`source_id` 改为 `text`**：
   - 增加 `platform text NOT NULL DEFAULT ''`，单平台源由适配器统一填该平台，多平台外部弹幕库按每条弹幕来源分别填写；`Adapter.Platform()` 删除。
   - `source_id` 改为 `text NOT NULL`：有原生 ID 的来源存原始字符串，无原生 ID 的格式或平台由 `danmaku` 包提供的公共指纹函数按弹幕内容（时间、模式、颜色、正文与同批同位序号）生成确定性指纹（如 `"fp:" + hex`），不采用易撞号的行号。
   - 主键改为 `(binding_id, platform, source_id)`，使源内去重与跨源去重键 `(platform, source_id)` 完全对齐。
   - 导出 B 站 XML 时，若 `source_id` 为规范十进制正 64 位整数（不含前导零与 `+`）则原样写出，否则对 `platform || 0x00 || utf8(source_id)` 取 SHA-256 前 8 字节并清零符号位（结果为 `0` 时取 `1`）写出。
   - 弹弹 API 的 `cid` 算法统一改为对 `platform || 0x00 || utf8(source_id)` 取 SHA-256 低 53 位，不保留双路径哈希分支。
2. **多格式上传弹幕文件仍一律无平台（延续 ADR 0004 第 1 条）**：
   - `danmakufile` 改为格式注册表（单集上传按扩展名优先排前、未命中时回退全格式内容探测以保兼容；按季上传文件夹严格按支持扩展名过滤），`file_set_files` 不持久化格式名、重新解析时动态识别，并统一导出允许上传的小写带点扩展名列表给按季上传与前端使用。
   - 无论何种上传格式（包括本身可能带平台前缀的 JSON），落库时 `platform` 一律为 `""`（`PlatformNone`），避免不同格式行为不对称以及篡改文件干扰跨源按 ID 去重。
3. **`source.Adapter` 拆为最小核心接口 + 当前真实需要的可选能力接口**：
   - 核心 `Adapter` 只保留 `ID()`、`Name()`、`Describe(ref)`（`Display.URL` 可空）与 `Fetch(ctx, ref)`（`Fetched.Duration` 可空，每条弹幕自带 `Platform`）。
   - 可选能力按当前真实需求拆为 `LinkResolver` 与 `CollectionAdapter`（均嵌入核心 `Adapter` 接口），并按需通过可选接口上报三态凭据状态（无需凭据、已配置、未配置）；所有能力探测收口在 `source.Registry` 中，业务层不做裸类型断言。暂不为尚未实现的“关键词搜索”预留 `Searcher` 接口或拆分 `CollectionProvider`，仅在表结构上保持兼容（`link` 与 `duration` 可空）。
   - 远端源配置继续采用静态配置文件/环境变量（不入库），统一归组到 `sources:`（如 `sources.bilibili:`，不保留旧顶层 `bilibili:` 兼容别名，且启动时显式拦截非空的旧 `DANFUSE_BILIBILI_*` 环境变量避免容器部署静默失效）；`GET /api/settings` 下发通用的已启用源能力、三态凭据状态（`auth: { configured, detail? } | null`）与支持的文件扩展名，替换原写死的 B 站专属字段。

## Considered Options

- **允许自带平台前缀的上传文件保留 `platform`（并让文件退出跨源按 ID 去重）**：上传弹弹play JSON 等备份时能在播放器里保留来源前缀，但会造成“B 站 XML 无平台、部分 JSON 有平台”的不对称体验，并引入额外的跨源去重例外规则，因此放弃。
- **`cid` 对可解析为 `int64` 的 `source_id` 保留旧大端字节编码**：可让已有 B 站弹幕的 `cid` 值保持不变，但客户端并不跨次持久化 `cid`，不值得永久维护两条哈希分支。
- **维持单一大接口 `source.Adapter` + `Capabilities()` 声明**：每个无合集或非链接适配器都要写大量返回 `ErrUnsupported` 的空壳方法，编译期也不检查关联方法是否成对实现。
- **把远端源配置与凭据迁入数据库并支持 Web UI 动态增删改**：需要额外的加密/脱敏、适配器与限流器热重建及多实例同步，不符合当前单二进制 + 静态配置/环境变量的简洁运维模型。

## Consequences

- `cid` 算法统一后，已有 B 站弹幕在弹弹 API 返回的 `cid` 数值会变化，不影响协议兼容与播放器单次渲染。
- 配置文件里原有顶层 `bilibili:`（`DANFUSE_BILIBILI_*`）迁至 `sources.bilibili:`（`DANFUSE_SOURCES_BILIBILI_*`），升级时需同步更新配置。
- 管理界面改由 `GET /api/settings` 返回的源能力与文件扩展名驱动，后续接入符合既有能力接口的新平台或新文件格式时前端无需修改。
