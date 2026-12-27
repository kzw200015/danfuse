import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  advance,
  binding,
  card,
  defaultPatterns,
  deferred,
  folderSeasonBinding,
  lighthouse,
  mockCatalog,
  mockRootLayout,
  mockViewport,
  picked,
  renderRoutes,
  seasonBinding,
  settings,
} from '@/__tests__/utils'
import { refetchSeasonBinding } from '@/api/bindings'
import { ApiError } from '@/api/request'
import {
  backfillSeasonBinding,
  createCollection,
  createFolder,
  deleteSeasonBinding,
  getDefaultEpisodePatterns,
  getSeasonBinding,
  previewCollectionEdit,
  previewFolderEdit,
  previewNewCollection,
  previewNewFolder,
  saveCollection,
  saveFolder,
  setFollow,
  type Candidate,
  type CollectionSeasonBindingDetail,
  type FolderSeasonBindingDetail,
  type Item,
  type SeasonBinding,
  type SeasonBindingDetail,
  type SlotView,
} from '@/api/season-bindings'
import { getSeries, type SeriesDetail } from '@/api/series'
import { getSettings } from '@/api/settings'

vi.mock('@/api/bindings')
vi.mock('@/api/season-bindings')
vi.mock('@/api/series')
// 根布局会取最近一次同步和设置
vi.mock('@/api/settings')
vi.mock('@/api/sync')

/**
 * 星海旅人的第 1 季（季 11）：合集的季绑定 1；第 1 集（集 110）有一个季绑定 1 建出的绑定，
 * 第 2 集（集 111）没有绑定
 */
function starVoyager(): SeriesDetail {
  return {
    id: 1,
    type: 'tv',
    title: '星海旅人',
    originalTitle: null,
    year: 2019,
    premiereDate: null,
    tmdbId: null,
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
            id: 110,
            number: 1,
            title: '启程',
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [binding(1, { seasonBindingId: 1 })],
          },
          { id: 111, number: 2, title: null, duration: 1420, bangumiEpisodeId: null, bindings: [] },
        ],
      },
    ],
  }
}

/** 服务端的目录与各季绑定的条目、没有条目的槽位，mock 的接口按它返回；用例改它来模拟后端的变化 */
let all: SeriesDetail[]
let parts: Record<number, { items: Item[]; emptySlots: SlotView[] }>

const season = () => all[0]!.seasons[0]!

/** 服务端的季绑定 */
function serverBinding(id: number) {
  return season().seasonBindings.find((b) => b.id === id)!
}

/** 服务端的季绑定的详情 */
function serverDetail(id: number): SeasonBindingDetail {
  const sb = structuredClone(serverBinding(id))
  const extra = structuredClone(parts[id] ?? { items: [], emptySlots: [] })
  return sb.kind === 'collection' ? { ...sb, ...extra } : { ...sb, ...extra }
}

function collectionDetail(id: number): CollectionSeasonBindingDetail {
  const detail = serverDetail(id)
  if (detail.kind !== 'collection') throw new Error(`season binding ${id} is not collection`)
  return detail
}

function folderDetail(id: number): FolderSeasonBindingDetail {
  const detail = serverDetail(id)
  if (detail.kind !== 'folder') throw new Error(`season binding ${id} is not folder`)
  return detail
}

/** 往季 11 加一个季绑定（服务端） */
function addBinding<T extends SeasonBinding>(sb: T) {
  season().seasonBindings.push(sb)
  return sb
}

beforeEach(() => {
  all = [starVoyager(), lighthouse()]
  parts = {}
  mockRootLayout()
  mockCatalog(() => all)
  vi.mocked(getDefaultEpisodePatterns).mockResolvedValue({ episodePatterns: defaultPatterns })
  vi.mocked(getSeasonBinding).mockImplementation(async (id) => serverDetail(id))
})

/** 一个条目派生的结果，默认是对到 episodeNumber 集、新建的 */
function item(label: string, number: number | null, patch: Partial<Item> = {}): Item {
  return {
    entryKey: label,
    label,
    number,
    episodeNumber: number,
    status: 'create',
    matchSource: number === null ? '' : 'auto',
    reason: null,
    replaces: null,
    ...patch,
  }
}

/** 预览的一组，默认是接着编号的番剧：B 站从第 13 集起 */
function candidate(patch: Partial<Candidate> = {}): Candidate {
  return {
    collectionKind: 'bangumi',
    title: '星海旅人 第二部分',
    sourceUrl: 'https://www.bilibili.com/bangumi/play/ss36429',
    sourceLabel: 'B 站番剧 ss36429',
    finished: true,
    numberedByRule: false,
    current: false,
    defaultSelected: false,
    items: [],
    removed: [],
    overrides: [],
    hasPinConflict: false,
    summary: { create: 0, replace: 0, remove: 0, keep: 0 },
    ...patch,
  }
}

/** 区域 region 里预览表各行的文字（序号、条目、保存后） */
function previewRows(region: ReturnType<typeof within>) {
  return within(region.getByRole('table', { name: '预览表' }))
    .getAllByRole('row')
    .slice(1)
    .map((row) =>
      within(row)
        .getAllByRole('cell')
        .slice(0, 3)
        .map((c) => c.textContent),
    )
}

/** 区域 region 里预览的汇总标签 */
function tags(region: ReturnType<typeof within>) {
  return within(region.getByRole('region', { name: '预览' }))
    .getAllByText(/^(新建|替换|删除|保留) \d+$/)
    .map((t) => t.textContent)
}

/** 在季面板上展开"绑定合集"，贴链接、点预览 */
async function openCollectionForm(link: string) {
  renderRoutes('/catalog/1/11')
  fireEvent.click(await screen.findByRole('button', { name: '绑定合集' }))
  const form = within(await screen.findByRole('region', { name: '绑定合集' }))
  fireEvent.change(await form.findByRole('textbox', { name: '合集的链接' }), {
    target: { value: link },
  })
  fireEvent.click(form.getByRole('button', { name: '预览' }))
  return form
}

