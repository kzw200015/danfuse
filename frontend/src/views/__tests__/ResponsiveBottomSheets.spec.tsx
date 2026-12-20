import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  binding,
  card,
  defaultPatterns,
  fileBinding,
  lighthouse,
  mockCatalog,
  mockRootLayout,
  mockViewport,
  renderRoutes,
  seasonBinding,
} from '@/__tests__/utils'
import { deleteBindingFile, listBindingFiles } from '@/api/bindings'
import type { SeriesDetail } from '@/api/series'
import {
  getDefaultEpisodePatterns,
  previewCollectionEdit,
  updateSeasonBindingOffset,
} from '@/api/season-bindings'

vi.mock('@/api/bindings')
vi.mock('@/api/season-bindings')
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
    tmdbId: null,
    posterHash: null,
    sourceLink: null,
    seasons: [
      {
        id: 11,
        number: 1,
        title: '第一季',
        bangumiSubjectId: null,
        seasonBindings: [seasonBinding(1, { defaultOffset: 1.5 })],
        episodes: [
          {
            id: 110,
            number: 1,
            title: '启程',
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [binding(1, { status: 'dead' }), fileBinding(2, { title: '手传弹幕' })],
          },
          {
            id: 111,
            number: 2,
            title: '重逢',
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [],
          },
        ],
      },
    ],
  }
}

let all: SeriesDetail[]

beforeEach(() => {
  all = [makeSeries(), lighthouse()]
  mockRootLayout()
  mockCatalog(() => all)
  vi.mocked(getDefaultEpisodePatterns).mockResolvedValue({ episodePatterns: defaultPatterns })
})

