import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  binding,
  card,
  mockCatalog,
  mockClipboard,
  mockRootLayout,
  mockViewport,
  renderRoutes,
} from '@/__tests__/utils'
import { listBindingDanmaku, updateBinding } from '@/api/bindings'
import { createBlockedWord, listBlockedWords } from '@/api/blocked-words'
import { getChConvert } from '@/api/ch-convert'
import type { SeriesDetail } from '@/api/series'

vi.mock('@/api/bindings')
vi.mock('@/api/blocked-words')
vi.mock('@/api/ch-convert')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

function makeSeries(): SeriesDetail {
  return {
    id: 1,
    type: 'tv',
    title: '星海旅人',
    originalTitle: 'Star Voyager',
    year: 2019,
    premiereDate: '2019-04-06',
    tmdbId: 60735,
    posterHash: null,
    sourceLink: null,
    seasons: [
      {
        id: 11,
        number: 1,
        title: '第一季',
        bangumiSubjectId: null,
        seasonBindings: [],
        episodes: [
          {
            id: 110,
            number: 1,
            title: '启程',
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [binding(1, { offset: -5 })],
          },
        ],
      },
    ],
  }
}

let all: SeriesDetail[]

beforeEach(() => {
  all = [makeSeries()]
  mockRootLayout()
  mockCatalog(() => all)
  vi.mocked(listBlockedWords).mockResolvedValue([])
  vi.mocked(getChConvert).mockResolvedValue({ mode: 'follow' })
  vi.mocked(createBlockedWord).mockResolvedValue({
    id: 99,
    kind: 'keyword',
    pattern: '前排',
    createdAt: '2026-10-05T08:00:00Z',
  })
  vi.mocked(updateBinding).mockImplementation(async (id, patch) => {
    const b = all[0]!.seasons[0]!.episodes[0]!.bindings.find((x) => x.id === id)!
    if (patch.offset !== undefined) b.offset = patch.offset
    return b
  })
})