describe('季面板', () => {
  it('右上角两个添加按钮：表单在卡片列表上方展开，可直接切换另一种表单；取消后收起', async () => {
    renderRoutes('/catalog/1/11')
    expect(await screen.findByRole('heading', { name: '季绑定（1）' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '上传弹幕文件夹' }))

    const form = await screen.findByRole('region', { name: '上传弹幕文件夹' })
    expect(screen.getByRole('button', { name: '上传弹幕文件夹' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(screen.getByRole('button', { name: '绑定合集' })).toBeEnabled()
    // 在卡片列表上方
    expect(
      form.compareDocumentPosition(await screen.findByRole('article', { name: '星海旅人 第一季' })),
    ).toBe(Node.DOCUMENT_POSITION_FOLLOWING)

    fireEvent.click(within(form).getByRole('button', { name: '取消' }))
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: '上传弹幕文件夹' })).not.toBeInTheDocument(),
    )
    expect(screen.getByRole('button', { name: '绑定合集' })).toBeEnabled()
  })

  it('右上角"导出 ZIP"：这一季有弹幕时可选原始 ZIP 或合并 ZIP，整季都没有时禁用', async () => {
    all[0]!.seasons.push(
      {
        id: 12,
        number: 2,
        title: null,
        bangumiSubjectId: null,
        seasonBindings: [],
        episodes: [
          {
            id: 120,
            number: 1,
            title: null,
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [binding(2, { danmakuCount: 0 })],
          },
          { id: 121, number: 2, title: null, duration: 1420, bangumiEpisodeId: null, bindings: [] },
        ],
      },
      {
        id: 13,
        number: 3,
        title: null,
        bangumiSubjectId: null,
        seasonBindings: [],
        episodes: [],
      },
    )
    const { router } = renderRoutes('/catalog/1/11')

    // 第 1 集的绑定有弹幕，第 2 集没有绑定
    const trigger = await screen.findByRole('button', { name: '导出 ZIP' })
    fireEvent.click(trigger)
    const rawLink = await screen.findByRole('link', { name: /原始导出（ZIP）/ })
    expect(rawLink).toHaveAttribute('href', '/api/seasons/11/export')
    expect(rawLink).toHaveAttribute('download')
    const mergedLink = screen.getByRole('link', { name: /合并导出（ZIP）/ })
    expect(mergedLink).toHaveAttribute('href', '/api/seasons/11/export?merged=true')
    expect(mergedLink).toHaveAttribute('download')

    // 绑定都没有弹幕
    await act(() => router.navigate('/catalog/1/12'))
    expect(await screen.findByRole('heading', { name: '第 2 季' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '导出 ZIP' })).toBeDisabled()

    // 没有集
    await act(() => router.navigate('/catalog/1/13'))
    expect(await screen.findByRole('heading', { name: '第 3 季' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '导出 ZIP' })).toBeDisabled()
  })

  it('无源支持 collectionLink 能力时隐藏"绑定合集"入口，保留"上传弹幕文件夹"', async () => {
    season().bangumiSubjectId = 400101
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        sources: [
          {
            id: 'only-link',
            name: '仅单集',
            capabilities: { link: true, collectionLink: false, search: false },
            auth: null,
          },
        ],
      }),
    )
    renderRoutes('/catalog/1/11')

    expect(await screen.findByRole('button', { name: '上传弹幕文件夹' })).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '绑定合集' })).not.toBeInTheDocument(),
    )
    expect(screen.getByRole('link', { name: 'Bangumi #400101' })).toHaveAttribute(
      'href',
      'https://bgm.tv/subject/400101',
    )
    expect(screen.queryByRole('button', { name: '从 Bangumi 绑定' })).not.toBeInTheDocument()
    expect(screen.getByText(/手上有整季的弹幕存档时上传弹幕文件夹/)).toBeInTheDocument()
  })

  it('季有 Bangumi Subject ID 时展示直达外链，点"从 Bangumi 绑定"展开合集表单预填并立即预览', async () => {
    season().bangumiSubjectId = 400101
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [
        candidate({
          collectionKind: 'MAIN',
          sourceUrl: 'https://bgm.tv/subject/400101',
          sourceLabel: 'Animeko 本篇',
          title: '星海旅人',
          items: [item('第 1 话', 1)],
          summary: { create: 1, replace: 0, remove: 0, keep: 0 },
        }),
      ],
    })
    renderRoutes('/catalog/1/11')

    const bgmLink = await screen.findByRole('link', { name: 'Bangumi #400101' })
    expect(bgmLink).toHaveAttribute('href', 'https://bgm.tv/subject/400101')

    fireEvent.click(screen.getByRole('button', { name: '从 Bangumi 绑定' }))

    const form = within(await screen.findByRole('region', { name: '绑定合集' }))
    expect(await form.findByRole('textbox', { name: '合集的链接' })).toHaveValue(
      'https://bgm.tv/subject/400101',
    )
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenCalledWith(11, {
        link: 'https://bgm.tv/subject/400101',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
    // 仍由用户审核后手动创建，不会自动提交创建请求
    expect(createCollection).not.toHaveBeenCalled()
    expect(await form.findByRole('button', { name: '创建' })).toBeEnabled()

    // 关闭后再点普通"绑定合集"，输入框应为空
    fireEvent.click(form.getByRole('button', { name: '取消' }))
    fireEvent.click(screen.getByRole('button', { name: '绑定合集' }))
    const emptyForm = within(await screen.findByRole('region', { name: '绑定合集' }))
    expect(await emptyForm.findByRole('textbox', { name: '合集的链接' })).toHaveValue('')
  })

  it('季没有 Bangumi Subject ID 时不展示外链和快捷按钮', async () => {
    renderRoutes('/catalog/1/11')
    expect(await screen.findByRole('heading', { name: '季绑定（1）' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Bangumi #/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '从 Bangumi 绑定' })).not.toBeInTheDocument()
  })

  it('设置加载中默认显示"绑定合集"入口', async () => {
    vi.mocked(getSettings).mockReturnValue(new Promise(() => {}))
    renderRoutes('/catalog/1/11')

    expect(await screen.findByRole('button', { name: '绑定合集' })).toBeInTheDocument()
  })

  it('电影没有季面板，也就没有季的"导出 ZIP"，只有集面板的', async () => {
    all[1]!.seasons[0]!.episodes[0]!.bindings = [binding(5)]
    renderRoutes('/catalog/2')

    expect(await screen.findByRole('button', { name: '导出弹幕' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '导出 ZIP' })).not.toBeInTheDocument()
  })
})

describe('绑定合集', () => {
  it('贴链接预览：汇总和逐条目的表；改集号对应约 0.6 秒后自动重新预览，新的预览出来之前不能创建；创建后卡片显示补建进度', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    // 按集号对应派生：默认 1 = 1 时都在目录里没有，改成 13 = 1 后对到第 1、2 集
    vi.mocked(previewNewCollection).mockImplementation(async (_, form) => {
      const shifted = form.mappingFrom === 13
      return {
        fromSavedItems: false,
        candidates: [
          candidate({
            items: [
              item(
                '第13话 回顾',
                13,
                shifted ? { episodeNumber: 1, status: 'alreadyBound' } : { status: 'noEpisode' },
              ),
              item('第14话 再出发', 14, shifted ? { episodeNumber: 2 } : { status: 'noEpisode' }),
              item('SP 总集篇', null, { status: 'unmatched', reason: '平台没有给出整数集号' }),
            ],
            summary: { create: shifted ? 1 : 0, replace: 0, remove: 0, keep: 0 },
          }),
        ],
      }
    })
    vi.mocked(createCollection).mockImplementation(async () => {
      const sb = addBinding(
        seasonBinding(2, {
          title: '星海旅人 第二部分',
          mappingFrom: 13,
          running: true,
          bindingCount: 0,
          lastCheckedAt: null,
        }),
      )
      return { ...structuredClone(sb), items: [], emptySlots: [] }
    })

    const form = await openCollectionForm(' ss36429 ')

    expect(form.getByText('正在列出合集，最长约 25 秒…')).toBeInTheDocument()
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenCalledWith(11, {
        link: 'ss36429',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
    await form.findByRole('region', { name: '预览' })
    expect(form.getByRole('link', { name: '星海旅人 第二部分' })).toHaveAttribute(
      'href',
      'https://www.bilibili.com/bangumi/play/ss36429',
    )
    expect(form.getByText('B 站番剧 ss36429 · 共 3 条 · 已完结')).toBeInTheDocument()
    // 已完结但当前预览存在目录缺集（noEpisode）：默认开启追更，与后端自动关追更条件对齐
    expect(form.getByRole('switch', { name: '开启追更' })).toBeChecked()
    expect(form.getByText('（已完结但目录缺集，默认开启）')).toBeInTheDocument()
    // 番剧的集号由平台给出，没有集号规则
    expect(form.queryByRole('group', { name: '集号规则' })).not.toBeInTheDocument()
    expect(tags(form)).toEqual(['新建 0', '替换 0', '删除 0', '保留 0'])
    expect(previewRows(form)).toEqual([
      ['13', '第13话 回顾', '第 13 集 · 目录里没有这一集'],
      ['14', '第14话 再出发', '第 14 集 · 目录里没有这一集'],
      ['—', 'SP 总集篇', '对不上（平台没有给出整数集号）'],
    ])
    expect(form.getByRole('button', { name: '创建' })).toBeEnabled()

    // 改集号对应：新的预览出来之前不能创建
    fireEvent.change(form.getByRole('textbox', { name: '合集第几集' }), {
      target: { value: '13' },
    })
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()
    expect(previewNewCollection).toHaveBeenCalledTimes(1)
    await advance(600)
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenLastCalledWith(11, {
        link: 'ss36429',
        episodePatterns: defaultPatterns,
        mappingFrom: 13,
        mappingTo: 1,
      }),
    )
    await waitFor(() =>
      expect(previewRows(form)).toEqual([
        ['13', '第13话 回顾', '第 1 集 · 跳过：已有同源绑定'],
        ['14', '第14话 再出发', '第 2 集 · 新建'],
        ['—', 'SP 总集篇', '对不上（平台没有给出整数集号）'],
      ]),
    )
    expect(tags(form)).toEqual(['新建 1', '替换 0', '删除 0', '保留 0'])
    // 调整集号对应后目录不再缺集，已完结默认切回关闭追更
    expect(form.getByRole('switch', { name: '开启追更' })).not.toBeChecked()
    expect(form.getByText('（已完结，默认关闭）')).toBeInTheDocument()

    // 集号对应不合法：不预览，不能创建
    fireEvent.change(form.getByRole('textbox', { name: '本地第几集' }), {
      target: { value: '-1' },
    })
    await advance(600)
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()
    expect(previewNewCollection).toHaveBeenCalledTimes(2)
    fireEvent.change(form.getByRole('textbox', { name: '本地第几集' }), {
      target: { value: '1' },
    })
    await waitFor(() => expect(form.getByRole('button', { name: '创建' })).toBeEnabled())

    // 没有删除和替换：直接创建，不弹确认框
    fireEvent.click(form.getByRole('button', { name: '创建' }))

    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        link: 'ss36429',
        collectionKind: 'bangumi',
        episodePatterns: defaultPatterns,
        mappingFrom: 13,
        mappingTo: 1,
        follow: false,
        defaultOffset: 0,
      }),
    )
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(await screen.findByText('已创建季绑定，正在后台补建')).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: '绑定合集' })).not.toBeInTheDocument(),
    )
    const created = await card('星海旅人 第二部分')
    expect(created.getByText(/^补建中/)).toBeInTheDocument()
    expect(created.getByText('还没有检查')).toBeInTheDocument()

    // 补建进行中每秒轮询详情；结束后停止轮询，剧详情随之刷新
    Object.assign(serverBinding(2), { bindingCount: 1 })
    await advance(1000)
    expect(await created.findByText('建出 1 个绑定')).toBeInTheDocument()
    Object.assign(serverBinding(2), { running: false, lastCheckedAt: '2026-10-05T09:00:00Z' })
    const reloads = vi.mocked(getSeries).mock.calls.length
    await advance(1000)
    await waitFor(() => expect(created.queryByText(/^补建中/)).not.toBeInTheDocument())
    await waitFor(() => expect(vi.mocked(getSeries).mock.calls.length).toBeGreaterThan(reloads))
    const stopped = vi.mocked(getSeasonBinding).mock.calls.length
    await advance(3000)
    expect(getSeasonBinding).toHaveBeenCalledTimes(stopped)
  })

  it('链接对应多个合集：先选一个；按规则编号的合集才有集号规则，改了自动重新预览；创建时带上选中的候选', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const pages = candidate({
      collectionKind: 'multiPage',
      title: '星海旅人 全集',
      sourceUrl: 'https://www.bilibili.com/video/BV17x411w7KC',
      sourceLabel: 'B 站多 P 投稿 BV17x411w7KC',
      finished: false,
      numberedByRule: true,
      items: [item('01', 1)],
    })
    vi.mocked(previewNewCollection).mockImplementation(async (_, form) => ({
      fromSavedItems: false,
      candidates: [
        pages,
        candidate({
          ...pages,
          collectionKind: 'ugcSeason',
          title: '搬运合集',
          sourceLabel: 'B 站投稿合集 8597253',
          items: [
            item('星海旅人 第1集', 1, { status: 'keep' }),
            form.episodePatterns.length === 1
              ? item('星海旅人 第2集 PV', null, { status: 'unmatched', reason: '认不出集号' })
              : item('星海旅人 第2集 PV', 2),
          ],
        }),
      ],
    }))
    vi.mocked(createCollection).mockReturnValue(new Promise(() => {}))

    const form = await openCollectionForm('BV17x411w7KC')

    const choices = within(await form.findByRole('radiogroup', { name: '选择要绑定的合集' }))
    expect(choices.getAllByRole('radio').map((r) => r.textContent)).toEqual([
      '这个稿件《星海旅人 全集》的 1 个分 PB 站多 P 投稿 BV17x411w7KC',
      '它所在的合集《搬运合集》共 2 条B 站投稿合集 8597253',
    ])
    // 还没选：没有预览表，不能创建
    expect(form.queryByRole('table', { name: '预览表' })).not.toBeInTheDocument()
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()

    fireEvent.click(choices.getByRole('radio', { name: /搬运合集/ }))

    expect(choices.getByRole('radio', { name: /搬运合集/ })).toHaveAttribute('aria-checked', 'true')
    expect(previewRows(form)).toEqual([
      ['1', '星海旅人 第1集', '第 1 集 · 保留'],
      ['2', '星海旅人 第2集 PV', '第 2 集 · 新建'],
    ])
    // 改集号规则：编辑的起点是默认规则，改完自动重新预览
    expect(form.getByRole('textbox', { name: '集号规则第 1 条' })).toHaveValue('第(\\d+)集')
    fireEvent.click(form.getByRole('button', { name: '删除第 2 条' }))
    fireEvent.change(form.getByRole('textbox', { name: '集号规则第 1 条' }), {
      target: { value: ' 第(\\d+)集$ ' },
    })
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()
    await advance(600)
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenLastCalledWith(11, {
        link: 'BV17x411w7KC',
        episodePatterns: ['第(\\d+)集$'],
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
    await waitFor(() =>
      expect(previewRows(form)[1]).toEqual(['—', '星海旅人 第2集 PV', '对不上（认不出集号）']),
    )
    // 重新预览之后选中的候选不变
    expect(choices.getByRole('radio', { name: /搬运合集/ })).toHaveAttribute('aria-checked', 'true')

    fireEvent.click(form.getByRole('button', { name: '创建' }))
    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        link: 'BV17x411w7KC',
        collectionKind: 'ugcSeason',
        episodePatterns: ['第(\\d+)集$'],
        mappingFrom: 1,
        mappingTo: 1,
        follow: true,
        defaultOffset: 0,
      }),
    )
  })

  it('已完结合集但目录缺集时默认开启追更并提交 follow=true', async () => {
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [
        candidate({
          collectionKind: 'bangumi',
          title: '完结但缺集番',
          sourceLabel: 'B 站番剧 ss999',
          finished: true,
          items: [
            item('第1话', 1, { episodeNumber: 1, status: 'create' }),
            item('第2话', 2, { episodeNumber: 2, status: 'noEpisode' }),
          ],
          summary: { create: 1, replace: 0, remove: 0, keep: 0 },
        }),
      ],
    })
    vi.mocked(createCollection).mockReturnValue(new Promise(() => {}))

    const form = await openCollectionForm('ss999')
    await form.findByRole('region', { name: '预览' })

    expect(form.getByRole('switch', { name: '开启追更' })).toBeChecked()
    expect(form.getByText('（已完结但目录缺集，默认开启）')).toBeInTheDocument()

    fireEvent.click(form.getByRole('button', { name: '创建' }))
    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        link: 'ss999',
        collectionKind: 'bangumi',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        follow: true,
        defaultOffset: 0,
      }),
    )
  })

  it('已完结合集且目录缺集时，手动关闭追更不展示默认提示并提交 follow=false', async () => {
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [
        candidate({
          collectionKind: 'bangumi',
          title: '完结但缺集番',
          sourceLabel: 'B 站番剧 ss999',
          finished: true,
          items: [
            item('第1话', 1, { episodeNumber: 1, status: 'create' }),
            item('第2话', 2, { episodeNumber: 2, status: 'noEpisode' }),
          ],
          summary: { create: 1, replace: 0, remove: 0, keep: 0 },
        }),
      ],
    })
    vi.mocked(createCollection).mockReturnValue(new Promise(() => {}))

    const form = await openCollectionForm('ss999')
    await form.findByRole('region', { name: '预览' })

    const followSwitch = form.getByRole('switch', { name: '开启追更' })
    fireEvent.click(followSwitch)
    expect(followSwitch).not.toBeChecked()
    expect(form.queryByText('（已完结但目录缺集，默认开启）')).not.toBeInTheDocument()
    expect(form.queryByText('（已完结，默认关闭）')).not.toBeInTheDocument()

    fireEvent.click(form.getByRole('button', { name: '创建' }))
    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        link: 'ss999',
        collectionKind: 'bangumi',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        follow: false,
        defaultOffset: 0,
      }),
    )
  })

  it('预览失败时不能创建，提示留在表单里；创建失败的提示也留在表单里', async () => {
    vi.mocked(previewNewCollection).mockRejectedValueOnce(new ApiError('暂不支持系列', 1, 400))
    const form = await openCollectionForm('https://space.bilibili.com/1/lists/2?type=series')

    expect(await form.findByRole('alert')).toHaveTextContent('暂不支持系列')
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()

    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [candidate({ items: [item('第13话 回顾', 13, { status: 'noEpisode' })] })],
    })
    vi.mocked(createCollection).mockRejectedValue(new ApiError('B 站接口异常', 1, 502))
    fireEvent.change(form.getByRole('textbox', { name: '合集的链接' }), {
      target: { value: 'ss36429' },
    })
    fireEvent.click(form.getByRole('button', { name: '预览' }))
    await form.findByRole('region', { name: '预览' })
    await waitFor(() => expect(form.getByRole('button', { name: '创建' })).toBeEnabled())
    expect(form.queryByRole('alert')).not.toBeInTheDocument()

    fireEvent.click(form.getByRole('button', { name: '创建' }))
    expect(await form.findByRole('alert')).toHaveTextContent('B 站接口异常')
    expect(season().seasonBindings).toHaveLength(1)
  })

  it('多候选预览遵循后端 defaultSelected 自动默认选中，并支持手动切换；无默认选中时保持未选等待手选', async () => {
    const mainCand = candidate({
      collectionKind: 'MAIN',
      title: '葬送的芙莉莲',
      sourceUrl: null,
      sourceLabel: 'Animeko 本篇',
      finished: false,
      defaultSelected: false,
      items: [item('葬送的芙莉莲 / 第1话 冒险结束', 1)],
      summary: { create: 1, replace: 0, remove: 0, keep: 0 },
    })
    const specialCand = candidate({
      collectionKind: 'SPECIAL',
      title: '葬送的芙莉莲',
      sourceUrl: null,
      sourceLabel: 'Animeko 特别篇',
      finished: false,
      defaultSelected: true,
      items: [item('葬送的芙莉莲 / 第1话 魅力解剖SP', 1)],
      summary: { create: 1, replace: 0, remove: 0, keep: 0 },
    })
    vi.mocked(previewNewCollection)
      .mockResolvedValueOnce({ fromSavedItems: false, candidates: [mainCand, specialCand] })
      .mockResolvedValueOnce({
        fromSavedItems: false,
        candidates: [
          { ...mainCand, defaultSelected: false },
          { ...specialCand, defaultSelected: false },
        ],
      })

    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('button', { name: '绑定合集' }))
    const form = within(await screen.findByRole('region', { name: '绑定合集' }))
    fireEvent.change(await form.findByRole('textbox', { name: '合集的链接' }), {
      target: { value: 'https://bgm.tv/subject/400602' },
    })
    fireEvent.click(form.getByRole('button', { name: '预览' }))

    // 1. 遵循后端 defaultSelected 自动选中非首位的特别篇候选，且可手动切换
    let choices = within(await form.findByRole('radiogroup', { name: '选择要绑定的合集' }))
    expect(choices.getByRole('radio', { name: /Animeko 特别篇/ })).toHaveAttribute(
      'aria-checked',
      'true',
    )
    expect(previewRows(form)).toEqual([['1', '葬送的芙莉莲 / 第1话 魅力解剖SP', '第 1 集 · 新建']])
    expect(form.getByRole('button', { name: '创建' })).toBeEnabled()

    fireEvent.click(choices.getByRole('radio', { name: /Animeko 本篇/ }))
    expect(choices.getByRole('radio', { name: /Animeko 本篇/ })).toHaveAttribute(
      'aria-checked',
      'true',
    )
    expect(previewRows(form)).toEqual([['1', '葬送的芙莉莲 / 第1话 冒险结束', '第 1 集 · 新建']])

    // 2. 换链接返回全未标记 defaultSelected 的多候选时保持未选中并禁用创建
    fireEvent.change(form.getByRole('textbox', { name: '合集的链接' }), {
      target: { value: 'https://www.bilibili.com/video/BV1xx411c7XX' },
    })
    fireEvent.click(form.getByRole('button', { name: '预览' }))
    choices = within(await form.findByRole('radiogroup', { name: '选择要绑定的合集' }))
    await waitFor(() => {
      for (const radio of choices.getAllByRole('radio')) {
        expect(radio).toHaveAttribute('aria-checked', 'false')
      }
    })
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()
  })
})

