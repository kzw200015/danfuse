import { beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import { listBlockedWords } from '@/api/blocked-words'
import { getChConvert, updateChConvert, type ChConvertMode } from '@/api/ch-convert'
import { listSeries } from '@/api/series'
import { getSettings } from '@/api/settings'
import { getLatestSyncRun, getSyncRun, listSyncRuns, type SyncRunDetail } from '@/api/sync'
import { mockRootLayout, renderRoutes, settings, syncRun } from './utils'

vi.mock('@/api/blocked-words')
vi.mock('@/api/ch-convert')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

beforeEach(() => {
  vi.mocked(listBlockedWords).mockResolvedValue([])
  vi.mocked(getChConvert).mockResolvedValue({ mode: 'follow' })
  vi.mocked(updateChConvert).mockImplementation(async (mode) => ({ mode }))
  vi.mocked(listSeries).mockResolvedValue([])
  mockRootLayout()
  vi.mocked(listSyncRuns).mockResolvedValue([])
})

describe('App', () => {
  it('根路径重定向到目录页', async () => {
    const { router } = renderRoutes('/')

    expect(await screen.findByRole('link', { name: '目录' })).toHaveAttribute(
      'aria-current',
      'page',
    )
    expect(router.state.location.pathname).toBe('/catalog')
  })

  it('顶栏导航切换页面', async () => {
    const { router } = renderRoutes('/catalog')

    fireEvent.click(await screen.findByRole('link', { name: '同步' }))

    // 页面是懒加载的，加载完成后导航才生效
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/sync')
      expect(screen.getByRole('link', { name: '同步' })).toHaveAttribute('aria-current', 'page')
      expect(screen.getByRole('link', { name: '目录' })).not.toHaveAttribute('aria-current')
    })
  })
})

describe('"同步"导航项上的同步状态', () => {
  it.each<{ name: string; latest: SyncRunDetail; want: string }>([
    {
      name: '还在列出媒体库',
      latest: syncRun(1, { status: 'running', finishedAt: null, total: null, done: 0 }),
      want: '同步…',
    },
    {
      name: '进行中显示已完成/总数',
      latest: syncRun(1, { status: 'running', finishedAt: null, total: 12, done: 5 }),
      want: '同步5/12',
    },
    {
      name: '失败',
      latest: syncRun(1, { status: 'failed', total: null, done: 0, error: '列出媒体库失败' }),
      want: '同步最近一次同步失败',
    },
    {
      name: '中断',
      latest: syncRun(1, { status: 'interrupted', finishedAt: null, done: 2 }),
      want: '同步最近一次同步已中断',
    },
    { name: '有警告显示条数', latest: syncRun(1, { warningCount: 4 }), want: '同步4' },
    { name: '正常结束不显示', latest: syncRun(1), want: '同步' },
  ])('$name', async ({ latest, want }) => {
    vi.mocked(getLatestSyncRun).mockResolvedValue(latest)
    vi.mocked(listSyncRuns).mockResolvedValue([latest, syncRun(0, { warningCount: 9 })])
    vi.mocked(getSyncRun).mockResolvedValue(latest)
    renderRoutes('/sync')

    // 同步页的表格出现时列表已经取到
    await screen.findByRole('cell', { name: '#1' })
    await waitFor(() =>
      expect(screen.getByRole('link', { name: /^同步/ })).toHaveAccessibleName(want),
    )
  })
})

async function openSettings() {
  fireEvent.click(await screen.findByRole('button', { name: '设置' }))
  return screen.findByRole('dialog')
}

/** 设置弹出层里 term 这一项的值 */
async function settingValue(dialog: HTMLElement, term: string) {
  return (await within(dialog).findByText(term)).nextElementSibling?.textContent
}

