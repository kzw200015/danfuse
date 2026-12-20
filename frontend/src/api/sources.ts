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