describe('编辑合集的季绑定', () => {
  it('打开就按保存的表单预览、选中保存的候选；没改也能保存，没有删除和替换时直接保存', async () => {
    vi.mocked(previewCollectionEdit).mockResolvedValue({
      fromSavedItems: false,
      candidates: [
        candidate({
          title: '星海旅人 第一季',
          current: true,
          items: [item('第1话', 1, { status: 'keep' }), item('第2话', 2)],
          summary: { create: 1, replace: 0, remove: 0, keep: 1 },
        }),
      ],
    })
    vi.mocked(saveCollection).mockImplementation(async (id) => {
      Object.assign(serverBinding(id), { running: true })
      return collectionDetail(id)
    })
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')

    fireEvent.click(sb.getByRole('button', { name: '编辑' }))

    const form = within(sb.getByRole('region', { name: '编辑季绑定' }))
    expect(form.getByRole('textbox', { name: '合集的链接' })).toHaveValue('https://b23.tv/ss41410')
    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenCalledWith(1, {
        link: 'https://b23.tv/ss41410',
        adapter: 'bilibili',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        refresh: false,
      }),
    )
    await form.findByRole('region', { name: '预览' })
    expect(tags(form)).toEqual(['新建 1', '替换 0', '删除 0', '保留 1'])
    expect(form.getByRole('textbox', { name: '合集第几集' })).toHaveValue('1')
    await waitFor(() => expect(form.getByRole('button', { name: '保存' })).toBeEnabled())

    fireEvent.click(form.getByRole('button', { name: '保存' }))

    await waitFor(() =>
      expect(saveCollection).toHaveBeenCalledWith(1, {
        link: 'https://b23.tv/ss41410',
        adapter: 'bilibili',
        collectionKind: 'bangumi',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(await screen.findByText('已保存，正在后台补建')).toBeInTheDocument()
    await waitFor(() =>
      expect(sb.queryByRole('region', { name: '编辑季绑定' })).not.toBeInTheDocument(),
    )
    expect(await sb.findByText(/^补建中/)).toBeInTheDocument()
  })

  it('有删除或替换时先确认，逐条列出要删的绑定、说明偏移归零；正在补建时的 409 留在表单里', async () => {
    const old = { episodeNumber: 1, bindingId: 1, title: '弹幕源 1', dead: false }
    vi.mocked(previewCollectionEdit).mockResolvedValue({
      fromSavedItems: false,
      candidates: [
        candidate({
          current: true,
          items: [item('第1话 重新投稿', 1, { status: 'replace', replaces: old })],
          removed: [{ episodeNumber: 2, bindingId: 7, title: '旧的 PV', dead: true }],
          summary: { create: 0, replace: 1, remove: 1, keep: 0 },
        }),
      ],
    })
    vi.mocked(saveCollection).mockRejectedValue(new ApiError('正在补建或保存，稍后再试', 1, 409))
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')
    fireEvent.click(sb.getByRole('button', { name: '编辑' }))
    const form = within(sb.getByRole('region', { name: '编辑季绑定' }))
    await form.findByRole('region', { name: '预览' })

    expect(form.getByText('删除 1')).toHaveAttribute('data-variant', 'destructive')
    expect(previewRows(form)).toEqual([
      ['1', '第1话 重新投稿', '第 1 集 · 替换（原：弹幕源 1）'],
      ['—', '旧的 PV', '第 2 集 · 删除（没有条目对到这一集）'],
    ])
    await waitFor(() => expect(form.getByRole('button', { name: '保存' })).toBeEnabled())

    fireEvent.click(form.getByRole('button', { name: '保存' }))

    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText('第 2 集 · 旧的 PV')).toBeInTheDocument()
    expect(dialog.getByText(/默认偏移初始化/)).toBeInTheDocument()
    expect(dialog.getByText('第 1 集 · 弹幕源 1 → 第1话 重新投稿')).toBeInTheDocument()
    expect(saveCollection).not.toHaveBeenCalled()
    act(() => fireEvent.click(dialog.getByRole('button', { name: '保存' })))

    await waitFor(() => expect(saveCollection).toHaveBeenCalledOnce())
    expect(await form.findByRole('alert')).toHaveTextContent('正在补建或保存，稍后再试')

    // 取消：收起编辑，什么都不改
    fireEvent.click(form.getByRole('button', { name: '取消' }))
    await waitFor(() =>
      expect(sb.queryByRole('region', { name: '编辑季绑定' })).not.toBeInTheDocument(),
    )
    expect(sb.getByRole('button', { name: '编辑' })).toBeEnabled()
  })

  it('无链接合集（link 为 null）编辑时展示作品摘要、离线本地预览，不展示空白链接框', async () => {
    Object.assign(serverBinding(1), {
      adapter: 'dandanplay',
      link: null,
      sourceUrl: null,
      sourceLabel: '弹弹play 本篇',
    })
    vi.mocked(previewCollectionEdit).mockResolvedValue({
      fromSavedItems: true,
      candidates: [
        candidate({
          collectionKind: null,
          sourceUrl: null,
          sourceLabel: '弹弹play 本篇',
          title: '星海旅人 第一季',
          current: true,
        }),
      ],
    })
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')

    fireEvent.click(sb.getByRole('button', { name: '编辑' }))

    const form = within(sb.getByRole('region', { name: '编辑季绑定' }))
    expect(form.queryByRole('textbox', { name: '合集的链接' })).not.toBeInTheDocument()
    expect(form.getByRole('button', { name: '更换作品' })).toBeInTheDocument()
    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenCalledWith(1, {
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        refresh: false,
      }),
    )
    expect(await form.findByText(/基于已保存条目本地预览/)).toBeInTheDocument()
  })
})

