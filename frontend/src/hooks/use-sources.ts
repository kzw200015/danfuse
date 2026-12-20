import { useQuery } from '@tanstack/react-query'

import { listSourceWorkEpisodes } from '@/api/sources'

/**
 * 查询键：按源与作品展开的可选分集 ['source-work-episodes', adapter, workId]。
 * 展开结果随表单关闭丢弃，不做长期缓存（gcTime: 0）。
 */
export const sourceKeys = {
  workEpisodes: (adapter: string | undefined, workId: string | undefined) =>
    ['source-work-episodes', adapter, workId] as const,
}

/** 按作品标识展开指定源适配器的可选分集列表；未选中作品或未处于搜索模式时不请求 */
export function useSourceWorkEpisodes(
  work: { adapter: string; workId: string } | null,
  enabled = true,
) {
  return useQuery({
    queryKey: sourceKeys.workEpisodes(work?.adapter, work?.workId),
    queryFn: () => listSourceWorkEpisodes(work!.adapter, work!.workId),
    enabled: enabled && work !== null,
    gcTime: 0,
  })
}
