import { useCallback, useState } from 'react'
import {
  keepPreviousData,
  useInfiniteQuery,
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { toast } from 'sonner'

import {
  appendBindingFiles,
  deleteBinding,
  deleteBindingFile,
  listBindingDanmaku,
  listBindingFiles,
  refetchBinding,
  reparseBinding,
  updateBinding,
  type AppendFilesResult,
  type Binding,
} from '@/api/bindings'
import { isApiStatus } from '@/api/request'
import { useReloadSeries } from '@/hooks/use-series'

/**
 * 查询键：绑定里的弹幕文件 ['binding-files', id]，绑定保存的弹幕 ['binding-danmaku', id, 内容版本, 跳到的时间]。
 * 绑定本身在剧详情里，没有单独的查询。
 * 变更键：一个绑定上会改动弹幕的操作（重新拉取、追加文件、重新解析、删文件、删除）统一经本模块挂上
 * ['bindings', id] 前缀，卡片经全局 MutationCache 追踪进行中的操作（切集再切回仍保持锁定与提示）。
 */
export const bindingKeys = {
  files: (id: number) => ['binding-files', id] as const,
  danmaku: (id: number, contentVersion: number, fromMs: number | null, q = '') =>
    ['binding-danmaku', id, contentVersion, fromMs, q] as const,
  write: (id: number) => ['bindings', id] as const,
  refetch: (id: number) => ['bindings', id, 'refetch'] as const,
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
 * 单集绑定的无头写操作与变更锁模块：
 * 收口改偏移、改标题、删除、重新拉取、追加文件与重新解析的全部 mutation 与全局 MutationCache 锁状态，
 * 含 422 失效重载与文件列表刷新；不返回任何 JSX，视图层只负责渲染按钮、确认框与进度条。
 */
export function useBindingActions(
  binding: Binding,
  { onTitleSaved }: { onTitleSaved?: () => void } = {},
) {
  const reload = useReloadSeries()
  const refreshFiles = useRefreshBindingFiles(binding.id)
  const [error, setError] = useState<string | null>(null)
  const [appendProgress, setAppendProgress] = useState(0)
  const clearError = () => setError(null)
  const showError = (e: Error) => setError(e.message)

  // 弹窗调用 mutateAsync 时错误由弹窗自行展示，避免背后卡片同时重复报错
  const saveOffset = useMutation({
    mutationFn: (offset: number) => updateBinding(binding.id, { offset }),
    onMutate: clearError,
    onSuccess: ({ offset }) => {
      toast.success(`偏移已改为 ${offset} 秒`)
      return reload()
    },
  })

  const saveTitle = useMutation({
    mutationFn: (title: string) => updateBinding(binding.id, { title }),
    onMutate: clearError,
    onSuccess: ({ title }) => {
      toast.success(`标题已改为「${title}」`)
      onTitleSaved?.()
      return reload()
    },
    onError: showError,
  })

  const remove = useMutation({
    mutationKey: bindingKeys.write(binding.id),
    mutationFn: () => deleteBinding(binding.id),
    onMutate: clearError,
    onSuccess: () => {
      toast.success('已删除绑定')
      return reload()
    },
    onError: showError,
  })

  const refetch = useMutation({
    mutationKey: bindingKeys.refetch(binding.id),
    mutationFn: (clear: boolean) => refetchBinding(binding.id, clear),
    onMutate: clearError,
    onSuccess: ({ added }, clear) => {
      const n = added.toLocaleString()
      toast.success(
        clear ? `已清空并重新拉取，共 ${n} 条弹幕` : added > 0 ? `新增 ${n} 条弹幕` : '没有新弹幕',
      )
      return reload()
    },
    onError: (e) => {
      showError(e)
      // 弹幕源不存在时后端已把绑定标为失效，重新加载这部剧，让失效状态显示出来
      if (isApiStatus(e, 422)) return reload()
    },
  })

  const append = useMutation({
    mutationKey: bindingKeys.write(binding.id),
    mutationFn: (files: File[]) =>
      appendBindingFiles(binding.id, files, (p) => setAppendProgress(Math.floor(p * 100))),
    onMutate: () => {
      setAppendProgress(0)
      clearError()
    },
    onSuccess: (result) => {
      toast.success(appendFilesMessage(result))
      return refreshFiles()
    },
    onError: showError,
  })

  // 变量是重新解析之前的条数，提示里对比
  const reparse = useMutation({
    mutationKey: bindingKeys.write(binding.id),
    mutationFn: (_before: number) => reparseBinding(binding.id),
    onMutate: clearError,
    onSuccess: ({ danmakuCount }, before) => {
      toast.success(
        `重新解析完成，共 ${danmakuCount.toLocaleString()} 条弹幕（之前 ${before.toLocaleString()} 条）`,
      )
      return refreshFiles()
    },
    onError: showError,
  })

  // 经全局 MutationCache 追踪进行中的写操作与拉取，切集再切回仍保持锁定与提示
  const busy = useIsMutating({ mutationKey: bindingKeys.write(binding.id) }) > 0
  const refetching = useIsMutating({ mutationKey: bindingKeys.refetch(binding.id) }) > 0

  return {
    error,
    setError,
    clearError,
    showError,
    busy,
    refetching,
    appending: append.isPending,
    appendProgress,
    reparsing: reparse.isPending,
    removing: remove.isPending,
    saveOffset,
    saveTitle,
    remove,
    refetch,
    append,
    reparse,
  }
}

/** 从独立文件绑定中删除单份文件并自动重新解析，挂上全局绑定写锁键 */
export function useDeleteBindingFile(bindingId: number) {
  const refreshFiles = useRefreshBindingFiles(bindingId)
  return useMutation({
    mutationKey: bindingKeys.write(bindingId),
    mutationFn: (fileId: number) => deleteBindingFile(bindingId, fileId),
    onSuccess: (updated) => {
      toast.success(`已删除文件并重新解析，共 ${updated.danmakuCount.toLocaleString()} 条弹幕`)
      return refreshFiles()
    },
  })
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