describe('季绑定卡片', () => {
  it('合集 sourceUrl 为 null 时降级为纯文本不渲染坏外链', async () => {
    Object.assign(serverBinding(1), { sourceUrl: null })
    renderRoutes('/catalog/1/11')

    const sb = await card('星海旅人 第一季')
    expect(sb.queryByRole('link', { name: '星海旅人 第一季' })).not.toBeInTheDocument()
    expect(sb.getByText('星海旅人 第一季')).toBeInTheDocument()
  })
  it('合集：状态、合集、来源、集号对应、建出的绑定数、上次检查与错误、追更开关；不写完结，不请求详情', async () => {
    Object.assign(serverBinding(1), { status: 'dead', lastError: '番剧不存在、已下架或不可见' })
    renderRoutes('/catalog/1/11')

    const article = await screen.findByRole('article', { name: '星海旅人 第一季' })
    expect(article).not.toHaveClass('border-destructive/40')
    const sb = within(article)
    const deadBtn = sb.getByRole('button', { name: '失效' })
    expect(deadBtn).toBeInTheDocument()
    fireEvent.click(deadBtn)
    expect(
      await screen.findByText(
        '上次检查时合集已不存在或已下架；已经建出的绑定不受影响，追更开着时照常检查，恢复后自动变回正常',
      ),
    ).toBeInTheDocument()
    expect(sb.getByRole('link', { name: '星海旅人 第一季' })).toHaveAttribute(
      'href',
      'https://www.bilibili.com/bangumi/play/ss41410',
    )
    expect(sb.getByText('B 站番剧 ss41410')).toBeInTheDocument()
    expect(sb.getByText('合集第 1 集 = 本地第 1 集')).toBeInTheDocument()
    expect(sb.getByText('建出 1 个绑定')).toBeInTheDocument()
    expect(sb.getByText(/^上次检查 /)).toBeInTheDocument()
    const deadReason = sb.getByText('源已失效：番剧不存在、已下架或不可见')
    expect(deadReason).toHaveClass('text-muted-foreground')
    expect(sb.getByRole('switch', { name: '追更' })).toBeChecked()
    expect(sb.queryByText(/已完结/)).not.toBeInTheDocument()
    expect(getSeasonBinding).not.toHaveBeenCalled()
  })

  it('合集检查失败分层：追更开启时琥珀色提示，追更关闭时降为次要灰字历史留痕，且均无红框', async () => {
    Object.assign(serverBinding(1), {
      status: 'active',
      follow: true,
      lastError: '请求被限流',
      failedItemCount: 2,
    })
    addBinding(
      seasonBinding(2, {
        title: '已关追更合集',
        status: 'active',
        follow: false,
        lastError: '历史网络超时',
      }),
    )
    renderRoutes('/catalog/1/11')

    const followingArticle = await screen.findByRole('article', { name: '星海旅人 第一季' })
    expect(followingArticle).not.toHaveClass('border-destructive/40')
    const followingCard = within(followingArticle)
    expect(followingCard.getByText('正常')).toBeInTheDocument()
    expect(followingCard.getByText('2 项补建失败')).toHaveClass('text-amber-700')
    expect(followingCard.getByText('上次检查：请求被限流')).toHaveClass('text-amber-700')

    const unfollowedArticle = screen.getByRole('article', { name: '已关追更合集' })
    expect(unfollowedArticle).not.toHaveClass('border-destructive/40')
    expect(within(unfollowedArticle).getByText('上次检查：历史网络超时')).toHaveClass(
      'text-muted-foreground',
    )
  })

  it('文件夹：条目数、集号对应、上传时间，同样能编辑、立即补建、删除、展开条目表；没有追更和上次检查', async () => {
    addBinding(folderSeasonBinding(2, { entryCount: 12, bindingCount: 10, mappingFrom: 2 }))
    renderRoutes('/catalog/1/11')

    const sb = await card('来自新世界')
    expect(sb.getByText('上传的弹幕文件夹 · 12 个条目')).toBeInTheDocument()
    expect(sb.getByText('第 2 集 = 本地第 1 集')).toBeInTheDocument()
    expect(sb.getByText('建出 10 个绑定')).toBeInTheDocument()
    expect(sb.getByText(/^上传于 /)).toBeInTheDocument()
    for (const name of ['编辑', '立即补建', '删除', '条目表']) {
      expect(sb.getByRole('button', { name })).toBeInTheDocument()
    }
    expect(sb.queryByRole('switch')).not.toBeInTheDocument()
    expect(sb.queryByText(/检查/)).not.toBeInTheDocument()
    // 文件夹只在展开条目表时取详情
    expect(getSeasonBinding).not.toHaveBeenCalled()
  })

  it('展开条目表：逐条显示状态，上次失败的以琥珀色写出原因；没有条目、绑定还留着的槽位用黄色提示列出', async () => {
    parts[1] = {
      items: [
        item('第1话', 1, { status: 'keep' }),
        item('第2话', 2, {
          lastError: 'B 站限流，下次补建再试',
          lastErrorAt: '2026-10-05T08:00:00Z',
        }),
        item('第3话', 3, {
          status: 'replace',
          replaces: { episodeNumber: 3, bindingId: 5, title: '旧稿件', dead: true },
        }),
        item('SP', null, { status: 'unmatched', reason: '平台没有给出整数集号' }),
      ],
      emptySlots: [{ episodeNumber: 5, bindingId: 9, title: '第5话 已下架', dead: true }],
    }
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')

    fireEvent.click(sb.getByRole('button', { name: '条目表' }))

    const table = within(await sb.findByRole('table', { name: '条目表' }))
    const rows = table.getAllByRole('row').slice(1)
    expect(
      rows.map((r) =>
        within(r)
          .getAllByRole('cell')
          .map((c) => c.textContent),
      ),
    ).toEqual([
      ['1', '第1话', '第 1 集 · 已建绑定'],
      ['2', '第2话', '第 2 集 · 待补建 · 上次失败：B 站限流，下次补建再试'],
      ['3', '第3话', '第 3 集 · 待替换（原：旧稿件）'],
      ['—', 'SP', '对不上（平台没有给出整数集号）'],
    ])
    const failedCell = within(rows[1]!).getAllByRole('cell')[2]
    expect(failedCell).toHaveClass('text-amber-700')
    expect(failedCell).not.toHaveClass('text-destructive')
    const note = within(sb.getByRole('note', { name: '没有条目的槽位' }))
    expect(note.getByText('没有条目、绑定还留着（1）')).toBeInTheDocument()
    expect(note.getByText('第 5 集 · 第5话 已下架（失效）')).toBeInTheDocument()
    expect(note.getByText(/补建不会删它们；编辑并保存一次季绑定会删掉/)).toBeInTheDocument()
  })

  it('立即补建：合集开始后显示补建中并轮询；正在补建时用 toast 提示', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.mocked(backfillSeasonBinding).mockImplementation(async (id) => {
      Object.assign(serverBinding(id), { running: true })
      return serverDetail(id)
    })
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')

    fireEvent.click(sb.getByRole('button', { name: '立即补建' }))

    expect(await screen.findByText('已开始补建')).toBeInTheDocument()
    expect(await sb.findByText(/^补建中/)).toBeInTheDocument()

    vi.mocked(backfillSeasonBinding).mockRejectedValue(new ApiError('正在补建，稍后再试', 1, 409))
    fireEvent.click(sb.getByRole('button', { name: '立即补建' }))
    expect(await screen.findByText('正在补建，稍后再试')).toBeInTheDocument()
    expect(sb.queryByRole('alert')).not.toBeInTheDocument()

    Object.assign(serverBinding(1), { running: false })
    await advance(1000)
    await waitFor(() => expect(sb.queryByText(/^补建中/)).not.toBeInTheDocument())
  })

  it('立即补建：文件夹当场完成，随即刷新剧详情', async () => {
    addBinding(folderSeasonBinding(2))
    vi.mocked(backfillSeasonBinding).mockImplementation(async (id) => serverDetail(id))
    renderRoutes('/catalog/1/11')
    const sb = await card('来自新世界')
    const reloads = vi.mocked(getSeries).mock.calls.length

    fireEvent.click(sb.getByRole('button', { name: '立即补建' }))

    expect(await screen.findByText('已补建')).toBeInTheDocument()
    expect(backfillSeasonBinding).toHaveBeenCalledWith(2)
    await waitFor(() => expect(vi.mocked(getSeries).mock.calls.length).toBeGreaterThan(reloads))
  })

  it('关掉追更', async () => {
    vi.mocked(setFollow).mockImplementation(async (id, follow) => {
      Object.assign(serverBinding(id), { follow })
      return collectionDetail(id)
    })
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')

    fireEvent.click(sb.getByRole('switch', { name: '追更' }))

    await waitFor(() => expect(setFollow).toHaveBeenCalledWith(1, false))
    expect(await screen.findByText('已关闭追更')).toBeInTheDocument()
    await waitFor(() => expect(sb.getByRole('switch', { name: '追更' })).not.toBeChecked())
  })

  it.each([
    ['合集', 1, '星海旅人 第一季', '它建出的 1 个绑定会连同弹幕一起删除，无法恢复。'],
    [
      '文件夹',
      2,
      '来自新世界',
      '它建出的 1 个绑定会连同弹幕一起删除，上传的文件也一起删除，无法恢复。',
    ],
  ])('删除%s的季绑定：确认框写明建出的绑定一起删除', async (_, id, name, text) => {
    addBinding(folderSeasonBinding(2))
    vi.mocked(deleteSeasonBinding).mockResolvedValue(null)
    renderRoutes('/catalog/1/11')
    const sb = await card(name)

    fireEvent.click(sb.getByRole('button', { name: '删除' }))

    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(text)).toBeInTheDocument()
    expect(dialog.queryByRole('checkbox')).not.toBeInTheDocument()
    act(() => fireEvent.click(dialog.getByRole('button', { name: '删除' })))

    await waitFor(() => expect(deleteSeasonBinding).toHaveBeenCalledWith(id))
    expect(await screen.findByText('已删除季绑定')).toBeInTheDocument()
  })
})

