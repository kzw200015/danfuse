import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  advance,
  mockSyncRuns,
  mockViewport,
  renderRoutes,
  seedSeries,
  settings,
  syncRun,
} from '@/__tests__/utils'
import { ApiError } from '@/api/request'
import { getSettings } from '@/api/settings'
import { getSyncRun, triggerSync } from '@/api/sync'

vi.mock('@/api/settings')
vi.mock('@/api/sync')

const jellyfin = settings({
  catalogSource: {
    kind: 'jellyfin',
    url: 'http://192.168.1.10:8096',
    publicUrl: '',
    libraries: ['番剧'],
  },
  syncInterval: 86400,
})

let server: ReturnType<typeof mockSyncRuns>

beforeEach(() => {
  // 轮询的定时器用假时间推进；shouldAdvanceTime 让其他定时器（渲染、toast、findBy）照常走
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.mocked(getSettings).mockResolvedValue(jellyfin)
  server = mockSyncRuns()
})

const syncNav = () => screen.findByRole('link', { name: /^同步/ })

/** 同步记录列表区域内的指定记录按钮 */
async function findRunItem(id: number) {
  const list = await screen.findByRole('list', { name: '同步记录列表' })
  return within(list).findByRole('button', { name: new RegExp(`#${id}\\b`) })
}

/** 等同步记录列表区取到后再点"立即同步"，免得列表的第一次请求晚于触发、直接取到这次同步 */
async function clickSyncNow() {
  const region = await screen.findByRole('region', { name: '同步记录' })
  await waitFor(() => {
    expect(
      within(region).queryByRole('list', { name: '同步记录列表' }) ??
        within(region).queryByText('还没有同步过'),
    ).not.toBeNull()
  })
  fireEvent.click(screen.getByRole('button', { name: '立即同步' }))
}

describe('标题行与立即同步', () => {
  it('触发后提示，顶栏和列表显示新的同步，结束后让剧列表失效', async () => {
    server.runs = [syncRun(1)]
    vi.mocked(triggerSync).mockImplementation(async () => {
      server.runs.unshift(syncRun(2, { status: 'running', finishedAt: null, total: null, done: 0 }))
      return { id: 2 }
    })
    const { queryClient } = renderRoutes('/sync')
    const invalidated = seedSeries(queryClient)

    await clickSyncNow()

    expect(await screen.findByText('已开始同步 #2')).toBeInTheDocument()
    // 还在列出媒体库
    expect(await within(await syncNav()).findByText('…')).toBeInTheDocument()
    expect(await findRunItem(2)).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: '同步中…' })).toBeDisabled()

    server.updateLatest({ total: 2, done: 1 })
    await advance(2000)
    expect(await within(await syncNav()).findByText('1/2')).toBeInTheDocument()
    expect(invalidated()).toEqual([false, false])

    server.updateLatest({
      status: 'succeeded',
      done: 2,
      createdSeries: 2,
      finishedAt: '2026-10-05T08:02:00Z',
    })
    await advance(2000)
    await waitFor(() => expect(invalidated()).toEqual([true, true]))
    expect(await screen.findByRole('button', { name: '立即同步' })).toBeEnabled()
  })

  it('已有同步在跑（还没轮询到，例如定时或其他实例刚开始的）时提示，轮询到之后"立即同步"禁用', async () => {
    server.runs = [syncRun(1)]
    vi.mocked(triggerSync).mockRejectedValue(new ApiError('同步正在进行', 1, 409))
    renderRoutes('/sync')

    await clickSyncNow()
    expect(await screen.findByRole('alert')).toHaveTextContent('同步正在进行')

    server.runs.unshift(syncRun(2, { status: 'running', finishedAt: null, total: 3, done: 1 }))
    await advance(2000)
    expect(await screen.findByRole('button', { name: '同步中…' })).toBeDisabled()
    expect(await findRunItem(2)).toBeInTheDocument()
    expect(await within(await syncNav()).findByText('1/3')).toBeInTheDocument()
  })

  it('选中的同步还在运行时轮询详情，结束后停止', async () => {
    server.runs = [syncRun(1, { status: 'running', finishedAt: null, total: 3, done: 1 })]
    renderRoutes('/sync')
    expect(await screen.findByText('同步 #1')).toBeInTheDocument()

    server.updateLatest({ warningCount: 1, warnings: ['乙：没有有效的集，整部跳过'] })
    await advance(2000)
    expect(await screen.findByText('乙：没有有效的集，整部跳过')).toBeInTheDocument()

    server.updateLatest({ status: 'succeeded', done: 3, finishedAt: '2026-10-05T08:02:00Z' })
    await advance(2000)
    await waitFor(() => expect(screen.getByRole('button', { name: '立即同步' })).toBeEnabled())
    await advance(2000)
    const calls = vi.mocked(getSyncRun).mock.calls.length
    await advance(6000)
    expect(getSyncRun).toHaveBeenCalledTimes(calls)
  })

  it('其他失败显示在按钮下方，可以关闭', async () => {
    vi.mocked(triggerSync).mockRejectedValue(new ApiError('服务正在关闭', 1, 503))
    renderRoutes('/sync')

    await clickSyncNow()

    expect(await screen.findByRole('alert')).toHaveTextContent('服务正在关闭')
    fireEvent.click(screen.getByRole('button', { name: '关闭' }))
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
  })

  it('未配置目录源时提示，"立即同步"禁用', async () => {
    vi.mocked(getSettings).mockResolvedValue(settings())
    renderRoutes('/sync')

    expect(await screen.findByText('未配置目录源')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '立即同步' })).toBeDisabled()
  })

  it('标题旁显示定时间隔和最近一次同步的开始时间', async () => {
    vi.setSystemTime(new Date('2026-10-05T11:00:00Z'))
    server.runs = [syncRun(1)]
    renderRoutes('/sync')

    expect(
      await screen.findByText('每 24 小时自动同步一次，最近一次开始于 3 小时前'),
    ).toBeInTheDocument()
  })
})

