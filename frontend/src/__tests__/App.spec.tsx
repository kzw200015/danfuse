import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import { listBlockedWords } from '@/api/blocked-words'
import { getChConvert, updateChConvert, type ChConvertMode } from '@/api/ch-convert'
import { listLogs } from '@/api/logs'
import { listSeries } from '@/api/series'
import { checkSourceAuth, getSettings } from '@/api/settings'
import { getLatestSyncRun, getSyncRun, listSyncRuns, type SyncRunDetail } from '@/api/sync'
import {
  mockClipboard,
  mockRootLayout,
  mockViewport,
  renderRoutes,
  settings,
  syncRun,
} from './utils'

vi.mock('@/api/blocked-words')
vi.mock('@/api/ch-convert')
vi.mock('@/api/logs')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

beforeEach(() => {
  vi.mocked(listBlockedWords).mockResolvedValue([])
  vi.mocked(getChConvert).mockResolvedValue({ mode: 'follow' })
  vi.mocked(updateChConvert).mockImplementation(async (mode) => ({ mode }))
  vi.mocked(listLogs).mockResolvedValue({ capacity: 1000, level: 'info', dropped: 0, entries: [] })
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

  it('桌面/平板展示单行顶栏导航，移动端隐藏顶栏并切换为底部 Tab Bar，动态跨断点切换保持当前页面', async () => {
    const viewport = mockViewport('desktop')
    const { router } = renderRoutes('/catalog')

    // 桌面端：存在顶栏，提供目录/同步/日志/设置四个一级导航链接，以及最右侧深浅色切换按钮
    const banner = await screen.findByRole('banner')
    expect(within(banner).getByRole('link', { name: '目录' })).toHaveAttribute(
      'aria-current',
      'page',
    )
    expect(within(banner).getByRole('link', { name: '同步' })).toBeInTheDocument()
    expect(within(banner).getByRole('link', { name: '日志' })).toBeInTheDocument()
    expect(within(banner).getByRole('link', { name: '设置' })).toBeInTheDocument()
    expect(within(banner).queryByRole('link', { name: '屏蔽词' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '设置' })).not.toBeInTheDocument()

    // 切到日志页
    fireEvent.click(within(banner).getByRole('link', { name: '日志' }))
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/logs')
      expect(screen.getByRole('link', { name: '日志' })).toHaveAttribute('aria-current', 'page')
    })

    // 切到设置页
    fireEvent.click(within(banner).getByRole('link', { name: '设置' }))
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/settings')
      expect(screen.getByRole('link', { name: '设置' })).toHaveAttribute('aria-current', 'page')
    })

    // 动态切换到移动端（< md）：顶栏消失，底部 Tab Bar 呈现四个导航并保留设置页激活态
    viewport.set('mobile')
    expect(screen.queryByRole('banner')).not.toBeInTheDocument()
    const bottomNav = screen.getByRole('navigation', { name: '底部导航' })
    expect(within(bottomNav).getByRole('link', { name: '目录' })).toBeInTheDocument()
    expect(within(bottomNav).getByRole('link', { name: '同步' })).toBeInTheDocument()
    expect(within(bottomNav).getByRole('link', { name: '日志' })).toBeInTheDocument()
    expect(within(bottomNav).queryByRole('link', { name: '屏蔽词' })).not.toBeInTheDocument()
    expect(within(bottomNav).getByRole('link', { name: '设置' })).toHaveAttribute(
      'aria-current',
      'page',
    )

    // 移动端通过底栏切换到日志页
    fireEvent.click(within(bottomNav).getByRole('link', { name: '日志' }))
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/logs')
      expect(within(bottomNav).getByRole('link', { name: '日志' })).toHaveAttribute(
        'aria-current',
        'page',
      )
    })

    // 移动端通过底栏切换到同步页
    fireEvent.click(within(bottomNav).getByRole('link', { name: '同步' }))
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/sync')
      expect(within(bottomNav).getByRole('link', { name: '同步' })).toHaveAttribute(
        'aria-current',
        'page',
      )
    })

    // 动态切回平板（>= md）：恢复单行顶栏且仍停留在同步页
    viewport.set('tablet')
    const restoredBanner = screen.getByRole('banner')
    expect(screen.queryByRole('navigation', { name: '底部导航' })).not.toBeInTheDocument()
    expect(within(restoredBanner).getByRole('link', { name: '同步' })).toHaveAttribute(
      'aria-current',
      'page',
    )
  })

  it('顶栏最右侧提供深浅色切换按钮，并与设置页外观选项实时同步', async () => {
    mockViewport('desktop')
    renderRoutes('/settings')

    const banner = await screen.findByRole('banner')
    const themeGroup = await screen.findByRole('group', { name: '外观主题' })
    expect(document.documentElement.classList.contains('dark')).toBe(false)

    // 点击切为深色
    fireEvent.click(within(banner).getByRole('button', { name: '切换为深色' }))
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(within(banner).getByRole('button', { name: '切换为浅色' })).toBeInTheDocument()
    expect(within(themeGroup).getByRole('button', { name: '深色' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )

    // 再点切回浅色
    fireEvent.click(within(banner).getByRole('button', { name: '切换为浅色' }))
    expect(document.documentElement.classList.contains('dark')).toBe(false)
    expect(within(banner).getByRole('button', { name: '切换为深色' })).toBeInTheDocument()
    expect(within(themeGroup).getByRole('button', { name: '浅色' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
  })

  it('任意远端弹幕源凭据疑似失效时，桌面顶栏与手机底栏的「设置」入口均显示告警红点与无障碍提示', async () => {
    const viewport = mockViewport('desktop')
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        sources: [
          {
            id: 'bilibili',
            name: 'B 站',
            capabilities: { link: true, collectionLink: true, search: false },
            auth: { configured: true, health: 'valid', checkable: true },
          },
          {
            id: 'bahamut',
            name: '动画疯',
            capabilities: { link: true, collectionLink: false, search: false },
            auth: { configured: true, health: 'invalid', detail: '登录已过期', checkable: true },
          },
        ],
      }),
    )

    renderRoutes('/catalog')

    // 桌面顶栏
    const desktopSettingsLink = await screen.findByRole('link', { name: /^设置/ })
    await waitFor(() =>
      expect(
        within(desktopSettingsLink).getByRole('img', { name: /凭据疑似失效/ }),
      ).toBeInTheDocument(),
    )

    // 动态切到手机底栏
    viewport.set('mobile')
    const bottomNav = screen.getByRole('navigation', { name: '底部导航' })
    const mobileSettingsLink = within(bottomNav).getByRole('link', { name: /^设置/ })
    expect(
      within(mobileSettingsLink).getByRole('img', { name: /凭据疑似失效/ }),
    ).toBeInTheDocument()
  })

  it('所有远端弹幕源凭据正常或未配置时，「设置」入口不显示告警红点', async () => {
    const viewport = mockViewport('desktop')
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        sources: [
          {
            id: 'bilibili',
            name: 'B 站',
            capabilities: { link: true, collectionLink: true, search: false },
            auth: { configured: true, health: 'valid', checkable: true },
          },
        ],
      }),
    )

    renderRoutes('/catalog')
    const desktopSettingsLink = await screen.findByRole('link', { name: '设置' })
    await waitFor(() => expect(getSettings).toHaveBeenCalled())
    expect(
      within(desktopSettingsLink).queryByRole('img', { name: /凭据疑似失效/ }),
    ).not.toBeInTheDocument()

    viewport.set('mobile')
    const mobileSettingsLink = within(
      screen.getByRole('navigation', { name: '底部导航' }),
    ).getByRole('link', { name: '设置' })
    expect(
      within(mobileSettingsLink).queryByRole('img', { name: /凭据疑似失效/ }),
    ).not.toBeInTheDocument()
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

    // 同步页的记录列表出现时列表已经取到
    const list = await screen.findByRole('list', { name: '同步记录列表' })
    await within(list).findByRole('button', { name: /#1\b/ })
    await waitFor(() =>
      expect(screen.getByRole('link', { name: /^同步/ })).toHaveAccessibleName(want),
    )
  })

  it('手机端底部 Tab Bar 同样持续展示同步状态', async () => {
    mockViewport('mobile')
    const running = syncRun(1, { status: 'running', finishedAt: null, total: 12, done: 5 })
    vi.mocked(getLatestSyncRun).mockResolvedValue(running)
    renderRoutes('/catalog')

    const bottomNav = await screen.findByRole('navigation', { name: '底部导航' })
    await waitFor(() =>
      expect(within(bottomNav).getByRole('link', { name: /^同步/ })).toHaveAccessibleName(
        '同步5/12',
      ),
    )
  })
})