describe('三层匹配与行内条目覆盖', () => {
  it('合集预览表展示 Bangumi 匹配/手动指定/已忽略标识，支持指定本季集号、输入非负整数、忽略与恢复默认，同层撞车标红并禁用保存', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.mocked(previewNewCollection).mockImplementation(async (_, form) => {
      const ovMap = new Map((form.overrides ?? []).map((o) => [o.entryKey, o]))
      const pinCounts = new Map<number, number>()
      for (const o of ovMap.values()) {
        if (o.action === 'pin') pinCounts.set(o.episode, (pinCounts.get(o.episode) ?? 0) + 1)
      }
      const makeRow = (
        entryKey: string,
        label: string,
        num: number | null,
        fallback: Partial<Item>,
      ): Item => {
        const ov = ovMap.get(entryKey)
        if (ov?.action === 'ignore') {
          return item(label, num, {
            entryKey,
            episodeNumber: null,
            status: 'ignored',
            matchSource: 'override',
          })
        }
        if (ov?.action === 'pin') {
          if ((pinCounts.get(ov.episode) ?? 0) > 1) {
            return item(label, num, {
              entryKey,
              episodeNumber: null,
              status: 'unmatched',
              matchSource: 'override',
              reason: '手动指定的集号重复',
            })
          }
          return item(label, num, {
            entryKey,
            episodeNumber: ov.episode,
            status: ov.episode <= 2 ? 'create' : 'noEpisode',
            matchSource: 'override',
          })
        }
        return item(label, num, { entryKey, ...fallback })
      }
      const hasPinConflict = [...pinCounts.values()].some((n) => n > 1)
      return {
        fromSavedItems: false,
        candidates: [
          candidate({
            collectionKind: 'MAIN',
            sourceLabel: 'Animeko 本篇',
            title: '三层匹配番',
            finished: false,
            overrides: form.overrides ?? [],
            hasPinConflict,
            items: [
              makeRow('k-bgm', '第1话', 1, {
                episodeNumber: 1,
                status: 'create',
                matchSource: 'bangumiId',
              }),
              makeRow('k-sp', 'SP 29.1', null, {
                episodeNumber: null,
                status: 'unmatched',
                matchSource: '',
                reason: '集号「29.1」不是整数',
              }),
            ],
            summary: { create: 1, replace: 0, remove: 0, keep: 0 },
          }),
        ],
      }
    })
    vi.mocked(createCollection).mockImplementation(async () => collectionDetail(1))

    const form = await openCollectionForm('https://bgm.tv/subject/400602')
    const table = within(await form.findByRole('table', { name: '预览表' }))

    // 1. 精确匹配标识清晰展示
    const rowBgm = within(table.getAllByRole('row')[1]!)
    expect(rowBgm.getByText('Bangumi 匹配')).toBeInTheDocument()

    // 2. 给 SP 行通过本季已有集快捷列表指定到第 2 集 -> 防抖触发预览并显示「手动指定」
    const rowSp = within(table.getAllByRole('row')[2]!)
    fireEvent.click(rowSp.getByRole('button', { name: /指定集号/ }))
    fireEvent.click(await screen.findByRole('button', { name: '第 2 集' }))
    await advance(600)
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenLastCalledWith(11, {
        link: 'https://bgm.tv/subject/400602',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [{ entryKey: 'k-sp', action: 'pin', episode: 2 }],
      }),
    )
    expect(await rowSp.findByText('手动指定')).toBeInTheDocument()
    expect(rowSp.getByRole('button', { name: '恢复默认' })).toBeInTheDocument()

    // 3. 把第 1 话也手动指定到第 2 集 -> 同层手动撞车，标红且禁用创建按钮
    fireEvent.click(rowBgm.getByRole('button', { name: /指定集号/ }))
    const epInput = await screen.findByRole('textbox', { name: '目标本地集号' })
    fireEvent.change(epInput, { target: { value: '2' } })
    fireEvent.click(screen.getByRole('button', { name: '确定' }))
    await advance(600)
    await waitFor(() =>
      expect(form.getByText('存在手动指定的集号重复，请调整后再保存')).toBeInTheDocument(),
    )
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()
    expect(rowBgm.getAllByRole('cell')[2]).toHaveClass('text-destructive')
    expect(rowSp.getAllByRole('cell')[2]).toHaveClass('text-destructive')

    // 4. 将第 1 话改为「忽略」，解除撞车并启用创建按钮，提交时携带 overrides
    fireEvent.click(rowBgm.getByRole('button', { name: '忽略' }))
    await advance(600)
    await waitFor(() => expect(rowBgm.getByText('已忽略')).toBeInTheDocument())
    await waitFor(() => expect(form.getByRole('button', { name: '创建' })).toBeEnabled())

    fireEvent.click(form.getByRole('button', { name: '创建' }))
    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        link: 'https://bgm.tv/subject/400602',
        collectionKind: 'MAIN',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [
          { entryKey: 'k-sp', action: 'pin', episode: 2 },
          { entryKey: 'k-bgm', action: 'ignore' },
        ],
        follow: true,
        defaultOffset: 0,
      }),
    )
  })

  it('编辑合集与文件夹回填已保存的 overrides，修改后保存带上最新 overrides', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    Object.assign(serverBinding(1), {
      overrides: [{ entryKey: 'k-sp', action: 'pin', episode: 2 }],
    })
    addBinding(
      folderSeasonBinding(2, {
        title: '来自新世界',
        overrides: [{ entryKey: 'SP', action: 'ignore' }],
      }),
    )
    vi.mocked(previewCollectionEdit).mockResolvedValue({
      fromSavedItems: true,
      candidates: [
        candidate({
          current: true,
          overrides: [{ entryKey: 'k-sp', action: 'pin', episode: 2 }],
          items: [
            item('SP', null, { entryKey: 'k-sp', episodeNumber: 2, matchSource: 'override' }),
          ],
          summary: { create: 1, replace: 0, remove: 0, keep: 0 },
        }),
      ],
    })
    vi.mocked(saveCollection).mockImplementation(async (id) => collectionDetail(id))

    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')
    fireEvent.click(sb.getByRole('button', { name: '编辑' }))
    const form = within(sb.getByRole('region', { name: '编辑季绑定' }))

    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenCalledWith(1, {
        link: 'https://b23.tv/ss41410',
        adapter: 'bilibili',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [{ entryKey: 'k-sp', action: 'pin', episode: 2 }],
        refresh: false,
      }),
    )
    const table = within(await form.findByRole('table', { name: '预览表' }))
    const row = within(table.getAllByRole('row')[1]!)
    // 点「恢复默认」清除覆盖
    fireEvent.click(row.getByRole('button', { name: '恢复默认' }))
    await advance(600)
    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenLastCalledWith(1, {
        link: 'https://b23.tv/ss41410',
        adapter: 'bilibili',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        refresh: false,
      }),
    )
    fireEvent.click(form.getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(saveCollection).toHaveBeenCalledWith(1, {
        link: 'https://b23.tv/ss41410',
        adapter: 'bilibili',
        collectionKind: 'bangumi',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )

    // 文件夹编辑：回填并修改覆盖，保存时把 overrides 传给 saveFolder
    vi.mocked(previewFolderEdit).mockResolvedValue({
      fromSavedItems: false,
      candidates: [
        candidate({
          collectionKind: null,
          title: '来自新世界',
          sourceUrl: null,
          sourceLabel: null,
          numberedByRule: true,
          current: true,
          overrides: [{ entryKey: 'SP', action: 'pin', episode: 2 }],
          items: [
            item('来自新世界 / SP', null, {
              entryKey: 'SP',
              episodeNumber: 2,
              matchSource: 'override',
            }),
          ],
          summary: { create: 1, replace: 0, remove: 0, keep: 0 },
        }),
      ],
    })
    vi.mocked(saveFolder).mockImplementation(async (id) => folderDetail(id))

    const folderCard = await card('来自新世界')
    fireEvent.click(folderCard.getByRole('button', { name: '编辑' }))
    const folderForm = within(folderCard.getByRole('region', { name: '编辑「来自新世界」' }))
    await waitFor(() =>
      expect(previewFolderEdit).toHaveBeenCalledWith(2, {
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [{ entryKey: 'SP', action: 'ignore' }],
      }),
    )
    const folderTable = within(await folderForm.findByRole('table', { name: '预览表' }))
    const folderRow = within(folderTable.getAllByRole('row')[1]!)
    fireEvent.click(folderRow.getByRole('button', { name: /指定集号/ }))
    fireEvent.click(await screen.findByRole('button', { name: '第 2 集' }))
    await advance(600)
    await waitFor(() => expect(folderForm.getByRole('button', { name: '保存' })).toBeEnabled())
    fireEvent.click(folderForm.getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(saveFolder).toHaveBeenCalledWith(
        2,
        null,
        {
          episodePatterns: defaultPatterns,
          mappingFrom: 1,
          mappingTo: 1,
          overrides: [{ entryKey: 'SP', action: 'pin', episode: 2 }],
        },
        expect.any(Function),
      ),
    )
  })

  it('详情条目表展示 Bangumi 匹配、手动指定与已忽略状态', async () => {
    parts[1] = {
      items: [
        item('第1话', 1, { status: 'keep', matchSource: 'bangumiId' }),
        item('SP', null, { status: 'keep', episodeNumber: 2, matchSource: 'override' }),
        item('预告', null, { status: 'ignored', episodeNumber: null, matchSource: 'override' }),
      ],
      emptySlots: [],
    }
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')
    fireEvent.click(sb.getByRole('button', { name: '条目表' }))

    const table = within(await sb.findByRole('table', { name: '条目表' }))
    const rows = table.getAllByRole('row').slice(1)
    expect(within(rows[0]!).getByText('Bangumi 匹配')).toBeInTheDocument()
    expect(within(rows[1]!).getByText('手动指定')).toBeInTheDocument()
    expect(within(rows[2]!).getByText('已忽略')).toBeInTheDocument()
  })

  it('编辑态存在已消失条目的过期 pin:N 时，将当前有效条目 pin:N 不误报冲突且仅提交有效覆盖', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    Object.assign(serverBinding(1), {
      overrides: [{ entryKey: 'k-stale', action: 'pin', episode: 2 }],
    })
    vi.mocked(previewCollectionEdit).mockImplementation(async (_, form) => {
      const activeOverrides = (form.overrides ?? []).filter((o) => o.entryKey === 'k-live')
      const pin = activeOverrides.find((o) => o.action === 'pin')
      return {
        fromSavedItems: true,
        candidates: [
          candidate({
            current: true,
            overrides: activeOverrides,
            hasPinConflict: false,
            items: [
              item('现存条目', null, {
                entryKey: 'k-live',
                episodeNumber: pin?.action === 'pin' ? pin.episode : null,
                status: pin ? 'create' : 'unmatched',
                matchSource: pin ? 'override' : '',
                reason: pin ? null : '认不出集号',
              }),
            ],
            summary: { create: pin ? 1 : 0, replace: 0, remove: 0, keep: 0 },
          }),
        ],
      }
    })
    vi.mocked(saveCollection).mockImplementation(async (id) => collectionDetail(id))

    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人 第一季')
    fireEvent.click(sb.getByRole('button', { name: '编辑' }))
    const form = within(sb.getByRole('region', { name: '编辑季绑定' }))

    const table = within(await form.findByRole('table', { name: '预览表' }))
    const row = within(table.getAllByRole('row')[1]!)
    fireEvent.click(row.getByRole('button', { name: /指定集号/ }))
    fireEvent.click(await screen.findByRole('button', { name: '第 2 集' }))
    await advance(600)

    expect(form.queryByText('存在手动指定的集号重复，请调整后再保存')).not.toBeInTheDocument()
    await waitFor(() => expect(form.getByRole('button', { name: '保存' })).toBeEnabled())

    fireEvent.click(form.getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(saveCollection).toHaveBeenCalledWith(1, {
        link: 'https://b23.tv/ss41410',
        adapter: 'bilibili',
        collectionKind: 'bangumi',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [{ entryKey: 'k-live', action: 'pin', episode: 2 }],
      }),
    )
  })

  it('多候选切换后把不同候选的条目 pin 到同一本地集号不产生假冲突，且创建只提交当前候选覆盖', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.mocked(previewNewCollection).mockImplementation(async (_, form) => {
      const ovByKey = new Map((form.overrides ?? []).map((o) => [o.entryKey, o]))
      const buildCand = (
        collectionKind: string,
        sourceLabel: string,
        entryKey: string,
        label: string,
      ) => {
        const ov = ovByKey.get(entryKey)
        const active = ov ? [ov] : []
        return candidate({
          collectionKind,
          sourceLabel,
          title: '多候选番',
          finished: false,
          defaultSelected: collectionKind === 'MAIN',
          overrides: active,
          hasPinConflict: false,
          items: [
            item(label, null, {
              entryKey,
              episodeNumber: ov?.action === 'pin' ? ov.episode : null,
              status: ov?.action === 'pin' ? 'create' : 'unmatched',
              matchSource: ov ? 'override' : '',
              reason: ov ? null : '认不出集号',
            }),
          ],
          summary: { create: ov?.action === 'pin' ? 1 : 0, replace: 0, remove: 0, keep: 0 },
        })
      }
      return {
        fromSavedItems: false,
        candidates: [
          buildCand('MAIN', 'Animeko 本篇', 'k-main', '本篇条目'),
          buildCand('SPECIAL', 'Animeko 特别篇', 'k-sp', '特别篇条目'),
        ],
      }
    })
    vi.mocked(createCollection).mockImplementation(async () => collectionDetail(1))

    const form = await openCollectionForm('https://bgm.tv/subject/400602')
    // 1. 先在本篇候选把 k-main pin 到第 1 集
    let table = within(await form.findByRole('table', { name: '预览表' }))
    fireEvent.click(within(table.getAllByRole('row')[1]!).getByRole('button', { name: /指定集号/ }))
    fireEvent.click(await screen.findByRole('button', { name: /^第 1 集/ }))
    await advance(600)

    // 2. 切换到特别篇候选，把 k-sp 也 pin 到第 1 集 -> 不应与本篇候选的 k-main 产生假冲突
    const choices = within(form.getByRole('radiogroup', { name: '选择要绑定的合集' }))
    fireEvent.click(choices.getByRole('radio', { name: /Animeko 特别篇/ }))
    table = within(form.getByRole('table', { name: '预览表' }))
    fireEvent.click(within(table.getAllByRole('row')[1]!).getByRole('button', { name: /指定集号/ }))
    fireEvent.click(await screen.findByRole('button', { name: /^第 1 集/ }))
    await advance(600)

    expect(form.queryByText('存在手动指定的集号重复，请调整后再保存')).not.toBeInTheDocument()
    await waitFor(() => expect(form.getByRole('button', { name: '创建' })).toBeEnabled())

    fireEvent.click(form.getByRole('button', { name: '创建' }))
    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        link: 'https://bgm.tv/subject/400602',
        collectionKind: 'SPECIAL',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [{ entryKey: 'k-sp', action: 'pin', episode: 1 }],
        follow: true,
        defaultOffset: 0,
      }),
    )
  })
})