describe('桌面端主从双栏（>= lg）', () => {
  it('默认选中并高亮最近一次，点左侧列表即时切换右侧详情与 ?run', async () => {
    server.runs = [
      syncRun(2, { createdSeries: 1, createdSeasons: 2, createdEpisodes: 12 }),
      syncRun(1, {
        trigger: 'schedule',
        status: 'failed',
        total: null,
        done: 0,
        error: '列出媒体库失败：GET /Library/VirtualFolders: 401 Unauthorized',
      }),
    ]
    const { router } = renderRoutes('/sync')

    const run2 = await findRunItem(2)
    const run1 = await findRunItem(1)
    expect(run2).toHaveAttribute('aria-pressed', 'true')
    expect(run1).toHaveAttribute('aria-pressed', 'false')

    const detail = screen.getByRole('region', { name: '同步详情' })
    expect(await within(detail).findByText('同步 #2')).toBeInTheDocument()
    expect(within(detail).getByText('新增 剧 1 · 季 2 · 集 12')).toBeInTheDocument()

    fireEvent.click(run1)

    expect(await within(detail).findByText('同步 #1')).toBeInTheDocument()
    expect(router.state.location.search).toBe('?run=1')
    expect(run1).toHaveAttribute('aria-pressed', 'true')
    expect(run2).toHaveAttribute('aria-pressed', 'false')
    expect(within(detail).getByRole('alert')).toHaveTextContent(
      '失败原因：列出媒体库失败：GET /Library/VirtualFolders: 401 Unauthorized',
    )
  })

  it('直接访问带 ?run= 的地址时高亮对应记录并加载其详情', async () => {
    server.runs = [syncRun(2), syncRun(1, { createdEpisodes: 8 })]
    renderRoutes('/sync?run=1')

    expect(await findRunItem(1)).toHaveAttribute('aria-pressed', 'true')
    expect(await findRunItem(2)).toHaveAttribute('aria-pressed', 'false')
    const detail = screen.getByRole('region', { name: '同步详情' })
    expect(await within(detail).findByText('同步 #1')).toBeInTheDocument()
    expect(within(detail).getByText(/集 8/)).toBeInTheDocument()
  })

  it('中断的同步说明已提交的部分保留', async () => {
    server.runs = [syncRun(1, { status: 'interrupted', finishedAt: null, total: 5, done: 2 })]
    renderRoutes('/sync?run=1')

    expect(await screen.findByText(/已提交的部分保留，重新同步即可补齐/)).toBeInTheDocument()
  })

  it('警告超过保存的条数时注明总数', async () => {
    const warnings = Array.from({ length: 200 }, (_, i) => `剧${i}：没有有效的集，整部跳过`)
    server.runs = [syncRun(1, { warningCount: 250, warnings })]
    renderRoutes('/sync?run=1')

    expect(await screen.findByText('共 250 条，只保存了前 200 条')).toBeInTheDocument()
    const list = screen.getByRole('list', { name: '警告' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(200)
  })

  it('选中的同步不存在时显示原因并可返回同步列表', async () => {
    server.runs = [syncRun(1)]
    const { router } = renderRoutes('/sync?run=9')

    expect(await screen.findByRole('alert')).toHaveTextContent('同步记录不存在')
    fireEvent.click(screen.getByRole('link', { name: '返回同步列表' }))
    await waitFor(() => expect(router.state.location.search).toBe(''))
    expect(await screen.findByText('同步 #1')).toBeInTheDocument()
  })

  it('?run= 不是合法的 ID 时不发请求，直接显示不存在并可返回列表', async () => {
    server.runs = [syncRun(1)]
    const { router } = renderRoutes('/sync?run=abc')

    expect(await screen.findByRole('alert')).toHaveTextContent('同步记录不存在')
    expect(await findRunItem(1)).toBeInTheDocument()
    expect(getSyncRun).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('link', { name: '返回同步列表' }))
    await waitFor(() => expect(router.state.location.search).toBe(''))
  })
})

describe('中窄屏主从切换（< lg）', () => {
  it.each(['mobile', 'tablet'] as const)(
    '%s：默认展示页头与记录卡片列表（不展详情），点击进入详情子视图且不硬滚动，点返回回到列表',
    async (tier) => {
      mockViewport(tier)
      vi.setSystemTime(new Date('2026-10-05T11:00:00Z'))
      const scrollIntoView = vi.spyOn(Element.prototype, 'scrollIntoView')
      server.runs = [syncRun(2), syncRun(1, { createdSeries: 3 })]
      const { router } = renderRoutes('/sync')

      expect(
        await screen.findByText('每 24 小时自动同步一次，最近一次开始于 3 小时前'),
      ).toBeInTheDocument()
      expect(screen.getByRole('button', { name: '立即同步' })).toBeEnabled()
      const run1 = await findRunItem(1)
      expect(screen.queryByRole('region', { name: '同步详情' })).not.toBeInTheDocument()
      expect(getSyncRun).not.toHaveBeenCalled()

      fireEvent.click(run1)

      expect(router.state.location.search).toBe('?run=1')
      expect(await screen.findByText('同步 #1')).toBeInTheDocument()
      expect(screen.getByText(/新增 剧 3/)).toBeInTheDocument()
      expect(screen.queryByRole('list', { name: '同步记录列表' })).not.toBeInTheDocument()
      expect(scrollIntoView).not.toHaveBeenCalled()

      fireEvent.click(screen.getByRole('link', { name: '返回同步列表' }))

      await waitFor(() => expect(router.state.location.search).toBe(''))
      expect(await findRunItem(2)).toBeInTheDocument()
      expect(screen.queryByText('同步 #1')).not.toBeInTheDocument()
    },
  )

  it('直接访问带 ?run= 的地址时直接展示详情子视图，点击返回回到列表', async () => {
    mockViewport('mobile')
    server.runs = [syncRun(2), syncRun(1, { createdSeasons: 4 })]
    const { router } = renderRoutes('/sync?run=1')

    expect(await screen.findByText('同步 #1')).toBeInTheDocument()
    expect(screen.getByText(/季 4/)).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: '同步记录列表' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('link', { name: '返回同步列表' }))
    await waitFor(() => expect(router.state.location.search).toBe(''))
    expect(await findRunItem(2)).toBeInTheDocument()
  })

  it.each([
    { query: '?run=9', expectRequest: true },
    { query: '?run=abc', expectRequest: false },
  ])('直接访问无效地址 $query 时展示明确错误提示并可返回列表', async ({ query, expectRequest }) => {
    mockViewport('mobile')
    server.runs = [syncRun(1)]
    const { router } = renderRoutes(`/sync${query}`)

    expect(await screen.findByRole('alert')).toHaveTextContent('同步记录不存在')
    expect(vi.mocked(getSyncRun).mock.calls.length > 0).toBe(expectRequest)

    fireEvent.click(screen.getByRole('link', { name: '返回同步列表' }))
    await waitFor(() => expect(router.state.location.search).toBe(''))
    expect(await findRunItem(1)).toBeInTheDocument()
  })

  it('触发立即同步后自动切入新建同步详情并轮询，结束后使目录缓存失效', async () => {
    mockViewport('mobile')
    server.runs = [syncRun(1)]
    vi.mocked(triggerSync).mockImplementation(async () => {
      server.runs.unshift(syncRun(2, { status: 'running', finishedAt: null, total: 2, done: 0 }))
      return { id: 2 }
    })
    const { queryClient, router } = renderRoutes('/sync')
    const invalidated = seedSeries(queryClient)

    await clickSyncNow()

    expect(await screen.findByText('已开始同步 #2')).toBeInTheDocument()
    expect(router.state.location.search).toBe('?run=2')
    expect(await screen.findByText('同步 #2')).toBeInTheDocument()

    server.updateLatest({
      status: 'succeeded',
      done: 2,
      warningCount: 1,
      warnings: ['新剧：缺少集号'],
      finishedAt: '2026-10-05T08:02:00Z',
    })
    await advance(2000)

    expect(await screen.findByText('新剧：缺少集号')).toBeInTheDocument()
    await waitFor(() => expect(invalidated()).toEqual([true, true]))

    fireEvent.click(screen.getByRole('link', { name: '返回同步列表' }))
    expect(await findRunItem(2)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '立即同步' })).toBeEnabled()
  })

  it('视口跨越 lg 断点缩放时保持 ?run 定位不丢失', async () => {
    const viewport = mockViewport('desktop')
    server.runs = [syncRun(2), syncRun(1)]
    renderRoutes('/sync')

    fireEvent.click(await findRunItem(1))
    expect(await screen.findByText('同步 #1')).toBeInTheDocument()

    viewport.set('mobile')
    expect(screen.queryByRole('list', { name: '同步记录列表' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: '返回同步列表' })).toBeInTheDocument()
    expect(screen.getByText('同步 #1')).toBeInTheDocument()

    viewport.set('desktop')
    expect(await findRunItem(1)).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByText('同步 #1')).toBeInTheDocument()
  })
})

