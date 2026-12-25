import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import { listBlockedWords } from '@/api/blocked-words'
import { ApiError } from '@/api/request'
import { listSeries } from '@/api/series'
import { getSettings, updateSyncSettings, type Settings } from '@/api/settings'
import { listSyncRuns } from '@/api/sync'
import { mockRootLayout, renderRoutes, settings } from '@/__tests__/utils'

vi.mock('@/api/blocked-words')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

beforeEach(() => {
  vi.mocked(listBlockedWords).mockResolvedValue([])
  vi.mocked(listSeries).mockResolvedValue([])
  vi.mocked(listSyncRuns).mockResolvedValue([])
  mockRootLayout()
})

const jellyfinSource = {
  kind: 'jellyfin',
  url: 'http://jellyfin:8096',
  publicUrl: '',
  libraries: ['番剧'],
  listTimeoutMs: 120_000,
  posterTimeoutMs: 30_000,
  apiKeyConfigured: true,
}

async function openSyncSettingsCard() {
  const result = renderRoutes('/settings')
  const card = await screen.findByRole('region', { name: '定时同步' })
  return { ...result, card }
}

describe('定时同步设置卡片', () => {
  it('支持开关定时同步、按小时数值输入与保留次数编辑，保存后同步页文案立即联动更新', async () => {
    let current: Settings = settings({
      catalogSource: jellyfinSource,
      sync: { intervalMs: 0, keepRuns: 20 },
    })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateSyncSettings).mockImplementation(async (payload) => {
      current = settings({
        ...current,
        sync: { intervalMs: payload.intervalMs, keepRuns: payload.keepRuns },
      })
      return structuredClone(current)
    })

    const { card } = await openSyncSettingsCard()

    const toggle = within(card).getByRole('switch', { name: '开启定时同步' })
    const saveButton = within(card).getByRole('button', { name: '保存' })
    expect(toggle).toHaveAttribute('aria-checked', 'false')
    expect(within(card).queryByLabelText('同步间隔')).not.toBeInTheDocument()
    expect(within(card).getByLabelText('保留记录')).toHaveValue('20')
    expect(saveButton).toBeDisabled()

    // 1. 开启定时同步，输入 1.5 小时并调整保留次数为 35，保存提交 5400000 毫秒
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-checked', 'true')
    const intervalInput = within(card).getByLabelText('同步间隔')
    expect(intervalInput).toHaveValue('24')

    fireEvent.change(intervalInput, { target: { value: '1.5' } })
    fireEvent.change(within(card).getByLabelText('保留记录'), { target: { value: '35' } })
    expect(saveButton).toBeEnabled()
    fireEvent.click(saveButton)

    await waitFor(() =>
      expect(updateSyncSettings).toHaveBeenCalledWith({ intervalMs: 5_400_000, keepRuns: 35 }),
    )
    expect(await screen.findByText('定时同步设置已保存')).toBeInTheDocument()

    // 导航到同步页：标题旁文案立即按新设置联动更新
    fireEvent.click(screen.getByRole('link', { name: /^同步/ }))
    expect(await screen.findByText('每 1 小时 30 分钟自动同步一次')).toBeInTheDocument()

    // 2. 返回设置页关闭定时同步并保存，提交 intervalMs: 0
    fireEvent.click(screen.getByRole('link', { name: /^设置/ }))
    const cardAgain = await screen.findByRole('region', { name: '定时同步' })
    expect(within(cardAgain).getByLabelText('同步间隔')).toHaveValue('1.5')
    expect(within(cardAgain).getByLabelText('保留记录')).toHaveValue('35')

    fireEvent.click(within(cardAgain).getByRole('switch', { name: '开启定时同步' }))
    fireEvent.click(within(cardAgain).getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(updateSyncSettings).toHaveBeenLastCalledWith({ intervalMs: 0, keepRuns: 35 }),
    )

    fireEvent.click(screen.getByRole('link', { name: /^同步/ }))
    expect(await screen.findByText('未开启定时同步')).toBeInTheDocument()
  })

  it('未配置目录源时仍允许独立保存非零定时同步间隔并展示休眠说明', async () => {
    let current: Settings = settings({
      catalogSource: null,
      sync: { intervalMs: 0, keepRuns: 20 },
    })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateSyncSettings).mockImplementation(async (payload) => {
      current = settings({
        ...current,
        sync: { intervalMs: payload.intervalMs, keepRuns: payload.keepRuns },
      })
      return structuredClone(current)
    })

    const { card } = await openSyncSettingsCard()
    fireEvent.click(within(card).getByRole('switch', { name: '开启定时同步' }))
    expect(within(card).getByText(/未启用目录源时定时同步保持休眠/)).toBeInTheDocument()

    fireEvent.change(within(card).getByLabelText('同步间隔'), { target: { value: '6' } })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))

    await waitFor(() =>
      expect(updateSyncSettings).toHaveBeenCalledWith({ intervalMs: 21_600_000, keepRuns: 20 }),
    )
    expect(await screen.findByText('定时同步设置已保存')).toBeInTheDocument()
  })

  it('前端校验非法数值与后端保存失败时展示可关闭的错误提示', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        catalogSource: jellyfinSource,
        sync: { intervalMs: 3_600_000, keepRuns: 20 },
      }),
    )

    const { card } = await openSyncSettingsCard()

    // 1. 非法同步间隔（0 或非数字）不发请求并显示错误提示
    fireEvent.change(within(card).getByLabelText('同步间隔'), { target: { value: '0' } })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    expect(await within(card).findByRole('alert')).toHaveTextContent('同步间隔必须为大于 0 的数字')
    expect(updateSyncSettings).not.toHaveBeenCalled()

    // 2. 非法保留次数（0）不发请求并显示错误提示
    fireEvent.change(within(card).getByLabelText('同步间隔'), { target: { value: '2' } })
    fireEvent.change(within(card).getByLabelText('保留记录'), { target: { value: '0' } })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    expect(await within(card).findByRole('alert')).toHaveTextContent(
      '保留记录数必须为大于等于 1 的整数',
    )
    expect(updateSyncSettings).not.toHaveBeenCalled()

    // 3. 后端返回错误时展示并支持关闭
    vi.mocked(updateSyncSettings).mockRejectedValueOnce(
      new ApiError('保存失败：数据库不可用', 1, 500),
    )
    fireEvent.change(within(card).getByLabelText('保留记录'), { target: { value: '15' } })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    const alert = await within(card).findByRole('alert')
    expect(alert).toHaveTextContent('保存失败：数据库不可用')

    fireEvent.click(within(alert).getByRole('button', { name: '关闭' }))
    await waitFor(() => expect(within(card).queryByRole('alert')).not.toBeInTheDocument())
  })

  it('非整小时或极小间隔下仅改保留记录时原精确毫秒不被截断篡改，保存规整后值不变时同步重置草稿与 dirty', async () => {
    let current: Settings = settings({
      catalogSource: jellyfinSource,
      sync: { intervalMs: 1_200_000, keepRuns: 20 },
    })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateSyncSettings).mockImplementation(async (payload) => {
      current = settings({
        ...current,
        sync: { intervalMs: payload.intervalMs, keepRuns: payload.keepRuns },
      })
      return structuredClone(current)
    })

    const { card } = await openSyncSettingsCard()
    const intervalInput = within(card).getByLabelText('同步间隔')
    const keepRunsInput = within(card).getByLabelText('保留记录')
    const saveButton = within(card).getByRole('button', { name: '保存' })

    // 1. 库内 intervalMs = 1200000（20 分钟，格式化后为 0.333333），仅改保留记录必须提交精确 1200000
    fireEvent.change(keepRunsInput, { target: { value: '25' } })
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateSyncSettings).toHaveBeenCalledWith({ intervalMs: 1_200_000, keepRuns: 25 }),
    )
    expect(saveButton).toBeDisabled()

    // 2. 改为 1 小时保存后，再输入等价文本 "1.0" 保存，后端规整值仍为 3600000：草稿应重置回 "1" 且 dirty 归 false
    fireEvent.change(intervalInput, { target: { value: '1' } })
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateSyncSettings).toHaveBeenLastCalledWith({ intervalMs: 3_600_000, keepRuns: 25 }),
    )
    await waitFor(() => expect(saveButton).toBeDisabled())

    fireEvent.change(intervalInput, { target: { value: '1.0' } })
    expect(saveButton).toBeEnabled()
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateSyncSettings).toHaveBeenLastCalledWith({ intervalMs: 3_600_000, keepRuns: 25 }),
    )
    await waitFor(() => expect(intervalInput).toHaveValue('1'))
    expect(saveButton).toBeDisabled()
  })
})