describe('弹幕查看器移动端全屏与双行列表', () => {
  it('移动端（< md）：全屏覆盖打开，常驻搜索框，偏移与时间跳转控件默认折叠且可展开使用', async () => {
    mockViewport('mobile')
    vi.mocked(listBindingDanmaku).mockImplementation(async (_id, fromMs) => ({
      items: [
        {
          timeMs: fromMs ?? 2_000,
          mode: 1,
          color: 0xffffff,
          text: fromMs === null ? '开头弹幕' : `跳转后 ${fromMs}`,
        },
      ],
      next: null,
    }))

    renderRoutes('/catalog/1/11/110')
    fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))

    const panel = await screen.findByRole('dialog')
    const viewer = within(panel)
    expect(await viewer.findByText('开头弹幕')).toBeInTheDocument()

    // 搜索框默认常驻，偏移与时间跳转控件默认收起
    expect(viewer.getByRole('textbox', { name: '搜索弹幕正文' })).toBeInTheDocument()
    const toggle = viewer.getByRole('button', { name: '偏移与时间跳转' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(viewer.queryByRole('textbox', { name: '当前偏移（秒）' })).not.toBeInTheDocument()
    expect(viewer.queryByLabelText('跳到弹幕源时间')).not.toBeInTheDocument()

    // 展开后可调整偏移、输入时间跳转、拖动时间轴
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')

    const offsetInput = viewer.getByRole('textbox', { name: '当前偏移（秒）' })
    expect(offsetInput).toHaveValue('-5')
    fireEvent.change(offsetInput, { target: { value: '2' } })
    fireEvent.click(viewer.getByRole('button', { name: '应用' }))
    await waitFor(() => expect(updateBinding).toHaveBeenCalledWith(1, { offset: 2 }))

    const timeInput = viewer.getByLabelText('跳到弹幕源时间')
    fireEvent.change(timeInput, { target: { value: '1:30' } })
    fireEvent.click(viewer.getByRole('button', { name: '跳转' }))
    expect(await viewer.findByText('跳转后 90000')).toBeInTheDocument()
    expect(listBindingDanmaku).toHaveBeenLastCalledWith(1, 90_000, undefined)

    const slider = await viewer.findByRole('slider', { hidden: true })
    fireEvent.keyDown(slider, { key: 'End' })
    expect(await viewer.findByText('跳转后 1421000')).toBeInTheDocument()
    expect(viewer.getByLabelText('跳到弹幕源时间')).toHaveValue('23:41')

    // 收起再展开，保留已跳转时间
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(viewer.queryByLabelText('跳到弹幕源时间')).not.toBeInTheDocument()
    fireEvent.click(toggle)
    expect(viewer.getByLabelText('跳到弹幕源时间')).toHaveValue('23:41')

    // 点关闭按钮可收起全屏查看器
    fireEvent.click(viewer.getByRole('button', { name: '关闭' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('窄屏（< sm）：以双行紧凑卡片展示弹幕，支持复制正文与快捷屏蔽；>= sm 恢复 6 列表格', async () => {
    const viewport = mockViewport('mobile')
    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    mockClipboard({ writeText })
    vi.mocked(listBindingDanmaku).mockResolvedValue({
      items: [
        { timeMs: 2_000, mode: 1, color: 0xffffff, text: '前排' },
        { timeMs: 61_250, mode: 5, color: 0xff0000, text: '顶部红字完整换行展示' },
      ],
      next: null,
    })

    renderRoutes('/catalog/1/11/110')
    fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))

    const viewer = within(await screen.findByRole('dialog'))
    const list = within(await viewer.findByRole('list', { name: '弹幕' }))
    expect(viewer.queryByRole('table', { name: '弹幕' })).not.toBeInTheDocument()

    const [firstItem, secondItem] = list.getAllByRole('listitem')
    const first = within(firstItem!)
    expect(first.getByText('0:02')).toBeInTheDocument()
    expect(first.getByText('-0:03')).toBeInTheDocument()
    expect(first.getByText('播放时跳过')).toBeInTheDocument()
    expect(first.getByText('前排')).toBeInTheDocument()
    expect(first.queryByLabelText(/^颜色 /)).not.toBeInTheDocument()
    expect(first.getByRole('button', { name: '设为对轴参考' })).toBeInTheDocument()

    const second = within(secondItem!)
    expect(second.getByText('1:01')).toBeInTheDocument()
    expect(second.getByText('0:56')).toBeInTheDocument()
    expect(second.queryByText('播放时跳过')).not.toBeInTheDocument()
    expect(second.getByText('顶部')).toBeInTheDocument()
    expect(second.getByLabelText('颜色 #ff0000')).toBeInTheDocument()
    expect(second.getByText('顶部红字完整换行展示')).toBeInTheDocument()

    // 复制正文
    fireEvent.click(second.getByRole('button', { name: '复制正文' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('顶部红字完整换行展示'))
    expect(await screen.findByText('已复制弹幕正文')).toBeInTheDocument()

    // 快捷屏蔽
    fireEvent.click(first.getByRole('button', { name: '快捷屏蔽' }))
    await waitFor(() => expect(createBlockedWord).toHaveBeenCalledWith('keyword', '前排'))
    expect(await screen.findByText('已加入屏蔽词「前排」')).toBeInTheDocument()

    // 切到 sm ~ md（680px）：仍为移动端可折叠控件，但列表切换为 6 列表格
    viewport.set(680)
    expect(await viewer.findByRole('table', { name: '弹幕' })).toBeInTheDocument()
    expect(viewer.queryByRole('list', { name: '弹幕' })).not.toBeInTheDocument()
    expect(viewer.getByRole('button', { name: '偏移与时间跳转' })).toBeInTheDocument()

    // 切到桌面端：取消折叠开关，直接展示偏移与时间跳转控件及 6 列表格
    viewport.set('desktop')
    const desktopViewer = within(await screen.findByRole('dialog'))
    expect(desktopViewer.getByRole('table', { name: '弹幕' })).toBeInTheDocument()
    expect(desktopViewer.queryByRole('button', { name: '偏移与时间跳转' })).not.toBeInTheDocument()
    expect(desktopViewer.getByRole('textbox', { name: '当前偏移（秒）' })).toBeInTheDocument()
    expect(desktopViewer.getByLabelText('跳到弹幕源时间')).toBeInTheDocument()
  })

  it('移动端设为对轴参考：偏移计算栏固定在滚动列表上方，实时预览并应用偏移且不重置列表滚动位置', async () => {
    mockViewport('mobile')
    vi.mocked(listBindingDanmaku).mockResolvedValue({
      items: [
        { timeMs: 2_000, mode: 1, color: 0xffffff, text: '前排' },
        { timeMs: 90_000, mode: 1, color: 0xffffff, text: 'OP 开始' },
      ],
      next: null,
    })

    renderRoutes('/catalog/1/11/110')
    fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))

    const viewer = within(await screen.findByRole('dialog'))
    const list = await viewer.findByRole('list', { name: '弹幕' })
    const scrollContainer = list.parentElement!
    scrollContainer.scrollTop = 180

    const [, opItem] = within(list).getAllByRole('listitem')
    fireEvent.click(within(opItem!).getByRole('button', { name: '设为对轴参考' }))

    const calc = viewer.getByRole('region', { name: '对轴计算器' })
    expect(scrollContainer.contains(calc)).toBe(false)
    expect(calc.compareDocumentPosition(scrollContainer) & Node.DOCUMENT_POSITION_FOLLOWING).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    )

    const targetInput = within(calc).getByRole('textbox', { name: '目标本地时间' })
    expect(targetInput).toHaveValue('1:25')
    fireEvent.change(targetInput, { target: { value: '1:20' } })
    expect(within(calc).getByText(/→ 偏移/)).toHaveTextContent('→ 偏移 -10 秒')

    fireEvent.click(within(calc).getByRole('button', { name: '应用偏移' }))
    await waitFor(() => expect(updateBinding).toHaveBeenCalledWith(1, { offset: -10 }))
    await waitFor(() =>
      expect(viewer.queryByRole('region', { name: '对轴计算器' })).not.toBeInTheDocument(),
    )

    // 列表滚动容器未重新挂载，滚动位置保持不变，且本地时间已按新偏移更新
    const updatedList = viewer.getByRole('list', { name: '弹幕' })
    expect(updatedList.parentElement).toBe(scrollContainer)
    expect(scrollContainer.scrollTop).toBe(180)
    const [, updatedOp] = within(updatedList).getAllByRole('listitem')
    expect(within(updatedOp!).getByText('1:20')).toBeInTheDocument()
  })

  it.each(['desktop', 'mobile'] as const)(
    '在 %s 视口提供携带当前集 ID 前往设置页试测屏蔽词的直达入口',
    async (tier) => {
      mockViewport(tier)
      vi.mocked(listBindingDanmaku).mockResolvedValue({
        items: [{ timeMs: 2_000, mode: 1, color: 0xffffff, text: '前排' }],
        next: null,
      })

      const { router } = renderRoutes('/catalog/1/11/110')
      fireEvent.click((await card('弹幕源 1')).getByRole('button', { name: '弹幕 1,234 条' }))

      const viewer = within(await screen.findByRole('dialog'))
      const testLink = viewer.getByRole('link', { name: '屏蔽词试测' })
      expect(testLink).toHaveAttribute('href', '/settings?episode=110#blocked-words')

      fireEvent.click(testLink)
      await waitFor(() => {
        expect(router.state.location.pathname).toBe('/settings')
        expect(router.state.location.search).toBe('?episode=110')
      })
      expect(await screen.findByRole('heading', { level: 1, name: '设置' })).toBeInTheDocument()
      expect(screen.getByRole('textbox', { name: '试测集 ID' })).toHaveValue('110')
    },
  )
})
