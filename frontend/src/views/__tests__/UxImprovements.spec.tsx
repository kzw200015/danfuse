import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  binding,
  card,
  defaultPatterns,
  fileBinding,
  lighthouse,
  mockCatalog,
  mockRootLayout,
  mockSyncRuns,
  renderRoutes,
  seasonBinding,
  settings,
  syncRun,
} from '@/__tests__/utils'
import {
  deleteBindingFile,
  listBindingDanmaku,
  listBindingFiles,
  updateBinding,
} from '@/api/bindings'
import {
  batchCreateBlockedWords,
  createBlockedWord,
  deleteBlockedWord,
  listBlockedWords,
  testBlockedWord,
} from '@/api/blocked-words'
import {
  getDefaultEpisodePatterns,
  getSeasonBinding,
  previewCollectionEdit,
  previewNewCollection,
  refetchSeasonBinding,
  updateSeasonBindingOffset,
} from '@/api/season-bindings'
import type { SeriesDetail } from '@/api/series'
import { checkSourceAuth, getSettings } from '@/api/settings'
import { triggerSync } from '@/api/sync'

vi.mock('@/api/bindings')
vi.mock('@/api/blocked-words')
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
        seasonBindings: [
          seasonBinding(1, {
            finished: true,
            failedItemCount: 1,
            defaultOffset: 1.5,
          }),
        ],
        episodes: [
          {
            id: 110,
            number: 1,
            title: '启程',
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [
              binding(1, {
                offset: -5,
                lastError: '远端超时',
                fetchAttemptedAt: '2026-10-06T09:00:00Z',
              }),
              fileBinding(2, { title: '手传弹幕' }),
            ],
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
  vi.mocked(listBlockedWords).mockResolvedValue([])
})