describe('设置弹出层', () => {
  it('只读显示配置，API key、源凭据只显示状态', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        catalogSource: {
          kind: 'jellyfin',
          url: 'http://jellyfin:8096',
          publicUrl: 'https://media.example.com/jellyfin',
          libraries: ['番剧', '电影'],
        },
        syncInterval: 86400,
        sources: [
          {
            id: 'bilibili',
            name: 'B 站',
            capabilities: { link: true, collectionLink: true },
            auth: { configured: true },
          },
        ],
      }),
    )
    renderRoutes('/catalog')

    const dialog = await openSettings()

    expect(await settingValue(dialog, '种类')).toBe('Jellyfin')
    expect(await settingValue(dialog, '接口地址')).toBe('http://jellyfin:8096')
    expect(await settingValue(dialog, '公网地址')).toBe('https://media.example.com/jellyfin')
    expect(await settingValue(dialog, '媒体库')).toBe('番剧电影')
    expect(await settingValue(dialog, '定时同步')).toBe('每 24 小时')
    expect(await settingValue(dialog, 'API key')).toBe('已配置')
    expect(await settingValue(dialog, '定时拉取')).toBe(
      '绑定建出后 60 天内按前密后疏阶梯拉取（0–3 天每 12 小时、3–7 天每 24 小时、7–14 天每 48 小时、14 天后每 96 小时），连续 3 次无新增自动停止',
    )
    const bili = await within(dialog).findByRole('region', { name: 'B 站' })
    expect(await settingValue(bili, '支持')).toBe('单集链接、合集链接')
    expect(await settingValue(bili, '凭据')).toBe('已配置')
  })

  it('动态渲染多个远端源及三态凭据状态（auth 为 null 时不显示凭据行）', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        sources: [
          {
            id: 'no-auth',
            name: '公开源',
            capabilities: { link: true, collectionLink: false },
            auth: null,
          },
          {
            id: 'authed-detail',
            name: '会员源',
            capabilities: { link: true, collectionLink: true },
            auth: { configured: true, detail: '大会员有效' },
          },
          {
            id: 'unauthed-detail',
            name: '待配源',
            capabilities: { link: false, collectionLink: true },
            auth: { configured: false, detail: '缺少 Token' },
          },
          {
            id: 'unauthed-plain',
            name: '纯未配源',
            capabilities: { link: true, collectionLink: false },
            auth: { configured: false },
          },
        ],
      }),
    )
    renderRoutes('/catalog')

    const dialog = await openSettings()

    const noAuth = await within(dialog).findByRole('region', { name: '公开源' })
    expect(await settingValue(noAuth, '支持')).toBe('单集链接')
    expect(within(noAuth).queryByText('凭据')).not.toBeInTheDocument()

    const authed = within(dialog).getByRole('region', { name: '会员源' })
    expect(await settingValue(authed, '凭据')).toBe('已配置，大会员有效')

    const unauthedDetail = within(dialog).getByRole('region', { name: '待配源' })
    expect(await settingValue(unauthedDetail, '支持')).toBe('合集链接')
    expect(await settingValue(unauthedDetail, '凭据')).toBe('未配置，缺少 Token')

    const unauthedPlain = within(dialog).getByRole('region', { name: '纯未配源' })
    expect(await settingValue(unauthedPlain, '凭据')).toBe('未配置')
  })

  it('未配置公网地址时，提示访问时使用接口地址', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        catalogSource: {
          kind: 'jellyfin',
          url: 'http://192.168.1.10:8096/jellyfin',
          publicUrl: '',
          libraries: ['番剧'],
        },
      }),
    )
    renderRoutes('/catalog')

    const dialog = await openSettings()

    expect(await settingValue(dialog, '公网地址')).toBe('未配置，访问时使用接口地址')
  })

  it('未配置目录源、源凭据，关闭定时拉取', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({ scheduledFetch: { interval: 43200, window: 0 } }),
    )
    renderRoutes('/catalog')

    const dialog = await openSettings()

    expect(await within(dialog).findByText('未配置目录源')).toBeInTheDocument()
    expect(await settingValue(dialog, '定时拉取')).toBe('关闭')
    expect(await settingValue(dialog, '凭据')).toBe('未配置，以未登录的身份拉取，弹幕可能不全')
  })

  it('弹弹 API 地址按当前页面的地址拼出，可以复制', async () => {
    vi.mocked(getSettings).mockResolvedValue(settings({ dandanplayToken: 's3cret' }))
    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    onTestFinished(() => {
      Reflect.deleteProperty(navigator, 'clipboard')
    })
    renderRoutes('/catalog')

    const dialog = await openSettings()
    const url = `${location.origin}/dandanplay/s3cret`
    expect(await within(dialog).findByText(url)).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: '复制' }))
    expect(await screen.findByText('已复制弹弹 API 地址')).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith(url)
  })

  it('没有 navigator.clipboard 时经 execCommand 降级复制成功', async () => {
    const execCommand = vi.fn<(commandId: string) => boolean>().mockReturnValue(true)
    const original = document.execCommand
    Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true })
    onTestFinished(() => {
      Object.defineProperty(document, 'execCommand', { value: original, configurable: true })
    })
    renderRoutes('/catalog')

    const dialog = await openSettings()
    expect(await within(dialog).findByText(`${location.origin}/dandanplay`)).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: '复制' }))
    expect(await screen.findByText('已复制弹弹 API 地址')).toBeInTheDocument()
    expect(execCommand).toHaveBeenCalledWith('copy')
  })

  it('浏览器不允许写剪贴板时提示手动复制', async () => {
    // 与通过 http 访问内网地址时一样，jsdom 没有 navigator.clipboard
    renderRoutes('/catalog')

    const dialog = await openSettings()
    expect(await within(dialog).findByText(`${location.origin}/dandanplay`)).toBeInTheDocument()

    fireEvent.click(within(dialog).getByRole('button', { name: '复制' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('手动复制')
  })

  it('在设置弹出层读取并切换简繁转换策略，失败时显示错误提示', async () => {
    let current: ChConvertMode = 'follow'
    vi.mocked(getChConvert).mockImplementation(async () => ({ mode: current }))
    vi.mocked(updateChConvert).mockImplementation(async (mode) => {
      current = mode
      return { mode }
    })
    renderRoutes('/catalog')

    const dialog = await openSettings()
    expect(
      await within(dialog).findByText(
        '外观、屏蔽词与简繁转换立即生效；其余设置来自配置，只读，修改后重启服务生效',
      ),
    ).toBeInTheDocument()
    const group = await within(dialog).findByRole('group', { name: '简繁转换' })
    await waitFor(() =>
      expect(within(group).getByRole('button', { name: '遵循客户端' })).toHaveAttribute(
        'aria-pressed',
        'true',
      ),
    )

    fireEvent.click(within(group).getByRole('button', { name: '转简体' }))
    expect(await screen.findByText('简繁转换已改为转简体')).toBeInTheDocument()
    expect(updateChConvert).toHaveBeenCalledWith('simplified')
    await waitFor(() =>
      expect(within(group).getByRole('button', { name: '转简体' })).toHaveAttribute(
        'aria-pressed',
        'true',
      ),
    )

    fireEvent.click(within(group).getByRole('button', { name: '不转换' }))
    expect(await screen.findByText('简繁转换已改为不转换')).toBeInTheDocument()
    expect(updateChConvert).toHaveBeenCalledWith('none')

    vi.mocked(updateChConvert).mockRejectedValueOnce(new Error('保存失败'))
    fireEvent.click(within(group).getByRole('button', { name: '转繁体' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('保存失败')
  })
})
