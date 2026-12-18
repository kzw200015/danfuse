import { useCallback } from 'react'
import { keepPreviousData, useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'

import { listBindingDanmaku, listBindingFiles } from '@/api/bindings'
import { useReloadSeries } from '@/hooks/use-series'

/**
 * 查询键：绑定里的弹幕文件 ['binding-files', id]，绑定保存的弹幕 ['binding-danmaku', id, 内容版本, 跳到的时间]。
 * 绑定本身在剧详情里，没有单独的查询。
 * 变更键：一个绑定上会改动弹幕的操作（重新拉取、追加文件、重新解析、删除）都带 ['bindings', id] 前缀，
 * 卡片经全局 useIsMutating 追踪进行中的操作（即使切集再切回也能恢复锁定与提示）。
 */
export const bindingKeys = {
  files: (id: number) => ['binding-files', id] as const,
  danmaku: (id: number, contentVersion: number, fromMs: number | null, q = '') =>
    ['binding-danmaku', id, contentVersion, fromMs, q] as const,
  write: (id: number) => ['bindings', id] as const,
  refetch: (id: number) => ['bindings', id, 'refetch'] as const,
}

/** 用弹幕文件建的绑定里的文件；只在弹出层挂载时取 */
export function useBindingFiles(id: number) {
  return useQuery({ queryKey: bindingKeys.files(id), queryFn: () => listBindingFiles(id) })
}

/** 刷新剧详情及指定绑定的文件列表 */
export function useRefreshBindingFiles(id: number) {
  const reloadSeries = useReloadSeries()
  const queryClient = useQueryClient()
  return useCallback(
    () =>
      Promise.all([
        reloadSeries(),
        queryClient.invalidateQueries({ queryKey: bindingKeys.files(id) }),
      ]),
    [reloadSeries, queryClient, id],
  )
}

/**
 * 绑定保存的弹幕，按弹幕源时间升序分页加载，fromMs 不为 null 时从这个时间开始，q 非空时按关键词过滤；只在对话框挂载时取。
 * 键里带着内容版本，版本一变就是另一份数据，同一个键的数据不会过时，因此不重新请求（staleTime 为无穷）。
 * 换键（跳转、搜索、版本变了）时，新的一页到达之前保留上一份数据（isPlaceholderData 为 true）。
 */
export function useBindingDanmaku(
  id: number,
  contentVersion: number,
  fromMs: number | null,
  q = '',
) {
  const query = q.trim()
  return useInfiniteQuery({
    queryKey: bindingKeys.danmaku(id, contentVersion, fromMs, query),
    queryFn: ({ pageParam }) =>
      query
        ? listBindingDanmaku(id, fromMs, pageParam, query)
        : listBindingDanmaku(id, fromMs, pageParam),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next ?? undefined,
    staleTime: Infinity,
    placeholderData: keepPreviousData,
  })
}