describe('警告筛选与复制', () => {
  it('按关键词筛选警告，并一键复制当前命中的警告', async () => {
    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })
    server.runs = [
      syncRun(1, {
        warningCount: 2,
        warnings: ['剧 A：缺少集号', '电影 B：无 TMDB'],
      }),
    ]
    renderRoutes('/sync?run=1')

    expect(await screen.findByText('共 2 条')).toBeInTheDocument()

    fireEvent.change(screen.getByRole('textbox', { name: '筛选警告' }), {
      target: { value: '电影 B' },
    })
    expect(screen.getByText('共 2 条（命中 1 条）')).toBeInTheDocument()
    expect(screen.queryByText('剧 A：缺少集号')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '复制全部警告' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('电影 B：无 TMDB'))
    expect(await screen.findByText('已复制 1 条警告')).toBeInTheDocument()
  })

  it('剪贴板不可用时展示降级提示且可关闭', async () => {
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: vi.fn<(text: string) => Promise<void>>().mockRejectedValue(new Error('denied')),
      },
      configurable: true,
    })
    const originalExecCommand = document.execCommand
    document.execCommand = vi.fn<() => boolean>().mockReturnValue(false)
    try {
      server.runs = [syncRun(1, { warningCount: 1, warnings: ['剧 A：缺少集号'] })]
      renderRoutes('/sync?run=1')

      fireEvent.click(await screen.findByRole('button', { name: '复制全部警告' }))
      const alert = await screen.findByRole('alert')
      expect(alert).toHaveTextContent('浏览器不允许写剪贴板，请手动选中复制')

      fireEvent.click(within(alert).getByRole('button', { name: '关闭' }))
      await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
    } finally {
      document.execCommand = originalExecCommand
    }
  })
})
