import type { AppendFilesResult } from '@/api/bindings'
import type { Episode, Season, SeriesDetail, SeriesSummary, SeriesType } from '@/api/series'

/**
 * 名称的自然顺序：数字按数值比较（"第2部"排在"第10部"前面），汉字按拼音。
 * 固定用 zh，不随浏览器的语言变，目录和文件夹的条目的排序都用它
 */
export const naturalOrder = new Intl.Collator('zh', { numeric: true })

/** 剧列表的分类：全部，或只看一种类型。在地址栏的查询参数 ?type= 里，没有时为全部 */
export type SeriesCategory = 'all' | SeriesType

export const seriesCategories: { value: SeriesCategory; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'tv', label: '剧集' },
  { value: 'movie', label: '电影' },
]

/** 剧列表的排序方式：首播日期（默认）、标题、未绑集数 */
export type SeriesSort = 'premiere' | 'title' | 'unbound'

export const seriesSorts: { value: SeriesSort; label: string }[] = [
  { value: 'premiere', label: '首播日期' },
  { value: 'title', label: '标题' },
  { value: 'unbound', label: '未绑集数' },
]

/** 剧列表的筛选条件，同时生效 */
export interface SeriesFilters {
  followingOnly: boolean
  noTmdbIdOnly: boolean
  failuresOnly: boolean
  deadOnly: boolean
  incompleteOnly: boolean
  unboundOnly: boolean
}

export const defaultSeriesFilters: SeriesFilters = {
  followingOnly: false,
  noTmdbIdOnly: false,
  failuresOnly: false,
  deadOnly: false,
  incompleteOnly: false,
  unboundOnly: false,
}

export const seriesFilterOptions: {
  key: keyof SeriesFilters
  token: string
  label: string
  optionLabel: string
}[] = [
  { key: 'incompleteOnly', token: 'incomplete', label: '未绑完', optionLabel: '只看未绑完' },
  { key: 'unboundOnly', token: 'unbound', label: '完全未绑定', optionLabel: '只看完全未绑定' },
  {
    key: 'failuresOnly',
    token: 'failures',
    label: '有补建/检查失败',
    optionLabel: '只看有补建/检查失败',
  },
  { key: 'deadOnly', token: 'dead', label: '有失效源', optionLabel: '只看有失效源' },
  { key: 'followingOnly', token: 'following', label: '追更中', optionLabel: '只看追更中' },
  { key: 'noTmdbIdOnly', token: 'noTmdb', label: '无 TMDB ID', optionLabel: '只看没有 TMDB ID 的' },
]

/** 地址栏里的分类；没有或不认识的值都当作全部 */
export function parseCategory(search: URLSearchParams): SeriesCategory {
  const type = search.get('type')
  return type === 'tv' || type === 'movie' ? type : 'all'
}

/** 选中某个分类后的查询串：其他查询参数不动，全部时去掉 type */
export function categorySearch(search: URLSearchParams, category: SeriesCategory) {
  const s = updateCatalogSearch(search, { category }).toString()
  return s ? `?${s}` : ''
}

/** 从 URL 查询参数解析目录列表的全部筛选、搜索与排序状态 */
export function parseCatalogQuery(search: URLSearchParams): {
  keyword: string
  category: SeriesCategory
  filters: SeriesFilters
  sort: SeriesSort
} {
  const keyword = search.get('q') ?? ''
  const category = parseCategory(search)
  const rawSort = search.get('sort')
  const sort: SeriesSort = rawSort === 'title' || rawSort === 'unbound' ? rawSort : 'premiere'
  const tokens = new Set(
    (search.get('filter') ?? '')
      .split(',')
      .map((t) => t.trim())
      .filter(Boolean),
  )
  const filters: SeriesFilters = { ...defaultSeriesFilters }
  for (const o of seriesFilterOptions) {
    filters[o.key] = tokens.has(o.token)
  }
  return { keyword, category, filters, sort }
}

