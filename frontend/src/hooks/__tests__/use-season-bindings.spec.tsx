import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'

import {
  advance,
  deferred,
  folderSeasonBinding,
  newQueryClient,
  seasonBinding,
  seedSeries,
} from '@/__tests__/utils'
import { ApiError } from '@/api/request'
import {
  backfillSeasonBinding,
  deleteSeasonBinding,
  getSeasonBinding,
  refetchSeasonBinding,
  type Preview,
  type SeasonBindingDetail,
} from '@/api/season-bindings'
import {
  previewDebounce,
  seasonBindingKeys,
  useSeasonBindingPreview,
  useSeasonBindingRuntime,
  useWatchSeasonBinding,
} from '@/hooks/use-season-bindings'

import { seriesKeys } from '@/hooks/use-series'

vi.mock('@/api/season-bindings')

function makePreview(title: string): Preview {
  return {
    fromSavedItems: false,
    candidates: [
      {
        collectionKind: null,
        title,
        sourceUrl: null,
        sourceLabel: null,
        finished: false,
        numberedByRule: true,
        current: false,
        defaultSelected: true,
        items: [],
        removed: [],
        overrides: [],
        hasPinConflict: false,
        summary: { create: 0, replace: 0, remove: 0, keep: 0 },
      },
    ],
  }
}

describe('useWatchSeasonBinding', () => {
  // 合集保存表单时当场删掉没有条目的槽位，文件夹当场建出绑定：两种写入之后剧详情都要重新加载
  it.each([
    ['合集', seasonBinding(1, { running: true })],
    ['文件夹', folderSeasonBinding(2)],
  ])('%s的写入成功后把详情放进缓存，让剧列表和剧详情失效', async (_, sb) => {
    const queryClient = newQueryClient()
    const seriesInvalidated = seedSeries(queryClient)
    const { result } = renderHook(useWatchSeasonBinding, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    })
    const detail: SeasonBindingDetail = { ...sb, items: [], emptySlots: [] }

    await act(() => result.current(detail))

    expect(queryClient.getQueryData(seasonBindingKeys.detail(sb.id))).toBe(detail)
    expect(seriesInvalidated()).toEqual([true, true])
  })
})

function createQueryWrapper() {
  const queryClient = newQueryClient()
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  )
}

/** 冲刷挂起的微任务与 TanStack Query 的 0ms 通知批次，不推进假时钟 */
const flushQuery = () => advance(0)

