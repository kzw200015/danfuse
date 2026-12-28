import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'

import { binding, deferred, fileBinding, newQueryClient, seedSeries } from '@/__tests__/utils'
import { deleteBindingFile, refetchBinding, type Binding } from '@/api/bindings'
import { ApiError } from '@/api/request'
import { useBindingActions, useDeleteBindingFile } from '@/hooks/use-bindings'

vi.mock('@/api/bindings')

describe('useBindingActions & useDeleteBindingFile', () => {
  it('删文件与卡片写操作共享全局 MutationCache 锁，在途期间兄弟钩子立即进入 busy', async () => {
    const queryClient = newQueryClient()
    const seriesInvalidated = seedSeries(queryClient)
    const fb = fileBinding(7)
    const pending = deferred<Binding>()
    vi.mocked(deleteBindingFile).mockReturnValueOnce(pending.promise)

    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    )
    const actions = renderHook(() => useBindingActions(fb), { wrapper })
    const delFile = renderHook(() => useDeleteBindingFile(fb.id), { wrapper })

    expect(actions.result.current.busy).toBe(false)

    act(() => {
      delFile.result.current.mutate(101)
    })
    await waitFor(() => expect(actions.result.current.busy).toBe(true))

    await act(async () => {
      pending.resolve({ ...fb, danmakuCount: 10 })
    })
    await waitFor(() => expect(actions.result.current.busy).toBe(false))
    expect(seriesInvalidated()).toEqual([true, true])
  })

  it('远端重拉遇 422 源失效时记录错误并自动刷新剧详情', async () => {
    const queryClient = newQueryClient()
    const seriesInvalidated = seedSeries(queryClient)
    const rb = binding(3)
    vi.mocked(refetchBinding).mockRejectedValueOnce(new ApiError('视频不存在', 1, 422))

    const { result } = renderHook(() => useBindingActions(rb), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
      ),
    })

    act(() => {
      result.current.refetch.mutate(false)
    })
    await waitFor(() => expect(result.current.error).toBe('视频不存在'))
    expect(seriesInvalidated()).toEqual([true, true])
  })
})
