import type {
  Candidate,
  EntryOverride,
  EpisodeRuleForm,
  Item,
  SeasonBinding,
  Summary,
} from '@/api/season-bindings'
import type { Episode, Season } from '@/api/series'

/**
 * 条目表（详情，补建的语义）里一个条目的状态文字：对到的集写在前面；替换写出原来的绑定。
 * 上次补建失败的原因（item.lastError）不在这里，由条目表另外标出
 */
export function itemStatusText(item: Item) {
  return withEpisode(item, statusText(item))
}

/** 写明是哪一集的文字："第 N 集 · text"，例如槽位写成"第 N 集 · 绑定的标题" */
export function episodeText(episodeNumber: number, text: string) {
  return `第 ${episodeNumber} 集 · ${text}`
}

/** 条目对到了集时，把集写在 text 前面 */
function withEpisode(item: Item, text: string) {
  return item.episodeNumber === null ? text : episodeText(item.episodeNumber, text)
}

function statusText(item: Item) {
  switch (item.status) {
    case 'keep':
      return '已建绑定'
    case 'create':
      return '待补建'
    case 'replace':
      return item.replaces ? `待替换（原：${item.replaces.title}）` : '待替换'
    case 'alreadyBound':
      return '已有同源绑定'
    case 'unmatched':
      return `对不上（${item.reason ?? '认不出集号'}）`
    case 'beforeStart':
      return '在起点之前'
    case 'noEpisode':
      return '目录里没有这一集'
    case 'ignored':
      return '已忽略'
  }
}

/**
 * 预览表"保存后"一列的文字（保存表单的语义）：对到的集写在前面，接着是保存后的状态；替换写出原来的绑定
 */
export function previewStatusText(item: Item) {
  return withEpisode(item, previewText(item))
}

function previewText(item: Item) {
  switch (item.status) {
    case 'keep':
      return '保留'
    case 'create':
      return '新建'
    case 'replace':
      return item.replaces ? `替换（原：${item.replaces.title}）` : '替换'
    case 'alreadyBound':
      return '跳过：已有同源绑定'
    default:
      return statusText(item)
  }
}

/**
 * 链接对应多个合集时，候选的说明。B 站的稿件既有多个分 P、又属于合集时，两个候选分别是"这个稿件的 N 个分 P"
 * 和"它所在的合集"（种类标识 multiPage、ugcSeason 由 B 站适配器给出）；其他种类写出合集的标签、标题和条数。
 */
export function candidateText(c: Candidate) {
  const n = c.items.length
  switch (c.collectionKind) {
    case 'multiPage':
      return `这个稿件《${c.title}》的 ${n} 个分 P`
    case 'ugcSeason':
      return `它所在的合集《${c.title}》共 ${n} 条`
    default:
      return `${c.sourceLabel ?? ''}《${c.title}》共 ${n} 条`
  }
}

/** 预览顶部的汇总标签：新建、替换、删除、保留各几个；删除大于 0 时标红 */
export function summaryTags(summary: Summary) {
  return [
    { text: `新建 ${summary.create}`, destructive: false },
    { text: `替换 ${summary.replace}`, destructive: false },
    { text: `删除 ${summary.remove}`, destructive: summary.remove > 0 },
    { text: `保留 ${summary.keep}`, destructive: false },
  ]
}

/** 季绑定的名称：文件夹的季绑定为文件夹名；合集的季绑定为合集标题，标题为空时用合集的标签 */
export function seasonBindingName(sb: SeasonBinding) {
  return sb.kind === 'folder' ? sb.title : sb.title || sb.sourceLabel
}

/** 统计指定季绑定在当前季各集中已建出的远端绑定总数与失效数 */
export function seasonBindingRemoteStats(episodes: Episode[], seasonBindingId: number) {
  let remoteCount = 0
  let deadCount = 0
  for (const ep of episodes) {
    for (const b of ep.bindings) {
      if (b.seasonBindingId !== seasonBindingId || b.kind !== 'remote') continue
      remoteCount++
      if (b.status === 'dead') deadCount++
    }
  }
  return { remoteCount, deadCount }
}

/**
 * 绑定卡片上季绑定的锁形标签：文字只写季绑定的名称，悬停提示写全名和来源，to 是季面板的路径（建出的绑定要到那里改）。
 * season 是绑定所在的季（剧 seriesId 的，带着剧详情里的季绑定），季绑定与它建出的绑定总在同一季；
 * path 拼出目录页的地址，组件里传 useCatalogPath() 的结果以保留地址栏的分类。
 * 不是季绑定建出的绑定为 null，找不到对应的季绑定时（理论上不会发生）只写"季绑定"
 */
