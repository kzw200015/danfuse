import { useCallback, useEffect, useId, useRef, useState } from 'react'
import {
  hashKey,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryKey,
} from '@tanstack/react-query'
import { toast } from 'sonner'

import { isApiStatus } from '@/api/request'
import {
  backfillSeasonBinding,
  deleteSeasonBinding,
  getDefaultEpisodePatterns,
  getSeasonBinding,
  refetchSeasonBinding,
  setFollow,
  type Preview,
  type SeasonBinding,
  type SeasonBindingDetail,
  type SeasonBindingRefetchScope,
} from '@/api/season-bindings'
import { getSeries } from '@/api/series'
import { seriesKeys, useReloadSeries } from '@/hooks/use-series'

/** 季绑定表单的预览：新建的按季 ID，编辑的按季绑定 ID */
export type PreviewKind = 'new-collection' | 'collection' | 'new-folder' | 'folder'

/**
 * 查询键：季绑定详情 ['season-bindings', id]；表单的预览 ['season-binding-preview', kind, id]（不缓存，见 useSeasonBindingPreview）。
 * 季绑定的列表在剧详情里，没有单独的查询
 */
export const seasonBindingKeys = {
  detail: (id: number) => ['season-bindings', id] as const,
  preview: (kind: PreviewKind, id: number) => ['season-binding-preview', kind, id] as const,
}

/** 默认的集号规则，写死在后端，取一次就不再刷新；查询键 ['episode-rules', 'default'] */
const defaultEpisodePatternsOptions = queryOptions({
  queryKey: ['episode-rules', 'default'],
  queryFn: async () => (await getDefaultEpisodePatterns()).episodePatterns,
  staleTime: Infinity,
})

export function useDefaultEpisodePatterns() {
  return useQuery(defaultEpisodePatternsOptions)
}

/** 正在补建或批量重新拉取时轮询详情的间隔 */
const pollInterval = 1000

/** 合集正在补建（文件夹的写入当场完成，没有补建中） */
export function isRunning(sb: SeasonBinding | undefined) {
  return sb?.kind === 'collection' && sb.running
}

/** 合集正在批量重新拉取 */
export function isRefetching(sb: SeasonBinding | undefined) {
  return sb?.kind === 'collection' && sb.refetching
}

/** 合集正在后台执行补建或批量重新拉取 */
export function isSeasonBindingBusy(sb: SeasonBinding | undefined) {
  return isRunning(sb) || isRefetching(sb)
}

/**
 * 季绑定的运行态与生命周期协调模块（合集与文件夹共用）：
 * - 直接从 QueryClient 读取所属剧详情的 dataUpdatedAt，不再要求父组件透传缓存时间戳；
 * - 统一驱动展开拉详情、补建（running）与批量重拉（refetching）双态轮询及衔接切换，任一结束时刷新剧详情；
 * - 收口追更开关、立即补建、批量重新拉取与删除四项写操作，封闭 409 自动拉详情进轮询、404 重载与删除清缓存策略，
 *   不对外暴露裸 refetch 后门。
 */
