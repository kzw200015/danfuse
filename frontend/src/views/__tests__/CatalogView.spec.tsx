import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  binding,
  card,
  deferred,
  fileBinding,
  folderSeasonBinding,
  lighthouse,
  mockCatalog,
  mockRootLayout,
  mockViewport,
  renderRoutes,
  seasonBinding,
  settings,
} from '@/__tests__/utils'
import {
  appendBindingFiles,
  createFileBinding,
  createTargetBinding,
  deleteBinding,
  listBindingDanmaku,
  listBindingFiles,
  refetchBinding,
  reparseBinding,
  updateBinding,
  type Binding,
  type DanmakuPage,
  type RefetchResult,
} from '@/api/bindings'
import { ApiError } from '@/api/request'
import { getSeasonBinding, refetchSeasonBinding } from '@/api/season-bindings'
import {
  deleteEpisode,
  deleteSeason,
  deleteSeries,
  getSeries,
  type SeriesDetail,
} from '@/api/series'
import { getSettings } from '@/api/settings'
import { resolveSourceLink } from '@/api/sources'
import { seriesKeys } from '@/hooks/use-series'
import { initLayout } from '@/stores/layout'

vi.mock('@/api/bindings')
vi.mock('@/api/season-bindings')
vi.mock('@/api/series')
// 根布局会取最近一次同步和设置
vi.mock('@/api/settings')
vi.mock('@/api/sources')
vi.mock('@/api/sync')

const tv: SeriesDetail = {
  id: 1,
  type: 'tv',
  title: '星海旅人',
  originalTitle: 'Star Voyager',
  year: 2019,
  premiereDate: '2019-04-06',
  tmdbId: 60735,
  posterHash: 'abcdef0123456789',
  sourceLink: { url: 'https://media.example.com/jellyfin/web/#/details?id=jf1', label: 'Jellyfin' },
  seasons: [
    {
      id: 10,
      number: 0,
      title: null,
      bangumiSubjectId: null,
      seasonBindings: [],
      episodes: [
        { id: 100, number: 1, title: '番外', duration: 600, bangumiEpisodeId: null, bindings: [] },
      ],
    },
    {
      id: 11,
      number: 1,
      title: '远航篇',
      bangumiSubjectId: null,
      seasonBindings: [],
      episodes: [
        {
          id: 110,
          number: 1,
          title: '启程',
          duration: 1420,
          bangumiEpisodeId: null,
          bindings: [
            binding(1, { duration: 1427 }),
            binding(2, { status: 'dead', duration: 1418, danmakuCount: 0 }),
          ],
        },
        { id: 111, number: 2, title: null, duration: null, bangumiEpisodeId: null, bindings: [] },
      ],
    },
  ],
}

/** 服务端的目录，mock 的接口按它返回；用例改它来模拟新建的绑定 */
let all: SeriesDetail[]

beforeEach(() => {
  all = [structuredClone(tv), lighthouse()]
  mockRootLayout()
  mockCatalog(() => all)
})

const seasonNav = () => within(screen.getByRole('navigation', { name: '季' }))

/** 模拟桌面鼠标移入并静止，触发 Base UI Tooltip */
function hoverTip(el: Element) {
  fireEvent.pointerEnter(el, { pointerType: 'mouse' })
  fireEvent.mouseEnter(el)
  fireEvent.mouseMove(el)
}

/** 点删除剧、季或集的按钮，在确认框里确认 */
async function confirmDelete(button: string) {
  fireEvent.click(await screen.findByRole('button', { name: button }))
  fireEvent.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', { name: '删除' }),
  )
}

