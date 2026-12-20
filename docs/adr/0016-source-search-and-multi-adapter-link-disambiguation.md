# 源适配器引入搜索能力、多源链接消歧与无链接展示约定

> 扩展 ADR 0013 第 3 条的源适配器能力模型，并落地 ADR 0012 预留的无链接季绑定与单集绑定结构。

接入弹弹play 开放弹幕网络时，原有「一切发现均走网页链接、注册表由首个认领者独占」的假设遇到三个现实冲突：其一，弹弹play 没有面向浏览器的作品或分集网页，也没有按 Bangumi Episode ID 反查单集的接口；其二，弹弹play 原生支持按 Bangumi Subject ID 查询作品，与已认领 `bgm.tv/subject/{id}` 的 Animeko 共享同一组链接；其三，Bangumi 页面本身是番剧索引而非弹幕来源站点，将其作为弹幕源卡片的跳转外链会混淆来源归属。

我们决定：

1. **引入 `source.Searcher` 可选能力接口，采用结构化无链接定位**：
   - 源适配器可按需实现搜索能力（按关键词搜索作品、按作品展开分集），能力声明经 `GET /api/settings` 下发，管理 API 提供只读搜索接口（`GET /api/sources/{id}/search` 与 `GET /api/sources/{id}/search/{workId}/episodes`）。
   - 季绑定预览、创建与保存支持互斥的两种定位方式：真实网页链接（`link` + 可选 `adapter`），或无链接的结构化定位（`adapter` + 作品标识，落库 `season_binding_collections.link = NULL`；编辑已有无链接季绑定时直接沿用已存 `adapter + ref`）。
   - 单集绑定支持提交网页链接（`url`）或搜索分集给出的结构化目标（`adapter` + 不透明 `target`）；弹弹play 不实现 `LinkResolver`，仅实现 `Adapter`、`CollectionAdapter`、`Searcher` 与 `AuthReporter`/`AuthChecker`。
2. **共享链接由用户显式选源，而非首个认领者独占**：
   - `source.Registry` 允许多个适配器认领同一 URL（如 `bgm.tv/subject/{id}` 同时被 Animeko 与弹弹play 认领）；请求显式指定 `adapter` 时直达该适配器，未指定且命中多个当前可用适配器时，不并发请求全部上游，而是返回候选适配器列表交由用户在界面二选一后再发单次请求。
   - 凭据未配置的适配器仍保持注册（保证历史绑定可读与设置页可展示状态），但目录内的搜索入口与多源链接消歧仅纳入当前可用的源，不打扰未配置用户。
3. **番剧索引链接不作为弹幕源卡片外链**：
   - 仅借助第三方元数据站（如 Bangumi）作索引、自身没有独立播放/弹幕网页的源（弹弹play 与 Animeko），其 `Describe` 与 `DescribeCollection` 的 `Display.URL` 一律留空，卡片展示纯文本来源标签；Bangumi 跳转统一由目录侧的 Bangumi 外链承担。

## Considered Options

- **为无网页源定义内部伪协议字符串（如 `dandanplay:17617`、`dandanplay:bgmtv:400602`、`dandanplay:ep:176170001`）复用纯 `link` 表单**：后端接口改动最小，但会把内部编码暴露给用户、违背 ADR 0012 将 `link` 设为可空的初衷，且无法优雅处理多个源共享真实 `bgm.tv/subject/{id}` 链接的场景，因此放弃。
- **共享链接命中多个适配器时并行请求所有匹配源并合并候选列表**：用户可少点一次选择，但每次绑定都会白白向未选平台发额外请求，且任一上游超时或限流都会拖慢甚至打断正常绑定，因此放弃。
- **让弹弹play 适配器额外调用 Bangumi 官方 API 反查单集以实现 `LinkResolver`**：可让单集表单也支持贴 `bgm.tv/ep/{id}` 选弹弹play，但会引入对 `api.bgm.tv` 的额外外部依赖，且两站分集/特别篇编号偶有差异会导致错绑，收益不抵复杂度，因此放弃。
- **将 Bangumi `subject`/`ep` 链接保留为 Animeko 或弹弹play 的 `Display.URL`**：点弹幕源卡片却跳转到与弹幕托管无关的 Bangumi 页面，在同时绑定 Animeko 与弹弹play 时更易造成混淆，因此统一留空。

## Consequences

- `season_binding_collections.link` 的可空能力正式投入使用，前端季绑定编辑表单需同时兼容「带链接」与「无链接（展示已选作品摘要、支持更换作品）」两种形态。
- 现有 Animeko 适配器的 `Describe` 与 `DescribeCollection` 同步调整为 `Display.URL = ""`（`sourceUrl: null`），卡片改为纯文本标签；目录页原有的 `Bangumi #id` 外链不受影响。
- 后续接入任何无网页链接的外部弹幕库或共享同一元数据链接的新源，均直接复用 `Searcher` 与多源链接消歧机制。