describe('useSeasonBindingPreview', () => {
  it('首次挂载输入非空时立即请求；防抖期内 A -> B -> A 取消多余请求并立刻恢复 current', async () => {
    vi.useFakeTimers()
    const previewA = makePreview('A')
    const fetcher = vi.fn<(input: { v: string }) => Promise<Preview>>(async (input) =>
      makePreview(input.v),
    )
    fetcher.mockResolvedValueOnce(previewA)

    const { result, rerender } = renderHook(
      ({ input }: { input: { v: string } | null }) =>
        useSeasonBindingPreview(['test-preview', 1], fetcher, input),
      {
        initialProps: { input: { v: 'A' } as { v: string } | null },
        wrapper: createQueryWrapper(),
      },
    )

    // 首次挂载在假时钟 0ms 时即触发请求，不等待 600ms 防抖
    await flushQuery()
    expect(fetcher).toHaveBeenCalledTimes(1)
    expect(result.current.current).toBe(true)
    expect(result.current.preview).toBe(previewA)

    // 改为 B（防抖期内 current 为 false，但保留上次成功的预览），在防抖到期前改回 A
    rerender({ input: { v: 'B' } })
    expect(result.current.current).toBe(false)
    expect(result.current.preview).toBe(previewA)

    await advance(previewDebounce / 2)
    rerender({ input: { v: 'A' } })
    expect(result.current.current).toBe(true)

    await advance(previewDebounce)
    expect(fetcher).toHaveBeenCalledTimes(1)
  })

  it('二次预览失败时保留上次预览，修改输入后立即清掉旧错误且乱序响应不污染当前结果', async () => {
    vi.useFakeTimers()
    const previewA = makePreview('A')
    const previewC = makePreview('C')
    const slowB = deferred<Preview>()
    const fetcher = vi.fn<(input: { v: string }) => Promise<Preview>>(async (input) => {
      if (input.v === 'A') return previewA
      if (input.v === 'B-err') throw new Error('预览失败')
      if (input.v === 'B-slow') return slowB.promise
      return previewC
    })

    const { result, rerender } = renderHook(
      ({ input }: { input: { v: string } | null }) =>
        useSeasonBindingPreview(['test-preview', 2], fetcher, input),
      {
        initialProps: { input: { v: 'A' } as { v: string } | null },
        wrapper: createQueryWrapper(),
      },
    )
    await flushQuery()
    expect(result.current.current).toBe(true)

    // 二次预览失败：current 为 false、保留 previewA、露出错误
    rerender({ input: { v: 'B-err' } })
    await advance(previewDebounce)
    await flushQuery()
    expect(result.current.error?.message).toBe('预览失败')
    expect(result.current.current).toBe(false)
    expect(result.current.preview).toBe(previewA)

    // 修改输入后立即清掉旧错误（防抖期内不遮挡等待提示）
    rerender({ input: { v: 'B-slow' } })
    expect(result.current.error).toBeNull()
    await advance(previewDebounce)
    expect(fetcher).toHaveBeenCalledWith({ v: 'B-slow' })

    // B-slow 尚未返回时又切到 C 并成功，随后过期的 B-slow 晚到也不得覆盖 C
    rerender({ input: { v: 'C' } })
    await advance(previewDebounce)
    await flushQuery()
    expect(result.current.current).toBe(true)
    expect(result.current.preview).toBe(previewC)

    await act(async () => {
      slowB.resolve(makePreview('B-stale'))
    })
    expect(result.current.preview).toBe(previewC)
    expect(result.current.current).toBe(true)
  })

  it('forceRefresh 跳过 600ms 防抖立即以 force=true 请求并在飞行期间标记 forcing，后续改输入回到非强制防抖', async () => {
    vi.useFakeTimers()
    const previewA = makePreview('A')
    const previewARefreshed = makePreview('A-refreshed')
    const previewB = makePreview('B')
    const forced = deferred<Preview>()
    const fetcher = vi.fn<
      (input: { v: string }, options?: { force?: boolean }) => Promise<Preview>
    >(async (input, options) => {
      if (options?.force) return forced.promise
      return input.v === 'A' ? previewA : previewB
    })

    const { result, rerender } = renderHook(
      ({ input }: { input: { v: string } | null }) =>
        useSeasonBindingPreview(['test-preview', 3], fetcher, input),
      {
        initialProps: { input: { v: 'A' } as { v: string } | null },
        wrapper: createQueryWrapper(),
      },
    )
    await flushQuery()
    expect(result.current.current).toBe(true)
    expect(result.current.forcing).toBe(false)

    // 点击强制刷新：0ms 立即发起 force=true，期间 forcing=true、current=false、保留旧预览
    act(() => result.current.forceRefresh())
    await flushQuery()
    expect(fetcher).toHaveBeenLastCalledWith({ v: 'A' }, { force: true })
    expect(result.current.forcing).toBe(true)
    expect(result.current.current).toBe(false)
    expect(result.current.preview).toBe(previewA)

    await act(async () => {
      forced.resolve(previewARefreshed)
    })
    await flushQuery()
    expect(result.current.forcing).toBe(false)
    expect(result.current.current).toBe(true)
    expect(result.current.preview).toBe(previewARefreshed)

    // 刷新完成后修改输入：恢复 600ms 防抖且不携带 force
    rerender({ input: { v: 'B' } })
    expect(fetcher).toHaveBeenCalledTimes(2)
    await advance(previewDebounce)
    await flushQuery()
    expect(fetcher).toHaveBeenLastCalledWith({ v: 'B' })
    expect(result.current.forcing).toBe(false)
    expect(result.current.preview).toBe(previewB)
  })

  it('输入变为 null 后，早先在途请求晚到不得污染预览结果', async () => {
    vi.useFakeTimers()
    const slowA = deferred<Preview>()
    const fetcher = vi.fn<(input: { v: string }) => Promise<Preview>>(() => slowA.promise)

    const { result, rerender } = renderHook(
      ({ input }: { input: { v: string } | null }) =>
        useSeasonBindingPreview(['test-preview', 4], fetcher, input),
      {
        initialProps: { input: { v: 'A' } as { v: string } | null },
        wrapper: createQueryWrapper(),
      },
    )
    await flushQuery()
    expect(fetcher).toHaveBeenCalledTimes(1)

    // 输入清空（变为 null），防抖到期后禁用查询
    rerender({ input: null })
    await advance(previewDebounce)
    await flushQuery()

    // 早先请求晚到，但当前输入已无效，不应写入 lastPreview
    await act(async () => {
      slowA.resolve(makePreview('A-stale'))
    })
    await flushQuery()
    expect(result.current.preview).toBeUndefined()
    expect(result.current.current).toBe(false)
  })

  it('keyPrefix 变化时立即同步为新输入（不把旧 debounced 值带到新前缀），变为 null 时立即禁用且清空旧预览', async () => {
    vi.useFakeTimers()
    const previewLink = makePreview('disambig')
    const previewAnimeko = makePreview('animeko')
    const fetcher = vi.fn<(input: { adapter?: string; v: string }) => Promise<Preview>>(
      async (input) => (input.adapter === 'animeko' ? previewAnimeko : previewLink),
    )

    const { result, rerender } = renderHook(
      ({ prefix, input }: { prefix: string; input: { adapter?: string; v: string } | null }) =>
        useSeasonBindingPreview(['test-preview', prefix], fetcher, input),
      {
        initialProps: {
          prefix: 'link::1',
          input: { v: '1' } as { adapter?: string; v: string } | null,
        },
        wrapper: createQueryWrapper(),
      },
    )

    await flushQuery()
    expect(fetcher).toHaveBeenCalledTimes(1)
    expect(fetcher).toHaveBeenLastCalledWith({ v: '1' })
    expect(result.current.preview).toBe(previewLink)

    // 切换 keyPrefix 并携带新 input（模拟消歧选源）：0ms 只发 1 次带新 adapter 的请求，绝不拿旧 input 复发
    rerender({ prefix: 'link:animeko:1', input: { adapter: 'animeko', v: '1' } })
    expect(result.current.preview).toBeUndefined()
    await flushQuery()
    expect(fetcher).toHaveBeenCalledTimes(2)
    expect(fetcher).toHaveBeenLastCalledWith({ adapter: 'animeko', v: '1' })
    expect(result.current.preview).toBe(previewAnimeko)
    expect(result.current.current).toBe(true)

    // 600ms 后也不会再次重复请求
    await advance(previewDebounce)
    expect(fetcher).toHaveBeenCalledTimes(2)

    // 切换 keyPrefix 且 input 为 null（模拟切到搜索源或更换作品）：不发任何请求且旧预览立即清空
    rerender({ prefix: 'search-empty', input: null })
    expect(result.current.preview).toBeUndefined()
    expect(result.current.current).toBe(false)
    await advance(previewDebounce)
    expect(fetcher).toHaveBeenCalledTimes(2)
  })

  it('同一表单内来回切源时复用已预览的缓存（无空白闪烁、不重发请求），卸载后缓存清理', async () => {
    vi.useFakeTimers()
    const previewAnimeko = makePreview('animeko')
    const previewDandan = makePreview('dandanplay')
    const fetcher = vi.fn<(input: { adapter: string; v: string }) => Promise<Preview>>(
      async (input) => (input.adapter === 'animeko' ? previewAnimeko : previewDandan),
    )
    const wrapper = createQueryWrapper()

    const { result, rerender, unmount } = renderHook(
      ({ prefix, input }: { prefix: string; input: { adapter: string; v: string } }) =>
        useSeasonBindingPreview(['test-preview', prefix], fetcher, input),
      {
        initialProps: { prefix: 'link:animeko:1', input: { adapter: 'animeko', v: '1' } },
        wrapper,
      },
    )

    await flushQuery()
    expect(fetcher).toHaveBeenCalledTimes(1)
    expect(result.current.preview).toBe(previewAnimeko)

    // 首次切到弹弹play：发起 1 次请求
    rerender({ prefix: 'link:dandanplay:1', input: { adapter: 'dandanplay', v: '1' } })
    expect(result.current.preview).toBeUndefined()
    await flushQuery()
    expect(fetcher).toHaveBeenCalledTimes(2)
    expect(result.current.preview).toBe(previewDandan)

    // 切回 Animeko：同帧直接命中本表单缓存，不闪烁也不重复请求
    rerender({ prefix: 'link:animeko:1', input: { adapter: 'animeko', v: '1' } })
    expect(result.current.preview).toBe(previewAnimeko)
    expect(result.current.current).toBe(true)
    await advance(previewDebounce)
    expect(fetcher).toHaveBeenCalledTimes(2)

    // 卸载表单后重新打开：缓存已清，重新请求
    unmount()
    renderHook(
      () =>
        useSeasonBindingPreview(['test-preview', 'link:animeko:1'], fetcher, {
          adapter: 'animeko',
          v: '1',
        }),
      { wrapper },
    )
    await flushQuery()
    expect(fetcher).toHaveBeenCalledTimes(3)
  })
})