/** 更新目录列表 URL 查询参数（仅写入非默认值，保持地址简洁） */
export function updateCatalogSearch(
  search: URLSearchParams,
  patch: Partial<{
    keyword: string
    category: SeriesCategory
    filters: SeriesFilters
    sort: SeriesSort
  }>,
): URLSearchParams {
  const next = new URLSearchParams(search)
  if (patch.keyword !== undefined) {
    if (patch.keyword) next.set('q', patch.keyword)
    else next.delete('q')
  }
  if (patch.category !== undefined) {
    if (patch.category === 'all') next.delete('type')
    else next.set('type', patch.category)
  }
  if (patch.sort !== undefined) {
    if (patch.sort === 'premiere') next.delete('sort')
    else next.set('sort', patch.sort)
  }
  if (patch.filters !== undefined) {
    const active = seriesFilterOptions.filter((f) => patch.filters![f.key]).map((f) => f.token)
    if (active.length > 0) next.set('filter', active.join(','))
    else next.delete('filter')
  }
  return next
}

function comparePremiere(a: SeriesSummary, b: SeriesSummary) {
  return (
    sortYear(b) - sortYear(a) ||
    (b.premiereDate ?? '').localeCompare(a.premiereDate ?? '') ||
    naturalOrder.compare(a.title, b.title)
  )
}

/**
 * 按分类、剧名或原名、追更/无 TMDB/补建或检查失败/失效源/未绑完/未绑定筛选，再按指定排序方式排序。
 */
export function filterSeries(
  list: SeriesSummary[],
  {
    keyword = '',
    category = 'all',
    followingOnly = false,
    noTmdbIdOnly = false,
    failuresOnly = false,
    deadOnly = false,
    incompleteOnly = false,
    unboundOnly = false,
    sort = 'premiere',
  }: {
    keyword?: string
    category?: SeriesCategory
    followingOnly?: boolean
    noTmdbIdOnly?: boolean
    failuresOnly?: boolean
    deadOnly?: boolean
    incompleteOnly?: boolean
    unboundOnly?: boolean
    sort?: SeriesSort
  } = {},
): SeriesSummary[] {
  const k = keyword.trim().toLowerCase()

  return list
    .filter(
      (s) =>
        (category === 'all' || s.type === category) &&
        (!followingOnly || s.following) &&
        (!noTmdbIdOnly || s.tmdbId === null) &&
        (!failuresOnly || s.seasonBindingFailureCount > 0) &&
        (!deadOnly || s.deadSourceCount > 0) &&
        (!incompleteOnly || s.boundEpisodeCount < s.episodeCount) &&
        (!unboundOnly || s.boundEpisodeCount === 0) &&
        (!k || s.title.toLowerCase().includes(k) || !!s.originalTitle?.toLowerCase().includes(k)),
    )
    .toSorted((a, b) => {
      if (sort === 'title') return naturalOrder.compare(a.title, b.title)
      if (sort === 'unbound') {
        const unboundA = Math.max(0, a.episodeCount - a.boundEpisodeCount)
        const unboundB = Math.max(0, b.episodeCount - b.boundEpisodeCount)
        return unboundB - unboundA || comparePremiere(a, b)
      }
      return comparePremiere(a, b)
    })
}

/** 排序用的年份：首播日期的年份，没有首播日期时取年份，都没有时排在最后 */
function sortYear(s: SeriesSummary) {
  return s.premiereDate ? Number(s.premiereDate.slice(0, 4)) : (s.year ?? -Infinity)
}

/** 默认选中的季：第 1 季，没有就第一个季 */
export function defaultSeason(seasons: Season[]): Season | undefined {
  return seasons.find((s) => s.number === 1) ?? seasons[0]
}

/** 地址栏选中的季和集；ID 不在这部剧里时 missing 指出是哪一级 */
export type Selection =
  | { missing: 'season'; season?: undefined; episode?: undefined }
  | { missing: 'episode'; season: Season; episode?: undefined }
  | { missing?: undefined; season?: Season; episode?: Episode }

/** 解析地址栏里的季 ID、集 ID。没给季时选默认的季；电影没给集时选中唯一那一集 */
export function resolveSelection(
  series: SeriesDetail,
  seasonId: string | undefined,
  episodeId: string | undefined,
): Selection {
  const season =
    seasonId === undefined
      ? defaultSeason(series.seasons)
      : series.seasons.find((s) => String(s.id) === seasonId)
  if (!season) {
    return seasonId === undefined ? {} : { missing: 'season' }
  }
  if (episodeId === undefined) {
    return { season, episode: series.type === 'movie' ? season.episodes[0] : undefined }
  }
  const episode = season.episodes.find((e) => String(e.id) === episodeId)
  return episode ? { season, episode } : { missing: 'episode', season }
}