export function useSeasonBindingRuntime(
  seriesId: number,
  binding: SeasonBinding,
  expanded: boolean,
) {
  const queryClient = useQueryClient()
  const reloadSeries = useReloadSeries()
  const watch = useWatchSeasonBinding()
  const [error, setError] = useState<string | null>(null)
  const clearError = () => setError(null)
  const showError = (e: Error) => setError(e.message)

  const [removed, setRemoved] = useState(false)

  // 响应式订阅剧详情缓存的 dataUpdatedAt（传真实 queryFn 且 enabled: false，不触发额外请求也不覆盖上游 queryFn）：
  // 当 reloadSeries 返回结构相同的新一轮运行态（replaceEqualDeep 复用 data 引用）时仍能感知时间戳推进并恢复轮询
  const { dataUpdatedAt: summaryUpdatedAt } = useQuery({
    queryKey: seriesKeys.detail(seriesId),
    queryFn: () => getSeries(seriesId),
    enabled: false,
  })
  const summaryBusy = isSeasonBindingBusy(binding)
  const query = useQuery({
    queryKey: seasonBindingKeys.detail(binding.id),
    queryFn: () => getSeasonBinding(binding.id),
    enabled: (q) => !removed && (expanded || summaryBusy || isSeasonBindingBusy(q.state.data)),
    refetchInterval: (q) =>
      !removed &&
      (isSeasonBindingBusy(q.state.data) ||
        (summaryBusy && q.state.dataUpdatedAt < summaryUpdatedAt))
        ? pollInterval
        : false,
  })
  const { refetch } = query
  const latest = query.data && query.dataUpdatedAt >= summaryUpdatedAt ? query.data : null
  const view: SeasonBinding = latest ?? binding
  const running = isRunning(view)
  const refetching = isRefetching(view)
  // 当剧详情比当前详情缓存更新且处于运行态（含 running 与 refetching 衔接切换时）立即拉取最新详情
  const summarySyncAt = !removed && summaryBusy && latest === null ? summaryUpdatedAt : null

  useEffect(() => {
    if (summarySyncAt !== null) void refetch()
  }, [summarySyncAt, refetch])

  const wasRunning = useRef(running)
  const wasRefetching = useRef(refetching)
  useEffect(() => {
    const runningFinished = wasRunning.current && !running
    const refetchingFinished = wasRefetching.current && !refetching
    if (runningFinished || refetchingFinished) void reloadSeries()
    wasRunning.current = running
    wasRefetching.current = refetching
  }, [running, refetching, reloadSeries])

  const follow = useMutation({
    mutationFn: (on: boolean) => setFollow(binding.id, on),
    onMutate: clearError,
    onSuccess: (d, on) => {
      toast.success(on ? '已打开追更，正在后台补建' : '已关闭追更')
      return watch(d)
    },
    onError: showError,
  })

  const backfill = useMutation({
    mutationFn: () => backfillSeasonBinding(binding.id),
    onMutate: clearError,
    onSuccess: (d) => {
      toast.success(d.kind === 'collection' ? '已开始补建' : '已补建')
      return watch(d)
    },
    onError: async (e) => {
      if (isApiStatus(e, 409)) {
        toast.error(e.message)
        // 正在补建：取一次详情，立即进入轮询态
        await refetch()
        return
      }
      showError(e)
    },
  })

  const batchRefetch = useMutation({
    mutationFn: (opts: { scope: SeasonBindingRefetchScope; clear: boolean }) =>
      refetchSeasonBinding(binding.id, opts),
    onMutate: clearError,
    onSuccess: async (res, opts) => {
      if (res.queued === 0) {
        toast.info(
          opts.scope === 'dead'
            ? '这个季绑定没有失效的远端绑定'
            : '这个季绑定没有可重新拉取的远端绑定',
        )
        return
      }
      toast.success(
        opts.clear
          ? `已在后台开始清空并重新拉取 ${res.queued} 个远端绑定`
          : `已在后台开始重新拉取 ${res.queued} 个远端绑定`,
      )
      if (res.running) {
        await Promise.all([refetch(), reloadSeries()])
      }
    },
    onError: async (e) => {
      if (isApiStatus(e, 409)) {
        toast.error(e.message)
        // 正在批量重新拉取：取一次详情立即进入轮询态
        await refetch()
        return
      }
      showError(e)
    },
  })

  const remove = useMutation({
    mutationFn: () => deleteSeasonBinding(binding.id),
    onMutate: clearError,
    onSuccess: async () => {
      setRemoved(true)
      toast.success('已删除季绑定')
      await reloadSeries()
      queryClient.removeQueries({ queryKey: seasonBindingKeys.detail(binding.id) })
    },
    onError: async (e) => {
      showError(e)
      // 已经不在了（例如在别处删掉了）：先禁用详情查询再刷新剧详情，最后移除缓存，避免卸载前误发 404 请求
      if (isApiStatus(e, 404)) {
        setRemoved(true)
        await reloadSeries()
        queryClient.removeQueries({ queryKey: seasonBindingKeys.detail(binding.id) })
      }
    },
  })

  return {
    view,
    detail: query.data,
    detailError: query.error,
    running,
    refetching,
    error,
    clearError,
    follow,
    backfill,
    batchRefetch,
    remove,
  }
}

/**
 * 返回一个函数：季绑定的写入（创建、保存表单、开关追更、立即补建）成功后，把返回的详情放进缓存，随即重新加载剧详情
 * （季绑定的列表、追更标记；文件夹当场建出的绑定、保存表单时删掉的槽位）。
 * 合集的详情显示正在补建时，useSeasonBinding 随即开始轮询，补建结束后再重新加载一次剧详情。
 */
export function useWatchSeasonBinding() {
  const queryClient = useQueryClient()
  const reloadSeries = useReloadSeries()
  return useCallback(
    async (detail: SeasonBindingDetail) => {
      queryClient.setQueryData(seasonBindingKeys.detail(detail.id), detail)
      await reloadSeries()
    },
    [queryClient, reloadSeries],
  )
}

/** 改了表单之后等这么久再重新预览（防抖） */
export const previewDebounce = 600