describe('体验优化端到端交互', () => {
  it('目录搜索与筛选同步到 URL，可移除条件胶囊，空目录提供前往同步页按钮', async () => {
    const { router } = renderRoutes('/catalog?filter=failures&sort=unbound')
    const aside = within(await screen.findByRole('complementary'))

    expect(await aside.findByText('1 / 2 部')).toBeInTheDocument()
    expect(aside.getByRole('link', { name: /星海旅人/ })).toBeInTheDocument()
    expect(aside.getByText('1 失败')).toBeInTheDocument()

    fireEvent.click(aside.getByRole('button', { name: '移除筛选 有补建/检查失败' }))
    await waitFor(() => expect(router.state.location.search).toBe('?sort=unbound'))
    expect(await aside.findByText('2 部')).toBeInTheDocument()

    // 空目录显示直达同步页按钮
    all = []
    renderRoutes('/catalog')
    expect(await screen.findByRole('link', { name: '前往同步页' })).toHaveAttribute('href', '/sync')
  })

  it('单集面板上一集 / 下一集按钮与 Alt+ArrowDown 快捷键切换', async () => {
    const { router } = renderRoutes('/catalog/1/11/110')
    expect(await screen.findByRole('heading', { name: '第 1 集启程' })).toBeInTheDocument()

    fireEvent.keyDown(window, { key: 'ArrowDown', altKey: true })
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/111'))
    expect(await screen.findByRole('heading', { name: '第 2 集重逢' })).toBeInTheDocument()
  })

  it('合集表单：修改链接未重新预览时禁用保存；编辑态默认本地预览，点刷新合集触发 refresh=true', async () => {
    vi.mocked(previewCollectionEdit).mockImplementation(async (_id, form) => ({
      fromSavedItems: !form.refresh,
      candidates: [
        {
          collectionKind: 'bangumi',
          title: '星海旅人 第一季',
          sourceUrl: 'https://www.bilibili.com/bangumi/play/ss41410',
          sourceLabel: 'B 站番剧 ss41410',
          finished: true,
          numberedByRule: false,
          current: true,
          defaultSelected: true,
          items: [
            {
              entryKey: 'k1',
              label: '第1话',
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
    }))

    renderRoutes('/catalog/1/11')
    const sbCard = await card('星海旅人 第一季')
    expect(sbCard.getByText('已完结')).toBeInTheDocument()
    expect(sbCard.getByText('1 项补建失败')).toBeInTheDocument()
    expect(sbCard.getByText('默认偏移 1.5 秒')).toBeInTheDocument()

    fireEvent.click(sbCard.getByRole('button', { name: '编辑' }))
    const form = within(sbCard.getByRole('region', { name: '编辑季绑定' }))
    await form.findByRole('region', { name: '预览' })
    expect(previewCollectionEdit).toHaveBeenCalledWith(
      1,
      expect.objectContaining({ refresh: false }),
    )

    // 初始展示基于已保存条目的本地预览提示
    expect(form.getByText(/基于已保存条目本地预览/)).toBeInTheDocument()

    // 点击刷新合集 -> refresh: true，刷新完成后不再标注本地预览
    fireEvent.click(form.getByRole('button', { name: '刷新合集' }))
    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenCalledWith(
        1,
        expect.objectContaining({ refresh: true }),
      ),
    )
    await waitFor(() => expect(form.queryByText(/基于已保存条目本地预览/)).not.toBeInTheDocument())

    // 修改链接未重新预览 -> 保存禁用并提示
    fireEvent.change(form.getByRole('textbox', { name: '合集的链接' }), {
      target: { value: 'https://b23.tv/ss99999' },
    })
    expect(form.getByRole('button', { name: '保存' })).toBeDisabled()
    expect(form.getByText(/链接已修改/)).toBeInTheDocument()
  })

  it('季绑定批量偏移与按季绑定批量重新拉取', async () => {
    all[0]!.seasons[0]!.episodes[0]!.bindings[0]!.seasonBindingId = 1
    vi.mocked(getSeasonBinding).mockResolvedValue({
      ...seasonBinding(1, { defaultOffset: 3 }),
      items: [],
      emptySlots: [],
    })
    vi.mocked(updateSeasonBindingOffset).mockResolvedValue({
      ...seasonBinding(1, { defaultOffset: 3 }),
      items: [],
      emptySlots: [],
    })
    vi.mocked(refetchSeasonBinding).mockResolvedValue({ queued: 1, running: true })

    renderRoutes('/catalog/1/11')
    const sbCard = await card('星海旅人 第一季')
    fireEvent.click(sbCard.getByRole('button', { name: '批量偏移' }))
    const input = await screen.findByRole('textbox', { name: '批量偏移（秒）' })
    fireEvent.change(input, { target: { value: '3' } })
    fireEvent.click(screen.getByRole('button', { name: '应用' }))

    await waitFor(() =>
      expect(updateSeasonBindingOffset).toHaveBeenCalledWith(1, {
        mode: 'set',
        value: 3,
        updateDefault: true,
        applyToSlots: true,
      }),
    )

    // 季绑定卡片上直接批量重新拉取（季面板顶部不再有旧入口）
    expect(screen.queryByRole('button', { name: '批量重新拉取' })).not.toBeInTheDocument()
    fireEvent.click(sbCard.getByRole('button', { name: '重新拉取' }))
    await waitFor(() =>
      expect(refetchSeasonBinding).toHaveBeenCalledWith(1, { scope: 'all', clear: false }),
    )
  })

  it('季绑定条目表与空槽的集号可点击直达单集面板', async () => {
    vi.mocked(getSeasonBinding).mockResolvedValue({
      ...seasonBinding(1),
      items: [
        {
          entryKey: 'k1',
          label: '第1话',
          number: 1,
          episodeNumber: 1,
          status: 'keep',
          matchSource: 'auto',
          reason: null,
          replaces: null,
          lastError: null,
          lastErrorAt: null,
        },
      ],
      emptySlots: [{ episodeNumber: 2, bindingId: 9, title: '旧源', dead: false }],
    })
    const { router } = renderRoutes('/catalog/1/11')
    const sbCard = await card('星海旅人 第一季')
    fireEvent.click(sbCard.getByRole('button', { name: '条目表' }))

    const note = await sbCard.findByRole('note', { name: '没有条目的槽位' })
    fireEvent.click(within(note).getByRole('link', { name: '第 2 集' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/catalog/1/11/111'))
  })

  it('绑定卡片：失败原因、偏移方向键步进与 Esc、独立文件改标题与删单份文件', async () => {
    vi.mocked(updateBinding).mockImplementation(async (id, patch) => {
      const b = all[0]!.seasons[0]!.episodes[0]!.bindings.find((x) => x.id === id)!
      Object.assign(b, patch)
      return b
    })
    vi.mocked(listBindingFiles).mockResolvedValue([
      { id: 10, name: 'a.xml', size: 100, uploadedAt: '2026-10-05T08:00:00Z' },
      { id: 11, name: 'b.xml', size: 200, uploadedAt: '2026-10-05T08:00:00Z' },
    ])
    vi.mocked(deleteBindingFile).mockResolvedValue(fileBinding(2, { danmakuCount: 1500 }))

    renderRoutes('/catalog/1/11/110')
    const remote = await card('弹幕源 1')
    expect(remote.getByText('上次拉取失败：远端超时')).toBeInTheDocument()

    // 偏移方向键步进 + Esc 撤销
    const offsetInput = remote.getByRole('textbox', { name: '偏移（秒）' })
    fireEvent.focus(offsetInput)
    fireEvent.keyDown(offsetInput, { key: 'ArrowUp' })
    expect(offsetInput).toHaveValue('-4')
    fireEvent.keyDown(offsetInput, { key: 'ArrowDown', shiftKey: true })
    expect(offsetInput).toHaveValue('-4.1')
    fireEvent.keyDown(offsetInput, { key: 'Escape' })
    expect(offsetInput).toHaveValue('-5')

    // 独立文件绑定改标题
    const fileCard = await card('手传弹幕')
    fireEvent.click(fileCard.getByRole('button', { name: '修改标题' }))
    const titleInput = fileCard.getByRole('textbox', { name: '绑定标题' })
    fireEvent.change(titleInput, { target: { value: '精校字幕组弹幕' } })
    fireEvent.click(fileCard.getByRole('button', { name: '保存标题' }))
    await waitFor(() => expect(updateBinding).toHaveBeenCalledWith(2, { title: '精校字幕组弹幕' }))

    // 删除单份文件
    fireEvent.click(fileCard.getByRole('button', { name: '弹幕文件 · 2 份' }))
    fireEvent.click(await screen.findByRole('button', { name: '删除文件 a.xml' }))
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: '删除并重新解析',
      }),
    )
    await waitFor(() => expect(deleteBindingFile).toHaveBeenCalledWith(2, 10))
  })

  it('查看弹幕弹窗：关键词搜索、本地时间与跳过标注、对轴计算应用、快捷屏蔽', async () => {
    vi.mocked(listBindingDanmaku).mockResolvedValue({
      items: [
        { timeMs: 2_000, mode: 1, color: 0xffffff, text: '前排' },
        { timeMs: 90_000, mode: 1, color: 0xffffff, text: 'OP 开始' },
      ],
      next: null,
    })
    vi.mocked(updateBinding).mockImplementation(async (id, patch) => {
      const b = all[0]!.seasons[0]!.episodes[0]!.bindings.find((x) => x.id === id)!
      if (patch.offset !== undefined) b.offset = patch.offset
      return b
    })
    vi.mocked(createBlockedWord).mockResolvedValue({
      id: 99,
      kind: 'keyword',
      pattern: '前排',
      createdAt: '2026-10-05T08:00:00Z',
    })

    renderRoutes('/catalog/1/11/110')
    const remote = await card('弹幕源 1')
    fireEvent.click(remote.getByRole('button', { name: '弹幕 1,234 条' }))

    const dialog = within(await screen.findByRole('dialog'))
    expect(await dialog.findByText('OP 开始')).toBeInTheDocument()
    // 偏移 -5s，timeMs=2s -> 本地时间 -3s，应标注播放时跳过
    expect(dialog.getByText('播放时跳过')).toBeInTheDocument()

    // 关键词搜索
    const search = dialog.getByRole('textbox', { name: '搜索弹幕正文' })
    fireEvent.change(search, { target: { value: 'OP' } })
    fireEvent.keyDown(search, { key: 'Enter' })
    await waitFor(() => expect(listBindingDanmaku).toHaveBeenCalledWith(1, null, undefined, 'OP'))

    // 设为对轴参考并应用偏移
    const alignButtons = dialog.getAllByRole('button', { name: '设为对轴参考' })
    fireEvent.click(alignButtons[1]!)
    const targetInput = dialog.getByRole('textbox', { name: '目标本地时间' })
    fireEvent.change(targetInput, { target: { value: '1:20' } })
    fireEvent.click(dialog.getByRole('button', { name: '应用偏移' }))
    await waitFor(() => expect(updateBinding).toHaveBeenCalledWith(1, { offset: -10 }))

    // 快捷屏蔽
    const blockButtons = dialog.getAllByRole('button', { name: '快捷屏蔽' })
    fireEvent.click(blockButtons[0]!)
    await waitFor(() => expect(createBlockedWord).toHaveBeenCalledWith('keyword', '前排'))
  })

  it('设置页：切换深色模式持久化与按需检测源凭据', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        sources: [
          {
            id: 'bilibili',
            name: 'B 站',
            capabilities: { link: true, collectionLink: true, search: false },
            auth: { configured: true, checkable: true },
          },
        ],
      }),
    )
    vi.mocked(checkSourceAuth).mockResolvedValue({
      configured: true,
      health: 'valid',
      detail: '凭据有效',
      checkedAt: '2026-10-06T10:00:00Z',
      checkable: true,
    })

    renderRoutes('/catalog')
    fireEvent.click(await screen.findByRole('link', { name: '设置' }))
    await screen.findByRole('heading', { level: 1, name: '设置' })
    const page = within(screen.getByRole('main'))

    fireEvent.click(await page.findByRole('button', { name: '深色' }))
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    expect(localStorage.getItem('theme')).toBe('dark')

    fireEvent.click(page.getByRole('button', { name: '检测凭据' }))
    await waitFor(() => expect(checkSourceAuth).toHaveBeenCalledWith('bilibili'))
    expect(await page.findByText('有效')).toBeInTheDocument()
  })

  it('设置页屏蔽词：批量导入、按集试测与删除撤销', async () => {
    vi.mocked(listBlockedWords).mockResolvedValue([
      { id: 1, kind: 'keyword', pattern: '剧透', createdAt: '2026-10-05T08:00:00Z' },
    ])
    vi.mocked(batchCreateBlockedWords).mockResolvedValue({ created: 2, skipped: 1, items: [] })
    vi.mocked(testBlockedWord).mockResolvedValue({
      total: 100,
      matched: 2,
      samples: [{ timeMs: 12_000, text: '剧透警告' }],
    })
    vi.mocked(deleteBlockedWord).mockResolvedValue(null)
    vi.mocked(createBlockedWord).mockResolvedValue({
      id: 2,
      kind: 'keyword',
      pattern: '剧透',
      createdAt: '2026-10-05T08:00:00Z',
    })

    renderRoutes('/settings?episode=110#blocked-words')
    await screen.findByRole('heading', { level: 1, name: '设置' })
    const page = within(screen.getByRole('main'))

    // 按集试测（预填集 ID 110）
    fireEvent.change(page.getByRole('textbox', { name: '屏蔽词' }), {
      target: { value: '剧透' },
    })
    expect(page.getByRole('textbox', { name: '试测集 ID' })).toHaveValue('110')
    fireEvent.click(page.getByRole('button', { name: '开始试测' }))
    await waitFor(() => expect(testBlockedWord).toHaveBeenCalledWith('keyword', '剧透', 110))
    expect(await page.findByText('剧透警告')).toBeInTheDocument()

    // 展开批量导入
    fireEvent.click(page.getByRole('button', { name: '批量添加' }))
    fireEvent.change(page.getByRole('textbox', { name: '批量屏蔽词' }), {
      target: { value: '词一\n词二\n词一' },
    })
    fireEvent.click(page.getByRole('button', { name: /导入 3 条/ }))
    await waitFor(() =>
      expect(batchCreateBlockedWords).toHaveBeenCalledWith([
        { kind: 'keyword', pattern: '词一' },
        { kind: 'keyword', pattern: '词二' },
        { kind: 'keyword', pattern: '词一' },
      ]),
    )

    // 删除 + 撤销
    fireEvent.click(page.getByRole('button', { name: '删除屏蔽词 剧透' }))
    const undoBtn = await screen.findByRole('button', { name: '撤销' })
    fireEvent.click(undoBtn)
    await waitFor(() => expect(createBlockedWord).toHaveBeenCalledWith('keyword', '剧透'))
  })

  it('同步页：触发同步后自动切换到新记录，警告支持关键词过滤', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        catalogSource: {
          kind: 'jellyfin',
          url: 'http://jf:8096',
          publicUrl: '',
          libraries: ['番剧'],
          listTimeoutMs: 120_000,
          posterTimeoutMs: 30_000,
          apiKeyConfigured: true,
        },
      }),
    )
    const server = mockSyncRuns()
    server.runs = [
      syncRun(1, {
        warningCount: 2,
        warnings: ['跳过：剧 A 缺少集号', '跳过：电影 B 无 TMDB'],
      }),
    ]
    vi.mocked(triggerSync).mockImplementation(async () => {
      server.runs.unshift(syncRun(2, { status: 'running', finishedAt: null }))
      return { id: 2 }
    })

    const { router } = renderRoutes('/sync?run=1')
    expect(await screen.findByText('跳过：剧 A 缺少集号')).toBeInTheDocument()

    // 警告过滤
    fireEvent.change(screen.getByRole('textbox', { name: '筛选警告' }), {
      target: { value: '电影 B' },
    })
    expect(screen.queryByText('跳过：剧 A 缺少集号')).not.toBeInTheDocument()
    expect(screen.getByText('跳过：电影 B 无 TMDB')).toBeInTheDocument()

    // 触发同步自动切到 ?run=2
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: '立即同步' }))
    })
    await waitFor(() => expect(router.state.location.search).toBe('?run=2'))
  })

  it('新建合集表单：未完结默认开启追更，支持默认偏移并随提交传入', async () => {
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [
        {
          collectionKind: 'bangumi',
          title: '连载新番',
          sourceUrl: null,
          sourceLabel: 'B 站番剧 ss1',
          finished: false,
          numberedByRule: false,
          current: false,
          defaultSelected: true,
          items: [
            {
              entryKey: 'k1',
              label: '第1话',
              number: 1,
              episodeNumber: 1,
              status: 'create',
              matchSource: 'auto',
              reason: null,
              replaces: null,
            },
          ],
          removed: [],
          overrides: [],
          hasPinConflict: false,
          summary: { create: 1, replace: 0, remove: 0, keep: 0 },
        },
      ],
    })
    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('button', { name: '绑定合集' }))
    const form = within(await screen.findByRole('region', { name: '绑定合集' }))
    fireEvent.change(await form.findByRole('textbox', { name: '合集的链接' }), {
      target: { value: 'ss1' },
    })
    fireEvent.click(form.getByRole('button', { name: '预览' }))
    await form.findByRole('region', { name: '预览' })
    expect(form.getByRole('switch', { name: '开启追更' })).toBeChecked()
    expect(form.getByRole('textbox', { name: '默认偏移（秒）' })).toHaveValue('0')
  })

  it('偏移输入框按 Esc 撤销恢复原值，不触发保存请求', async () => {
    vi.mocked(updateBinding).mockClear()
    renderRoutes('/catalog/1/11/110')
    const [input] = await screen.findAllByRole('textbox', { name: '偏移（秒）' })
    if (!input) throw new Error('未找到偏移输入框')
    expect(input).toHaveValue('-5')
    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: '15' } })
    expect(input).toHaveValue('15')

    fireEvent.keyDown(input, { key: 'Escape' })
    expect(input).toHaveValue('-5')
    expect(updateBinding).not.toHaveBeenCalled()
  })

  it('对轴参考保留毫秒精度：刚点定位时预填不产生截断偏移且禁用应用，修改后才计算新偏移', async () => {
    vi.mocked(listBindingDanmaku).mockResolvedValue({
      items: [{ timeMs: 281, mode: 1, color: 0xffffff, text: '5' }],
      next: null,
    })
    vi.mocked(updateBinding).mockImplementation(async (id, patch) => {
      const b = all[0]!.seasons[0]!.episodes[0]!.bindings.find((x) => x.id === id)!
      if (patch.offset !== undefined) b.offset = patch.offset
      return b
    })

    renderRoutes('/catalog/1/11/110')
    // 文件绑定 2 的初始偏移为 0
    const fileCard = await card('手传弹幕')
    fireEvent.click(fileCard.getByRole('button', { name: /弹幕 .* 条/ }))

    const dialog = within(await screen.findByRole('dialog'))
    expect(await dialog.findByText('5')).toBeInTheDocument()

    fireEvent.click(dialog.getByRole('button', { name: '设为对轴参考' }))
    const targetInput = dialog.getByRole('textbox', { name: '目标本地时间' })
    expect(targetInput).toHaveValue('0:00.281')
    expect(dialog.queryByText(/→ 偏移/)).not.toBeInTheDocument()
    expect(dialog.getByRole('button', { name: '应用偏移' })).toBeDisabled()

    fireEvent.change(targetInput, { target: { value: '0:05.281' } })
    expect(dialog.getByText(/→ 偏移/)).toHaveTextContent('→ 偏移 5 秒')
    const applyBtn = dialog.getByRole('button', { name: '应用偏移' })
    expect(applyBtn).toBeEnabled()
    fireEvent.click(applyBtn)
    await waitFor(() => expect(updateBinding).toHaveBeenCalledWith(2, { offset: 5 }))
  })
})