/** 季切换上的标签 */
export function seasonLabel(season: Season) {
  return season.number === 0 ? '特别篇' : `S${season.number}`
}

export function seasonName(season: Season) {
  return season.number === 0 ? '第 0 季（特别篇）' : `第 ${season.number} 季`
}

/** 年份与类型，例如"2019 · 剧集" */
export function seriesMeta(series: Pick<SeriesSummary, 'type' | 'year'>) {
  return `${series.year ?? '年份未知'} · ${series.type === 'movie' ? '电影' : '剧集'}`
}

/** 剧详情的年份、类型与首播日期，例如"2019 · 剧集 · 首播 2019-04-06"；没有首播日期时不写这一项 */
export function seriesDetailMeta(series: Pick<SeriesDetail, 'type' | 'year' | 'premiereDate'>) {
  const meta = seriesMeta(series)
  return series.premiereDate ? `${meta} · 首播 ${series.premiereDate}` : meta
}

/** 剧在 TMDB 上的页面；电视剧和电影各有一套编号，按类型分路径。没有 TMDB ID 时为 null */
export function tmdbUrl(series: Pick<SeriesDetail, 'type' | 'tmdbId'>) {
  if (series.tmdbId === null) return null
  return `https://www.themoviedb.org/${series.type === 'movie' ? 'movie' : 'tv'}/${series.tmdbId}`
}

/** 用标题在 B 站综合搜索弹幕源 */
export function bilibiliSearchUrl(title: string) {
  return `https://search.bilibili.com/all?keyword=${encodeURIComponent(title)}`
}

/** 用标题在动画疯搜索弹幕源 */
export function bahamutSearchUrl(title: string) {
  return `https://ani.gamer.com.tw/search.php?keyword=${encodeURIComponent(title)}`
}

/** 用标题在 Bangumi 搜索动画条目（cat=2 限定动画分类） */
export function bangumiSearchUrl(title: string) {
  return `https://bgm.tv/subject_search/${encodeURIComponent(title)}?cat=2`
}

/** 季或电影在 Bangumi 上的条目页 */
export function bangumiSubjectUrl(subjectId: number) {
  return `https://bgm.tv/subject/${subjectId}`
}

/** 单集在 Bangumi 上的章节页 */
export function bangumiEpisodeUrl(episodeId: number) {
  return `https://bgm.tv/ep/${episodeId}`
}

/** 一组集的绑定统计：已绑定的集数（至少有一个绑定）、失效的绑定数 */
export function bindingStats(episodes: Episode[]) {
  return {
    bound: episodes.filter((e) => e.bindings.length > 0).length,
    dead: episodes.flatMap((e) => e.bindings).filter((b) => b.status === 'dead').length,
  }
}

/** 一季的状态摘要（用于多季标签的紧凑状态指示与提示） */
export function seasonStatusSummary(season: Season) {
  const stats = bindingStats(season.episodes)
  const total = season.episodes.length
  const failureCount = season.seasonBindings.reduce(
    (sum, sb) =>
      sb.kind === 'collection'
        ? sum +
          (sb.status === 'active' && sb.follow && sb.lastError !== null ? 1 : 0) +
          sb.failedItemCount
        : sum,
    0,
  )
  const following = season.seasonBindings.some((sb) => sb.kind === 'collection' && sb.follow)
  return {
    bound: stats.bound,
    total,
    dead: stats.dead,
    failureCount,
    following,
  }
}

/** 键盘事件目标是否处于文本编辑元素内，全局快捷键应忽略 */
export function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return (
    target.tagName === 'INPUT' ||
    target.tagName === 'TEXTAREA' ||
    target.tagName === 'SELECT' ||
    target.isContentEditable
  )
}

/** 这一集有没有可导出的弹幕：至少一个绑定保存了弹幕。导出集、季时没有就禁用按钮，不另发请求 */
export function hasDanmaku(episode: Episode) {
  return episode.bindings.some((b) => b.danmakuCount > 0)
}

/**
 * 删除剧、季或集的确认框里的一句：随之删除的下级有多少，由已加载的剧详情算出。
 * 剧写季数和集数（电影在界面上没有季和集，不写），季写集数，都写绑定数和弹幕条数。
 */
