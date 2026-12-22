import { request, slowRequestTimeout } from './request'

/** 源搜索返回的一部作品 */
export interface SourceWork {
  workId: string
  title: string
  type?: string
  episodeCount?: number
  startDate?: string
}

/** 源搜索按作品展开的单个可选分集 */
export interface SourceWorkEpisode {
  group: string
  groupLabel: string
  episodeNumber: string
  title: string
  /** 不透明单集目标标识，原样回传给单集绑定创建接口 */
  target: string
}

/** 链接命中多个可用源适配器时返回的候选项（季绑定预览与集面板链接解析共用） */
export interface AdapterOption {
  id: string
  name: string
}

/** 集面板只读链接解析：合集/作品展开后的单个可选分集 */
export interface ResolvedLinkEpisode {
  episodeNumber: string
  title: string
  target: string
}

/** 集面板只读链接解析：合集/作品展开后的单个分组 */
export interface ResolvedLinkGroup {
  group: string
  groupLabel: string
  items: ResolvedLinkEpisode[]
}

/** 集面板只读链接解析响应：单集直达、多源消歧、或合集分集展开 */
export type ResolveLinkResult =
  | { kind: 'episode'; adapter: string; target: string }
  | { kind: 'adapters'; adapters: AdapterOption[] }
  | {
      kind: 'collection'
      adapter: string
      adapterName: string
      title: string
      groups: ResolvedLinkGroup[]
    }

/** 集面板统一只读链接解析（不写库）；支持传入 AbortSignal 中止在途请求 */
export function resolveSourceLink(link: string, adapter?: string, signal?: AbortSignal) {
  return request<ResolveLinkResult>({
    url: '/sources/resolve-link',
    method: 'POST',
    data: adapter ? { link, adapter } : { link },
    timeout: slowRequestTimeout,
    signal,
  })
}

/** 按关键词搜索指定源适配器的作品列表 */
export function searchSourceWorks(sourceId: string, q: string) {
  return request<{ items: SourceWork[] }>({
    url: `/sources/${encodeURIComponent(sourceId)}/search`,
    params: { q },
    timeout: slowRequestTimeout,
  })
}

/** 按作品标识展开指定源适配器的可选分集列表 */
export function listSourceWorkEpisodes(sourceId: string, workId: string) {
  return request<{ items: SourceWorkEpisode[] }>({
    url: `/sources/${encodeURIComponent(sourceId)}/search/${encodeURIComponent(workId)}/episodes`,
    timeout: slowRequestTimeout,
  })
}
