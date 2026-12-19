import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import { clearLogs, listLogs, type LogEntry, type LogsResponse } from '@/api/logs'
import { ApiError } from '@/api/request'
import { advance, mockClipboard, mockRootLayout, renderRoutes } from '@/__tests__/utils'

vi.mock('@/api/logs')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

function logEntry(seq: number, patch: Partial<LogEntry> = {}): LogEntry {
  return {
    seq,
    time: `2026-12-20T00:00:0${seq}.000Z`,
    level: 'info',
    message: `message-${seq}`,
    attrs: [],
    ...patch,
  }
}

function logsResponse(entries: LogEntry[], patch: Partial<LogsResponse> = {}): LogsResponse {
  return {
    capacity: 1000,
    level: 'info',
    dropped: 0,
    entries,
    ...patch,
  }
}

beforeEach(() => {
  mockRootLayout()
  vi.mocked(clearLogs).mockResolvedValue(null)
})

describe('日志页', () => {
  it('展示内存日志、容量与淘汰计数，支持按级别、关键词筛选与排序切换', async () => {
    vi.mocked(listLogs).mockResolvedValue(
      logsResponse(
        [
          logEntry(1, {
            level: 'info',
            message: 'database connected',
            attrs: [{ key: 'host', value: 'pg' }],
          }),
          logEntry(2, {
            level: 'warn',
            message: 'poster timeout',
            attrs: [{ key: 'series', value: '星海旅人' }],
          }),
          logEntry(3, {
            level: 'error',
            message: 'sync failed',
            attrs: [{ key: 'code', value: '502' }],
          }),
        ],
        { capacity: 500, dropped: 12 },
      ),
    )

    renderRoutes('/logs')

    expect(
      await screen.findByText(/当前 3 \/ 500 条 · 已淘汰 12 条 · 服务端级别 INFO/),
    ).toBeInTheDocument()

    // 默认最新在前
    const list = screen.getByRole('list', { name: '日志列表' })
    const items = within(list).getAllByRole('listitem')
    expect(items.map((el) => el.textContent)).toEqual([
      expect.stringContaining('sync failed'),
      expect.stringContaining('poster timeout'),
      expect.stringContaining('database connected'),
    ])

    // 切换为时间正序
    fireEvent.click(screen.getByRole('button', { name: '最新在前' }))
    expect(screen.getByRole('button', { name: '时间正序' })).toBeInTheDocument()
    expect(within(list).getAllByRole('listitem')[0]).toHaveTextContent('database connected')

    // 按级别过滤
    const levelGroup = screen.getByRole('group', { name: '日志级别' })
    fireEvent.click(within(levelGroup).getByRole('button', { name: /WARN/ }))
    expect(within(list).getAllByRole('listitem')).toHaveLength(1)
    expect(within(list).getByRole('listitem')).toHaveTextContent('poster timeout')
    expect(screen.getByText(/命中 1 条/)).toBeInTheDocument()

    // 切回全部后按关键词搜索字段
    fireEvent.click(within(levelGroup).getByRole('button', { name: /全部/ }))
    fireEvent.change(screen.getByRole('textbox', { name: '筛选日志' }), {
      target: { value: 'code=502' },
    })
    await waitFor(() => expect(within(list).getAllByRole('listitem')).toHaveLength(1))
    expect(within(list).getByRole('listitem')).toHaveTextContent('sync failed')

    // 无匹配时给出提示
    fireEvent.change(screen.getByRole('textbox', { name: '筛选日志' }), {
      target: { value: 'no-such-log' },
    })
    expect(await screen.findByText('没有匹配的日志')).toBeInTheDocument()
  })

  it('支持复制当前筛选日志，并在确认后清空内存日志', async () => {
    const entries = [
      logEntry(1, { level: 'info', message: 'server started' }),
      logEntry(2, {
        level: 'error',
        message: 'boom',
        attrs: [{ key: 'err', value: 'bad gateway' }],
      }),
    ]
    let current = logsResponse(entries)
    vi.mocked(listLogs).mockImplementation(async () => structuredClone(current))
    vi.mocked(clearLogs).mockImplementation(async () => {
      current = logsResponse([])
      return null
    })

    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    mockClipboard({ writeText })

    renderRoutes('/logs')
    await screen.findByRole('list', { name: '日志列表' })

    // 筛选仅 ERROR 后复制
    fireEvent.click(
      within(screen.getByRole('group', { name: '日志级别' })).getByRole('button', {
        name: /ERROR/,
      }),
    )
    fireEvent.click(screen.getByRole('button', { name: '复制' }))
    expect(await screen.findByText('已复制 1 条日志')).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith(
      expect.stringContaining('[ERROR] boom err="bad gateway"'),
    )

    // 点击清空弹出确认框，确认后调用接口并显示空状态
    fireEvent.click(screen.getByRole('button', { name: '清空' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('不影响已输出到标准输出的日志')
    fireEvent.click(within(dialog).getByRole('button', { name: '确认清空' }))

    expect(await screen.findByText('已清空内存日志')).toBeInTheDocument()
    expect(await screen.findByText('暂无日志')).toBeInTheDocument()
    expect(clearLogs).toHaveBeenCalled()
  })

  it('默认不轮询，支持手动刷新与按需开启/关闭自动刷新', async () => {
    let entries = [logEntry(1, { message: 'booted' })]
    vi.mocked(listLogs).mockImplementation(async () => logsResponse(structuredClone(entries)))

    vi.useFakeTimers({ shouldAdvanceTime: true })
    renderRoutes('/logs')

    expect(await screen.findByText('booted')).toBeInTheDocument()
    const autoBtn = screen.getByRole('button', { name: '自动刷新' })
    expect(autoBtn).toHaveAttribute('aria-pressed', 'false')

    // 默认不轮询
    entries = [...entries, logEntry(2, { message: 'manual-entry' })]
    await advance(4500)
    expect(screen.queryByText('manual-entry')).not.toBeInTheDocument()

    // 手动刷新立即拿到
    fireEvent.click(screen.getByRole('button', { name: '刷新' }))
    expect(await screen.findByText('manual-entry')).toBeInTheDocument()

    // 开启自动刷新后按 2 秒轮询
    fireEvent.click(autoBtn)
    expect(autoBtn).toHaveAttribute('aria-pressed', 'true')
    entries = [...entries, logEntry(3, { message: 'polled-entry' })]
    await advance(2100)
    expect(await screen.findByText('polled-entry')).toBeInTheDocument()

    // 再次点击关闭后停止轮询
    fireEvent.click(autoBtn)
    expect(autoBtn).toHaveAttribute('aria-pressed', 'false')
    entries = [...entries, logEntry(4, { message: 'after-stop' })]
    await advance(4500)
    expect(screen.queryByText('after-stop')).not.toBeInTheDocument()
  })

  it('加载失败时展示错误提示', async () => {
    vi.mocked(listLogs).mockRejectedValue(new ApiError('读取日志失败', 1, 500))

    renderRoutes('/logs')

    expect(await screen.findByRole('alert')).toHaveTextContent('读取日志失败')
  })
})