describe('CatalogView', () => {
  it('剧：默认选中第 1 季，右栏显示季面板', async () => {
    renderRoutes('/catalog/1')

    expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()
    expect(screen.getByText('Star Voyager')).toBeInTheDocument()
    expect(screen.getByText('2019 · 剧集 · 首播 2019-04-06')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'TMDB' })).toHaveAttribute(
      'href',
      'https://www.themoviedb.org/tv/60735',
    )
    expect(screen.getByRole('link', { name: 'B 站' })).toHaveAttribute(
      'href',
      'https://search.bilibili.com/all?keyword=%E6%98%9F%E6%B5%B7%E6%97%85%E4%BA%BA',
    )
    expect(screen.getByRole('link', { name: '动画疯' })).toHaveAttribute(
      'href',
      'https://ani.gamer.com.tw/search.php?keyword=%E6%98%9F%E6%B5%B7%E6%97%85%E4%BA%BA',
    )
    expect(screen.getByRole('link', { name: 'Bangumi' })).toHaveAttribute(
      'href',
      'https://bgm.tv/subject_search/%E6%98%9F%E6%B5%B7%E6%97%85%E4%BA%BA?cat=2',
    )
    expect(screen.getByRole('link', { name: '原名搜 Bangumi' })).toHaveAttribute(
      'href',
      'https://bgm.tv/subject_search/Star%20Voyager?cat=2',
    )
    expect(screen.getByRole('link', { name: 'Jellyfin' })).toHaveAttribute(
      'href',
      'https://media.example.com/jellyfin/web/#/details?id=jf1',
    )
    expect(
      within(screen.getByRole('complementary')).getByRole('link', { name: /星海旅人/ }),
    ).toHaveAttribute('aria-current', 'true')

    expect(seasonNav().getByRole('link', { name: '特别篇' })).not.toHaveAttribute('aria-current')
    expect(seasonNav().getByRole('link', { name: 'S1' })).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('link', { name: /启程/ })).toHaveAttribute('href', '/catalog/1/11/110')
    expect(screen.getByRole('link', { name: /23:40/ })).toBeInTheDocument()

    expect(screen.getByRole('link', { name: /整季/ })).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('heading', { name: /^第 1 季/ })).toHaveTextContent('第 1 季远航篇')
    expect(screen.getByText(/季 ID 11/)).toBeInTheDocument()
  })

  it('点集打开集面板，点季标题行回到季面板', async () => {
    const { router } = renderRoutes('/catalog/1/10')

    expect(await screen.findByRole('heading', { name: '第 0 季（特别篇）' })).toBeInTheDocument()
    expect(seasonNav().getByRole('link', { name: '特别篇' })).toHaveAttribute(
      'aria-current',
      'true',
    )

    fireEvent.click(seasonNav().getByRole('link', { name: 'S1' }))
    fireEvent.click(await screen.findByRole('link', { name: /启程/ }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/110'))
    expect(screen.getByRole('link', { name: /整季/ })).not.toHaveAttribute('aria-current')
    expect(screen.getByText('星海旅人 › 第 1 季')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()
    expect(screen.getByText('时长 23:40 · 集 ID 110')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('link', { name: /整季/ }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11'))
    expect(screen.getByText(/季 ID 11/)).toBeInTheDocument()
  })

  it('电影：不显示季切换和集列表，右栏直接显示正片', async () => {
    renderRoutes('/catalog/2')

    expect(await screen.findByRole('heading', { name: '正片' })).toBeInTheDocument()
    expect(screen.getByText('时长 1:30:00 · 集 ID 200')).toBeInTheDocument()
    expect(screen.queryByRole('navigation', { name: '季' })).not.toBeInTheDocument()
    expect(screen.queryByTitle('查看整季')).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'TMDB' })).not.toBeInTheDocument() // 没有 TMDB ID
    expect(screen.queryByRole('link', { name: 'Jellyfin' })).not.toBeInTheDocument() // 没有目录源链接
    expect(screen.queryByText(/首播/)).not.toBeInTheDocument() // 没有首播日期
    expect(screen.getByRole('link', { name: 'B 站' })).toHaveAttribute(
      'href',
      'https://search.bilibili.com/all?keyword=%E9%95%BF%E5%A4%9C%E7%81%AF%E5%A1%94',
    )
    // 只能整部删除
    expect(screen.getByRole('button', { name: '删除这部剧' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '删除这一集' })).not.toBeInTheDocument()
  })

  it('窄屏（< md）：电影直达正片展示完整剧头，剧/季同页通过分段 Tab 展示集列表与整季绑定', async () => {
    mockViewport('mobile')
    all[1]!.originalTitle = 'Long Night Lighthouse'
    all[1]!.premiereDate = '2020-07-01'
    const { router } = renderRoutes('/catalog/2')

    expect(await screen.findByRole('heading', { name: '正片' })).toBeInTheDocument()
    expect(screen.getByText('Long Night Lighthouse')).toBeInTheDocument()
    expect(screen.getByText('2020 · 电影 · 首播 2020-07-01')).toBeInTheDocument()
    expect(screen.getByText(/无 TMDB ID/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'B 站' })).toBeInTheDocument()
    // 中栏未挂载，全页只有集面板内唯一一个"删除这部剧"按钮
    expect(screen.getAllByRole('button', { name: '删除这部剧' })).toHaveLength(1)

    await act(() => router.navigate('/catalog/1/11'))
    expect(await screen.findByRole('tab', { name: '集列表' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
    expect(screen.getByRole('tab', { name: '整季绑定' })).toHaveAttribute('aria-selected', 'false')
    expect(screen.queryByTitle('查看整季')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: /启程/ })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('tab', { name: '整季绑定' }))
    expect(router.state.location.pathname).toBe('/catalog/1/11')
    expect(screen.getByRole('tab', { name: '整季绑定' })).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()
  })

  it('有海报时显示图片，没有海报或加载失败时显示占位图', async () => {
    renderRoutes('/catalog/1')
    expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()

    // 左栏这一行和中栏各一张；电影没有海报
    const posters = screen.getAllByRole('presentation')
    expect(posters).toHaveLength(2)
    for (const img of posters) {
      expect(img).toHaveAttribute('src', '/api/series/1/poster?v=abcdef0123456789')
    }
    const list = within(screen.getByRole('complementary'))
    expect(
      within(list.getByRole('link', { name: /长夜灯塔/ })).getByRole('img', { name: '没有海报' }),
    ).toBeVisible()

    fireEvent.error(posters[1]!)

    expect(screen.getAllByRole('presentation')).toHaveLength(1)
    expect(screen.getAllByRole('img', { name: '没有海报' })).toHaveLength(2)
  })

  it('剧列表按分类筛选：分类在地址栏里，点进剧、切换分类都保留', async () => {
    const { router } = renderRoutes('/catalog')
    const list = within(await screen.findByRole('complementary'))
    expect(await list.findByText('2 部')).toBeInTheDocument()
    const categories = within(list.getByRole('navigation', { name: '分类' }))
    expect(categories.getByRole('link', { name: '全部' })).toHaveAttribute('aria-current', 'true')

    fireEvent.click(categories.getByRole('link', { name: '电影' }))

    expect(router.state.location.search).toBe('?type=movie')
    expect(await list.findByText('1 / 2 部')).toBeInTheDocument()
    expect(categories.getByRole('link', { name: '电影' })).toHaveAttribute('aria-current', 'true')
    expect(list.queryByRole('link', { name: /星海旅人/ })).not.toBeInTheDocument()

    // 点进剧，分类留在地址栏里
    fireEvent.click(list.getByRole('link', { name: /长夜灯塔/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/2'))
    expect(router.state.location.search).toBe('?type=movie')
    expect(list.getByText('1 / 2 部')).toBeInTheDocument()

    // 切换分类时选中的剧不变
    fireEvent.click(categories.getByRole('link', { name: '剧集' }))
    expect(router.state.location.pathname).toBe('/catalog/2')
    expect(router.state.location.search).toBe('?type=tv')
    expect(await list.findByRole('link', { name: /星海旅人/ })).toBeInTheDocument()

    fireEvent.change(list.getByRole('textbox', { name: '筛选剧名或原名' }), {
      target: { value: '灯塔' },
    })
    expect(list.getByText('没有匹配的剧')).toBeInTheDocument()

    fireEvent.click(categories.getByRole('link', { name: '全部' }))
    expect(router.state.location.search).toBe('?q=%E7%81%AF%E5%A1%94')
    expect(await list.findByRole('link', { name: /长夜灯塔/ })).toBeInTheDocument()
  })

  it('剧列表搜索框支持中文输入法组合态：组合期间保留本地输入不写地址栏，上屏后同步筛选，外部改地址栏也同步回输入框', async () => {
    const { router } = renderRoutes('/catalog')
    const list = within(await screen.findByRole('complementary'))
    expect(await list.findByText('2 部')).toBeInTheDocument()

    const input = list.getByRole('textbox', { name: '筛选剧名或原名' })

    // 1. Chrome 顺序：compositionstart → 拼音 change → 上屏 change → compositionend
    fireEvent.compositionStart(input)
    fireEvent.change(input, { target: { value: 'xing' } })
    expect(input).toHaveValue('xing')
    expect(router.state.location.search).toBe('')
    expect(list.getByText('2 部')).toBeInTheDocument()

    fireEvent.change(input, { target: { value: '星' } })
    expect(router.state.location.search).toBe('')
    fireEvent.compositionEnd(input)
    expect(input).toHaveValue('星')
    expect(router.state.location.search).toBe('?q=%E6%98%9F')
    expect(list.getByText('1 / 2 部')).toBeInTheDocument()
    expect(list.getByRole('link', { name: /星海旅人/ })).toBeInTheDocument()
    expect(list.queryByRole('link', { name: /长夜灯塔/ })).not.toBeInTheDocument()

    // 2. Safari 顺序：compositionstart → 拼音 change → compositionend → 上屏 change
    fireEvent.compositionStart(input)
    fireEvent.change(input, { target: { value: '星hai' } })
    expect(router.state.location.search).toBe('?q=%E6%98%9F')
    fireEvent.compositionEnd(input)
    fireEvent.change(input, { target: { value: '星海' } })
    expect(input).toHaveValue('星海')
    expect(router.state.location.search).toBe('?q=%E6%98%9F%E6%B5%B7')

    // 3. 外部导航更改地址栏（如点击导航栏回到目录或前进/后退）时同步回输入框
    await act(() => router.navigate('/catalog?q=%E7%81%AF%E5%A1%94'))
    expect(input).toHaveValue('灯塔')
    expect(list.getByRole('link', { name: /长夜灯塔/ })).toBeInTheDocument()

    await act(() => router.navigate('/catalog'))
    expect(input).toHaveValue('')
    expect(list.getByText('2 部')).toBeInTheDocument()
  })

  it.each([
    ['/catalog/3', '找不到这部剧', '返回目录', '/catalog'],
    ['/catalog/abc', '找不到这部剧', '返回目录', '/catalog'],
    ['/catalog/1/20', '找不到这一季', '返回星海旅人', '/catalog/1'],
    ['/catalog/1/11/100', '找不到这一集', '返回第 1 季', '/catalog/1/11'],
    // 返回链接带上剧列表的分类
    ['/catalog/1/20?type=tv', '找不到这一季', '返回星海旅人', '/catalog/1?type=tv'],
    // 电影在界面上没有季，返回这部电影
    ['/catalog/2/20/999', '找不到这一集', '返回长夜灯塔', '/catalog/2'],
  ])('%s 不存在时提示并返回上一级', async (path, text, back, backTo) => {
    renderRoutes(path)

    expect(await screen.findByText(new RegExp(text))).toBeInTheDocument()
    expect(screen.getByRole('link', { name: back })).toHaveAttribute('href', backTo)
  })

  it('剧列表筛选条件：只看没有 TMDB ID 的，与只看追更中同时生效', async () => {
    renderRoutes('/catalog')
    const list = within(await screen.findByRole('complementary'))
    expect(await list.findByText('2 部')).toBeInTheDocument()
    fireEvent.click(list.getByRole('button', { name: '筛选条件' }))
    const toggle = await screen.findByRole('checkbox', { name: '只看没有 TMDB ID 的' })
    fireEvent.click(toggle)

    expect(list.getByText('1 / 2 部')).toBeInTheDocument()
    expect(list.getByRole('link', { name: /长夜灯塔/ })).toBeInTheDocument()
    expect(list.queryByRole('link', { name: /星海旅人/ })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('checkbox', { name: '只看追更中' }))
    expect(list.getByText('没有符合筛选条件的剧')).toBeInTheDocument()
  })

  it('已加载的剧重新加载时不存在了，显示找不到', async () => {
    const { queryClient } = renderRoutes('/catalog/1')
    expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()

    vi.mocked(getSeries).mockRejectedValue(new ApiError('剧不存在', 1, 404))
    await act(() => queryClient.invalidateQueries({ queryKey: seriesKeys.list }))

    expect(await screen.findByText(/找不到这部剧/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '返回目录' })).toHaveAttribute('href', '/catalog')
    expect(screen.queryByRole('heading', { name: '星海旅人' })).not.toBeInTheDocument()
  })
})

describe('绑定', () => {
  it('剧列表、集列表和季面板显示绑定统计，剧列表标出没有 TMDB ID 的剧', async () => {
    renderRoutes('/catalog/1')

    const list = within(await screen.findByRole('complementary'))
    // 剧列表只展示已绑定集数/总集数，不再展示失效数
    expect(await list.findByRole('link', { name: /星海旅人/ })).toHaveTextContent(/1\/3$/)
    expect(list.getByRole('link', { name: /星海旅人/ })).not.toHaveTextContent(/失效/)
    expect(list.getByRole('link', { name: /长夜灯塔/ })).toHaveTextContent(/0\/1$/)

    // 没有 TMDB ID 的剧带警告
    expect(
      within(list.getByRole('link', { name: /长夜灯塔/ })).getByRole('img', {
        name: '没有 TMDB ID',
      }),
    ).toBeInTheDocument()
    expect(
      within(list.getByRole('link', { name: /星海旅人/ })).queryByRole('img', {
        name: '没有 TMDB ID',
      }),
    ).not.toBeInTheDocument()

    // 集列表：绑定数不再因失效标红，鼠标悬停经自定义 Tooltip 显示含失效说明（无原生 title）
    const ep1 = within(screen.getByRole('link', { name: /启程/ }))
    const countBadge = ep1.getByText('2')
    expect(countBadge).not.toHaveAttribute('title')
    hoverTip(countBadge)
    expect(await screen.findByText('2 个绑定，含 1 个已失效')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /^2/ })).toHaveTextContent(/^2——$/)

    // 季面板头部不再展示失效绑定数
    expect(screen.getByText(/季 ID 11/)).toHaveTextContent('2 集 · 已绑定 1 集 · 季 ID 11')
  })

  it('集面板：每个绑定一张卡片', async () => {
    renderRoutes('/catalog/1/11/110')

    expect(await screen.findByRole('heading', { name: '绑定（2）' })).toBeInTheDocument()
    const first = within(screen.getByRole('article', { name: '弹幕源 1' }))
    expect(first.getByText('正常')).toBeInTheDocument()
    expect(first.getByRole('link', { name: '弹幕源 1' })).toHaveAttribute(
      'href',
      'https://www.bilibili.com/video/BV1xx411c7X1',
    )
    expect(first.getByText('B 站投稿 BV1xx411c7X1')).toBeInTheDocument()
    expect(first.getByText('弹幕 1,234 条')).toBeInTheDocument()
    // 与本集时长相差 3 秒以上时标出并提示偏移方向
    expect(first.getByText(/^弹幕源 23:47/)).toHaveTextContent(
      '弹幕源 23:47 / 本集 23:40（弹幕源长 7 秒，片头差时偏移通常填 -7）',
    )

    const second = within(screen.getByRole('article', { name: '弹幕源 2' }))
    expect(second.getByRole('button', { name: '失效' })).toBeInTheDocument()
    expect(second.getByText(/^弹幕源 23:38/)).toHaveTextContent('弹幕源 23:38 / 本集 23:40')
    fireEvent.click(second.getByRole('button', { name: '失效' }))
    expect(
      await screen.findByText('上次拉取时弹幕源已不存在；已保存的弹幕仍照常输出'),
    ).toBeInTheDocument()
  })

  it('失效原因与临时重拉失败原因文案区分呈现，双筛选器将失败与失效源独立筛选', async () => {
    all[0]!.seasons[1]!.episodes[0]!.bindings = [
      binding(1, { title: '临时失败源', status: 'active', lastError: '请求被限流' }),
      binding(2, { title: '已下架源', status: 'dead', lastError: '视频不存在' }),
    ]
    all[0]!.seasons[1]!.seasonBindings = [
      seasonBinding(1, {
        title: '追更检查失败合集',
        follow: true,
        status: 'active',
        lastError: '网络超时',
        failedItemCount: 1,
      }),
    ]
    all[1]!.seasons[0]!.seasonBindings = [
      seasonBinding(2, {
        title: '已下架合集',
        follow: true,
        status: 'dead',
        lastError: '番剧已下架',
        failedItemCount: 0,
      }),
    ]

    const { router } = renderRoutes('/catalog/1/11/110')
    const aside = within(await screen.findByRole('complementary'))
    // 剧 1 显示 2 失败（1 追更中检查失败 + 1 条目补建失败），剧 2 合集失效不显示失败
    expect(await aside.findByText('2 失败')).toBeInTheDocument()
    expect(aside.getByRole('link', { name: /长夜灯塔/ })).not.toHaveTextContent(/失败|失效/)

    // 多季 Tab：仅对追更中（绿点）与补建/检查失败（琥珀点）展示指示点，未绑完不再画圆点，全无红点
    const s1Tab = seasonNav().getByRole('link', { name: 'S1' })
    expect(s1Tab.querySelector('.bg-destructive')).toBeNull()
    expect(s1Tab.querySelector('.bg-amber-500')).not.toBeNull()
    expect(s1Tab.querySelector('.bg-emerald-600')).not.toBeNull()
    hoverTip(s1Tab)
    expect(
      await screen.findByText('第 1 季 · 已绑 1/2 · 追更中 · 2 处补建/检查失败'),
    ).toBeInTheDocument()

    const spTab = seasonNav().getByRole('link', { name: '特别篇' })
    expect(spTab.querySelectorAll('span')).toHaveLength(0)

    // 绑定卡片原因行与边框：无整卡红框，临时失败为「上次拉取失败」，失效为「源已失效」
    const transientArticle = await screen.findByRole('article', { name: '临时失败源' })
    expect(transientArticle).not.toHaveClass('border-destructive/40')
    const transientCard = within(transientArticle)
    expect(transientCard.getByText('正常')).toBeInTheDocument()
    expect(transientCard.getByText('上次拉取失败：请求被限流')).toBeInTheDocument()

    const deadArticle = screen.getByRole('article', { name: '已下架源' })
    expect(deadArticle).not.toHaveClass('border-destructive/40')
    const deadCard = within(deadArticle)
    expect(deadCard.getByRole('button', { name: '失效' })).toBeInTheDocument()
    expect(deadCard.getByText('源已失效：视频不存在')).toBeInTheDocument()

    // 分别验证双筛选器：有补建/检查失败（仅剧 1）与有失效源（剧 1 与仅合集失效的剧 2）
    fireEvent.click(aside.getByRole('button', { name: '筛选条件' }))
    fireEvent.click(await screen.findByRole('checkbox', { name: '只看有补建/检查失败' }))
    await waitFor(() => expect(router.state.location.search).toBe('?filter=failures'))
    expect(aside.getByText('1 / 2 部')).toBeInTheDocument()
    expect(aside.getByRole('link', { name: /星海旅人/ })).toBeInTheDocument()
    expect(aside.queryByRole('link', { name: /长夜灯塔/ })).not.toBeInTheDocument()

    fireEvent.click(aside.getByRole('button', { name: '移除筛选 有补建/检查失败' }))
    fireEvent.click(aside.getByRole('button', { name: '筛选条件' }))
    fireEvent.click(await screen.findByRole('checkbox', { name: '只看有失效源' }))
    await waitFor(() => expect(router.state.location.search).toBe('?filter=dead'))
    expect(aside.getByText('2 部')).toBeInTheDocument()
    expect(aside.getByRole('link', { name: /长夜灯塔/ })).toBeInTheDocument()
  })

  it('远端绑定 sourceUrl 和 duration 为 null 时：标题降级为纯文本，省略时长对比', async () => {
    all[0]!.seasons[1]!.episodes[0]!.bindings = [
      binding(10, { title: '无外链源', sourceUrl: null, duration: null }),
    ]
    renderRoutes('/catalog/1/11/110')

    const card10 = await card('无外链源')
    expect(card10.queryByRole('link', { name: '无外链源' })).not.toBeInTheDocument()
    expect(card10.getByText('无外链源')).toBeInTheDocument()
    expect(card10.queryByText(/弹幕源 .* \/ 本集/)).not.toBeInTheDocument()
  })

  it('无源支持链接/合集/搜索能力时隐藏"绑定链接"入口，但保留剧头快捷搜索与文件上传', async () => {
    all[0]!.seasons[1]!.episodes[1]!.bangumiEpisodeId = 800102
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        sources: [
          {
            id: 'none',
            name: '无能力源',
            capabilities: { link: false, collectionLink: false, search: false },
            auth: null,
          },
        ],
      }),
    )
    renderRoutes('/catalog/1/11/111')

    expect(await screen.findByRole('button', { name: '上传弹幕文件' })).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '绑定链接' })).not.toBeInTheDocument(),
    )
    expect(screen.getByRole('link', { name: 'Bangumi #800102' })).toHaveAttribute(
      'href',
      'https://bgm.tv/ep/800102',
    )
    expect(screen.queryByRole('button', { name: '从 Bangumi 绑定' })).not.toBeInTheDocument()
    expect(
      screen.getByText('还没有绑定。点右上角"上传弹幕文件"，弹幕会立即保存。'),
    ).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'B 站' })).toHaveAttribute(
      'href',
      'https://search.bilibili.com/all?keyword=%E6%98%9F%E6%B5%B7%E6%97%85%E4%BA%BA',
    )
    expect(screen.getByRole('link', { name: '动画疯' })).toHaveAttribute(
      'href',
      'https://ani.gamer.com.tw/search.php?keyword=%E6%98%9F%E6%B5%B7%E6%97%85%E4%BA%BA',
    )
    expect(screen.getByRole('link', { name: 'Bangumi' })).toHaveAttribute(
      'href',
      'https://bgm.tv/subject_search/%E6%98%9F%E6%B5%B7%E6%97%85%E4%BA%BA?cat=2',
    )
    expect(screen.getByRole('link', { name: '原名搜 Bangumi' })).toHaveAttribute(
      'href',
      'https://bgm.tv/subject_search/Star%20Voyager?cat=2',
    )
  })

  it('集有 Bangumi Episode ID 时展示直达外链，点"从 Bangumi 绑定"预填到绑定链接表单并由用户手动提交', async () => {
    all[0]!.seasons[1]!.episodes[1]!.bangumiEpisodeId = 800102
    const created = binding(9, {
      adapter: 'animeko',
      sourceUrl: null,
      sourceLabel: 'Animeko ep800102',
      danmakuCount: 42,
    })
    vi.mocked(resolveSourceLink).mockResolvedValue({
      kind: 'episode',
      adapter: 'animeko',
      target: '800102',
    })
    vi.mocked(createTargetBinding).mockImplementation(async () => {
      all[0]!.seasons[1]!.episodes[1]!.bindings.push(created)
      return created
    })
    renderRoutes('/catalog/1/11/111')

    const epLink = await screen.findByRole('link', { name: 'Bangumi #800102' })
    expect(epLink).toHaveAttribute('href', 'https://bgm.tv/ep/800102')

    // 先展开空表单，再点快捷按钮应刷新填入 Bangumi 单集链接
    fireEvent.click(screen.getByRole('button', { name: '绑定链接' }))
    const emptyForm = within(await screen.findByRole('region', { name: '绑定链接' }))
    expect(emptyForm.getByRole('textbox', { name: '弹幕源链接' })).toHaveValue('')

    fireEvent.click(screen.getByRole('button', { name: '从 Bangumi 绑定' }))
    const prefilledForm = within(await screen.findByRole('region', { name: '绑定链接' }))
    expect(prefilledForm.getByRole('textbox', { name: '弹幕源链接' })).toHaveValue(
      'https://bgm.tv/ep/800102',
    )
    expect(resolveSourceLink).not.toHaveBeenCalled()
    expect(createTargetBinding).not.toHaveBeenCalled()

    // 用户手动点"绑定"才提交，先只读解析再一步直达创建绑定
    fireEvent.click(prefilledForm.getByRole('button', { name: '绑定' }))
    await waitFor(() =>
      expect(resolveSourceLink).toHaveBeenCalledWith(
        'https://bgm.tv/ep/800102',
        undefined,
        expect.any(AbortSignal),
      ),
    )
    await waitFor(() => expect(createTargetBinding).toHaveBeenCalledWith(111, 'animeko', '800102'))
  })

  it('集没有 Bangumi Episode ID 时不展示外链和快捷按钮', async () => {
    renderRoutes('/catalog/1/11/111')
    expect(await screen.findByRole('heading', { name: '第 2 集' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Bangumi #/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '从 Bangumi 绑定' })).not.toBeInTheDocument()
  })

  it('电影有 Bangumi Subject ID 时仅在正片区展示 Bangumi 外链（剧头不重复展示）', async () => {
    all[1]!.seasons[0]!.bangumiSubjectId = 400201
    renderRoutes('/catalog/2')

    const links = await screen.findAllByRole('link', { name: 'Bangumi #400201' })
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute('href', 'https://bgm.tv/subject/400201')
  })

  it('电影正片不展示旧的批量重新拉取入口，各条远端绑定各自使用组合按钮操作', async () => {
    all[1]!.seasons[0]!.episodes[0]!.bindings = [
      binding(11, { title: '正片远端 1' }),
      binding(13, { title: '正片远端 2', status: 'dead' }),
    ]
    renderRoutes('/catalog/2')

    const first = await card('正片远端 1')
    expect(screen.queryByRole('button', { name: '批量重新拉取' })).not.toBeInTheDocument()
    expect(first.getByRole('button', { name: '重新拉取' })).toBeInTheDocument()
    expect(first.getByRole('button', { name: '更多重新拉取操作' })).toBeInTheDocument()

    // 窄屏「本集更多操作」菜单中也不再包含批量重新拉取项
    fireEvent.click(screen.getByRole('button', { name: '本集更多操作' }))
    expect(await screen.findByRole('menuitem', { name: /原始导出（ZIP）/ })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: /全部远端绑定/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: /仅重试失效绑定/ })).not.toBeInTheDocument()
  })

  it('设置加载中默认显示"绑定链接"入口，有 link 能力时展示通用空状态提示', async () => {
    vi.mocked(getSettings).mockReturnValue(new Promise(() => {}))
    renderRoutes('/catalog/1/11/111')

    expect(await screen.findByRole('button', { name: '绑定链接' })).toBeInTheDocument()
    expect(
      screen.getByText(
        '还没有绑定。点右上角"绑定链接"贴一条弹幕源链接，或"上传弹幕文件"，弹幕会立即保存。',
      ),
    ).toBeInTheDocument()
  })

  it('每张卡片有"导出 XML"：有弹幕时链接到导出接口，没有弹幕时禁用', async () => {
    renderRoutes('/catalog/1/11/110')

    const link = (await card('弹幕源 1')).getByRole('link', { name: '导出 XML' })
    expect(link).toHaveAttribute('href', '/api/bindings/1/export')
    expect(link).toHaveAttribute('download')

    const disabledBtn = (await card('弹幕源 2')).getByRole('button', { name: '导出 XML' })
    expect(disabledBtn).toBeDisabled()
  })

  it('集面板右上角"导出弹幕"：有弹幕时可选原始 ZIP 或合并 XML，没有时禁用', async () => {
    const episodes = all[0]!.seasons[1]!.episodes
    episodes[1]!.bindings = [binding(3, { danmakuCount: 0 }), binding(4, { danmakuCount: 0 })]
    const { router } = renderRoutes('/catalog/1/11/110')

    // 绑定 2 没有弹幕，绑定 1 有，就能导出
    const trigger = await screen.findByRole('button', { name: '导出弹幕' })
    expect(trigger).toBeEnabled()
    fireEvent.click(trigger)
    const rawLink = await screen.findByRole('link', { name: /原始导出（ZIP）/ })
    expect(rawLink).toHaveAttribute('href', '/api/episodes/110/export')
    expect(rawLink).toHaveAttribute('download')
    const mergedLink = screen.getByRole('link', { name: /合并导出（XML）/ })
    expect(mergedLink).toHaveAttribute('href', '/api/episodes/110/export?merged=true')
    expect(mergedLink).toHaveAttribute('download')

    // 绑定都没有弹幕
    await act(() => router.navigate('/catalog/1/11/111'))
    expect(await screen.findByRole('heading', { name: '绑定（2）' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '导出弹幕' })).toBeDisabled()

    // 没有绑定
    await act(() => router.navigate('/catalog/1/10/100'))
    expect(await screen.findByRole('heading', { name: '绑定（0）' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '导出弹幕' })).toBeDisabled()
  })

  it('电影的集面板也有"导出弹幕"', async () => {
    all[1]!.seasons[0]!.episodes[0]!.bindings = [binding(5)]
    renderRoutes('/catalog/2')

    fireEvent.click(await screen.findByRole('button', { name: '导出弹幕' }))
    expect(await screen.findByRole('link', { name: /原始导出（ZIP）/ })).toHaveAttribute(
      'href',
      '/api/episodes/200/export',
    )
  })

  describe('季绑定建出的绑定', () => {
    beforeEach(() => {
      const season = all[0]!.seasons[1]!
      season.seasonBindings = [seasonBinding(1), folderSeasonBinding(2)]
      season.episodes[0]!.bindings.push(
        binding(3, { seasonBindingId: 1 }),
        fileBinding(4, { seasonBindingId: 2 }),
      )
    })

    it('和手动绑定排在一起，标签只写季绑定的名称，悬停提示来源，点它跳到季面板', async () => {
      const { router } = renderRoutes('/catalog/1/11/110?type=tv')

      expect(await screen.findByRole('heading', { name: '绑定（4）' })).toBeInTheDocument()
      const linkTag = (await card('弹幕源 3')).getByRole('link', {
        name: '星海旅人 第一季',
      })
      expect(linkTag).not.toHaveAttribute('title')
      hoverTip(linkTag)
      expect(
        await screen.findByText('由合集的季绑定「星海旅人 第一季」按集号对应建出'),
      ).toBeInTheDocument()
      // 地址栏里剧列表的分类跟着带过去，统一指向季路径
      expect(linkTag).toHaveAttribute('href', '/catalog/1/11?type=tv')
      const folderTag = (await card('20130709')).getByRole('link', { name: '来自新世界' })
      hoverTip(folderTag)
      expect(await screen.findByText('由文件夹的季绑定「来自新世界」建出')).toBeInTheDocument()
      expect((await card('弹幕源 1')).queryByText(/季绑定/)).not.toBeInTheDocument()

      fireEvent.click(linkTag)

      await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11'))
      expect(screen.getByText(/季 ID 11/)).toBeInTheDocument()
    })

    it('不能删除或追加文件，不重复展示底部跳转入口，其余操作照旧', async () => {
      renderRoutes('/catalog/1/11/110')
      const link = await card('弹幕源 3')
      const file = await card('20130709')

      // 偏移、重新拉取组合按钮、重新解析照旧；不再出现独立清空按钮与删除按钮
      expect(link.getByRole('textbox', { name: '偏移（秒）' })).toBeInTheDocument()
      expect(link.getByRole('button', { name: '重新拉取' })).toBeInTheDocument()
      expect(link.getByRole('button', { name: '更多重新拉取操作' })).toBeInTheDocument()
      expect(link.queryByRole('button', { name: '清空后重新拉取' })).not.toBeInTheDocument()
      expect(file.getByRole('button', { name: '重新解析' })).toBeInTheDocument()
      for (const c of [link, file]) {
        expect(c.queryByRole('button', { name: '删除' })).not.toBeInTheDocument()
        expect(c.queryByRole('link', { name: '在季绑定里改 →' })).not.toBeInTheDocument()
      }
      expect(file.queryByRole('button', { name: '追加文件' })).not.toBeInTheDocument()
      expect(file.queryByLabelText('追加文件')).not.toBeInTheDocument()
      // 手动绑定的照旧
      expect((await card('弹幕源 1')).getByRole('button', { name: '删除' })).toBeInTheDocument()
    })

    it('建出的文件绑定的文件在条目上，文件列表不显示加入时间', async () => {
      vi.mocked(listBindingFiles).mockResolvedValue([
        { id: 1, name: '20130709.xml', size: 12_600, uploadedAt: null },
      ])
      renderRoutes('/catalog/1/11/110')
      const file = await card('20130709')

      fireEvent.click(file.getByRole('button', { name: '弹幕文件 · 2 份' }))

      const list = within(await screen.findByRole('list', { name: '弹幕文件' }))
      expect(list.getByText('12.3 KB')).toBeInTheDocument()
      expect(list.queryByText(/加入于/)).not.toBeInTheDocument()
    })
  })

  it('右上角两个添加按钮：表单在卡片列表上方展开，可直接切换另一种表单；取消后收起', async () => {
    renderRoutes('/catalog/1/11/110')
    expect(await screen.findByRole('heading', { name: '绑定（2）' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '绑定链接' }))

    const form = await screen.findByRole('region', { name: '绑定链接' })
    expect(screen.getByRole('button', { name: '绑定链接' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: '上传弹幕文件' })).toBeEnabled()
    // 在卡片列表上方
    expect(form.compareDocumentPosition(screen.getByRole('article', { name: '弹幕源 1' }))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    )

    // 可直接切到上传弹幕文件，无需先取消
    fireEvent.click(screen.getByRole('button', { name: '上传弹幕文件' }))
    const fileForm = await screen.findByRole('region', { name: '上传弹幕文件' })
    expect(screen.queryByRole('region', { name: '绑定链接' })).not.toBeInTheDocument()

    fireEvent.click(within(fileForm).getByRole('button', { name: '取消' }))
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: '上传弹幕文件' })).not.toBeInTheDocument(),
    )
  })

  it('贴单集链接：进行中显示已用秒数、不能取消，成功后收起，用 toast 提示并显示新的绑定', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const done = deferred<Binding>()
      vi.mocked(resolveSourceLink).mockResolvedValue({
        kind: 'episode',
        adapter: 'bilibili',
        target: 'av:294:1',
      })
      vi.mocked(createTargetBinding).mockReturnValue(done.promise)
      const input = await openLinkForm()
      fireEvent.change(input, { target: { value: ' BV1xx411c7XX ' } })
      fireEvent.click(screen.getByRole('button', { name: '绑定' }))

      expect(
        await screen.findByText('正在解析链接并拉取全部弹幕，最长约 25 秒…'),
      ).toBeInTheDocument()
      expect(resolveSourceLink).toHaveBeenCalledWith(
        'BV1xx411c7XX',
        undefined,
        expect.any(AbortSignal),
      )
      expect(createTargetBinding).toHaveBeenCalledWith(111, 'bilibili', 'av:294:1')
      expect(input).toBeDisabled()
      expect(screen.getByRole('button', { name: '取消' })).toBeDisabled()
      await act(() => vi.advanceTimersByTimeAsync(3000))
      expect(screen.getByRole('button', { name: /^拉取中/ })).toHaveTextContent('拉取中 3s')

      act(() => {
        const created = binding(9, { title: '新的弹幕源', danmakuCount: 2345 })
        all[0]!.seasons[1]!.episodes[1]!.bindings.push(created)
        done.resolve(created)
      })

      expect(await screen.findByText('已绑定，拉取到 2,345 条弹幕')).toBeInTheDocument()
      expect(await screen.findByRole('article', { name: '新的弹幕源' })).toBeInTheDocument()
      expect(screen.queryByRole('region', { name: '绑定链接' })).not.toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })

  it('贴链接失败：提示显示在输入框下方，改链接立即清理，也可手动关闭或重新提交', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      vi.mocked(resolveSourceLink).mockResolvedValue({
        kind: 'episode',
        adapter: 'bilibili',
        target: 'av:294:1',
      })
      vi.mocked(createTargetBinding).mockRejectedValue(
        new ApiError('视频不存在、已删除或不可见', 1, 422),
      )
      const input = await openLinkForm()
      fireEvent.change(input, { target: { value: 'BV1xx411c7XX' } })
      fireEvent.click(screen.getByRole('button', { name: '绑定' }))

      const alert = await screen.findByRole('alert')
      expect(alert).toHaveTextContent('视频不存在、已删除或不可见')
      // 在输入框所在的表单里，排在输入框之后
      expect(alert.closest('form')).toBe(input.closest('form'))
      expect(input.compareDocumentPosition(alert) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      // 不会自动消失；手动关闭后清除
      expect(input).toHaveValue('BV1xx411c7XX')
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      expect(screen.getByRole('alert')).toBeInTheDocument()
      fireEvent.click(within(alert).getByRole('button', { name: '关闭' }))
      await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())

      // 再失败一次，修改链接立即清空错误提示
      fireEvent.click(screen.getByRole('button', { name: '绑定' }))
      expect(await screen.findByRole('alert')).toBeInTheDocument()
      fireEvent.change(input, { target: { value: 'BV1xx411c7XY' } })
      await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
    } finally {
      vi.useRealTimers()
    }
  })

  it('换一集时收起表单，不带着上一集的输入和失败提示', async () => {
    vi.mocked(resolveSourceLink).mockRejectedValue(new ApiError('无法识别的链接', 1, 400))
    fireEvent.change(await openLinkForm(), { target: { value: 'abc' } })
    fireEvent.click(screen.getByRole('button', { name: '绑定' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('无法识别的链接')

    fireEvent.click(screen.getByRole('link', { name: /启程/ }))

    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByRole('region', { name: '绑定链接' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '绑定链接' }))
    expect(await screen.findByRole('textbox', { name: '弹幕源链接' })).toHaveValue('')
  })
})