/** 一季的存档：第 1、2 集各一个子目录（第 1 集有两份快照），一个认不出集号的 SP，一份说明 */
const archive = [
  '星海旅人/1/20120930.xml',
  '星海旅人/1/560685.xml',
  '星海旅人/2/20121007.xml',
  '星海旅人/SP/20121231.xml',
  '星海旅人/README.html',
].map(picked)

/** picked() 的文件内容的 SHA-256 */
const hash = '663ddd7a0a8adf83c191605743fa3a973fc2677385fd902292b30113f258e37e'

/** 存档的条目与哈希：后端按"文件夹名 / 条目名称"认集号，名称本身不带文件夹名 */
const archiveEntries = [
  { label: '1', sha256s: [hash, hash] },
  { label: '2', sha256s: [hash] },
  { label: 'SP', sha256s: [hash] },
]

/** 存档按条目派生的预览：第 1、2 集新建，SP 对不上；条目名称由后端给出 */
const archivePreview = {
  fromSavedItems: false,
  candidates: [
    candidate({
      collectionKind: null,
      title: '星海旅人',
      sourceUrl: null,
      sourceLabel: null,
      finished: false,
      numberedByRule: true,
      items: [
        item('1', 1, { status: 'alreadyBound' }),
        item('2', 2),
        item('SP', null, { status: 'unmatched', reason: '认不出集号' }),
      ],
      summary: { create: 2, replace: 0, remove: 0, keep: 0 },
    }),
  ],
}

/** 在 form 里选中文件夹（添加的表单要先取到默认的集号规则才显示选择框） */
async function pickFolder(form: ReturnType<typeof within>, files: File[]) {
  fireEvent.change(await form.findByLabelText('选择弹幕文件夹'), { target: { files } })
}