/**
 * 季绑定表单的预览，随表单自动刷新：同一 keyPrefix 下连续修改 input 时防抖 0.6 秒后再请求；
 * 首次挂载或 keyPrefix 变化（切换来源、模式、作品）时立即同步为当前 input，不把旧 keyPrefix 的防抖值带到新 keyPrefix，
 * 新 keyPrefix 下的首次非空 input 立即请求并清空旧来源的预览；input 为 null 时立即禁用查询，不发请求且不让早先在途请求污染结果。
 * 调用 forceRefresh 可跳过防抖并以 { force: true } 立即重新请求，使当前 keyPrefix 的旧表单缓存失效。
 * 预览缓存在当前表单挂载期间按 (scopeId, keyPrefix, input) 复用，使同一表单内来回切源或恢复参数时零闪烁；表单卸载时自动清空。
 * 同一 keyPrefix 下重新预览进行中或失败时仍保留上一次成功的 preview，便于对照修改规则。
 * current 表示 preview 是按当前的 input 算出的：防抖中、请求中、失败或 input 为 null 时都为 false，此时不能保存。
 */
export function useSeasonBindingPreview<T>(
  keyPrefix: QueryKey,
  preview: (input: T, options?: { force?: boolean }) => Promise<Preview>,
  input: T | null,
) {
  const queryClient = useQueryClient()
  const scopeId = useId()
  const prefixKey = hashKey(keyPrefix)
  const inputKey = hashKey([input])
  const latestRef = useRef(input)
  useEffect(() => {
    latestRef.current = input
  })

  // 表单卸载时清理本次打开表单期间的预览缓存，避免下次打开复用过期的槽位派生结果
  useEffect(() => {
    return () => {
      queryClient.removeQueries({ queryKey: [scopeId] })
    }
  }, [queryClient, scopeId])

  // 按 prefixKey 记录手动刷新版本号：点击刷新只递增当前前缀版本，切走切回天然命中最新缓存
  const [versions, setVersions] = useState<Record<string, number>>({})
  const version = versions[prefixKey] ?? 0

  const [debounced, setDebounced] = useState(() => ({
    prefix: prefixKey,
    key: inputKey,
    value: input,
    force: false,
  }))

  // keyPrefix 切换或 input 清空为 null 时立即同步，避免旧 debounced.value 与新 keyPrefix 组合触发多余请求
  const prefixChanged = debounced.prefix !== prefixKey
  const syncImmediately = prefixChanged || (input === null && debounced.value !== null)
  const active = syncImmediately
    ? { prefix: prefixKey, key: inputKey, value: input, force: false }
    : debounced

  if (syncImmediately) {
    setDebounced(active)
  }

  useEffect(() => {
    if (debounced.prefix !== prefixKey || debounced.key === inputKey) return
    const timer = setTimeout(
      () =>
        setDebounced({
          prefix: prefixKey,
          key: inputKey,
          value: latestRef.current,
          force: false,
        }),
      previewDebounce,
    )
    return () => clearTimeout(timer)
  }, [prefixKey, inputKey, debounced.prefix, debounced.key])

  const forceRefresh = useCallback(() => {
    if (latestRef.current === null) return
    setVersions((prev) => ({ ...prev, [prefixKey]: (prev[prefixKey] ?? 0) + 1 }))
    setDebounced({
      prefix: prefixKey,
      key: inputKey,
      value: latestRef.current,
      force: true,
    })
  }, [prefixKey, inputKey])

  const [lastState, setLastState] = useState<{ prefix: string; data: Preview | undefined }>({
    prefix: prefixKey,
    data: undefined,
  })
  const lastPreview = lastState.prefix === prefixKey ? lastState.data : undefined

  const enabled = active.value !== null
  const query = useQuery({
    queryKey: [scopeId, ...keyPrefix, version, active.value],
    queryFn: () =>
      active.force ? preview(active.value!, { force: true }) : preview(active.value!),
    enabled,
    gcTime: Infinity,
    staleTime: Infinity,
  })

  const nextLastData =
    enabled && query.data !== undefined
      ? query.data
      : lastState.prefix === prefixKey
        ? lastState.data
        : undefined
  if (lastState.prefix !== prefixKey || lastState.data !== nextLastData) {
    setLastState({ prefix: prefixKey, data: nextLastData })
  }

  const settled = input !== null && active.key === inputKey
  return {
    preview: (enabled ? query.data : undefined) ?? lastPreview,
    current: settled && query.isSuccess,
    error: settled ? query.error : null,
    forcing: settled && active.force && query.isFetching,
    forceRefresh,
  }
}