/** 打开第 2 集的集面板，展开"绑定链接"，返回链接输入框 */
async function openLinkForm() {
  renderRoutes('/catalog/1/11/111')
  fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
  return screen.findByRole('textbox', { name: '弹幕源链接' })
}

/** 打开第 2 集的集面板，展开"上传弹幕文件"，返回文件选择框 */
async function openFileForm() {
  renderRoutes('/catalog/1/11/111')
  fireEvent.click(await screen.findByRole('button', { name: '上传弹幕文件' }))
  return screen.findByLabelText('选择弹幕文件')
}

/** 服务端「启程」这一集的绑定，用例改它来模拟后端的修改 */
const bindingsOf110 = () => all[0]!.seasons[1]!.episodes[0]!.bindings

describe('维护绑定', () => {
  it('重新拉取：进行中显示已用秒数，成功后用 toast 显示新增条数', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const done = deferred<RefetchResult>()
    vi.mocked(refetchBinding).mockReturnValue(done.promise)
    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')

    fireEvent.click(first.getByRole('button', { name: '重新拉取' }))

    await waitFor(() => expect(refetchBinding).toHaveBeenCalledWith(1, false))
    expect(await first.findByText('正在拉取全部弹幕，最长约 25 秒…')).toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(3000))
    expect(first.getByRole('button', { name: /^拉取中/ })).toHaveTextContent('拉取中 3s')
    expect(first.getByRole('button', { name: '更多重新拉取操作' })).toBeDisabled()
    expect(first.getByRole('button', { name: '删除' })).toBeDisabled()

    act(() => {
      const b = bindingsOf110()[0]!
      b.danmakuCount += 12
      done.resolve({ binding: b, added: 12 })
    })

    expect(await screen.findByText('新增 12 条弹幕')).toBeInTheDocument()
    expect(await first.findByText('弹幕 1,246 条')).toBeInTheDocument()
    expect(first.queryByText(/最长约 25 秒/)).not.toBeInTheDocument()
  })

  it('清空后重新拉取：从组合按钮下拉打开确认框写明后果，确认后才拉取', async () => {
    vi.mocked(refetchBinding).mockResolvedValue({
      binding: binding(1, { danmakuCount: 1100 }),
      added: 1100,
    })
    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')

    expect(first.queryByRole('button', { name: '清空后重新拉取' })).not.toBeInTheDocument()
    fireEvent.click(first.getByRole('button', { name: '更多重新拉取操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '清空后重新拉取' }))

    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText('先完整拉取一遍，成功后替换现有弹幕。')).toBeInTheDocument()
    expect(dialog.getByText('源上已经删除或不可用的弹幕可能会丢失。')).toBeInTheDocument()
    expect(dialog.getByText('拉取失败时不做任何改动。')).toBeInTheDocument()
    expect(refetchBinding).not.toHaveBeenCalled()

    fireEvent.click(dialog.getByRole('button', { name: '清空并重新拉取' }))

    await waitFor(() => expect(refetchBinding).toHaveBeenCalledWith(1, true))
    expect(await screen.findByText('已清空并重新拉取，共 1,100 条弹幕')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
  })

  it('重新拉取失败：提示显示在这张卡片下方；弹幕源不存在时重新加载这部剧，显示失效', async () => {
    vi.mocked(refetchBinding).mockRejectedValue(new ApiError('B 站接口异常', 1, 502))
    renderRoutes('/catalog/1/11/110')
    const article = await screen.findByRole('article', { name: '弹幕源 1' })
    const first = within(article)

    fireEvent.click(first.getByRole('button', { name: '重新拉取' }))

    const alert = await first.findByRole('alert')
    expect(alert).toHaveTextContent('B 站接口异常')
    expect(article.lastElementChild).toBe(alert)
    expect(
      within(screen.getByRole('article', { name: '弹幕源 2' })).queryByRole('alert'),
    ).toBeNull()
    // 临时错误：状态不变，不重新加载
    expect(getSeries).toHaveBeenCalledTimes(1)

    // 弹幕源不存在：后端已把绑定标为失效
    vi.mocked(refetchBinding).mockImplementation(async () => {
      bindingsOf110()[0]!.status = 'dead'
      throw new ApiError('视频不存在、已删除或不可见', 1, 422)
    })
    fireEvent.click(first.getByRole('button', { name: '重新拉取' }))

    expect(await first.findByText('失效')).toBeInTheDocument()
    expect(first.getByRole('alert')).toHaveTextContent('视频不存在、已删除或不可见')

    // 保留到手动关闭
    fireEvent.click(within(first.getByRole('alert')).getByRole('button', { name: '关闭' }))
    await waitFor(() => expect(first.queryByRole('alert')).not.toBeInTheDocument())
  })

  it('偏移：回车或失焦时保存，不合法时在前端拦下', async () => {
    vi.mocked(updateBinding).mockImplementation(async (id, patch) => {
      const b = bindingsOf110().find((x) => x.id === id)!
      if (patch.offset !== undefined) b.offset = patch.offset
      return b
    })
    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')
    const input = first.getByRole('textbox', { name: '偏移（秒）' })
    expect(input).toHaveValue('0')

    // 没改动：不保存
    fireEvent.blur(input)
    expect(updateBinding).not.toHaveBeenCalled()

    // 不合法：拦下，提示在卡片下方，输入保留
    fireEvent.change(input, { target: { value: '90000' } })
    fireEvent.blur(input)
    expect(first.getByRole('alert')).toHaveTextContent(
      '偏移必须是 -86400 到 86400 之间的秒数，小数最多三位',
    )
    expect(updateBinding).not.toHaveBeenCalled()
    expect(input).toHaveValue('90000')
    expect(input).toHaveAttribute('aria-invalid', 'true')

    // 回车保存，提示清除
    fireEvent.change(input, { target: { value: '-2.5' } })
    act(() => input.focus())
    fireEvent.keyDown(input, { key: 'Enter' })

    await waitFor(() => expect(updateBinding).toHaveBeenCalledWith(1, { offset: -2.5 }))
    expect(await screen.findByText('偏移已改为 -2.5 秒')).toBeInTheDocument()
    expect(first.queryByRole('alert')).not.toBeInTheDocument()
    await waitFor(() =>
      expect(first.getByRole('textbox', { name: '偏移（秒）' })).toHaveValue('-2.5'),
    )
  })

  it('偏移：保留 decimal 数字键盘、聚焦提示正负方向、支持 ± 切换与显式保存', async () => {
    vi.mocked(updateBinding).mockImplementation(async (id, patch) => {
      const b = bindingsOf110().find((x) => x.id === id)!
      if (patch.offset !== undefined) b.offset = patch.offset
      return b
    })
    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')
    const input = first.getByRole('textbox', { name: '偏移（秒）' })
    expect(input).toHaveAttribute('inputmode', 'decimal')
    expect(first.queryByText(/正数弹幕延后/)).not.toBeInTheDocument()

    fireEvent.focus(input)
    expect(first.getByText(/正数弹幕延后/)).toBeInTheDocument()

    // 值为 0 时点 ± 变为 "-" 而不是 "-0"
    fireEvent.click(first.getByRole('button', { name: '切换偏移正负号' }))
    expect(input).toHaveValue('-')
    expect(updateBinding).not.toHaveBeenCalled()

    fireEvent.change(input, { target: { value: '3.5' } })
    fireEvent.click(first.getByRole('button', { name: '切换偏移正负号' }))
    expect(input).toHaveValue('-3.5')

    fireEvent.click(first.getByRole('button', { name: '保存' }))
    await waitFor(() => expect(updateBinding).toHaveBeenCalledTimes(1))
    expect(updateBinding).toHaveBeenCalledWith(1, { offset: -3.5 })
  })

  it('删除绑定：确认框写明它的弹幕会一起删除，确认后才删除', async () => {
    vi.mocked(deleteBinding).mockImplementation(async (id) => {
      const episode = all[0]!.seasons[1]!.episodes[0]!
      episode.bindings = episode.bindings.filter((b) => b.id !== id)
      return null
    })
    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')

    // 取消：不删除
    fireEvent.click(first.getByRole('button', { name: '删除' }))
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: '取消' }),
    )
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(deleteBinding).not.toHaveBeenCalled()

    fireEvent.click(first.getByRole('button', { name: '删除' }))
    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(/弹幕会一起删除/)).toHaveTextContent(
      '「弹幕源 1」的 1,234 条弹幕会一起删除，无法恢复。',
    )
    fireEvent.click(dialog.getByRole('button', { name: '删除' }))

    await waitFor(() => expect(deleteBinding).toHaveBeenCalledWith(1))
    expect(await screen.findByText('已删除绑定')).toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: '绑定（1）' })).toBeInTheDocument()
    expect(screen.queryByRole('article', { name: '弹幕源 1' })).not.toBeInTheDocument()
  })
})