/** 在季面板上展开"上传弹幕文件夹" */
async function openFolderForm() {
  renderRoutes('/catalog/1/11')
  fireEvent.click(await screen.findByRole('button', { name: '上传弹幕文件夹' }))
  return within(await screen.findByRole('region', { name: '上传弹幕文件夹' }))
}

describe('上传弹幕文件夹', () => {
  it('选文件夹后按条目的哈希预览；上传时带上文件并显示进度，成功后收起、刷新剧详情', async () => {
    vi.mocked(previewNewFolder).mockResolvedValue(archivePreview)
    const done = deferred<FolderSeasonBindingDetail>()
    let progress: ((p: number) => void) | undefined
    vi.mocked(createFolder).mockImplementation((_, __, ___, onProgress) => {
      progress = onProgress
      return done.promise
    })
    const form = await openFolderForm()
    // 还没选文件夹：没有集号规则，不能上传
    expect(await form.findByLabelText('选择弹幕文件夹')).toBeInTheDocument()
    expect(form.queryByRole('group', { name: '集号规则' })).not.toBeInTheDocument()
    expect(await form.findByRole('button', { name: '上传' })).toBeDisabled()

    await pickFolder(form, archive)

    expect(
      await form.findByText('已选：星海旅人（3 个条目，忽略了 1 份不支持的文件）'),
    ).toBeInTheDocument()
    await waitFor(() =>
      expect(previewNewFolder).toHaveBeenCalledWith(11, {
        folder: '星海旅人',
        entries: archiveEntries,
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
    // 集号对应预填 1 = 1
    expect(form.getByRole('textbox', { name: '第几集' })).toHaveValue('1')
    expect(form.getByRole('group', { name: '集号规则' })).toBeInTheDocument()
    await form.findByRole('region', { name: '预览' })
    expect(previewRows(form)).toEqual([
      ['1', '1', '第 1 集 · 跳过：已有同源绑定'],
      ['2', '2', '第 2 集 · 新建'],
      ['—', 'SP', '对不上（认不出集号）'],
    ])
    await waitFor(() => expect(form.getByRole('button', { name: '上传' })).toBeEnabled())

    fireEvent.click(form.getByRole('button', { name: '上传' }))

    await waitFor(() => expect(createFolder).toHaveBeenCalledOnce())
    const [seasonId, files, rules] = vi.mocked(createFolder).mock.calls[0]!
    expect(seasonId).toBe(11)
    expect(files.map((f) => f.webkitRelativePath)).toEqual([
      '星海旅人/1/560685.xml',
      '星海旅人/1/20120930.xml',
      '星海旅人/2/20121007.xml',
      '星海旅人/SP/20121231.xml',
    ])
    expect(rules).toEqual({ episodePatterns: defaultPatterns, mappingFrom: 1, mappingTo: 1 })
    act(() => progress!(0.5))
    expect(await form.findByText('上传中 50%')).toBeInTheDocument()
    expect(form.getByRole('progressbar', { name: '上传进度' })).toBeInTheDocument()
    // 上传进行中不能取消
    expect(form.getByRole('button', { name: '取消' })).toBeDisabled()
    act(() => progress!(1))
    expect(await form.findByText(/^正在保存/)).toBeInTheDocument()

    const reloads = vi.mocked(getSeries).mock.calls.length
    const sb = addBinding(folderSeasonBinding(2, { title: '星海旅人', bindingCount: 1 }))
    done.resolve(folderDetail(sb.id))

    expect(await screen.findByText('已上传「星海旅人」，建出 1 个绑定')).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: '上传弹幕文件夹' })).not.toBeInTheDocument(),
    )
    await waitFor(() => expect(vi.mocked(getSeries).mock.calls.length).toBeGreaterThan(reloads))
    expect(await card('星海旅人')).toBeTruthy()
  })

  it('文件夹的结构不对时直接提示，不预览', async () => {
    const form = await openFolderForm()

    await pickFolder(form, [picked('10月/星海旅人/1/20120930.xml')])

    expect(
      await form.findByText(
        '目录最多两层（文件夹 / 子目录 / 文件），这份文件超出了：10月/星海旅人/1/20120930.xml',
      ),
    ).toBeInTheDocument()
    expect(previewNewFolder).not.toHaveBeenCalled()
  })

  it('仅保留选择文件夹入口；浏览器不提供目录路径时给出不支持提示', async () => {
    const form = await openFolderForm()
    expect(form.queryByLabelText('选择多份弹幕 XML 文件')).not.toBeInTheDocument()

    await pickFolder(form, [new File(['<i></i>'], '1.xml', { type: 'text/xml' })])

    expect(
      await form.findByText(
        '当前浏览器不支持选择文件夹，请改用桌面浏览器按季上传，或进入单集上传弹幕文件',
      ),
    ).toBeInTheDocument()
    expect(previewNewFolder).not.toHaveBeenCalled()
  })

  it('上传失败：提示留在表单里，预览不变，可以再点一次', async () => {
    vi.mocked(previewNewFolder).mockResolvedValue(archivePreview)
    vi.mocked(createFolder).mockRejectedValue(
      new ApiError('认不出弹幕文件：星海旅人/1/560685.xml', 1, 422),
    )
    const form = await openFolderForm()
    await pickFolder(form, archive)
    await form.findByRole('region', { name: '预览' })
    await waitFor(() => expect(form.getByRole('button', { name: '上传' })).toBeEnabled())

    fireEvent.click(form.getByRole('button', { name: '上传' }))

    expect(await form.findByRole('alert')).toHaveTextContent(
      '认不出弹幕文件：星海旅人/1/560685.xml',
    )
    expect(form.getByRole('table', { name: '预览表' })).toBeInTheDocument()
    fireEvent.click(form.getByRole('button', { name: '上传' }))
    await waitFor(() => expect(createFolder).toHaveBeenCalledTimes(2))
  })

  it('按 settings.danmakuFile.extensions 过滤文件夹中的弹幕文件', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        danmakuFile: { ...settings().danmakuFile, extensions: ['.xml', '.ass'] },
      }),
    )
    vi.mocked(previewNewFolder).mockResolvedValue(archivePreview)
    const form = await openFolderForm()

    await pickFolder(form, [
      picked('星海旅人/1/ep1.ass'),
      picked('星海旅人/2/ep2.xml'),
      picked('星海旅人/README.txt'),
    ])

    expect(
      await form.findByText('已选：星海旅人（2 个条目，忽略了 1 份不支持的文件）'),
    ).toBeInTheDocument()
  })
})