/** 从当前页点击「设置」导航进入独立设置页，返回主内容区域 */
async function openSettings() {
  fireEvent.click(await screen.findByRole('link', { name: /^设置/ }))
  await screen.findByRole('heading', { level: 1, name: '设置' })
  return screen.getByRole('main')
}

/** 设置页里 term 这一项的值 */
async function settingValue(container: HTMLElement, term: string) {
  return (await within(container).findByText(term)).nextElementSibling?.textContent
}

describe('设置页', () => {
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
            capabilities: { link: true, collectionLink: true, search: false },
            auth: { configured: true },
          },
        ],
      }),
    )
    renderRoutes('/catalog')

    const page = await openSettings()

    expect(await settingValue(page, '种类')).toBe('Jellyfin')
    expect(await settingValue(page, '接口地址')).toBe('http://jellyfin:8096')
    expect(await settingValue(page, '公网地址')).toBe('https://media.example.com/jellyfin')
    expect(await settingValue(page, '媒体库')).toBe('番剧电影')
    expect(await settingValue(page, '定时同步')).toBe('每 24 小时')
    expect(await settingValue(page, 'API key')).toBe('已配置')
    expect(await settingValue(page, '定时拉取')).toBe(
      '绑定建出后 60 天内按前密后疏阶梯拉取（0–3 天每 12 小时、3–7 天每 24 小时、7–14 天每 48 小时、14 天后每 96 小时），连续 3 次无新增自动停止',
    )
    const bili = await within(page).findByRole('region', { name: 'B 站' })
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
            capabilities: { link: true, collectionLink: false, search: false },
            auth: null,
          },
          {
            id: 'authed-detail',
            name: '会员源',
            capabilities: { link: true, collectionLink: true, search: false },
            auth: { configured: true, detail: '大会员有效' },
          },
          {
            id: 'dandanplay',
            name: '弹弹play',
            capabilities: { link: false, collectionLink: true, search: true },
            auth: { configured: false, detail: '需要配置 AppId 和 AppSecret', checkable: true },
          },
          {
            id: 'unauthed-plain',
            name: '纯未配源',
            capabilities: { link: true, collectionLink: false, search: false },
            auth: { configured: false },
          },
        ],
      }),
    )
    renderRoutes('/catalog')

    const page = await openSettings()

    const noAuth = await within(page).findByRole('region', { name: '公开源' })
    expect(await settingValue(noAuth, '支持')).toBe('单集链接')
    expect(within(noAuth).queryByText('凭据')).not.toBeInTheDocument()

    const authed = within(page).getByRole('region', { name: '会员源' })
    expect(await settingValue(authed, '凭据')).toBe('已配置，大会员有效')

    const dandan = within(page).getByRole('region', { name: '弹弹play' })
    expect(await settingValue(dandan, '支持')).toBe('合集链接、搜索')
    expect(await settingValue(dandan, '凭据')).toBe('未配置，需要配置 AppId 和 AppSecret')
    expect(within(dandan).queryByRole('button', { name: '检测凭据' })).not.toBeInTheDocument()

    const unauthedPlain = within(page).getByRole('region', { name: '纯未配源' })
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

    const page = await openSettings()

    expect(await settingValue(page, '公网地址')).toBe('未配置，访问时使用接口地址')
  })

  it('未配置目录源、源凭据，关闭定时拉取', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({ scheduledFetch: { interval: 43200, window: 0 } }),
    )
    renderRoutes('/catalog')

    const page = await openSettings()

    expect(await within(page).findByText('未配置目录源')).toBeInTheDocument()
    expect(await settingValue(page, '定时拉取')).toBe('关闭')
    expect(await settingValue(page, '凭据')).toBe('未配置，以未登录的身份拉取，弹幕可能不全')
  })

  it('弹弹 API 地址按当前页面的地址拼出，可以复制', async () => {
    vi.mocked(getSettings).mockResolvedValue(settings({ dandanplayToken: 's3cret' }))
    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    mockClipboard({ writeText })
    renderRoutes('/catalog')

    const page = await openSettings()
    const url = `${location.origin}/dandanplay/s3cret`
    expect(await within(page).findByText(url)).toBeInTheDocument()

    fireEvent.click(within(page).getByRole('button', { name: '复制' }))
    expect(await screen.findByText('已复制弹弹 API 地址')).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith(url)
  })

  it('没有 navigator.clipboard 时经 execCommand 降级复制成功', async () => {
    const execCommand = vi.fn<(commandId: string) => boolean>().mockReturnValue(true)
    mockClipboard({ execCommand })
    renderRoutes('/catalog')

    const page = await openSettings()
    expect(await within(page).findByText(`${location.origin}/dandanplay`)).toBeInTheDocument()

    fireEvent.click(within(page).getByRole('button', { name: '复制' }))
    expect(await screen.findByText('已复制弹弹 API 地址')).toBeInTheDocument()
    expect(execCommand).toHaveBeenCalledWith('copy')
  })

  it('浏览器不允许写剪贴板时提示手动复制', async () => {
    // 与通过 http 访问内网地址时一样，jsdom 没有 navigator.clipboard
    renderRoutes('/catalog')

    const page = await openSettings()
    expect(await within(page).findByText(`${location.origin}/dandanplay`)).toBeInTheDocument()

    fireEvent.click(within(page).getByRole('button', { name: '复制' }))
    expect(await within(page).findByRole('alert')).toHaveTextContent('手动复制')
  })

  it('在设置页读取并切换简繁转换策略，失败时显示错误提示', async () => {
    let current: ChConvertMode = 'follow'
    vi.mocked(getChConvert).mockImplementation(async () => ({ mode: current }))
    vi.mocked(updateChConvert).mockImplementation(async (mode) => {
      current = mode
      return { mode }
    })
    renderRoutes('/catalog')

    const page = await openSettings()
    expect(
      await within(page).findByText(
        '外观、简繁转换与屏蔽词立即生效；其余设置来自配置，只读，修改后重启服务生效',
      ),
    ).toBeInTheDocument()
    expect(within(page).queryByRole('button', { name: '管理' })).not.toBeInTheDocument()
    const group = await within(page).findByRole('group', { name: '简繁转换' })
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
    expect(await within(page).findByRole('alert')).toHaveTextContent('保存失败')
  })

  it('进入设置页刷新运行期凭据状态，手动检测凭据后即时更新展示与导航红点', async () => {
    let currentSettings = settings({
      sources: [
        {
          id: 'dandanplay',
          name: '弹弹play',
          capabilities: { link: false, collectionLink: true, search: true },
          auth: { configured: true, health: 'valid', checkable: true },
        },
      ],
    })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(currentSettings))
    vi.mocked(checkSourceAuth).mockResolvedValue({
      configured: true,
      health: 'valid',
      detail: '凭据有效',
      checkedAt: '2026-10-06T10:00:00Z',
      checkable: true,
    })

    renderRoutes('/catalog')
    const settingsLink = await screen.findByRole('link', { name: '设置' })
    await waitFor(() => expect(getSettings).toHaveBeenCalled())
    expect(
      within(settingsLink).queryByRole('img', { name: /凭据疑似失效/ }),
    ).not.toBeInTheDocument()

    // 模拟运行期后端自动将凭据标为疑似失效；进入设置页时应重新拉取并立即反映在页面与导航红点上
    currentSettings = settings({
      sources: [
        {
          id: 'dandanplay',
          name: '弹弹play',
          capabilities: { link: false, collectionLink: true, search: true },
          auth: {
            configured: true,
            health: 'invalid',
            detail: '最近请求返回鉴权失败',
            checkable: true,
          },
        },
      ],
    })

    const page = await openSettings()
    const dandan = await within(page).findByRole('region', { name: '弹弹play' })
    expect(await within(dandan).findByText('疑似失效')).toBeInTheDocument()
    expect(within(dandan).getByText('已配置，最近请求返回鉴权失败')).toBeInTheDocument()
    await waitFor(() =>
      expect(
        within(screen.getByRole('link', { name: /^设置/ })).getByRole('img', {
          name: /凭据疑似失效/,
        }),
      ).toBeInTheDocument(),
    )

    // 手动触发检测凭据：恢复有效，同时导航红点消失
    fireEvent.click(within(dandan).getByRole('button', { name: '检测凭据' }))
    await waitFor(() => expect(checkSourceAuth).toHaveBeenCalledWith('dandanplay'))
    expect(await within(dandan).findByText('有效')).toBeInTheDocument()
    expect(within(dandan).getByText('已配置，凭据有效')).toBeInTheDocument()
    await waitFor(() =>
      expect(
        within(screen.getByRole('link', { name: '设置' })).queryByRole('img', {
          name: /凭据疑似失效/,
        }),
      ).not.toBeInTheDocument(),
    )
  })
})