/** 一份选中的弹幕文件，内容由 mock 的接口忽略 */
const xml = (name: string) => new File(['<i></i>'], name, { type: 'text/xml' })

describe('弹幕文件', () => {
  it('上传：选好文件就上传，成功后收起，用 toast 提示并显示新的绑定', async () => {
    vi.mocked(createFileBinding).mockImplementation(async () => {
      const created = fileBinding(9, { danmakuCount: 4321 })
      all[0]!.seasons[1]!.episodes[1]!.bindings.push(created)
      return created
    })
    const files = [xml('20130709.xml'), xml('20130711.xml')]

    fireEvent.change(await openFileForm(), { target: { files } })

    await waitFor(() =>
      expect(createFileBinding).toHaveBeenCalledWith(111, files, expect.any(Function)),
    )
    expect(await screen.findByText('已绑定，解析出 4,321 条弹幕')).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: '上传弹幕文件' })).not.toBeInTheDocument()
    const created = await card('20130709')
    // 没有弹幕源的链接（只有导出）、时长和拉取时间；标签点开是文件列表
    expect(created.getAllByRole('link').map((l) => l.textContent)).toEqual(['导出 XML'])
    expect(created.queryByText(/^弹幕源 /)).not.toBeInTheDocument()
    expect(created.queryByText(/上次拉取/)).not.toBeInTheDocument()
    expect(created.getByRole('button', { name: '弹幕文件 · 2 份' })).toBeInTheDocument()
  })

  it('上传失败：提示显示在上传区下方，保留到手动关闭；换一集时不带过来', async () => {
    vi.mocked(createFileBinding).mockRejectedValue(
      new ApiError('无法识别「README.html」：目前只支持 B 站的 XML 弹幕文件，且文件要完整', 1, 422),
    )
    fireEvent.change(await openFileForm(), { target: { files: [xml('README.html')] } })

    expect(await screen.findByRole('alert')).toHaveTextContent('无法识别「README.html」')
    fireEvent.click(screen.getByRole('link', { name: /启程/ }))
    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('卡片：只有追加文件、重新解析，标签点开是文件列表', async () => {
    bindingsOf110().push(fileBinding(3))
    vi.mocked(listBindingFiles).mockResolvedValue([
      { id: 10, name: '20130709.xml', size: 12_600, uploadedAt: '2026-10-05T08:00:00Z' },
      { id: 11, name: '20130711.xml', size: 809_839, uploadedAt: '2026-10-05T08:00:00Z' },
    ])
    renderRoutes('/catalog/1/11/110')
    const file = await card('20130709')

    expect(file.queryByRole('button', { name: '重新拉取' })).not.toBeInTheDocument()
    expect(file.queryByRole('button', { name: '更多重新拉取操作' })).not.toBeInTheDocument()
    expect(file.getByRole('button', { name: '追加文件' })).toBeInTheDocument()
    expect(file.getByRole('button', { name: '重新解析' })).toBeInTheDocument()
    // 打开时才取
    expect(listBindingFiles).not.toHaveBeenCalled()

    fireEvent.click(file.getByRole('button', { name: '弹幕文件 · 2 份' }))

    const list = within(await screen.findByRole('list', { name: '弹幕文件' }))
    expect(listBindingFiles).toHaveBeenCalledWith(3)
    expect(list.getByText('20130709.xml')).toBeInTheDocument()
    expect(list.getByText('20130711.xml')).toBeInTheDocument()
    expect(list.getByText(/^12\.3 KB · 加入于/)).toBeInTheDocument()
  })

  it('追加文件：选好就上传，成功后提示新加入与跳过的份数', async () => {
    bindingsOf110().push(fileBinding(3))
    vi.mocked(appendBindingFiles).mockImplementation(async (id) => {
      const b = bindingsOf110().find((x) => x.id === id)!
      b.danmakuCount += 120
      b.sourceLabel = '弹幕文件 · 3 份'
      return { binding: b, files: 1, skipped: 1, added: 120 }
    })
    renderRoutes('/catalog/1/11/110')
    const file = await card('20130709')
    const files = [xml('20150111.xml'), xml('20130709.xml')]

    fireEvent.change(file.getByLabelText('追加文件'), { target: { files } })

    await waitFor(() =>
      expect(appendBindingFiles).toHaveBeenCalledWith(3, files, expect.any(Function)),
    )
    expect(
      await screen.findByText('已加入 1 份文件，新增 120 条弹幕；1 份已在绑定里，跳过'),
    ).toBeInTheDocument()
    expect(await file.findByRole('button', { name: '弹幕文件 · 3 份' })).toBeInTheDocument()
    expect(file.getByText('弹幕 3,120 条')).toBeInTheDocument()
  })

  it('文件上传与追加文件按 settings.danmakuFile.extensions 生成 accept 属性', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        danmakuFile: { ...settings().danmakuFile, extensions: ['.xml', '.ass'] },
      }),
    )
    bindingsOf110().push(fileBinding(3))
    renderRoutes('/catalog/1/11/110')

    const fileCard = await card('20130709')
    await waitFor(() =>
      expect(fileCard.getByLabelText('追加文件')).toHaveAttribute('accept', '.xml,.ass'),
    )

    fireEvent.click(screen.getByRole('button', { name: '上传弹幕文件' }))
    expect(await screen.findByLabelText('选择弹幕文件')).toHaveAttribute('accept', '.xml,.ass')
  })

  it('重新解析：不用确认，成功后提示前后的条数；失败的提示显示在卡片下方', async () => {
    bindingsOf110().push(fileBinding(3))
    vi.mocked(reparseBinding).mockImplementation(async (id) => {
      const b = bindingsOf110().find((x) => x.id === id)!
      b.danmakuCount = 2990
      return b
    })
    renderRoutes('/catalog/1/11/110')
    const file = await card('20130709')

    fireEvent.click(file.getByRole('button', { name: '重新解析' }))

    await waitFor(() => expect(reparseBinding).toHaveBeenCalledWith(3))
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(
      await screen.findByText('重新解析完成，共 2,990 条弹幕（之前 3,000 条）'),
    ).toBeInTheDocument()

    vi.mocked(reparseBinding).mockRejectedValue(
      new ApiError(
        '无法识别「20130709.xml」：目前只支持 B 站的 XML 弹幕文件，且文件要完整',
        1,
        422,
      ),
    )
    fireEvent.click(file.getByRole('button', { name: '重新解析' }))
    expect(await file.findByRole('alert')).toHaveTextContent('无法识别「20130709.xml」')
  })
})