describe('useSeasonBindingRuntime', () => {
  it('backfill / batchRefetch 遇 409 自动拉详情并进入轮询，不依赖外部 refetch 后门', async () => {
    vi.useFakeTimers()
    vi.mocked(getSeasonBinding).mockReset()
    const queryClient = newQueryClient()
    seedSeries(queryClient)
    const sb = seasonBinding(1, { running: false, refetching: false })
    vi.mocked(backfillSeasonBinding).mockRejectedValueOnce(new ApiError('正在补建', 1, 409))
    vi.mocked(getSeasonBinding)
      .mockResolvedValueOnce({ ...sb, running: true, items: [], emptySlots: [] })
      .mockResolvedValueOnce({ ...sb, running: false, items: [], emptySlots: [] })

    const { result } = renderHook(() => useSeasonBindingRuntime(1, sb, false), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    })

    act(() => {
      result.current.backfill.mutate()
    })
    await flushQuery()
    expect(getSeasonBinding).toHaveBeenCalledTimes(1)
    expect(result.current.running).toBe(true)
    expect(result.current.error).toBeNull()

    await advance(1000)
    await advance(1)
    expect(getSeasonBinding).toHaveBeenCalledTimes(2)
    expect(result.current.running).toBe(false)
  })

  it('batchRefetch 遇 409 拉取详情进入 refetching 轮询；删除成功会移除详情缓存并刷新剧详情', async () => {
    vi.useFakeTimers()
    vi.mocked(getSeasonBinding).mockReset()
    const queryClient = newQueryClient()
    const seriesInvalidated = seedSeries(queryClient)
    const sb = seasonBinding(1, { running: false, refetching: false })
    vi.mocked(refetchSeasonBinding).mockRejectedValueOnce(new ApiError('正在批量重拉', 1, 409))
    vi.mocked(getSeasonBinding).mockResolvedValueOnce({
      ...sb,
      refetching: true,
      items: [],
      emptySlots: [],
    })
    vi.mocked(deleteSeasonBinding).mockResolvedValueOnce(null)

    const { result } = renderHook(() => useSeasonBindingRuntime(1, sb, false), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    })

    act(() => {
      result.current.batchRefetch.mutate({ scope: 'all', clear: false })
    })
    await flushQuery()
    expect(result.current.refetching).toBe(true)
    expect(queryClient.getQueryData(seasonBindingKeys.detail(1))).toBeDefined()

    act(() => {
      result.current.remove.mutate()
    })
    await flushQuery()
    expect(queryClient.getQueryData(seasonBindingKeys.detail(1))).toBeUndefined()
    expect(seriesInvalidated()).toEqual([true, true])
  })

  it('展开态删除返回 404 时不会因移除缓存而对已删季绑定重发 getSeasonBinding', async () => {
    vi.useFakeTimers()
    vi.mocked(getSeasonBinding).mockReset()
    const queryClient = newQueryClient()
    const seriesInvalidated = seedSeries(queryClient)
    const sb = seasonBinding(1, { running: false, refetching: false })
    vi.mocked(getSeasonBinding).mockResolvedValueOnce({ ...sb, items: [], emptySlots: [] })
    vi.mocked(deleteSeasonBinding).mockRejectedValueOnce(new ApiError('季绑定不存在', 1, 404))

    const { result } = renderHook(() => useSeasonBindingRuntime(1, sb, true), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    })
    await flushQuery()
    expect(getSeasonBinding).toHaveBeenCalledTimes(1)

    act(() => {
      result.current.remove.mutate()
    })
    await flushQuery()
    await advance(1)
    expect(result.current.error).toBe('季绑定不存在')
    expect(getSeasonBinding).toHaveBeenCalledTimes(1)
    expect(queryClient.getQueryData(seasonBindingKeys.detail(1))).toBeUndefined()
    expect(seriesInvalidated()).toEqual([true, true])
  })

  it('剧详情结构相同但 dataUpdatedAt 推进时，响应式感知更新并恢复轮询', async () => {
    vi.useFakeTimers()
    vi.mocked(getSeasonBinding).mockReset()
    const queryClient = newQueryClient()
    const sbRunning = seasonBinding(1, { running: true, refetching: false })
    const initialSeries = { id: 1 }
    queryClient.setQueryData(seriesKeys.detail(1), initialSeries)

    // T0：首次拉详情时已观察到运行结束（running: false）
    vi.mocked(getSeasonBinding)
      .mockResolvedValueOnce({ ...sbRunning, running: false, items: [], emptySlots: [] })
      .mockResolvedValueOnce({ ...sbRunning, running: true, items: [], emptySlots: [] })

    const { result } = renderHook(() => useSeasonBindingRuntime(1, sbRunning, false), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    })
    await flushQuery()
    await advance(1)
    expect(result.current.running).toBe(false)
    expect(getSeasonBinding).toHaveBeenCalledTimes(1)

    // T2：父级未重渲染（binding 引用不变），仅剧详情缓存推进 dataUpdatedAt（结构相同）
    await advance(100)
    act(() => {
      queryClient.setQueryData(seriesKeys.detail(1), { id: 1 })
    })
    await flushQuery()
    await advance(1)
    expect(getSeasonBinding).toHaveBeenCalledTimes(2)
    expect(result.current.running).toBe(true)
  })
})