export function deletionImpact(node: SeriesDetail | Season | Episode) {
  const parts: string[] = []
  let episodes: Episode[]
  if ('seasons' in node) {
    episodes = node.seasons.flatMap((s) => s.episodes)
    if (node.type === 'tv') parts.push(`${node.seasons.length} 季`, `${episodes.length} 集`)
  } else if ('episodes' in node) {
    episodes = node.episodes
    parts.push(`${episodes.length} 集`)
  } else {
    episodes = [node]
  }
  const bindings = episodes.flatMap((e) => e.bindings)
  const danmaku = bindings.reduce((n, b) => n + b.danmakuCount, 0)
  parts.push(
    bindings.length > 0
      ? `${bindings.length} 个绑定（共 ${danmaku.toLocaleString()} 条弹幕）`
      : '0 个绑定',
  )
  return `将一起删除 ${parts.join('、')}，无法恢复。`
}

/** 弹幕源比本集长多少秒，负数表示短；本集没有时长、或相差不到 3 秒时为 null，不必标出 */
export function durationMismatch(source: number, episode: number | null) {
  if (episode === null) return null
  const diff = source - episode
  return Math.abs(diff) >= 3 ? diff : null
}

/** 偏移绝对值的上限，秒（一天），与后端一致 */
export const MAX_OFFSET = 86400

/**
 * 偏移输入框里的秒数：十进制数，可带正负号，小数最多到毫秒（三位；读取时校正后的时间也只精确到毫秒），
 * 绝对值不超过 MAX_OFFSET。不合法时为 null（空的、指数写法、Infinity 这类都不算），在前端拦下，不发请求。
 */
export function parseOffset(text: string) {
  const s = text.trim()
  if (!/^[+-]?(\d+(\.\d{0,3})?|\.\d{1,3})$/.test(s)) return null
  const offset = Number(s)
  return Math.abs(offset) <= MAX_OFFSET ? offset : null
}

/** 正在输入正负号或小数点的中间态，不提前标红 */
export function isIntermediateOffset(text: string) {
  const s = text.trim()
  return s === '-' || s === '+' || s === '.' || s === '-.' || s === '+.'
}

/** 弹幕时间（int32 毫秒）的上限 */
const MAX_TIME_MS = 2 ** 31 - 1

/**
 * 跳转或对轴输入的时间：秒、m:ss 或 h:mm:ss（冒号后的分、秒为 0～59，可省去前导 0，秒后可带最多 3 位小数），
 * 返回毫秒；不合法或超出范围时为 null。
 */
export function parseTimestamp(text: string) {
  const s = text.trim()
  if (!/^\d+(?::[0-5]?\d){0,2}(?:\.\d{1,3})?$/.test(s)) return null
  const [whole = '', frac = ''] = s.split('.')
  const seconds = whole.split(':').reduce((acc, part) => acc * 60 + Number(part), 0)
  const ms = seconds * 1000 + (frac ? Number(frac.padEnd(3, '0')) : 0)
  return ms <= MAX_TIME_MS ? ms : null
}

/**
 * 已知一条弹幕的源时间（毫秒）与它在本地视频中应出现的目标时间（毫秒），算出目标偏移（秒，四舍五入至毫秒）。
 * 超出 [-MAX_OFFSET, MAX_OFFSET] 返回 null。
 */
export function computeOffsetForTarget(sourceTimeMs: number, targetLocalTimeMs: number) {
  const offset = Math.round(targetLocalTimeMs - sourceTimeMs) / 1000
  if (Math.abs(offset) > MAX_OFFSET) return null
  return offset === 0 ? 0 : offset
}

/** 目录页的地址：/catalog[/剧[/季[/集]]] */
export function catalogPath(...segments: number[]) {
  return ['/catalog', ...segments].join('/')
}

/** 文件大小，例如 512 B、12.3 KB、1.2 MB */
export function formatFileSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

/** 追加文件的结果提示：新加入几份、新增几条，已在绑定里的跳过几份 */
export function appendFilesMessage({
  files,
  skipped,
  added,
}: Pick<AppendFilesResult, 'files' | 'skipped' | 'added'>) {
  if (files === 0) return `没有新文件：${skipped} 份都已在这个绑定里`
  const message = `已加入 ${files} 份文件，新增 ${added.toLocaleString()} 条弹幕`
  return skipped > 0 ? `${message}；${skipped} 份已在绑定里，跳过` : message
}