describe('编辑文件夹的季绑定', () => {
  it('打开就按保存的条目预览，不换文件夹时只发集号规则、集号对应；换了文件夹带上文件夹和条目预览，保存时上传', async () => {
    addBinding(folderSeasonBinding(2, { title: '星海旅人' }))
    vi.mocked(previewFolderEdit).mockResolvedValue({
      fromSavedItems: false,
      candidates: [{ ...archivePreview.candidates[0]!, current: true }],
    })
    vi.mocked(saveFolder).mockImplementation(async (id) => folderDetail(id))
    renderRoutes('/catalog/1/11')
    const sb = await card('星海旅人')

    fireEvent.click(sb.getByRole('button', { name: '编辑' }))

    const form = within(sb.getByRole('region', { name: '编辑「星海旅人」' }))
    expect(form.getByText('换文件夹（不换就只改集号规则、集号对应）')).toBeInTheDocument()
    await waitFor(() =>
      expect(previewFolderEdit).toHaveBeenCalledWith(2, {
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
    await form.findByRole('region', { name: '预览' })
    await waitFor(() => expect(form.getByRole('button', { name: '保存' })).toBeEnabled())

    // 没改也能保存（保存时删掉没有条目的槽位）
    fireEvent.click(form.getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(saveFolder).toHaveBeenCalledWith(
        2,
        null,
        { episodePatterns: defaultPatterns, mappingFrom: 1, mappingTo: 1 },
        expect.any(Function),
      ),
    )
    expect(await screen.findByText('已保存「星海旅人」')).toBeInTheDocument()
    await waitFor(() =>
      expect(sb.queryByRole('region', { name: '编辑「星海旅人」' })).not.toBeInTheDocument(),
    )

    // 再编辑一次，换文件夹
    fireEvent.click(sb.getByRole('button', { name: '编辑' }))
    const again = within(sb.getByRole('region', { name: '编辑「星海旅人」' }))
    await again.findByRole('region', { name: '预览' })
    await pickFolder(
      again,
      archive.map((f) => picked(f.webkitRelativePath.replace('星海旅人', '星海旅人 v2'))),
    )

    await waitFor(() =>
      expect(previewFolderEdit).toHaveBeenLastCalledWith(2, {
        folder: '星海旅人 v2',
        entries: archiveEntries,
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
    await waitFor(() => expect(again.getByRole('button', { name: '保存' })).toBeEnabled())
    fireEvent.click(again.getByRole('button', { name: '保存' }))
    await waitFor(() => expect(saveFolder).toHaveBeenCalledTimes(2))
    const [, files] = vi.mocked(saveFolder).mock.calls[1]!
    expect(files).toHaveLength(4)
    expect(files?.[0]?.webkitRelativePath).toBe('星海旅人 v2/1/560685.xml')
  })
})

it('剧列表：追更中的剧带标记，可以只看追更中', async () => {
  renderRoutes('/catalog')
  const list = within(await screen.findByRole('complementary'))
  expect(await list.findByText('2 部')).toBeInTheDocument()
  expect(
    within(list.getByRole('link', { name: /星海旅人/ })).getByRole('img', { name: '追更中' }),
  ).toBeInTheDocument()
  expect(
    within(list.getByRole('link', { name: /长夜灯塔/ })).queryByRole('img', { name: '追更中' }),
  ).not.toBeInTheDocument()

  fireEvent.click(list.getByRole('button', { name: '筛选条件' }))
  const toggle = await screen.findByRole('checkbox', { name: '只看追更中' })
  fireEvent.click(toggle)

  expect(toggle).toBeChecked()
  expect(list.getByText('1 / 2 部')).toBeInTheDocument()
  expect(list.queryByRole('link', { name: /长夜灯塔/ })).not.toBeInTheDocument()

  fireEvent.click(toggle)
  expect(list.getByRole('link', { name: /长夜灯塔/ })).toBeInTheDocument()
})

describe('合集的季绑定批量重新拉取', () => {
  it('文件夹季绑定与尚未建出远端绑定的合集季绑定不显示组合按钮；仅归属本季绑定的远端绑定参与计数', async () => {
    // 季绑定 1 在集 110 有 1 个正常绑定，再在集 111 追加 1 个失效绑定，以及 1 个其他季绑定与 1 个手动绑定
    season().seasonBindings.push(
      seasonBinding(2, { title: '空合集季绑定', bindingCount: 0 }),
      folderSeasonBinding(3, { title: '弹幕文件夹' }),
    )
    season().episodes[1]!.bindings.push(
      binding(10, { seasonBindingId: 1, status: 'dead', title: '失效槽位' }),
      binding(11, { seasonBindingId: null, status: 'dead', title: '手动失效绑定' }),
    )

    renderRoutes('/catalog/1/11')

    // 0 绑定合集季绑定与文件夹季绑定不显示重新拉取组合按钮
    const emptyCard = await card('空合集季绑定')
    expect(emptyCard.queryByRole('button', { name: '重新拉取' })).not.toBeInTheDocument()
    expect(emptyCard.queryByRole('button', { name: '更多重新拉取操作' })).not.toBeInTheDocument()

    const folderCard = await card('弹幕文件夹')
    expect(folderCard.queryByRole('button', { name: '重新拉取' })).not.toBeInTheDocument()
    expect(folderCard.queryByRole('button', { name: '更多重新拉取操作' })).not.toBeInTheDocument()

    // 季绑定 1 精确统计到 2 个远端绑定（含 1 个失效），不包含手动失效绑定
    const sbCard = await card('星海旅人 第一季')
    fireEvent.click(sbCard.getByRole('button', { name: '更多重新拉取操作' }))
    expect(await screen.findByRole('menuitem', { name: '仅重试失效绑定（1）' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: '清空后重新拉取（2）' })).toBeInTheDocument()
  })

  it('无失效绑定时隐藏「仅重试失效绑定」；主按钮直发增量重拉，清空后重新拉取经风险确认框触发', async () => {
    vi.mocked(refetchSeasonBinding)
      .mockResolvedValueOnce({ queued: 1, running: true })
      .mockResolvedValueOnce({ queued: 1, running: true })

    renderRoutes('/catalog/1/11')
    const sbCard = await card('星海旅人 第一季')

    // 无失效绑定时隐藏「仅重试失效绑定」
    fireEvent.click(sbCard.getByRole('button', { name: '更多重新拉取操作' }))
    expect(await screen.findByRole('menuitem', { name: '清空后重新拉取（1）' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: /仅重试失效绑定/ })).not.toBeInTheDocument()

    // 点击「清空后重新拉取（1）」打开风险确认框，取消不发请求
    fireEvent.click(screen.getByRole('menuitem', { name: '清空后重新拉取（1）' }))
    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(/1 个远端绑定/)).toBeInTheDocument()
    expect(
      dialog.getByText(/单条拉取失败时保留该绑定原有弹幕，不删除绑定也不改动偏移/),
    ).toBeInTheDocument()
    fireEvent.click(dialog.getByRole('button', { name: '取消' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(refetchSeasonBinding).not.toHaveBeenCalled()

    // 主按钮一键无确认框直发增量重拉
    fireEvent.click(sbCard.getByRole('button', { name: '重新拉取' }))
    await waitFor(() =>
      expect(refetchSeasonBinding).toHaveBeenCalledWith(1, { scope: 'all', clear: false }),
    )
    expect(await screen.findByText('已在后台开始重新拉取 1 个远端绑定')).toBeInTheDocument()

    // 确认清空后重新拉取
    fireEvent.click(sbCard.getByRole('button', { name: '更多重新拉取操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '清空后重新拉取（1）' }))
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: '清空并重新拉取',
      }),
    )
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    await waitFor(() =>
      expect(refetchSeasonBinding).toHaveBeenCalledWith(1, { scope: 'all', clear: true }),
    )
    expect(await screen.findByText('已在后台开始清空并重新拉取 1 个远端绑定')).toBeInTheDocument()
  })

  it('存在失效绑定时可无确认框触发「仅重试失效绑定」；queued=0 时给出 info 提示', async () => {
    season().episodes[0]!.bindings[0]!.status = 'dead'
    vi.mocked(refetchSeasonBinding)
      .mockResolvedValueOnce({ queued: 1, running: true })
      .mockResolvedValueOnce({ queued: 0, running: false })

    renderRoutes('/catalog/1/11')
    const sbCard = await card('星海旅人 第一季')

    fireEvent.click(sbCard.getByRole('button', { name: '更多重新拉取操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '仅重试失效绑定（1）' }))

    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    await waitFor(() =>
      expect(refetchSeasonBinding).toHaveBeenCalledWith(1, { scope: 'dead', clear: false }),
    )
    expect(await screen.findByText('已在后台开始重新拉取 1 个远端绑定')).toBeInTheDocument()

    fireEvent.click(sbCard.getByRole('button', { name: '重新拉取' }))
    expect(await screen.findByText('这个季绑定没有可重新拉取的远端绑定')).toBeInTheDocument()
  })

  it('触发成功与 409 冲突均进入「重新拉取中 Ns」轮询态，禁用组合按钮但不阻塞编辑/补建/删除，结束后自动刷新剧详情', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.mocked(refetchSeasonBinding).mockImplementationOnce(async (id) => {
      Object.assign(serverBinding(id), { refetching: true })
      return { queued: 1, running: true }
    })

    renderRoutes('/catalog/1/11')
    const sbCard = await card('星海旅人 第一季')

    fireEvent.click(sbCard.getByRole('button', { name: '重新拉取' }))
    expect(await sbCard.findByText(/^重新拉取中/)).toBeInTheDocument()
    await advance(2000)
    expect(sbCard.getByText('重新拉取中 2s')).toBeInTheDocument()

    // 组合按钮禁用，但编辑、立即补建、删除均不阻塞
    expect(sbCard.getByRole('button', { name: '重新拉取' })).toBeDisabled()
    expect(sbCard.getByRole('button', { name: '更多重新拉取操作' })).toBeDisabled()
    expect(sbCard.getByRole('button', { name: '编辑' })).toBeEnabled()
    expect(sbCard.getByRole('button', { name: '立即补建' })).toBeEnabled()
    expect(sbCard.getByRole('button', { name: '删除' })).toBeEnabled()

    // 轮询结束（refetching -> false）后停止展示并自动刷新剧详情
    const reloadsBefore = vi.mocked(getSeries).mock.calls.length
    Object.assign(serverBinding(1), { refetching: false })
    await advance(1000)
    await waitFor(() => expect(sbCard.queryByText(/^重新拉取中/)).not.toBeInTheDocument())
    await waitFor(() =>
      expect(vi.mocked(getSeries).mock.calls.length).toBeGreaterThan(reloadsBefore),
    )
    expect(sbCard.getByRole('button', { name: '重新拉取' })).toBeEnabled()

    // 另一标签页已在拉取导致 409 冲突：弹 toast 并立刻拉取详情进入轮询态
    vi.mocked(refetchSeasonBinding).mockImplementationOnce(async (id) => {
      Object.assign(serverBinding(id), { refetching: true })
      throw new ApiError('这个季绑定正在批量重新拉取', 1, 409)
    })
    fireEvent.click(sbCard.getByRole('button', { name: '重新拉取' }))
    expect(await screen.findByText('这个季绑定正在批量重新拉取')).toBeInTheDocument()
    expect(await sbCard.findByText(/^重新拉取中/)).toBeInTheDocument()
    expect(sbCard.queryByRole('alert')).not.toBeInTheDocument()

    Object.assign(serverBinding(1), { refetching: false })
    await advance(1000)
    await waitFor(() => expect(sbCard.queryByText(/^重新拉取中/)).not.toBeInTheDocument())
  })

  it('进入页面时若后端已处于 refetching=true（如刷新浏览器或跨页返回），自动恢复展示重新拉取中与轮询；手机窄屏同样外露组合按钮', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    mockViewport('mobile')
    Object.assign(serverBinding(1), { refetching: true })

    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('tab', { name: '整季绑定' }))

    const sbCard = await card('星海旅人 第一季')
    expect(await sbCard.findByText(/^重新拉取中/)).toBeInTheDocument()
    expect(sbCard.getByRole('button', { name: '重新拉取' })).toBeDisabled()
    expect(sbCard.getByRole('button', { name: '更多重新拉取操作' })).toBeDisabled()

    Object.assign(serverBinding(1), { refetching: false })
    await advance(1000)
    await waitFor(() => expect(sbCard.queryByText(/^重新拉取中/)).not.toBeInTheDocument())
    expect(sbCard.getByRole('button', { name: '重新拉取' })).toBeEnabled()
  })

  it('补建结束刷新剧详情时若刚好衔接进入批量重新拉取，仍能继续轮询直至重拉结束不卡死', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    Object.assign(serverBinding(1), { running: true, refetching: false })
    renderRoutes('/catalog/1/11')

    const sbCard = await card('星海旅人 第一季')
    expect(await sbCard.findByText(/^补建中/)).toBeInTheDocument()

    // 详情轮询观察到补建结束，触发 reloadSeries()；在剧详情返回前后台刚好开始了批量重新拉取
    Object.assign(serverBinding(1), { running: false, refetching: false })
    vi.mocked(getSeries).mockImplementationOnce(async () => {
      Object.assign(serverBinding(1), { running: false, refetching: true })
      return structuredClone(all[0]!)
    })
    await advance(1000)

    // 应自动切换到「重新拉取中」并持续轮询，而非停滞
    expect(await sbCard.findByText(/^重新拉取中/)).toBeInTheDocument()
    expect(sbCard.getByRole('button', { name: '重新拉取' })).toBeDisabled()

    Object.assign(serverBinding(1), { running: false, refetching: false })
    await advance(1000)
    await waitFor(() => expect(sbCard.queryByText(/^重新拉取中/)).not.toBeInTheDocument())
    expect(sbCard.getByRole('button', { name: '重新拉取' })).toBeEnabled()
  })
})
