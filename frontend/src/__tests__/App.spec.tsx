import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import { listBlockedWords } from '@/api/blocked-words'
import { listLogs } from '@/api/logs'
import { listSeries, type SeriesDetail } from '@/api/series'
import {
  checkSourceAuth,
  getSettings,
  updateBilibiliSourceSettings,
  updateChConvertSettings,
  updateDandanplaySettings,
  updateDanmakuFileSettings,
  updateFollowSettings,
  updateScheduledFetchSettings,
  type ChConvertMode,
} from '@/api/settings'
import { getLatestSyncRun, getSyncRun, listSyncRuns, type SyncRunDetail } from '@/api/sync'
import {
  mockCatalog,
  mockClipboard,
  mockRootLayout,
  mockViewport,
  renderRoutes,
  seasonBinding,
  settings,
  syncRun,
} from './utils'

vi.mock('@/api/blocked-words')
vi.mock('@/api/logs')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

beforeEach(() => {
  vi.mocked(listBlockedWords).mockResolvedValue([])
  vi.mocked(listLogs).mockResolvedValue({ capacity: 1000, level: 'info', dropped: 0, entries: [] })
  vi.mocked(listSeries).mockResolvedValue([])
  mockRootLayout()
  vi.mocked(updateDandanplaySettings).mockImplementation(async (token) =>
    settings({ dandanplayToken: token || null }),
  )
  vi.mocked(updateChConvertSettings).mockImplementation(async (mode) =>
    settings({ chConvert: mode }),
  )
  vi.mocked(updateScheduledFetchSettings).mockImplementation(async (scheduledFetch) =>
    settings({ scheduledFetch }),
  )
  vi.mocked(updateFollowSettings).mockImplementation(async (follow) => settings({ follow }))
  vi.mocked(updateDanmakuFileSettings).mockImplementation(async (limits) =>
    settings({ danmakuFile: { extensions: ['.xml', '.json'], ...limits } }),
  )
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
  it('常用设置默认展开，底部调优卡片默认折叠且可按需展开，不泄露凭据明文', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        catalogSource: {
          kind: 'jellyfin',
          url: 'http://jellyfin:8096',
          publicUrl: 'https://media.example.com/jellyfin',
          libraries: ['番剧', '电影'],
          listTimeout: 120,
          posterTimeout: 30,
          apiKeyConfigured: true,
        },
        sync: { interval: 86400, keepRuns: 20 },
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

    // 常用展开区直接可见
    const catalogCard = await within(page).findByRole('region', { name: '目录源' })
    expect(
      within(catalogCard).getByRole('switch', { name: '启用 Jellyfin 目录源' }),
    ).toHaveAttribute('aria-checked', 'true')
    expect(within(catalogCard).getByLabelText('接口地址')).toHaveValue('http://jellyfin:8096')
    expect(within(catalogCard).getByLabelText('公网地址')).toHaveValue(
      'https://media.example.com/jellyfin',
    )
    expect(within(catalogCard).getByText('番剧')).toBeInTheDocument()
    expect(within(catalogCard).getByText('电影')).toBeInTheDocument()
    expect(within(catalogCard).getByText('已配置')).toBeInTheDocument()
    expect(await settingValue(page, '同步间隔')).toBe('每 24 小时')
    expect(await settingValue(page, '保留记录')).toBe('20 次')

    const bili = await within(page).findByRole('region', { name: 'B 站' })
    expect(await settingValue(bili, '支持')).toBe('单集链接、合集链接')
    expect(await settingValue(bili, '凭据')).toBe('已配置')

    // 底部 3 张调优卡片默认折叠
    const scheduledFetchToggle = within(page).getByRole('button', { name: /定时拉取/ })
    const followToggle = within(page).getByRole('button', { name: /季绑定追更/ })
    const uploadToggle = within(page).getByRole('button', { name: /弹幕文件上传上限/ })
    expect(scheduledFetchToggle).toHaveAttribute('aria-expanded', 'false')
    expect(followToggle).toHaveAttribute('aria-expanded', 'false')
    expect(uploadToggle).toHaveAttribute('aria-expanded', 'false')
    expect(within(page).queryByText(/连续 3 次无新增自动停止/)).not.toBeInTheDocument()

    // 展开后可见对应配置内容
    fireEvent.click(scheduledFetchToggle)
    expect(scheduledFetchToggle).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(page).getByText(
        '当前规则：绑定建出后 60 天内按前密后疏阶梯拉取（0–3 天每 12 小时、3–7 天每 24 小时、7–14 天每 48 小时、14 天后每 96 小时），连续 3 次无新增自动停止',
      ),
    ).toBeInTheDocument()

    fireEvent.click(followToggle)
    expect(followToggle).toHaveAttribute('aria-expanded', 'true')
    const followRegion = within(page).getByRole('region', { name: '季绑定追更' })
    expect(within(followRegion).getByLabelText('后台扫描间隔')).toHaveValue(1)
    expect(within(followRegion).getByLabelText('合集检查周期')).toHaveValue(12)

    fireEvent.click(uploadToggle)
    expect(uploadToggle).toHaveAttribute('aria-expanded', 'true')
    expect(within(page).getByLabelText('单次最多文件数')).toHaveValue('50')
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

  it('未配置公网地址时，公网地址输入框留空并提示沿用接口地址', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        catalogSource: {
          kind: 'jellyfin',
          url: 'http://192.168.1.10:8096/jellyfin',
          publicUrl: '',
          libraries: ['番剧'],
          listTimeout: 120,
          posterTimeout: 30,
          apiKeyConfigured: true,
        },
      }),
    )
    renderRoutes('/catalog')

    const page = await openSettings()
    const catalogCard = await within(page).findByRole('region', { name: '目录源' })

    const publicUrlInput = within(catalogCard).getByLabelText('公网地址')
    expect(publicUrlInput).toHaveValue('')
    expect(publicUrlInput).toHaveAttribute('placeholder', '留空则访问时使用接口地址')
  })

  it('未配置目录源、源凭据，关闭定时拉取', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({ scheduledFetch: { interval: 43200, window: 0 } }),
    )
    renderRoutes('/catalog')

    const page = await openSettings()

    expect(await within(page).findByText(/未配置目录源/)).toBeInTheDocument()
    expect(await settingValue(page, '凭据')).toBe('未配置，以未登录的身份拉取，弹幕可能不全')
    const scheduledFetchToggle = within(page).getByRole('button', { name: /定时拉取/ })
    fireEvent.click(scheduledFetchToggle)
    const sfRegion = within(page).getByRole('region', { name: '定时拉取' })
    expect(within(sfRegion).getByLabelText('有效窗口')).toHaveValue(0)
    expect(within(sfRegion).getByText('当前规则：关闭')).toBeInTheDocument()
  })

  it('定时拉取折叠卡片支持按小时/天编辑、设为 0 关闭与独立保存，并刷新规则说明', async () => {
    let current = settings({ scheduledFetch: { interval: 43200, window: 5184000 } })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateScheduledFetchSettings).mockImplementation(async (sf) => {
      current = settings({ ...current, scheduledFetch: sf })
      return structuredClone(current)
    })
    renderRoutes('/catalog')

    const page = await openSettings()
    const card = await within(page).findByRole('region', { name: '定时拉取' })
    const toggle = within(card).getByRole('button', { name: /定时拉取/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(within(card).getByText('有效窗口 1440 小时')).toBeInTheDocument()

    // 展开编辑
    fireEvent.click(toggle)
    const intervalInput = within(card).getByLabelText('基础间隔')
    const windowInput = within(card).getByLabelText('有效窗口')
    const saveButton = within(card).getByRole('button', { name: '保存' })
    expect(intervalInput).toHaveValue(12)
    expect(windowInput).toHaveValue(60)
    expect(within(card).getByText(/设为 0 关闭/)).toBeInTheDocument()
    expect(saveButton).toBeDisabled()

    // 客户端校验：基础间隔 <= 0 或有效窗口 < 0 不发请求并显示错误提示
    fireEvent.change(intervalInput, { target: { value: '0' } })
    fireEvent.click(saveButton)
    expect(await within(card).findByRole('alert')).toHaveTextContent('定时拉取间隔必须大于 0')
    expect(updateScheduledFetchSettings).not.toHaveBeenCalled()

    fireEvent.change(intervalInput, { target: { value: '6' } })
    fireEvent.change(windowInput, { target: { value: '-1' } })
    fireEvent.click(saveButton)
    expect(await within(card).findByRole('alert')).toHaveTextContent('有效窗口不能为负数')
    expect(updateScheduledFetchSettings).not.toHaveBeenCalled()

    // 改为 6 小时 / 30 天并保存
    fireEvent.change(windowInput, { target: { value: '30' } })
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateScheduledFetchSettings).toHaveBeenCalledWith({
        interval: 21600,
        window: 2592000,
      }),
    )
    expect(await screen.findByText('定时拉取设置已保存')).toBeInTheDocument()
    expect(
      within(card).getByText(
        '当前规则：绑定建出后 30 天内按前密后疏阶梯拉取（0–3 天每 6 小时、3–7 天每 12 小时、7–14 天每 24 小时、14 天后每 48 小时），连续 3 次无新增自动停止',
      ),
    ).toBeInTheDocument()
    expect(saveButton).toBeDisabled()

    // 设为 0 关闭定时拉取
    fireEvent.change(windowInput, { target: { value: '0' } })
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateScheduledFetchSettings).toHaveBeenCalledWith({
        interval: 21600,
        window: 0,
      }),
    )
    expect(within(card).getByText('当前规则：关闭')).toBeInTheDocument()

    // 收起后摘要同步变为关闭
    fireEvent.click(toggle)
    expect(within(card).getByText('关闭')).toBeInTheDocument()

    // 服务端报错时显示错误提示
    fireEvent.click(toggle)
    vi.mocked(updateScheduledFetchSettings).mockRejectedValueOnce(new Error('定时拉取保存失败'))
    fireEvent.change(within(card).getByLabelText('有效窗口'), { target: { value: '15' } })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    expect(await within(card).findByRole('alert')).toHaveTextContent('定时拉取保存失败')
  })

  it('季绑定追更折叠卡片支持按分钟/小时编辑与独立保存，并同步更新目录季绑定卡片的追更说明文案', async () => {
    let current = settings({ follow: { scanInterval: 60, checkInterval: 43200 } })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateFollowSettings).mockImplementation(async (follow) => {
      current = settings({ ...current, follow })
      return structuredClone(current)
    })
    const tvSeries: SeriesDetail = {
      id: 1,
      type: 'tv',
      title: '星海旅人',
      originalTitle: null,
      year: 2025,
      premiereDate: null,
      tmdbId: 1001,
      posterHash: null,
      sourceLink: null,
      seasons: [
        {
          id: 11,
          number: 1,
          title: null,
          bangumiSubjectId: null,
          seasonBindings: [seasonBinding(1)],
          episodes: [
            {
              id: 101,
              number: 1,
              title: '第一集',
              duration: 1420,
              bangumiEpisodeId: null,
              bindings: [],
            },
          ],
        },
      ],
    }
    mockCatalog(() => [tvSeries])
    mockViewport('desktop')
    renderRoutes('/settings')

    const page = await screen.findByRole('main')
    const card = await within(page).findByRole('region', { name: '季绑定追更' })
    const toggle = within(card).getByRole('button', { name: /季绑定追更/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')

    // 展开编辑
    fireEvent.click(toggle)
    const scanInput = within(card).getByLabelText('后台扫描间隔')
    const checkInput = within(card).getByLabelText('合集检查周期')
    const saveButton = within(card).getByRole('button', { name: '保存' })
    expect(scanInput).toHaveValue(1)
    expect(checkInput).toHaveValue(12)
    expect(saveButton).toBeDisabled()

    // 非法输入拦截
    fireEvent.change(scanInput, { target: { value: '0' } })
    fireEvent.click(saveButton)
    expect(await within(card).findByRole('alert')).toHaveTextContent('后台扫描间隔必须大于 0')
    expect(updateFollowSettings).not.toHaveBeenCalled()

    // 修改为 5 分钟 / 6 小时并保存
    fireEvent.change(scanInput, { target: { value: '5' } })
    fireEvent.change(checkInput, { target: { value: '6' } })
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateFollowSettings).toHaveBeenCalledWith({
        scanInterval: 300,
        checkInterval: 21600,
      }),
    )
    expect(await screen.findByText('季绑定追更设置已保存')).toBeInTheDocument()
    expect(
      within(card).getByText('当前规则：每 6 小时检查一次合集、目录同步进来新的集后 5 分钟内补建'),
    ).toBeInTheDocument()

    // 切到目录页打开该季的季绑定卡片，追更说明已直接从刷新后的 settings 缓存同步更新
    fireEvent.click(screen.getByRole('link', { name: '目录' }))
    fireEvent.click(await screen.findByRole('link', { name: /星海旅人/ }))
    const sbCard = await screen.findByRole('article', { name: '星海旅人 第一季' })
    fireEvent.click(within(sbCard).getByRole('button', { name: '追更说明' }))
    expect(
      await screen.findByText('开着时每 6 小时检查一次合集、目录同步进来新的集后 5 分钟内补建'),
    ).toBeInTheDocument()
  })

  it('弹弹 API 卡片支持编辑、清空、独立保存访问令牌，并实时更新可复制的完整地址', async () => {
    let current = settings({ dandanplayToken: null })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateDandanplaySettings).mockImplementation(async (token) => {
      current = settings({ ...current, dandanplayToken: token || null })
      return structuredClone(current)
    })
    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    mockClipboard({ writeText })
    renderRoutes('/catalog')

    const page = await openSettings()
    const card = await within(page).findByRole('region', { name: '弹弹 API' })
    expect(within(card).getByText(`${location.origin}/dandanplay`)).toBeInTheDocument()

    const tokenInput = within(card).getByLabelText('访问令牌')
    const saveButton = within(card).getByRole('button', { name: '保存' })
    expect(saveButton).toBeDisabled()

    // 填写新令牌并保存
    fireEvent.change(tokenInput, { target: { value: 's3cret' } })
    expect(saveButton).toBeEnabled()
    fireEvent.click(saveButton)

    await waitFor(() => expect(updateDandanplaySettings).toHaveBeenCalledWith('s3cret'))
    expect(await screen.findByText('弹弹 API 令牌已保存')).toBeInTheDocument()
    const nextUrl = `${location.origin}/dandanplay/s3cret`
    expect(within(card).getByText(nextUrl)).toBeInTheDocument()

    // 一键复制最新完整地址
    fireEvent.click(within(card).getByRole('button', { name: '复制' }))
    expect(await screen.findByText('已复制弹弹 API 地址')).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith(nextUrl)

    // 点击清空并保存，地址恢复为无令牌形式
    fireEvent.click(within(card).getByRole('button', { name: '清空' }))
    expect(tokenInput).toHaveValue('')
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    await waitFor(() => expect(updateDandanplaySettings).toHaveBeenCalledWith(''))
    expect(await screen.findByText('已清空弹弹 API 令牌')).toBeInTheDocument()
    expect(within(card).getByText(`${location.origin}/dandanplay`)).toBeInTheDocument()

    // 保存失败显示错误提示
    vi.mocked(updateDandanplaySettings).mockRejectedValueOnce(new Error('访问令牌非法'))
    fireEvent.change(tokenInput, { target: { value: '..' } })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    expect(await within(card).findByRole('alert')).toHaveTextContent('访问令牌非法')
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

  it('在设置页读取并切换简繁转换策略，立即更新全站设置缓存，失败时显示错误提示', async () => {
    let current = settings({ chConvert: 'follow' })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateChConvertSettings).mockImplementation(async (mode: ChConvertMode) => {
      current = settings({ ...current, chConvert: mode })
      return structuredClone(current)
    })
    renderRoutes('/catalog')

    const page = await openSettings()
    const group = await within(page).findByRole('group', { name: '简繁转换' })
    await waitFor(() =>
      expect(within(group).getByRole('button', { name: '遵循客户端' })).toHaveAttribute(
        'aria-pressed',
        'true',
      ),
    )

    fireEvent.click(within(group).getByRole('button', { name: '转简体' }))
    expect(await screen.findByText('简繁转换已改为转简体')).toBeInTheDocument()
    expect(updateChConvertSettings).toHaveBeenCalledWith('simplified')
    await waitFor(() =>
      expect(within(group).getByRole('button', { name: '转简体' })).toHaveAttribute(
        'aria-pressed',
        'true',
      ),
    )

    fireEvent.click(within(group).getByRole('button', { name: '不转换' }))
    expect(await screen.findByText('简繁转换已改为不转换')).toBeInTheDocument()
    expect(updateChConvertSettings).toHaveBeenCalledWith('none')

    vi.mocked(updateChConvertSettings).mockRejectedValueOnce(new Error('保存失败'))
    fireEvent.click(within(group).getByRole('button', { name: '转繁体' }))
    expect(await within(page).findByRole('alert')).toHaveTextContent('保存失败')
  })

  it('弹幕文件上传上限卡片默认折叠，展开后支持编辑五项上限、校验、独立保存并刷新全站设置缓存', async () => {
    let current = settings()
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateDanmakuFileSettings).mockImplementation(async (limits) => {
      current = settings({
        ...current,
        danmakuFile: { ...current.danmakuFile, ...limits },
      })
      return structuredClone(current)
    })
    renderRoutes('/catalog')

    const page = await openSettings()
    const card = await within(page).findByRole('region', { name: '弹幕文件上传上限' })
    const toggle = within(card).getByRole('button', { name: /弹幕文件上传上限/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(within(card).getByText('单次 50 份 / 50 MB')).toBeInTheDocument()

    // 展开卡片，展示支持扩展名与五项上限输入，无改动时保存禁用
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(within(card).getByText('.xml .json')).toBeInTheDocument()

    const maxFilesInput = within(card).getByLabelText('单次最多文件数')
    const maxFileMbInput = within(card).getByLabelText('单份文件上限')
    const maxUploadMbInput = within(card).getByLabelText('单次合计上限')
    const seasonMaxFilesInput = within(card).getByLabelText('按季最多文件数')
    const seasonMaxUploadMbInput = within(card).getByLabelText('按季合计上限')
    const saveButton = within(card).getByRole('button', { name: '保存' })

    expect(maxFilesInput).toHaveValue('50')
    expect(maxFileMbInput).toHaveValue('10')
    expect(maxUploadMbInput).toHaveValue('50')
    expect(seasonMaxFilesInput).toHaveValue('500')
    expect(seasonMaxUploadMbInput).toHaveValue('200')
    expect(saveButton).toBeDisabled()

    // 本地校验：填入 0 时报错且不发请求
    fireEvent.change(maxFilesInput, { target: { value: '0' } })
    expect(saveButton).toBeEnabled()
    fireEvent.click(saveButton)
    expect(await within(card).findByRole('alert')).toHaveTextContent(/大于等于 1/)
    expect(updateDanmakuFileSettings).not.toHaveBeenCalled()

    // 修改五项为有效正整数并保存，成功后更新全站设置缓存与折叠摘要
    fireEvent.change(maxFilesInput, { target: { value: '20' } })
    fireEvent.change(maxFileMbInput, { target: { value: '5' } })
    fireEvent.change(maxUploadMbInput, { target: { value: '30' } })
    fireEvent.change(seasonMaxFilesInput, { target: { value: '200' } })
    fireEvent.change(seasonMaxUploadMbInput, { target: { value: '120' } })
    fireEvent.click(saveButton)

    await waitFor(() =>
      expect(updateDanmakuFileSettings).toHaveBeenCalledWith({
        maxFiles: 20,
        maxFileMb: 5,
        maxUploadMb: 30,
        seasonMaxFiles: 200,
        seasonMaxUploadMb: 120,
      }),
    )
    expect(await screen.findByText('弹幕文件上传上限已保存')).toBeInTheDocument()
    await waitFor(() => expect(saveButton).toBeDisabled())

    // 折叠后摘要同步反映最新缓存值
    fireEvent.click(toggle)
    expect(within(card).getByText('单次 20 份 / 30 MB')).toBeInTheDocument()

    // 展开并模拟接口失败：展示错误提示
    fireEvent.click(toggle)
    vi.mocked(updateDanmakuFileSettings).mockRejectedValueOnce(new Error('服务器保存失败'))
    fireEvent.change(within(card).getByLabelText('单次最多文件数'), { target: { value: '25' } })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    expect(await within(card).findByRole('alert')).toHaveTextContent('服务器保存失败')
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

  it('B 站卡片支持 SESSDATA 三态输入与清除、秒级超时与速率/突发/并发独立保存，并保留凭据检测', async () => {
    let current = settings({
      sources: [
        {
          id: 'bilibili',
          name: 'B 站',
          capabilities: { link: true, collectionLink: true, search: false },
          auth: {
            configured: true,
            health: 'invalid',
            detail: '最近拉取提示登录失效，请检测或更换 SESSDATA',
            checkable: true,
          },
          bilibili: {
            sessdataConfigured: true,
            requestsPerSecond: 3,
            burst: 10,
            fetchConcurrency: 10,
            requestTimeout: 10,
          },
        },
      ],
    })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(updateBilibiliSourceSettings).mockImplementation(async (params) => {
      const prev = current.sources[0]!.bilibili!
      const nextConfigured =
        params.sessdata === undefined || params.sessdata === null
          ? prev.sessdataConfigured
          : params.sessdata !== ''
      current = settings({
        ...current,
        sources: [
          {
            ...current.sources[0]!,
            auth: nextConfigured
              ? { configured: true, checkable: true }
              : { configured: false, detail: '以未登录的身份拉取，弹幕可能不全', checkable: true },
            bilibili: {
              sessdataConfigured: nextConfigured,
              requestsPerSecond: params.requestsPerSecond,
              burst: params.burst,
              fetchConcurrency: params.fetchConcurrency,
              requestTimeout: params.requestTimeout,
            },
          },
        ],
      })
      return structuredClone(current)
    })

    renderRoutes('/catalog')
    const page = await openSettings()
    const card = await within(page).findByRole('region', { name: 'B 站' })

    // 保留能力标签、凭据健康徽标与「检测凭据」按钮
    expect(await settingValue(card, '支持')).toBe('单集链接、合集链接')
    expect(within(card).getByText('疑似失效')).toBeInTheDocument()
    expect(within(card).getByRole('button', { name: '检测凭据' })).toBeInTheDocument()

    const sessdataInput = within(card).getByLabelText('SESSDATA')
    const rpsInput = within(card).getByLabelText('平均请求速率')
    const burstInput = within(card).getByLabelText('突发上限')
    const concurrencyInput = within(card).getByLabelText('拉取并发数')
    const timeoutInput = within(card).getByLabelText('单次请求超时')
    const saveButton = within(card).getByRole('button', { name: '保存' })

    expect(sessdataInput).toHaveAttribute('placeholder', '已配置，留空保持不变')
    expect(sessdataInput).toHaveValue('')
    expect(rpsInput).toHaveValue(3)
    expect(burstInput).toHaveValue(10)
    expect(concurrencyInput).toHaveValue(10)
    expect(timeoutInput).toHaveValue(10)
    expect(saveButton).toBeDisabled()

    // 1. 仅修改速率、突发、并发与秒级超时，不触碰 SESSDATA：请求体必须省略 sessdata 字段
    fireEvent.change(rpsInput, { target: { value: '1.5' } })
    fireEvent.change(burstInput, { target: { value: '6' } })
    fireEvent.change(concurrencyInput, { target: { value: '4' } })
    fireEvent.change(timeoutInput, { target: { value: '15' } })
    expect(saveButton).toBeEnabled()
    fireEvent.click(saveButton)

    await waitFor(() =>
      expect(updateBilibiliSourceSettings).toHaveBeenCalledWith({
        requestsPerSecond: 1.5,
        burst: 6,
        fetchConcurrency: 4,
        requestTimeout: 15,
      }),
    )
    const firstCallArg = vi.mocked(updateBilibiliSourceSettings).mock.calls[0]![0]
    expect('sessdata' in firstCallArg).toBe(false)
    expect(await screen.findByText('B 站设置已保存')).toBeInTheDocument()
    // 后端重建适配器后，过时的「疑似失效」徽标已被清除
    expect(within(card).queryByText('疑似失效')).not.toBeInTheDocument()

    // 2. 填写新的 SESSDATA 并保存：请求体包含新值，保存后输入框清空
    fireEvent.change(sessdataInput, { target: { value: '  new-cookie%2C1  ' } })
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateBilibiliSourceSettings).toHaveBeenCalledWith({
        sessdata: 'new-cookie%2C1',
        requestsPerSecond: 1.5,
        burst: 6,
        fetchConcurrency: 4,
        requestTimeout: 15,
      }),
    )
    await waitFor(() => expect(sessdataInput).toHaveValue(''))

    // 3. 显式清除 SESSDATA（先点清除再点撤销，再点清除并保存）
    fireEvent.click(within(card).getByRole('button', { name: '清除凭据' }))
    expect(within(card).getByText('保存后将清除已配置的 SESSDATA')).toBeInTheDocument()
    fireEvent.click(within(card).getByRole('button', { name: '撤销清除' }))
    expect(within(card).queryByText('保存后将清除已配置的 SESSDATA')).not.toBeInTheDocument()
    expect(saveButton).toBeDisabled()

    fireEvent.click(within(card).getByRole('button', { name: '清除凭据' }))
    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(updateBilibiliSourceSettings).toHaveBeenCalledWith({
        sessdata: '',
        requestsPerSecond: 1.5,
        burst: 6,
        fetchConcurrency: 4,
        requestTimeout: 15,
      }),
    )
    await waitFor(() => expect(sessdataInput).toHaveAttribute('placeholder', '未配置'))
    expect(within(card).queryByRole('button', { name: '检测凭据' })).not.toBeInTheDocument()

    // 4. 保存失败时就地显示错误提示
    vi.mocked(updateBilibiliSourceSettings).mockRejectedValueOnce(new Error('SESSDATA 格式非法'))
    fireEvent.change(sessdataInput, { target: { value: 'bad;cookie' } })
    fireEvent.click(saveButton)
    expect(await within(card).findByRole('alert')).toHaveTextContent('SESSDATA 格式非法')
  })
})