export function seasonBindingTag(
  seasonBindingId: number | null,
  season: Pick<Season, 'id' | 'seasonBindings'>,
  seriesId: number,
  path: (...segments: number[]) => string,
) {
  if (seasonBindingId === null) return null
  const to = path(seriesId, season.id)
  const sb = season.seasonBindings.find((s) => s.id === seasonBindingId)
  if (!sb) return { text: '季绑定', title: '由季绑定建出', to }
  const name = seasonBindingName(sb)
  return {
    text: name,
    title:
      sb.kind === 'folder'
        ? `由文件夹的季绑定「${name}」建出`
        : `由合集的季绑定「${name}」按集号对应建出`,
    to,
  }
}

/** 添加季绑定时集号规则、集号对应的初始值：默认的集号规则与 1 = 1，不按内容猜 */
export function defaultRules(episodePatterns: string[]): EpisodeRuleForm {
  return { episodePatterns, mappingFrom: 1, mappingTo: 1 }
}

/** 非自动匹配来源的徽标文案；常规自动匹配和已忽略（状态文案本身已写明）返回 null */
export function matchSourceLabel(item: Item): string | null {
  if (item.matchSource === 'bangumiId') return 'Bangumi 匹配'
  if (item.matchSource === 'override' && item.status !== 'ignored') return '手动指定'
  return null
}

/** 替换同 entryKey 的覆盖，不存在则追加 */
export function upsertOverride(overrides: EntryOverride[], next: EntryOverride): EntryOverride[] {
  const idx = overrides.findIndex((o) => o.entryKey === next.entryKey)
  if (idx < 0) return [...overrides, next]
  return overrides.map((o, i) => (i === idx ? next : o))
}

/** 移除指定 entryKey 的条目覆盖 */
export function removeOverride(overrides: EntryOverride[], entryKey: string): EntryOverride[] {
  return overrides.filter((o) => o.entryKey !== entryKey)
}

/** 只保留 entryKey 存在于当前预览候选条目中的覆盖，隔离已消失的过期条目与其他候选 */
export function filterActiveOverrides(
  overrides: EntryOverride[],
  candidate: Pick<Candidate, 'items'> | undefined,
): EntryOverride[] {
  if (!candidate || overrides.length === 0) return []
  const validKeys = new Set(candidate.items.map((it) => it.entryKey))
  return overrides.filter((ov) => validKeys.has(ov.entryKey))
}

/** 找出被两个及以上不同条目手动指定（pin）的本地集号集合，用于标红冲突并禁用保存 */
export function findPinConflictEpisodes(overrides: EntryOverride[]): Set<number> {
  const seen = new Set<number>()
  const conflicts = new Set<number>()
  for (const ov of overrides) {
    if (ov.action !== 'pin') continue
    if (seen.has(ov.episode)) conflicts.add(ov.episode)
    else seen.add(ov.episode)
  }
  return conflicts
}

/** 编辑季绑定时集号规则、集号对应、条目覆盖的初始值：季绑定保存的 */
export function savedRules(sb: SeasonBinding): EpisodeRuleForm {
  return {
    episodePatterns: sb.episodePatterns,
    mappingFrom: sb.mappingFrom,
    mappingTo: sb.mappingTo,
    overrides: sb.overrides,
  }
}

/** 集号规则：去掉每条前后的空白、丢掉空的，提交和比较都用它 */
export function cleanPatterns(patterns: string[]) {
  return patterns.map((p) => p.trim()).filter(Boolean)
}

/** 两组集号规则逐条相同（顺序不同也算不同） */
export function samePatterns(a: string[], b: string[]) {
  return a.length === b.length && a.every((p, i) => p === b[i])
}

/** 集号对应的说明（悬停提示）：prefix 是 X 前面的称呼，见 MappingInputs */
export function mappingHint(prefix: string) {
  return `${prefix}第 X 集对应本地第 Y 集，之后一一顺延；序号小于 X 的条目不参与`
}

/** 集号对应的上限：与后端的 int 一致，九位数以内 */
const mappingNumberRe = /^\d{1,9}$/

/** 集号对应输入框里的数字：不小于 0 的整数，否则为 null（空的、负数、小数、太大的都不算），在前端拦下，不发请求 */
export function parseMappingNumber(text: string) {
  const s = text.trim()
  return mappingNumberRe.test(s) ? Number(s) : null
}