describe('删除剧、季、集', () => {
  beforeEach(() => {
    // 改动服务端的目录，之后重新加载时就看不到删掉的部分了
    vi.mocked(deleteSeries).mockImplementation(async (id) => {
      all = all.filter((s) => s.id !== id)
      return null
    })
    vi.mocked(deleteSeason).mockImplementation(async (id) => {
      for (const s of all) s.seasons = s.seasons.filter((se) => se.id !== id)
      return null
    })
    vi.mocked(deleteEpisode).mockImplementation(async (id) => {
      for (const se of all.flatMap((s) => s.seasons)) {
        se.episodes = se.episodes.filter((e) => e.id !== id)
      }
      return null
    })
  })

  it.each([
    {
      what: '集',
      path: '/catalog/1/11/110',
      button: '删除这一集',
      title: '删除第 1 集？',
      impact: '将一起删除 2 个绑定（共 1,234 条弹幕），无法恢复。',
      remove: deleteEpisode,
      id: 110,
      done: '已删除第 1 集',
      backTo: '/catalog/1/11',
      gone: /启程/, // 集列表里的这一集
    },
    {
      what: '季',
      path: '/catalog/1/11',
      button: '删除这一季',
      title: '删除第 1 季？',
      impact: '将一起删除 2 集、2 个绑定（共 1,234 条弹幕），无法恢复。',
      remove: deleteSeason,
      id: 11,
      done: '已删除第 1 季',
      backTo: '/catalog/1',
      gone: 'S1', // 季切换上的这一季
    },
    {
      what: '剧',
      path: '/catalog/1/11/110',
      button: '删除这部剧',
      title: '删除「星海旅人」？',
      impact: '将一起删除 2 季、3 集、2 个绑定（共 1,234 条弹幕），无法恢复。',
      remove: deleteSeries,
      id: 1,
      done: '已删除「星海旅人」',
      backTo: '/catalog',
      gone: /星海旅人/, // 剧列表里的这部剧
    },
  ])(
    '$button：确认框写明一起删掉多少和重新同步的后果，删除后 URL 退回上一级并重新加载',
    async ({ path, button, title, impact, remove, id, done, backTo, gone }) => {
      const { router } = renderRoutes(path)

      fireEvent.click(await screen.findByRole('button', { name: button }))

      const dialog = within(await screen.findByRole('alertdialog'))
      expect(dialog.getByText(title)).toBeInTheDocument()
      expect(dialog.getByText(impact)).toBeInTheDocument()
      expect(
        dialog.getByText(
          '如果它在目录源里还在，之后的同步（包括正在进行的这次）会用新 ID 重新建出来，' +
            '插件、播放器里缓存的旧 ID 会失效，需要重新搜一次。',
        ),
      ).toBeInTheDocument()
      expect(remove).not.toHaveBeenCalled()

      fireEvent.click(dialog.getByRole('button', { name: '删除' }))

      await waitFor(() => expect(remove).toHaveBeenCalledWith(id))
      expect(await screen.findByText(done)).toBeInTheDocument()
      await waitFor(() => expect(router.state.location.pathname).toBe(backTo))
      // 剧列表和剧详情重新加载，删掉的部分不见了。路由的更新在 transition 里提交，可能晚于重新加载的结果：
      // router.state 已经退回上一级时，画面上可能还是原地址的"找不到"，所以等到最终的画面
      await waitFor(() => {
        expect(screen.queryByRole('link', { name: gone })).not.toBeInTheDocument()
        expect(screen.queryByText(/找不到/)).not.toBeInTheDocument()
      })
    },
  )

  it('删除失败：提示显示在按钮下方，留在原地', async () => {
    vi.mocked(deleteEpisode).mockRejectedValue(new ApiError('服务器内部错误', 1, 500))
    const { router } = renderRoutes('/catalog/1/11/110')

    await confirmDelete('删除这一集')

    const alert = await screen.findByRole('alert')
    const button = screen.getByRole('button', { name: '删除这一集' })
    expect(alert).toHaveTextContent('服务器内部错误')
    expect(button.compareDocumentPosition(alert) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(router.state.location.pathname).toBe('/catalog/1/11/110')

    // 保留到手动关闭
    fireEvent.click(within(alert).getByRole('button', { name: '关闭' }))
    await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument())
  })

  it('删除失败的提示不跟到别的集、季、剧上', async () => {
    for (const remove of [deleteEpisode, deleteSeason, deleteSeries]) {
      vi.mocked(remove).mockRejectedValue(new ApiError('服务器内部错误', 1, 500))
    }
    renderRoutes('/catalog/1/11/110')

    await confirmDelete('删除这一集')
    expect(await screen.findByRole('alert')).toHaveTextContent('服务器内部错误')
    fireEvent.click(screen.getByRole('link', { name: /^2/ }))
    expect(await screen.findByRole('heading', { name: '第 2 集' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('link', { name: /整季/ }))
    await confirmDelete('删除这一季')
    expect(await screen.findByRole('alert')).toHaveTextContent('服务器内部错误')
    fireEvent.click(seasonNav().getByRole('link', { name: '特别篇' }))
    expect(await screen.findByRole('heading', { name: '第 0 季（特别篇）' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    await confirmDelete('删除这部剧')
    expect(await screen.findByRole('alert')).toHaveTextContent('服务器内部错误')
    fireEvent.click(
      within(screen.getByRole('complementary')).getByRole('link', { name: /长夜灯塔/ }),
    )
    expect(await screen.findByRole('heading', { name: '正片' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('删除进行中切到了别的集：提示写删掉的那一集，留在新的这一集', async () => {
    const done = deferred<null>()
    vi.mocked(deleteEpisode).mockReturnValue(done.promise)
    const { router } = renderRoutes('/catalog/1/11/110')

    await confirmDelete('删除这一集')
    await waitFor(() => expect(deleteEpisode).toHaveBeenCalledWith(110))
    fireEvent.click(screen.getByRole('link', { name: /^2/ }))
    expect(await screen.findByRole('heading', { name: '第 2 集' })).toBeInTheDocument()

    act(() => {
      all[0]!.seasons[1]!.episodes.shift()
      done.resolve(null)
    })

    expect(await screen.findByText('已删除第 1 集')).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.queryByRole('link', { name: /启程/ })).not.toBeInTheDocument(),
    )
    expect(router.state.location.pathname).toBe('/catalog/1/11/111')
    expect(screen.getByRole('button', { name: '删除这一集' })).toBeEnabled()
  })

  it.each([
    ['/catalog/1/11/110', '删除这一集', deleteEpisode, '集不存在', '找不到这一集', '返回第 1 季'],
    ['/catalog/1/11', '删除这一季', deleteSeason, '季不存在', '找不到这一季', '返回星海旅人'],
    ['/catalog/1', '删除这部剧', deleteSeries, '剧不存在', '找不到这部剧', '返回目录'],
  ])(
    '%s 已经在别处删掉了：返回 404 时重新加载，显示找不到和返回上一级的链接',
    async (path, button, remove, message, notFound, back) => {
      // 删除请求到达之前，服务端的目录里已经没有它了
      const deleteElsewhere = vi.mocked(remove).getMockImplementation()!
      vi.mocked(remove).mockImplementation(async (id) => {
        await deleteElsewhere(id)
        throw new ApiError(message, 1, 404)
      })
      const { router } = renderRoutes(path)

      await confirmDelete(button)

      expect(await screen.findByText(new RegExp(notFound))).toBeInTheDocument()
      expect(screen.getByRole('link', { name: back })).toBeInTheDocument()
      expect(router.state.location.pathname).toBe(path)
    },
  )
})

/** 一页弹幕：按顺序每隔 61.5 秒一条，白色滚动 */
function danmakuPage(texts: string[], next: string | null) {
  return {
    items: texts.map((text, i) => ({
      timeMs: i * 61_500,
      mode: 1 as const,
      color: 0xffffff,
      text,
    })),
    next,
  }
}

/** 表格一行的各个单元格的文本 */
function cells(row: HTMLElement) {
  return within(row)
    .getAllByRole('cell')
    .map((c) => c.textContent)
}

describe('查看弹幕', () => {
  it('点弹幕条数打开对话框：按弹幕源时间列出，非默认的颜色和类型才标出，可以加载下一页', async () => {
    vi.mocked(listBindingDanmaku).mockImplementation(async (_id, _from, after) =>
      after === undefined
        ? {
            items: [
              { timeMs: 1500, mode: 1, color: 0xffffff, text: '前排' },
              { timeMs: 61_250, mode: 5, color: 0xff0000, text: '顶部红字' },
            ],
            next: 'c1',
          }
        : danmakuPage(['最后一条'], null),
    )
    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')
    // 打开时才取
    expect(listBindingDanmaku).not.toHaveBeenCalled()

    fireEvent.click(first.getByRole('button', { name: '弹幕 1,234 条' }))

    const dialog = within(await screen.findByRole('dialog'))
    const table = within(await dialog.findByRole('table', { name: '弹幕' }))
    expect(listBindingDanmaku).toHaveBeenCalledWith(1, null, undefined)
    const [header, plain, styled] = table.getAllByRole('row')
    expect(header).toHaveTextContent('弹幕源时间本地时间类型颜色内容操作')
    expect(cells(plain!).slice(0, 5)).toEqual(['0:01', '0:01', '', '', '前排'])
    expect(cells(styled!).slice(0, 5)).toEqual(['1:01', '1:01', '顶部', '', '顶部红字'])
    expect(within(styled!).getByLabelText('颜色 #ff0000')).toBeInTheDocument()

    fireEvent.click(dialog.getByRole('button', { name: '加载更多' }))

    expect(await table.findByText('最后一条')).toBeInTheDocument()
    expect(listBindingDanmaku).toHaveBeenLastCalledWith(1, null, 'c1')
    expect(dialog.queryByRole('button', { name: '加载更多' })).not.toBeInTheDocument()
  })

  it('跳转：回车跳到输入的弹幕源时间，不合法时标红不跳，清空后回车回到开头', async () => {
    vi.mocked(listBindingDanmaku).mockImplementation(async (_id, fromMs) =>
      fromMs === null
        ? danmakuPage(['开头'], null)
        : fromMs === 90_000
          ? danmakuPage(['一分半'], null)
          : danmakuPage([], null),
    )
    renderRoutes('/catalog/1/11/110')
    fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(await dialog.findByText('开头')).toBeInTheDocument()
    const input = dialog.getByLabelText('跳到弹幕源时间')
    const jump = (text: string) => {
      fireEvent.change(input, { target: { value: text } })
      fireEvent.keyDown(input, { key: 'Enter' })
    }

    jump('1:30')
    expect(await dialog.findByText('一分半')).toBeInTheDocument()
    expect(listBindingDanmaku).toHaveBeenLastCalledWith(1, 90_000, undefined)

    jump('1:99')
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(dialog.getByText('一分半')).toBeInTheDocument()

    jump('9:00')
    expect(await dialog.findByText('这个时间之后没有弹幕')).toBeInTheDocument()

    jump('')
    expect(await dialog.findByText('开头')).toBeInTheDocument()

    // 移动端显式点击"跳转"按钮同样生效
    fireEvent.change(input, { target: { value: '1:30' } })
    fireEvent.click(dialog.getByRole('button', { name: '跳转' }))
    expect(await dialog.findByText('一分半')).toBeInTheDocument()
  })

  it('拖动条：长度到最晚一条弹幕，松手时跳转，输入框跟着显示时间', async () => {
    vi.mocked(listBindingDanmaku).mockImplementation(async (_id, fromMs) =>
      danmakuPage([fromMs === null ? '开头' : `从 ${fromMs}`], null),
    )
    renderRoutes('/catalog/1/11/110')
    fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))
    const dialog = within(await screen.findByRole('dialog'))
    // 滑块要等量出尺寸才显示，jsdom 里一直是 visibility: hidden，按名称查不到
    const slider = await dialog.findByRole('slider', { hidden: true })
    expect(slider).toHaveAttribute('aria-label', '弹幕源时间轴')
    // 最晚一条在 23:40.5，拖动条到 23:41
    expect(slider).toHaveAttribute('max', '1421000')

    fireEvent.keyDown(slider, { key: 'End' })

    expect(await dialog.findByText('从 1421000')).toBeInTheDocument()
    expect(dialog.getByLabelText('跳到弹幕源时间')).toHaveValue('23:41')
    expect(slider).toHaveAttribute('aria-valuetext', '23:41')

    fireEvent.keyDown(slider, { key: 'Home' })

    expect(await dialog.findByText('开头')).toBeInTheDocument()
    expect(dialog.getByLabelText('跳到弹幕源时间')).toHaveValue('')
  })

  it('拖动条：鼠标悬停时显示那个位置的时间，移开后消失；触屏指针不残留悬停气泡', async () => {
    vi.mocked(listBindingDanmaku).mockResolvedValue(danmakuPage(['开头'], null))
    renderRoutes('/catalog/1/11/110')
    fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))
    const dialog = within(await screen.findByRole('dialog'))
    const slider = await dialog.findByRole('slider', { hidden: true })
    const bar = slider.closest('[role=group]')!.parentElement!
    // 宽 1012 像素、滑块宽 12 像素：去掉两端各半个滑块后每像素 1421 毫秒
    Object.defineProperty(slider.parentElement!, 'offsetWidth', { value: 12 })
    vi.spyOn(bar, 'getBoundingClientRect').mockReturnValue(
      DOMRect.fromRect({ x: 100, width: 1012 }),
    )

    fireEvent.pointerMove(bar, { clientX: 100 + 6 + 400, pointerType: 'touch' })
    expect(dialog.queryByRole('tooltip')).not.toBeInTheDocument()

    fireEvent.pointerMove(bar, { clientX: 100 + 6 + 400, pointerType: 'mouse' })
    expect(dialog.getByRole('tooltip')).toHaveTextContent('9:28')

    fireEvent.pointerLeave(bar)
    expect(dialog.queryByRole('tooltip')).not.toBeInTheDocument()
  })

  it('跳转时新的一页到达之前保留原来的表格，不显示加载中', async () => {
    const done = deferred<DanmakuPage>()
    vi.mocked(listBindingDanmaku).mockImplementation((_id, fromMs) =>
      fromMs === null ? Promise.resolve(danmakuPage(['开头'], null)) : done.promise,
    )
    renderRoutes('/catalog/1/11/110')
    fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(await dialog.findByText('开头')).toBeInTheDocument()
    const input = dialog.getByLabelText('跳到弹幕源时间')

    fireEvent.change(input, { target: { value: '1:30' } })
    fireEvent.keyDown(input, { key: 'Enter' })

    await waitFor(() => expect(listBindingDanmaku).toHaveBeenLastCalledWith(1, 90_000, undefined))
    expect(dialog.getByText('开头')).toBeInTheDocument()
    expect(dialog.queryByText('加载中…')).not.toBeInTheDocument()

    act(() => done.resolve(danmakuPage(['一分半'], null)))

    expect(await dialog.findByText('一分半')).toBeInTheDocument()
    expect(dialog.queryByText('开头')).not.toBeInTheDocument()
  })

  it('没有弹幕时条数不可点', async () => {
    renderRoutes('/catalog/1/11/110')
    const second = await card('弹幕源 2')

    expect(second.getByText('弹幕 0 条')).toBeInTheDocument()
    expect(second.queryByRole('button', { name: '弹幕 0 条' })).not.toBeInTheDocument()
  })

  it('弹幕内容变了（剧详情重新加载后内容版本变了）就从头重新加载，对话框开着时也一样', async () => {
    let round = 1
    vi.mocked(listBindingDanmaku).mockImplementation(async () =>
      danmakuPage([`第 ${round} 次`], null),
    )
    vi.mocked(refetchBinding).mockImplementation(async () => {
      round = 2
      const first = bindingsOf110()[0]!
      first.contentVersion += 1
      return { binding: first, added: 1 }
    })
    const { queryClient } = renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')
    fireEvent.click(first.getByRole('button', { name: '弹幕 1,234 条' }))
    expect(await screen.findByText('第 1 次')).toBeInTheDocument()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    // 界面上的重新拉取：再打开时是新的
    fireEvent.click(first.getByRole('button', { name: '重新拉取' }))
    expect(await screen.findByText('新增 1 条弹幕')).toBeInTheDocument()
    fireEvent.click(first.getByRole('button', { name: '弹幕 1,234 条' }))
    expect(await screen.findByText('第 2 次')).toBeInTheDocument()

    // 后台的定时拉取：对话框开着，剧详情重新加载后就换成新的
    round = 3
    bindingsOf110()[0]!.contentVersion += 1
    await act(() => queryClient.invalidateQueries({ queryKey: seriesKeys.list }))

    expect(await screen.findByText('第 3 次')).toBeInTheDocument()
  })
})

describe('目录页响应式三栏、抽屉与电影合并栏', () => {
  it('宽屏桌面（>= xl）：默认三栏并排，顶栏按钮可折叠/展开左栏并持久化偏好', async () => {
    mockViewport('desktop')
    renderRoutes('/catalog/1')

    // 默认三栏并排：左栏剧列表 + 中栏季切换 + 右栏季面板
    expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()
    expect(screen.getByRole('complementary')).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: '季' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()

    // 左栏自身顶部按钮折叠左栏（不放在全局顶栏，避免切页跳动）
    const banner = screen.getByRole('banner')
    expect(within(banner).queryByRole('button', { name: /剧列表/ })).not.toBeInTheDocument()
    const collapseBtn = within(screen.getByRole('complementary')).getByRole('button', {
      name: '收起剧列表',
    })
    expect(collapseBtn).toHaveAttribute('aria-expanded', 'true')
    fireEvent.click(collapseBtn)

    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
    expect(within(banner).queryByRole('button', { name: /剧列表/ })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '展开剧列表' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
    expect(JSON.parse(localStorage.getItem('catalog-sidebar-open')!)).toMatchObject({
      state: { desktopSidebarOpen: false },
    })

    // 模拟刷新后偏好生效：左栏仍为折叠态
    cleanup()
    initLayout()
    renderRoutes('/catalog/1')
    expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()

    // 点击目录区左侧收起边条按钮重新展开左栏并持久化
    const expandBtn = screen.getByRole('button', { name: '展开剧列表' })
    fireEvent.click(expandBtn)
    expect(screen.getByRole('complementary')).toBeInTheDocument()
    expect(JSON.parse(localStorage.getItem('catalog-sidebar-open')!)).toMatchObject({
      state: { desktopSidebarOpen: true },
    })
  })

  it.each(['tablet', 'laptop'] as const)(
    '小桌面与平板（%s）：未选剧时主区直接展示剧列表，选剧后中右常驻双栏且左栏通过顶栏抽屉切换并自动关闭',
    async (tier) => {
      mockViewport(tier)
      const { router } = renderRoutes('/catalog')

      // 根路径直接展示剧列表，不渲染空白"选择一部剧"占位
      const rootList = within(await screen.findByRole('complementary'))
      expect(await rootList.findByRole('link', { name: /星海旅人/ })).toBeInTheDocument()
      expect(screen.queryByText('选择一部剧')).not.toBeInTheDocument()
      const banner = screen.getByRole('banner')
      expect(within(banner).queryByRole('button', { name: /剧列表/ })).not.toBeInTheDocument()

      // 选剧后：中栏与右栏常驻双栏，左侧不再占固定列
      fireEvent.click(rootList.getByRole('link', { name: /星海旅人/ }))
      await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1'))
      expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()
      expect(screen.getByRole('navigation', { name: '季' })).toBeInTheDocument()
      expect(screen.getByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()
      expect(screen.queryByRole('complementary')).not.toBeInTheDocument()

      // 点击目录区左侧边条按钮打开左侧剧列表抽屉（按钮不在全局顶栏中）
      expect(within(banner).queryByRole('button', { name: /剧列表/ })).not.toBeInTheDocument()
      const drawerTrigger = screen.getByRole('button', { name: '打开剧列表' })
      expect(drawerTrigger).toHaveAttribute('aria-expanded', 'false')
      fireEvent.click(drawerTrigger)

      const drawer = await screen.findByRole('dialog', { name: '剧列表' })
      expect(within(drawer).getByRole('button', { name: '关闭剧列表' })).toBeInTheDocument()

      // 在抽屉里切到另一部剧后抽屉自动关闭
      fireEvent.click(within(drawer).getByRole('link', { name: /长夜灯塔/ }))
      await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/2'))
      await waitFor(() =>
        expect(screen.queryByRole('dialog', { name: '剧列表' })).not.toBeInTheDocument(),
      )
      expect(screen.getByRole('button', { name: '打开剧列表' })).toHaveAttribute(
        'aria-expanded',
        'false',
      )
      expect(await screen.findByRole('heading', { name: '正片' })).toBeInTheDocument()
    },
  )

  it('手机端（< md）：根路径全屏展示剧列表，选剧与单集页均可通过页头按钮拉出左抽屉切换剧并自动关闭', async () => {
    mockViewport('mobile')
    const { router } = renderRoutes('/catalog')

    // 根路径全屏展示剧列表
    expect(screen.queryByRole('banner')).not.toBeInTheDocument()
    const rootList = within(await screen.findByRole('complementary'))
    expect(await rootList.findByRole('link', { name: /星海旅人/ })).toBeInTheDocument()
    expect(screen.queryByText('选择一部剧')).not.toBeInTheDocument()

    // 选剧后：进入剧视图，左列表收进抽屉，页头提供打开剧列表按钮
    fireEvent.click(rootList.getByRole('link', { name: /星海旅人/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1'))
    expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()

    // 进入单集页同样可拉出左抽屉切剧
    fireEvent.click(screen.getByRole('link', { name: /启程/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/110'))
    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()

    const openDrawerBtn = screen.getByRole('button', { name: '打开剧列表' })
    expect(openDrawerBtn).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(openDrawerBtn)

    const drawer = await screen.findByRole('dialog', { name: '剧列表' })
    fireEvent.click(within(drawer).getByRole('link', { name: /长夜灯塔/ }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/2'))
    await waitFor(() =>
      expect(screen.queryByRole('dialog', { name: '剧列表' })).not.toBeInTheDocument(),
    )
    expect(await screen.findByRole('heading', { name: '正片' })).toBeInTheDocument()
    // 电影页头同样支持再次唤出剧列表抽屉
    expect(screen.getByRole('button', { name: '打开剧列表' })).toBeInTheDocument()
  })

  it('/ 快捷键：左栏展开时直接聚焦，折叠或抽屉模式自动唤出抽屉并聚焦，输入框内按下不拦截', async () => {
    const viewport = mockViewport('desktop')
    renderRoutes('/catalog/1/11/110')
    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()

    // 1. 宽屏固定展开：按 / 直接聚焦左栏搜索框，不弹抽屉
    const inlineSearch = within(screen.getByRole('complementary')).getByRole('textbox', {
      name: '筛选剧名或原名',
    })
    fireEvent.keyDown(window, { key: '/' })
    expect(inlineSearch).toHaveFocus()
    expect(screen.queryByRole('dialog', { name: '剧列表' })).not.toBeInTheDocument()

    // 2. 宽屏折叠左栏：按 / 自动打开左抽屉并聚焦搜索框（不改变固定折叠偏好）
    fireEvent.click(screen.getByRole('button', { name: '收起剧列表' }))
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()

    fireEvent.keyDown(window, { key: '/' })
    const collapsedDrawer = await screen.findByRole('dialog', { name: '剧列表' })
    const collapsedSearch = within(collapsedDrawer).getByRole('textbox', {
      name: '筛选剧名或原名',
    })
    await waitFor(() => expect(collapsedSearch).toHaveFocus())

    // 关闭抽屉后左栏仍保持折叠态
    fireEvent.click(within(collapsedDrawer).getByRole('button', { name: '关闭剧列表' }))
    await waitFor(() =>
      expect(screen.queryByRole('dialog', { name: '剧列表' })).not.toBeInTheDocument(),
    )
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()

    // 3. 中窄屏抽屉模式：在输入元素内按 / 不拦截，在外部按 / 自动打开抽屉并聚焦
    viewport.set('laptop')
    const remoteCard = await card('弹幕源 1')
    const offsetInput = remoteCard.getByRole('textbox', { name: '偏移（秒）' })
    offsetInput.focus()
    fireEvent.keyDown(offsetInput, { key: '/' })
    expect(screen.queryByRole('dialog', { name: '剧列表' })).not.toBeInTheDocument()
    expect(offsetInput).toHaveFocus()

    offsetInput.blur()
    fireEvent.keyDown(window, { key: '/' })
    const laptopDrawer = await screen.findByRole('dialog', { name: '剧列表' })
    const laptopSearch = within(laptopDrawer).getByRole('textbox', {
      name: '筛选剧名或原名',
    })
    await waitFor(() => expect(laptopSearch).toHaveFocus())
  })

  it('固定列与抽屉间切换或跨断点缩放时，地址栏筛选状态与列表滚动位置不丢失', async () => {
    const viewport = mockViewport('desktop')
    const { router } = renderRoutes('/catalog/1?type=tv&filter=dead&sort=unbound&q=%E6%98%9F')

    const desktopSidebar = within(await screen.findByRole('complementary'))
    expect(await desktopSidebar.findByRole('link', { name: /星海旅人/ })).toBeInTheDocument()
    expect(desktopSidebar.getByRole('textbox', { name: '筛选剧名或原名' })).toHaveValue('星')
    expect(desktopSidebar.getByText('有失效源')).toBeInTheDocument()

    // 在固定左栏滚动列表
    const desktopList = desktopSidebar.getByRole('list')
    desktopList.scrollTop = 240
    fireEvent.scroll(desktopList)

    // 跨断点缩放到小桌面（md ~ xl）：地址栏查询参数保留，打开抽屉后筛选与滚动位置完整恢复
    viewport.set('laptop')
    expect(router.state.location.search).toBe('?type=tv&filter=dead&sort=unbound&q=%E6%98%9F')
    fireEvent.click(screen.getByRole('button', { name: '打开剧列表' }))
    const laptopDrawer = within(await screen.findByRole('dialog', { name: '剧列表' }))
    expect(laptopDrawer.getByRole('textbox', { name: '筛选剧名或原名' })).toHaveValue('星')
    expect(laptopDrawer.getByText('有失效源')).toBeInTheDocument()
    const drawerList = laptopDrawer.getByRole('list')
    expect(drawerList.scrollTop).toBe(240)

    // 在抽屉里继续滚动后放大回宽屏桌面（>= xl）：抽屉自动关闭，固定左栏恢复最新滚动位置
    drawerList.scrollTop = 410
    fireEvent.scroll(drawerList)
    viewport.set('desktop')

    await waitFor(() =>
      expect(screen.queryByRole('dialog', { name: '剧列表' })).not.toBeInTheDocument(),
    )
    const restoredSidebar = within(screen.getByRole('complementary'))
    expect(restoredSidebar.getByRole('textbox', { name: '筛选剧名或原名' })).toHaveValue('星')
    expect(restoredSidebar.getByRole('list').scrollTop).toBe(410)

    // 缩放到手机端（< md）打开抽屉同样保留筛选与滚动位置
    viewport.set('mobile')
    expect(router.state.location.search).toBe('?type=tv&filter=dead&sort=unbound&q=%E6%98%9F')
    fireEvent.click(screen.getByRole('button', { name: '打开剧列表' }))
    const mobileDrawer = within(await screen.findByRole('dialog', { name: '剧列表' }))
    expect(mobileDrawer.getByRole('textbox', { name: '筛选剧名或原名' })).toHaveValue('星')
    expect(mobileDrawer.getByRole('list').scrollTop).toBe(410)
  })

  it('电影合并栏：不再渲染中栏占位提示，宽屏展开左栏呈两栏、其余情况单栏直接呈现剧头与正片绑定', async () => {
    const viewport = mockViewport('desktop')
    all[1]!.originalTitle = 'Long Night Lighthouse'
    all[1]!.premiereDate = '2020-07-01'
    renderRoutes('/catalog/2')

    // 宽屏展开左栏：左侧剧列表 + 右侧电影合并区，无中栏占位提示
    expect(await screen.findByRole('heading', { name: '正片' })).toBeInTheDocument()
    expect(screen.getByRole('complementary')).toBeInTheDocument()
    expect(screen.queryByText(/电影只有正片一集/)).not.toBeInTheDocument()
    expect(screen.getByText('Long Night Lighthouse')).toBeInTheDocument()
    expect(screen.getByText('2020 · 电影 · 首播 2020-07-01')).toBeInTheDocument()
    expect(screen.getByText(/无 TMDB ID/)).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: '删除这部剧' })).toHaveLength(1)
    expect(screen.getByRole('region', { name: '绑定' })).toBeInTheDocument()

    // 宽屏折叠左栏、小桌面、平板、手机：均为单栏直接呈现剧头与正片绑定
    fireEvent.click(screen.getByRole('button', { name: '收起剧列表' }))
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
    expect(screen.queryByText(/电影只有正片一集/)).not.toBeInTheDocument()
    expect(screen.getByText('Long Night Lighthouse')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '正片' })).toBeInTheDocument()

    for (const tier of ['laptop', 'tablet', 'mobile'] as const) {
      viewport.set(tier)
      expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
      expect(screen.queryByText(/电影只有正片一集/)).not.toBeInTheDocument()
      expect(screen.getByText('Long Night Lighthouse')).toBeInTheDocument()
      expect(screen.getByRole('heading', { name: '正片' })).toBeInTheDocument()
      expect(screen.getAllByRole('button', { name: '删除这部剧' })).toHaveLength(1)
    }
  })
})

describe('手机端季页分段 Tab、多季滚动与路由语义统一', () => {
  it('手机端切换到「整季绑定」Tab 后可直接操作完整季绑定功能，无需跳转额外路径段', async () => {
    mockViewport('mobile')
    const season = all[0]!.seasons[1]!
    season.seasonBindings = [seasonBinding(1), folderSeasonBinding(2)]
    season.episodes[0]!.bindings.push(binding(3, { seasonBindingId: 1 }))
    vi.mocked(refetchSeasonBinding).mockResolvedValue({ queued: 1, running: true })
    vi.mocked(getSeasonBinding).mockResolvedValue({
      ...seasonBinding(1, { refetching: true }),
      items: [],
      emptySlots: [],
    })
    vi.mocked(deleteSeason).mockImplementation(async (id) => {
      all[0]!.seasons = all[0]!.seasons.filter((s) => s.id !== id)
      return null
    })

    const { router } = renderRoutes('/catalog/1/11')

    // 单层粘性页头 + 剧头 + 季选择器 + 分段 Tab
    expect(await screen.findByRole('heading', { name: '星海旅人' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '打开剧列表' })).toBeInTheDocument()
    expect(seasonNav().getByRole('link', { name: 'S1' })).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('tab', { name: '集列表' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('link', { name: /启程/ })).toBeInTheDocument()

    // 切换到「整季绑定」Tab：URL 不增加 /season 段，同页直接展示完整季绑定能力
    fireEvent.click(screen.getByRole('tab', { name: '整季绑定' }))
    expect(router.state.location.pathname).toBe('/catalog/1/11')
    expect(screen.getByRole('tab', { name: '整季绑定' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getAllByRole('button', { name: '打开剧列表' })).toHaveLength(1)
    expect(screen.getByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()
    expect(screen.getByRole('article', { name: '星海旅人 第一季' })).toBeInTheDocument()
    expect(screen.getByRole('article', { name: '来自新世界' })).toBeInTheDocument()

    // 合集与文件夹季绑定表单均可展开
    fireEvent.click(screen.getByRole('button', { name: '绑定合集' }))
    expect(await screen.findByRole('region', { name: '绑定合集' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '上传弹幕文件夹' }))
    expect(await screen.findByRole('region', { name: '上传弹幕文件夹' })).toBeInTheDocument()

    // 季面板不再有旧的整季批量重新拉取按钮；改为在合集季绑定卡片上直接触发重新拉取
    expect(screen.queryByRole('button', { name: '批量重新拉取' })).not.toBeInTheDocument()
    const sbCard = await card('星海旅人 第一季')
    fireEvent.click(sbCard.getByRole('button', { name: '重新拉取' }))
    await waitFor(() =>
      expect(refetchSeasonBinding).toHaveBeenCalledWith(1, { scope: 'all', clear: false }),
    )

    // 导出 ZIP
    fireEvent.click(screen.getByRole('button', { name: '导出 ZIP' }))
    expect(await screen.findByRole('link', { name: /原始导出（ZIP）/ })).toHaveAttribute(
      'href',
      '/api/seasons/11/export',
    )

    // 从单集页点击季绑定锁形标签回到该季时自动激活「整季绑定」Tab
    fireEvent.click(screen.getByRole('tab', { name: '集列表' }))
    fireEvent.click(await screen.findByRole('link', { name: /启程/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/110'))
    fireEvent.click((await card('弹幕源 3')).getByRole('link', { name: '星海旅人 第一季' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11'))
    expect(await screen.findByRole('tab', { name: '整季绑定' })).toHaveAttribute(
      'aria-selected',
      'true',
    )

    // 删除这一季
    await confirmDelete('删除这一季')
    await waitFor(() => expect(deleteSeason).toHaveBeenCalledWith(11))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1'))
  })

  it('手机端单集全屏页头提供返回该季、集号、上一集/下一集切换及剧列表抽屉，桌面端保留 Alt+↑/↓ 快捷键', async () => {
    mockViewport('mobile')
    const { router } = renderRoutes('/catalog/1/11')

    expect(await screen.findByRole('tab', { name: '集列表' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('link', { name: /启程/ }))

    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/110'))
    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()
    expect(screen.queryByRole('tablist')).not.toBeInTheDocument()

    // 单层粘性页头：返回该季链接、集号标题、上一集/下一集与打开剧列表入口
    const backLink = screen.getByRole('link', { name: '星海旅人 · S1' })
    expect(backLink).toHaveAttribute('href', '/catalog/1/11')
    expect(screen.getByText('第 1 集', { selector: 'span' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '上一集' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '打开剧列表' })).toBeInTheDocument()

    // 点下一集切到第 2 集
    fireEvent.click(screen.getByRole('link', { name: '下一集' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/111'))
    expect(await screen.findByRole('heading', { name: '第 2 集' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '上一集' })).toHaveAttribute(
      'href',
      '/catalog/1/11/110',
    )
    expect(screen.getByRole('button', { name: '下一集' })).toBeDisabled()

    // 点返回该季回到季页且默认显示「集列表」Tab
    fireEvent.click(screen.getByRole('link', { name: '星海旅人 · S1' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11'))
    expect(await screen.findByRole('tab', { name: '集列表' })).toHaveAttribute(
      'aria-selected',
      'true',
    )

    // 桌面端保留 Alt+↑ / Alt+↓ 切集快捷键
    cleanup()
    mockViewport('desktop')
    const { router: desktopRouter } = renderRoutes('/catalog/1/11/110')
    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()
    fireEvent.keyDown(window, { key: 'ArrowDown', altKey: true })
    await waitFor(() => expect(desktopRouter.state.location.pathname).toBe('/catalog/1/11/111'))
    fireEvent.keyDown(window, { key: 'ArrowUp', altKey: true })
    await waitFor(() => expect(desktopRouter.state.location.pathname).toBe('/catalog/1/11/110'))
  })

  it('多季选择器：选中季首次进入与切季时自动横向滚入可见区域', async () => {
    for (let n = 2; n <= 8; n++) {
      all[0]!.seasons.push({
        id: 10 + n,
        number: n,
        title: null,
        bangumiSubjectId: null,
        seasonBindings: [],
        episodes: [
          {
            id: 100 + n * 10,
            number: 1,
            title: `第${n}季首集`,
            duration: 1400,
            bangumiEpisodeId: null,
            bindings: [],
          },
        ],
      })
    }
    const scrolled: { el: Element; arg: unknown }[] = []
    const spy = vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (
      this: Element,
      arg,
    ) {
      scrolled.push({ el: this, arg })
    })

    try {
      // 手机端进入第 6 季
      mockViewport('mobile')
      renderRoutes('/catalog/1/16')
      const s6 = await within(await screen.findByRole('navigation', { name: '季' })).findByRole(
        'link',
        { name: 'S6' },
      )
      expect(s6).toHaveAttribute('aria-current', 'true')
      expect(
        scrolled.some(
          ({ el, arg }) =>
            el === s6 &&
            typeof arg === 'object' &&
            arg !== null &&
            (arg as ScrollIntoViewOptions).inline === 'nearest' &&
            (arg as ScrollIntoViewOptions).block === 'nearest',
        ),
      ).toBe(true)

      // 切换到第 8 季：新选中季自动滚入可见区
      scrolled.length = 0
      const s8 = seasonNav().getByRole('link', { name: 'S8' })
      fireEvent.click(s8)
      await waitFor(() => expect(s8).toHaveAttribute('aria-current', 'true'))
      expect(
        scrolled.some(
          ({ el, arg }) =>
            el === s8 &&
            typeof arg === 'object' &&
            arg !== null &&
            (arg as ScrollIntoViewOptions).inline === 'nearest' &&
            (arg as ScrollIntoViewOptions).block === 'nearest',
        ),
      ).toBe(true)

      // 桌面端中栏同样将选中季滚入可见区
      scrolled.length = 0
      cleanup()
      mockViewport('tablet')
      renderRoutes('/catalog/1/18')
      const tabletS8 = await within(
        await screen.findByRole('navigation', { name: '季' }),
      ).findByRole('link', { name: 'S8' })
      expect(tabletS8).toHaveAttribute('aria-current', 'true')
      expect(
        scrolled.some(
          ({ el, arg }) =>
            el === tabletS8 &&
            typeof arg === 'object' &&
            arg !== null &&
            (arg as ScrollIntoViewOptions).inline === 'nearest' &&
            (arg as ScrollIntoViewOptions).block === 'nearest',
        ),
      ).toBe(true)
    } finally {
      spy.mockRestore()
    }
  })

  it('跨断点旋转或缩放（< md ↔ >= md）：剧、季、集语义与地址保持一致不发生跳变', async () => {
    // 1. 剧/季地址跨断点缩放
    const viewport = mockViewport('desktop')
    const { router } = renderRoutes('/catalog/1/11')

    expect(await screen.findByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /启程/ })).toBeInTheDocument()

    // 桌面 -> 平板：依然中右并排展示集列表与第 1 季季面板
    viewport.set('tablet')
    expect(router.state.location.pathname).toBe('/catalog/1/11')
    expect(screen.getByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /启程/ })).toBeInTheDocument()
    expect(screen.queryByRole('tablist')).not.toBeInTheDocument()

    // 平板 -> 手机：同页季视图，显示分段 Tab，地址与选中季不变
    viewport.set('mobile')
    expect(router.state.location.pathname).toBe('/catalog/1/11')
    expect(seasonNav().getByRole('link', { name: 'S1' })).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('tab', { name: '集列表' })).toHaveAttribute('aria-selected', 'true')

    // 手机切到「整季绑定」Tab 后放大回平板再缩回手机：地址不变，语义与 Tab 状态保持一致
    fireEvent.click(screen.getByRole('tab', { name: '整季绑定' }))
    expect(screen.getByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()

    viewport.set('tablet')
    expect(router.state.location.pathname).toBe('/catalog/1/11')
    expect(screen.getByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /启程/ })).toBeInTheDocument()

    viewport.set('mobile')
    expect(router.state.location.pathname).toBe('/catalog/1/11')
    expect(screen.getByRole('tab', { name: '整季绑定' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('heading', { name: /^第 1 季/ })).toBeInTheDocument()

    // 2. 单集地址跨断点缩放
    fireEvent.click(screen.getByRole('tab', { name: '集列表' }))
    fireEvent.click(screen.getByRole('link', { name: /启程/ }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/110'))
    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()

    viewport.set('desktop')
    expect(router.state.location.pathname).toBe('/catalog/1/11/110')
    expect(screen.getByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /启程/ })).toHaveAttribute('aria-current', 'true')

    viewport.set('mobile')
    expect(router.state.location.pathname).toBe('/catalog/1/11/110')
    expect(screen.getByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '星海旅人 · S1' })).toHaveAttribute(
      'href',
      '/catalog/1/11',
    )
  })
})