describe('移动端底部抽屉与响应式弹层', () => {
  it('移动端（< md）：剧列表「筛选条件」以底部抽屉展示，可筛选排序并关闭；切回桌面端保持 Popover', async () => {
    const viewport = mockViewport('mobile')
    const { router } = renderRoutes('/catalog')

    fireEvent.click(await screen.findByRole('button', { name: '筛选条件' }))
    const sheet = await screen.findByRole('dialog', { name: '筛选条件' })
    expect(sheet).toHaveAttribute('data-slot', 'sheet-content')
    expect(sheet).toHaveAttribute('data-side', 'bottom')

    const inside = within(sheet)
    fireEvent.click(inside.getByRole('checkbox', { name: /有补建\/检查失败/ }))
    fireEvent.click(inside.getByRole('button', { name: '未绑集数' }))
    await waitFor(() => expect(router.state.location.search).toBe('?filter=failures&sort=unbound'))

    fireEvent.click(inside.getByRole('button', { name: '关闭' }))
    await waitFor(() =>
      expect(screen.queryByRole('dialog', { name: '筛选条件' })).not.toBeInTheDocument(),
    )

    // 切换到桌面端（>= md）：以 Popover 展示且不渲染底部抽屉
    viewport.set('desktop')
    fireEvent.click(screen.getByRole('button', { name: '筛选条件' }))
    const popover = await screen.findByRole('dialog', { name: '筛选条件' })
    expect(popover).toHaveAttribute('data-slot', 'popover-content')
    expect(within(popover).getByRole('button', { name: '未绑集数' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
  })

  it('移动端（< md）：季绑定「批量调整偏移」经更多操作以底部抽屉打开并提交；平板端保持 Popover', async () => {
    vi.mocked(updateSeasonBindingOffset).mockResolvedValue({
      ...seasonBinding(1, { defaultOffset: 0 }),
      items: [],
      emptySlots: [],
    })
    const viewport = mockViewport('mobile')
    renderRoutes('/catalog/1/11')

    fireEvent.click(await screen.findByRole('tab', { name: '整季绑定' }))
    const sbCard = await card('星海旅人 第一季')
    fireEvent.click(sbCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '批量调整偏移' }))

    const sheet = await screen.findByRole('dialog', { name: '批量调整偏移' })
    expect(sheet).toHaveAttribute('data-slot', 'sheet-content')
    expect(sheet).toHaveAttribute('data-side', 'bottom')

    const inside = within(sheet)
    fireEvent.click(inside.getByRole('button', { name: '增减偏移' }))
    fireEvent.change(inside.getByRole('textbox', { name: '批量偏移（秒）' }), {
      target: { value: '-1.5' },
    })
    fireEvent.click(inside.getByRole('button', { name: '应用' }))

    await waitFor(() =>
      expect(updateSeasonBindingOffset).toHaveBeenCalledWith(1, {
        mode: 'delta',
        value: -1.5,
        updateDefault: true,
        applyToSlots: true,
      }),
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog', { name: '批量调整偏移' })).not.toBeInTheDocument(),
    )

    // 平板端（>= md）：保持 Popover
    viewport.set('tablet')
    const desktopCard = await card('星海旅人 第一季')
    fireEvent.click(desktopCard.getByRole('button', { name: '批量偏移' }))
    const popover = await screen.findByRole('dialog', { name: '批量调整偏移' })
    expect(popover).toHaveAttribute('data-slot', 'popover-content')
  })

  it('移动端（< md）：文件绑定的「弹幕文件」清单以底部抽屉展示，可删除单份文件并走确认闭环；桌面端保持 Popover', async () => {
    vi.mocked(listBindingFiles).mockResolvedValue([
      { id: 10, name: '20130709.xml', size: 1024, uploadedAt: '2026-10-05T08:00:00Z' },
      { id: 11, name: '20130801.xml', size: 2048, uploadedAt: '2026-10-06T08:00:00Z' },
    ])
    vi.mocked(deleteBindingFile).mockResolvedValue(fileBinding(2, { danmakuCount: 1500 }))

    const viewport = mockViewport('mobile')
    renderRoutes('/catalog/1/11/110')

    const fileCard = await card('手传弹幕')
    fireEvent.click(fileCard.getByRole('button', { name: '弹幕文件 · 2 份' }))

    const sheet = await screen.findByRole('dialog', { name: '弹幕文件' })
    expect(sheet).toHaveAttribute('data-slot', 'sheet-content')
    expect(sheet).toHaveAttribute('data-side', 'bottom')

    const inside = within(sheet)
    expect(await inside.findByText('20130709.xml')).toBeInTheDocument()
    expect(inside.getByText('20130801.xml')).toBeInTheDocument()

    // 底部抽屉内触发删除单份文件确认框并完成删除
    fireEvent.click(inside.getByRole('button', { name: '删除文件 20130709.xml' }))
    const confirm = within(await screen.findByRole('alertdialog'))
    fireEvent.click(confirm.getByRole('button', { name: '删除并重新解析' }))
    await waitFor(() => expect(deleteBindingFile).toHaveBeenCalledWith(2, 10))

    // 关闭底部抽屉，切回桌面端保持 Popover
    fireEvent.click(inside.getByRole('button', { name: '关闭' }))
    await waitFor(() =>
      expect(screen.queryByRole('dialog', { name: '弹幕文件' })).not.toBeInTheDocument(),
    )

    viewport.set('desktop')
    const desktopFileCard = await card('手传弹幕')
    fireEvent.click(desktopFileCard.getByRole('button', { name: '弹幕文件 · 2 份' }))
    const popover = await screen.findByRole('dialog', { name: '弹幕文件' })
    expect(popover).toHaveAttribute('data-slot', 'popover-content')
  })

  it('打开状态下跨越 md 断点切换（mobile ↔ desktop）时弹层保持打开不中断操作', async () => {
    const viewport = mockViewport('mobile')
    renderRoutes('/catalog')

    fireEvent.click(await screen.findByRole('button', { name: '筛选条件' }))
    const sheet = await screen.findByRole('dialog', { name: '筛选条件' })
    expect(sheet).toHaveAttribute('data-slot', 'sheet-content')

    viewport.set('desktop')
    const popover = await screen.findByRole('dialog', { name: '筛选条件' })
    expect(popover).toHaveAttribute('data-slot', 'popover-content')

    viewport.set('mobile')
    const backToSheet = await screen.findByRole('dialog', { name: '筛选条件' })
    expect(backToSheet).toHaveAttribute('data-slot', 'sheet-content')
  })

  it('移动端编辑合集季绑定时可调整集号规则与集号对应并刷新预览', async () => {
    vi.mocked(previewCollectionEdit).mockResolvedValue({
      fromSavedItems: true,
      candidates: [
        {
          collectionKind: 'collection',
          title: '星海旅人 合集',
          sourceUrl: 'https://www.bilibili.com/video/BV1xx411c7X1',
          sourceLabel: 'B 站合集',
          finished: false,
          numberedByRule: true,
          current: true,
          defaultSelected: true,
          items: [
            {
              entryKey: 'k1',
              label: '星海旅人 / 第1集',
              number: 1,
              episodeNumber: 1,
              status: 'keep',
              matchSource: 'auto',
              reason: null,
              replaces: null,
            },
          ],
          removed: [],
          overrides: [],
          hasPinConflict: false,
          summary: { create: 0, replace: 0, remove: 0, keep: 1 },
        },
      ],
    })

    mockViewport('mobile')
    renderRoutes('/catalog/1/11')

    fireEvent.click(await screen.findByRole('tab', { name: '整季绑定' }))
    const sbCard = await card('星海旅人 第一季')
    fireEvent.click(sbCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '编辑' }))

    const form = within(await sbCard.findByRole('region', { name: '编辑季绑定' }))
    await form.findByRole('region', { name: '预览' })

    // 调整集号规则（新增一条）与集号对应，验证请求带上新值
    fireEvent.click(form.getByRole('button', { name: '新增' }))
    fireEvent.change(form.getByRole('textbox', { name: '集号规则第 3 条' }), {
      target: { value: 'S01E(\\d+)' },
    })
    fireEvent.change(form.getByRole('textbox', { name: '合集第几集' }), {
      target: { value: '2' },
    })
    fireEvent.change(form.getByRole('textbox', { name: '本地第几集' }), {
      target: { value: '3' },
    })

    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenLastCalledWith(
        1,
        expect.objectContaining({
          episodePatterns: [...defaultPatterns, 'S01E(\\d+)'],
          mappingFrom: 2,
          mappingTo: 3,
        }),
      ),
    )
  })
})
