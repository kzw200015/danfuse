import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  binding,
  card,
  defaultPatterns,
  deferred,
  mockCatalog,
  mockRootLayout,
  renderRoutes,
  seasonBinding,
  settings,
} from '@/__tests__/utils'
import { createTargetBinding, type Binding } from '@/api/bindings'
import { ApiError } from '@/api/request'
import {
  createCollection,
  getDefaultEpisodePatterns,
  previewCollectionEdit,
  previewNewCollection,
  saveCollection,
  type Candidate,
  type CollectionSeasonBindingDetail,
} from '@/api/season-bindings'
import type { SeriesDetail } from '@/api/series'
import { getSettings, type SourceSettings } from '@/api/settings'
import { listSourceWorkEpisodes, resolveSourceLink, searchSourceWorks } from '@/api/sources'

vi.mock('@/api/bindings')
vi.mock('@/api/season-bindings')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sources')
vi.mock('@/api/sync')

const animekoSource: SourceSettings = {
  id: 'animeko',
  name: 'Animeko',
  capabilities: { link: true, collectionLink: true, search: false },
  auth: null,
}

const dandanConfigured: SourceSettings = {
  id: 'dandanplay',
  name: '弹弹play',
  capabilities: { link: false, collectionLink: true, search: true },
  auth: { configured: true, health: 'valid', checkable: true },
}

const dandanUnconfigured: SourceSettings = {
  id: 'dandanplay',
  name: '弹弹play',
  capabilities: { link: false, collectionLink: true, search: true },
  auth: { configured: false, detail: '需要配置 AppId 和 AppSecret', checkable: true },
}

const extraSearchSource: SourceSettings = {
  id: 'extra-search',
  name: '测试可搜源',
  capabilities: { link: false, collectionLink: true, search: true },
  auth: null,
}

function frierenSeries(): SeriesDetail {
  return {
    id: 1,
    type: 'tv',
    title: '葬送的芙莉莲',
    originalTitle: '葬送のフリーレン',
    year: 2023,
    premiereDate: '2023-09-29',
    tmdbId: 209867,
    posterHash: null,
    sourceLink: null,
    seasons: [
      {
        id: 11,
        number: 1,
        title: null,
        bangumiSubjectId: 400602,
        seasonBindings: [],
        episodes: [
          {
            id: 110,
            number: 1,
            title: '冒险的终点',
            duration: 1420,
            bangumiEpisodeId: 1227087,
            bindings: [],
          },
        ],
      },
    ],
  }
}

function makeCandidate(over: Partial<Candidate> = {}): Candidate {
  return {
    collectionKind: 'MAIN',
    title: '葬送的芙莉莲',
    sourceUrl: null,
    sourceLabel: '弹弹play 本篇',
    finished: true,
    numberedByRule: false,
    current: false,
    defaultSelected: true,
    items: [
      {
        entryKey: '{"animeId":17617,"episodeId":176170001}',
        label: '第1话 冒险的终点',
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
    ...over,
  }
}

function makeDetail(
  over: Partial<CollectionSeasonBindingDetail> = {},
): CollectionSeasonBindingDetail {
  return {
    ...seasonBinding(1, {
      adapter: 'dandanplay',
      link: null,
      sourceUrl: null,
      sourceLabel: '弹弹play 本篇',
      title: '葬送的芙莉莲',
      running: true,
      ...over,
    }),
    items: [],
    emptySlots: [],
  }
}

let all: SeriesDetail[]

beforeEach(() => {
  vi.clearAllMocks()
  all = [frierenSeries()]
  mockRootLayout()
  mockCatalog(() => all)
  vi.mocked(getDefaultEpisodePatterns).mockResolvedValue({ episodePatterns: defaultPatterns })
  vi.mocked(getSettings).mockResolvedValue(settings({ sources: [animekoSource, dandanConfigured] }))
})

describe('未配置凭据源的隐藏与平滑降级', () => {
  beforeEach(() => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({ sources: [animekoSource, dandanUnconfigured] }),
    )
  })

  it('未配置弹弹play 凭据时，季面板与集面板不显示搜索源切换，季面板从 Bangumi 绑定保持一键直达', async () => {
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [makeCandidate({ sourceLabel: 'Animeko 本篇' })],
    })
    renderRoutes('/catalog/1/11')

    // 季面板：点「从 Bangumi 绑定」不弹菜单，直接打开合集表单并预填链接
    fireEvent.click(await screen.findByRole('button', { name: '从 Bangumi 绑定' }))
    const seasonForm = within(await screen.findByRole('region', { name: '绑定合集' }))
    expect(seasonForm.queryByRole('tab', { name: '搜索源' })).not.toBeInTheDocument()
    expect(await seasonForm.findByRole('textbox', { name: '合集的链接' })).toHaveValue(
      'https://bgm.tv/subject/400602',
    )
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenCalledWith(11, {
        link: 'https://bgm.tv/subject/400602',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )

    // 集面板：打开「绑定链接」不显示搜索源切换
    fireEvent.click(screen.getByRole('link', { name: /冒险的终点/ }))
    fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
    const epForm = within(await screen.findByRole('region', { name: '绑定链接' }))
    expect(epForm.queryByRole('tab', { name: '搜索源' })).not.toBeInTheDocument()
  })
})

describe('季面板：搜索源无链接绑定与编辑更换作品', () => {
  it('预填剧名、支持一键切原名搜索、选作品预览并创建无链接季绑定', async () => {
    vi.mocked(searchSourceWorks).mockResolvedValue({
      items: [
        {
          workId: '17617',
          title: '葬送的芙莉莲',
          type: 'TV动画',
          episodeCount: 28,
          startDate: '2023-09-29',
        },
      ],
    })
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [makeCandidate()],
    })
    vi.mocked(createCollection).mockResolvedValue(makeDetail())

    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('button', { name: '绑定合集' }))
    const form = within(await screen.findByRole('region', { name: '绑定合集' }))

    // 切到「搜索源」：单源免选并标明来源名，预填剧名，提供「用原名搜索」
    fireEvent.click(await form.findByRole('tab', { name: '搜索源' }))
    expect(form.getByText('搜索源：弹弹play')).toBeInTheDocument()
    const input = form.getByRole('textbox', { name: '搜索关键词' })
    expect(input).toHaveValue('葬送的芙莉莲')

    // 点「用原名搜索」立刻切换关键词并发起搜索
    fireEvent.click(form.getByRole('button', { name: '用原名搜索' }))
    expect(input).toHaveValue('葬送のフリーレン')
    await waitFor(() =>
      expect(searchSourceWorks).toHaveBeenCalledWith('dandanplay', '葬送のフリーレン'),
    )

    // 点选搜索结果进入合集预览（不带 link，带 adapter + workId）
    const workBtn = await form.findByRole('button', { name: /葬送的芙莉莲.*TV动画.*28 集/ })
    fireEvent.click(workBtn)
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenCalledWith(11, {
        adapter: 'dandanplay',
        workId: '17617',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )

    // 创建时提交 adapter + workId（无 link）
    await form.findByRole('region', { name: '预览' })
    fireEvent.click(form.getByRole('button', { name: '创建' }))
    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        adapter: 'dandanplay',
        workId: '17617',
        collectionKind: 'MAIN',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        follow: false,
        defaultOffset: 0,
      }),
    )
  })

  it('多个可用可搜源时展示源选择器并可切换搜索源', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({ sources: [animekoSource, dandanConfigured, extraSearchSource] }),
    )
    vi.mocked(searchSourceWorks).mockResolvedValue({ items: [] })

    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('button', { name: '绑定合集' }))
    const form = within(await screen.findByRole('region', { name: '绑定合集' }))
    fireEvent.click(await form.findByRole('tab', { name: '搜索源' }))

    const group = within(form.getByRole('group', { name: '选择搜索源' }))
    fireEvent.click(group.getByRole('button', { name: '测试可搜源' }))
    fireEvent.click(form.getByRole('button', { name: '搜索' }))

    await waitFor(() =>
      expect(searchSourceWorks).toHaveBeenCalledWith('extra-search', '葬送的芙莉莲'),
    )
  })

  it('编辑无链接季绑定可点击更换作品重新搜索并保存', async () => {
    all[0]!.seasons[0]!.seasonBindings = [
      seasonBinding(1, {
        adapter: 'dandanplay',
        link: null,
        sourceUrl: null,
        sourceLabel: '弹弹play 本篇',
        title: '旧作品',
      }),
    ]
    vi.mocked(previewCollectionEdit).mockImplementation(async (_id, form) => ({
      fromSavedItems: !form.workId,
      candidates: [
        makeCandidate({
          title: form.workId === '18000' ? '新作品' : '旧作品',
          current: !form.workId,
        }),
      ],
    }))
    vi.mocked(searchSourceWorks).mockResolvedValue({
      items: [{ workId: '18000', title: '新作品', type: 'TV动画', episodeCount: 12 }],
    })
    vi.mocked(saveCollection).mockResolvedValue(makeDetail({ title: '新作品' }))

    renderRoutes('/catalog/1/11')
    const sb = await card('旧作品')
    fireEvent.click(sb.getByRole('button', { name: '编辑' }))
    const form = within(sb.getByRole('region', { name: '编辑季绑定' }))

    // 初始展示作品摘要与更换作品，不展示空链接框
    expect(form.queryByRole('textbox', { name: '合集的链接' })).not.toBeInTheDocument()
    await form.findByText(/基于已保存条目本地预览/)

    // 点更换作品 -> 搜索 -> 选中新作品 -> 预览并保存
    fireEvent.click(form.getByRole('button', { name: '更换作品' }))
    fireEvent.click(form.getByRole('button', { name: '搜索' }))
    fireEvent.click(await form.findByRole('button', { name: /新作品/ }))

    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenLastCalledWith(1, {
        adapter: 'dandanplay',
        workId: '18000',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        refresh: false,
      }),
    )
    fireEvent.click(await form.findByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(saveCollection).toHaveBeenCalledWith(1, {
        adapter: 'dandanplay',
        workId: '18000',
        collectionKind: 'MAIN',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
  })

  it('预览后切到搜索源或点击更换作品时，不发多余请求且旧候选区立即清空', async () => {
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [makeCandidate({ title: '已预览合集', sourceLabel: 'Animeko 本篇' })],
    })
    vi.mocked(searchSourceWorks).mockResolvedValue({
      items: [{ workId: '17617', title: '搜索作品A', type: 'TV动画', episodeCount: 12 }],
    })

    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('button', { name: '绑定合集' }))
    const form = within(await screen.findByRole('region', { name: '绑定合集' }))

    // 先在粘贴链接模式预览出候选
    fireEvent.change(await form.findByRole('textbox', { name: '合集的链接' }), {
      target: { value: 'https://bgm.tv/subject/400602' },
    })
    fireEvent.click(form.getByRole('button', { name: '预览' }))
    expect(await form.findByText('已预览合集')).toBeInTheDocument()
    expect(previewNewCollection).toHaveBeenCalledTimes(1)

    // 切到「搜索源」：input 为 null，旧候选立即清空且不再发预览请求
    fireEvent.click(form.getByRole('tab', { name: '搜索源' }))
    expect(form.queryByText('已预览合集')).not.toBeInTheDocument()
    expect(form.queryByRole('region', { name: '预览' })).not.toBeInTheDocument()
    expect(previewNewCollection).toHaveBeenCalledTimes(1)

    // 搜索并选作品，预览后再点「更换作品」：旧候选立即清空且不再发多余预览请求
    fireEvent.click(form.getByRole('button', { name: '搜索' }))
    fireEvent.click(await form.findByRole('button', { name: /搜索作品A/ }))
    expect(await form.findByText('已预览合集')).toBeInTheDocument()
    expect(previewNewCollection).toHaveBeenCalledTimes(2)

    fireEvent.click(form.getByRole('button', { name: '更换作品' }))
    expect(form.queryByText('已预览合集')).not.toBeInTheDocument()
    expect(form.queryByRole('region', { name: '预览' })).not.toBeInTheDocument()
    expect(previewNewCollection).toHaveBeenCalledTimes(2)
  })

  it('编辑无链接季绑定选新作品后点「保持原作品」，完整恢复原有的条目覆盖', async () => {
    const savedOverride = {
      entryKey: '{"animeId":17617,"episodeId":176170001}',
      action: 'ignore' as const,
    }
    all[0]!.seasons[0]!.seasonBindings = [
      seasonBinding(1, {
        adapter: 'dandanplay',
        link: null,
        sourceUrl: null,
        sourceLabel: '弹弹play 本篇',
        title: '旧作品',
        overrides: [savedOverride],
      }),
    ]
    vi.mocked(previewCollectionEdit).mockImplementation(async (_id, form) => ({
      fromSavedItems: !form.workId,
      candidates: [
        makeCandidate({
          title: form.workId === '18000' ? '新作品' : '旧作品',
          current: !form.workId,
          overrides: form.overrides ?? [],
        }),
      ],
    }))
    vi.mocked(searchSourceWorks).mockResolvedValue({
      items: [{ workId: '18000', title: '新作品', type: 'TV动画', episodeCount: 12 }],
    })
    vi.mocked(saveCollection).mockResolvedValue(makeDetail({ title: '旧作品' }))

    renderRoutes('/catalog/1/11')
    const sb = await card('旧作品')
    fireEvent.click(sb.getByRole('button', { name: '编辑' }))
    const form = within(sb.getByRole('region', { name: '编辑季绑定' }))

    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenCalledWith(1, {
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [savedOverride],
        refresh: false,
      }),
    )

    // 更换作品并选中新作品（会清空 overrides）
    fireEvent.click(form.getByRole('button', { name: '更换作品' }))
    expect(form.queryByRole('region', { name: '预览' })).not.toBeInTheDocument()
    expect(previewCollectionEdit).toHaveBeenCalledTimes(1)

    fireEvent.click(form.getByRole('button', { name: '搜索' }))
    fireEvent.click(await form.findByRole('button', { name: /新作品/ }))
    await waitFor(() =>
      expect(previewCollectionEdit).toHaveBeenLastCalledWith(1, {
        adapter: 'dandanplay',
        workId: '18000',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        refresh: false,
      }),
    )

    // 点「保持原作品」：恢复原有的 savedOverride，复用本表单原作品预览缓存（不重复请求），保存时带上它
    fireEvent.click(form.getByRole('button', { name: '保持原作品' }))
    expect(await form.findByText(/基于已保存条目本地预览/)).toBeInTheDocument()
    expect(previewCollectionEdit).toHaveBeenCalledTimes(2)

    fireEvent.click(await form.findByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(saveCollection).toHaveBeenCalledWith(1, {
        collectionKind: 'MAIN',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        overrides: [savedOverride],
      }),
    )
  })
})

describe('季面板：Bangumi 多源消歧与快捷菜单', () => {
  it('粘贴 bgm.tv/subject/{id} 返回多源时展示二选一，切源时不残留旧源候选', async () => {
    const dandanDeferred = deferred<Awaited<ReturnType<typeof previewNewCollection>>>()
    vi.mocked(previewNewCollection).mockImplementation(async (_seasonId, form) => {
      if (!form.adapter) {
        return {
          fromSavedItems: false,
          candidates: [],
          adapters: [
            { id: 'animeko', name: 'Animeko' },
            { id: 'dandanplay', name: '弹弹play' },
          ],
        }
      }
      if (form.adapter === 'animeko') {
        return {
          fromSavedItems: false,
          candidates: [
            makeCandidate({
              title: 'Animeko 芙莉莲',
              sourceLabel: 'Animeko 本篇',
              finished: false,
            }),
          ],
        }
      }
      return dandanDeferred.promise
    })
    vi.mocked(createCollection).mockResolvedValue(
      makeDetail({ link: 'https://bgm.tv/subject/400602' }),
    )

    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('button', { name: '绑定合集' }))
    const form = within(await screen.findByRole('region', { name: '绑定合集' }))

    fireEvent.change(await form.findByRole('textbox', { name: '合集的链接' }), {
      target: { value: 'https://bgm.tv/subject/400602' },
    })
    fireEvent.click(form.getByRole('button', { name: '预览' }))

    // 后端返回 adapters：展示来源选择器，创建按钮禁用
    const chooser = within(await form.findByRole('group', { name: '选择弹幕源' }))
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()

    // 选 Animeko：仅发 1 次带 adapter 的预览请求，绝不携带旧空 adapter 多发请求
    expect(previewNewCollection).toHaveBeenCalledTimes(1)
    fireEvent.click(chooser.getByRole('button', { name: 'Animeko' }))
    expect(await form.findByText('Animeko 芙莉莲')).toBeInTheDocument()
    expect(previewNewCollection).toHaveBeenCalledTimes(2)
    expect(previewNewCollection).toHaveBeenNthCalledWith(2, 11, {
      link: 'https://bgm.tv/subject/400602',
      adapter: 'animeko',
      episodePatterns: defaultPatterns,
      mappingFrom: 1,
      mappingTo: 1,
    })

    // 切到弹弹play：新预览返回前不得残留 Animeko 的旧候选，且只发 1 次带 dandanplay 的请求
    fireEvent.click(chooser.getByRole('button', { name: '弹弹play' }))
    expect(form.queryByText('Animeko 芙莉莲')).not.toBeInTheDocument()
    expect(form.getByRole('button', { name: '创建' })).toBeDisabled()
    expect(previewNewCollection).toHaveBeenCalledTimes(3)
    expect(previewNewCollection).toHaveBeenNthCalledWith(3, 11, {
      link: 'https://bgm.tv/subject/400602',
      adapter: 'dandanplay',
      episodePatterns: defaultPatterns,
      mappingFrom: 1,
      mappingTo: 1,
    })

    // 弹弹play 预览返回后展示并可创建
    dandanDeferred.resolve({
      fromSavedItems: false,
      candidates: [makeCandidate({ title: '弹弹play 芙莉莲', sourceLabel: '弹弹play 本篇' })],
    })
    expect(await form.findByText('弹弹play 芙莉莲')).toBeInTheDocument()
    fireEvent.click(form.getByRole('button', { name: '创建' }))
    await waitFor(() =>
      expect(createCollection).toHaveBeenCalledWith(11, {
        link: 'https://bgm.tv/subject/400602',
        adapter: 'dandanplay',
        collectionKind: 'MAIN',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
        follow: false,
        defaultOffset: 0,
      }),
    )
  })

  it('季面板配置了弹弹play 时，点「从 Bangumi 绑定」弹出多源菜单并直达所选源预览', async () => {
    vi.mocked(previewNewCollection).mockResolvedValue({
      fromSavedItems: false,
      candidates: [makeCandidate({ title: '弹弹play 芙莉莲' })],
    })
    renderRoutes('/catalog/1/11')

    fireEvent.click(await screen.findByRole('button', { name: '从 Bangumi 绑定' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '弹弹play' }))

    const form = within(await screen.findByRole('region', { name: '绑定合集' }))
    expect(await form.findByRole('textbox', { name: '合集的链接' })).toHaveValue(
      'https://bgm.tv/subject/400602',
    )
    await waitFor(() =>
      expect(previewNewCollection).toHaveBeenCalledWith(11, {
        link: 'https://bgm.tv/subject/400602',
        adapter: 'dandanplay',
        episodePatterns: defaultPatterns,
        mappingFrom: 1,
        mappingTo: 1,
      }),
    )
  })
})

describe('集面板：搜索源展开分集点选绑定与单集 Bangumi 不受干扰', () => {
  it('搜索作品、展开本篇/特别篇分集，点选分集触发结构化绑定并展示进度与错误', async () => {
    vi.mocked(searchSourceWorks).mockResolvedValue({
      items: [{ workId: '17617', title: '葬送的芙莉莲', type: 'TV动画', episodeCount: 28 }],
    })
    vi.mocked(listSourceWorkEpisodes).mockResolvedValue({
      items: [
        {
          group: 'MAIN',
          groupLabel: '本篇',
          episodeNumber: '1',
          title: '第1话 冒险的终点',
          target: '17617:176170001',
        },
        {
          group: 'SPECIAL',
          groupLabel: '特别篇',
          episodeNumber: 'S1',
          title: '番外篇',
          target: '17617:176170901',
        },
      ],
    })
    const pendingBind = deferred<Binding>()
    vi.mocked(createTargetBinding)
      .mockRejectedValueOnce(new ApiError('这一集已经绑定过这个弹幕源', 1, 409))
      .mockReturnValueOnce(pendingBind.promise)

    renderRoutes('/catalog/1/11/110')
    fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
    const form = within(await screen.findByRole('region', { name: '绑定链接' }))

    fireEvent.click(form.getByRole('tab', { name: '搜索源' }))
    expect(form.getByRole('textbox', { name: '搜索关键词' })).toHaveValue('葬送的芙莉莲')
    fireEvent.click(form.getByRole('button', { name: '搜索' }))
    fireEvent.click(await form.findByRole('button', { name: /葬送的芙莉莲/ }))

    await waitFor(() => expect(listSourceWorkEpisodes).toHaveBeenCalledWith('dandanplay', '17617'))
    expect(await form.findByText('本篇')).toBeInTheDocument()
    expect(form.getByText('特别篇')).toBeInTheDocument()

    // 首次点击遇到 409 冲突提示
    fireEvent.click(form.getByRole('button', { name: /1.*第1话 冒险的终点/ }))
    await waitFor(() =>
      expect(createTargetBinding).toHaveBeenCalledWith(110, 'dandanplay', '17617:176170001'),
    )
    expect(await form.findByRole('alert')).toHaveTextContent('这一集已经绑定过这个弹幕源')

    // 再次点击展示「拉取中 Xs」进度，成功后收起表单
    fireEvent.click(form.getByRole('button', { name: /S1.*番外篇/ }))
    expect(await form.findByText(/拉取中 \d+s/)).toBeInTheDocument()

    pendingBind.resolve(
      binding(9, {
        adapter: 'dandanplay',
        sourceUrl: null,
        sourceLabel: '弹弹play 176170901',
        title: '番外篇',
      }),
    )
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: '绑定链接' })).not.toBeInTheDocument(),
    )
  })

  it('单集「从 Bangumi 绑定」仍单步直达粘贴链接模式，不受弹弹play 干扰', async () => {
    renderRoutes('/catalog/1/11/110')

    fireEvent.click(await screen.findByRole('button', { name: '从 Bangumi 绑定' }))
    const form = within(await screen.findByRole('region', { name: '绑定链接' }))
    expect(form.getByRole('textbox', { name: '弹幕源链接' })).toHaveValue(
      'https://bgm.tv/ep/1227087',
    )
  })

  it('多可搜源返回相同 workId 时，切换搜索源会清空已展开分集与错误态', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({ sources: [animekoSource, dandanConfigured, extraSearchSource] }),
    )
    vi.mocked(searchSourceWorks).mockImplementation(async (sourceId) => ({
      items: [
        {
          workId: '100',
          title: sourceId === 'dandanplay' ? '弹弹源作品' : '扩展源作品',
          type: 'TV动画',
          episodeCount: 12,
        },
      ],
    }))
    vi.mocked(listSourceWorkEpisodes).mockImplementation(async (sourceId) => ({
      items: [
        {
          group: 'MAIN',
          groupLabel: '本篇',
          episodeNumber: '1',
          title: sourceId === 'dandanplay' ? '弹弹分集1' : '扩展分集1',
          target: `${sourceId}:1`,
        },
      ],
    }))
    vi.mocked(createTargetBinding).mockRejectedValueOnce(
      new ApiError('这一集已经绑定过这个弹幕源', 1, 409),
    )

    renderRoutes('/catalog/1/11/110')
    fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
    const form = within(await screen.findByRole('region', { name: '绑定链接' }))
    fireEvent.click(form.getByRole('tab', { name: '搜索源' }))

    // 在弹弹play 中搜索并展开 workId=100，触发一次绑定错误
    fireEvent.click(form.getByRole('button', { name: '搜索' }))
    fireEvent.click(await form.findByRole('button', { name: /弹弹源作品/ }))
    fireEvent.click(await form.findByRole('button', { name: /1.*弹弹分集1/ }))
    expect(await form.findByRole('alert')).toHaveTextContent('这一集已经绑定过这个弹幕源')
    expect(listSourceWorkEpisodes).toHaveBeenCalledTimes(1)

    // 切换到「测试可搜源」：清空错误态与展开态，重新搜索出相同 workId=100 时不得自动展开
    const group = within(form.getByRole('group', { name: '选择搜索源' }))
    fireEvent.click(group.getByRole('button', { name: '测试可搜源' }))
    expect(form.queryByRole('alert')).not.toBeInTheDocument()

    fireEvent.click(form.getByRole('button', { name: '搜索' }))
    const extraWorkBtn = await form.findByRole('button', { name: /扩展源作品/ })
    expect(extraWorkBtn).toHaveAttribute('aria-pressed', 'false')
    expect(form.queryByText('弹弹分集1')).not.toBeInTheDocument()
    expect(form.queryByText('扩展分集1')).not.toBeInTheDocument()
    expect(listSourceWorkEpisodes).toHaveBeenCalledTimes(1)
  })

  it('动画疯优先预填原名并提供译名切换；切源时自动同步默认关键词但保留用户手输内容', async () => {
    const bahamutSource: SourceSettings = {
      id: 'bahamut',
      name: '动画疯',
      capabilities: { link: true, collectionLink: true, search: true },
      auth: null,
    }
    vi.mocked(getSettings).mockResolvedValue(
      settings({ sources: [bahamutSource, dandanConfigured] }),
    )
    vi.mocked(searchSourceWorks).mockResolvedValue({ items: [] })

    renderRoutes('/catalog/1/11/110')
    fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
    const form = within(await screen.findByRole('region', { name: '绑定链接' }))
    fireEvent.click(form.getByRole('tab', { name: '搜索源' }))

    // 动画疯在首个位置：默认预填原名，按钮显示「用译名搜索」
    const input = form.getByRole('textbox', { name: '搜索关键词' })
    expect(input).toHaveValue('葬送のフリーレン')
    expect(form.getByRole('button', { name: '用译名搜索' })).toBeInTheDocument()

    // 搜索无结果时提示可尝试使用译名搜索
    fireEvent.click(form.getByRole('button', { name: '搜索' }))
    await waitFor(() =>
      expect(searchSourceWorks).toHaveBeenCalledWith('bahamut', '葬送のフリーレン'),
    )
    expect(await form.findByText(/使用译名搜索/)).toBeInTheDocument()

    // 切到弹弹play：未手工改词时自动切回译名
    const group = within(form.getByRole('group', { name: '选择搜索源' }))
    fireEvent.click(group.getByRole('button', { name: '弹弹play' }))
    expect(input).toHaveValue('葬送的芙莉莲')
    expect(form.getByRole('button', { name: '用原名搜索' })).toBeInTheDocument()

    // 用户手工输入自定义词后切回动画疯：保留手输内容不被覆盖
    fireEvent.change(input, { target: { value: '芙莉蓮' } })
    fireEvent.click(group.getByRole('button', { name: '动画疯' }))
    expect(input).toHaveValue('芙莉蓮')
  })
})

function movieWithBangumi(bangumiSubjectId: number | null = 400999): SeriesDetail {
  return {
    id: 2,
    type: 'movie',
    title: '铃芽之旅',
    originalTitle: 'すずめの戸締まり',
    year: 2022,
    premiereDate: '2022-11-11',
    tmdbId: 916224,
    posterHash: null,
    sourceLink: null,
    seasons: [
      {
        id: 20,
        number: 1,
        title: null,
        bangumiSubjectId,
        seasonBindings: [],
        episodes: [
          {
            id: 200,
            number: 1,
            title: null,
            duration: 7300,
            bangumiEpisodeId: null,
            bindings: [],
          },
        ],
      },
    ],
  }
}

describe('集面板作品/合集链接展开与电影 Bangumi 快捷绑定', () => {
  it('仅存在 collectionLink 源（无 link 能力）时仍显示粘贴链接入口并可展开作品链接绑定', async () => {
    vi.mocked(getSettings).mockResolvedValue(settings({ sources: [dandanConfigured] }))
    vi.mocked(resolveSourceLink).mockResolvedValue({
      kind: 'collection',
      adapter: 'dandanplay',
      adapterName: '弹弹play',
      title: '铃芽之旅',
      groups: [
        {
          group: 'MAIN',
          groupLabel: '本篇',
          items: [{ episodeNumber: '1', title: '剧场版正片', target: '17617:176170001' }],
        },
      ],
    })
    const created = binding(30, {
      adapter: 'dandanplay',
      sourceUrl: null,
      sourceLabel: '弹弹play 176170001',
      title: '剧场版正片',
      danmakuCount: 500,
    })
    vi.mocked(createTargetBinding).mockImplementation(async () => {
      all[1]!.seasons[0]!.episodes[0]!.bindings.push(created)
      return created
    })
    all.push(movieWithBangumi(null))

    renderRoutes('/catalog/2')
    fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
    const form = within(await screen.findByRole('region', { name: '绑定链接' }))
    expect(form.getByRole('tab', { name: '粘贴链接' })).toHaveAttribute('aria-selected', 'true')

    fireEvent.change(form.getByRole('textbox', { name: '弹幕源链接' }), {
      target: { value: 'https://bgm.tv/subject/400999' },
    })
    fireEvent.click(form.getByRole('button', { name: '绑定' }))

    // 即使只有 1 集仍展示出来让用户确认，电影不显示「前往季面板」提示
    const epBtn = await form.findByRole('button', { name: /1.*剧场版正片/ })
    expect(createTargetBinding).not.toHaveBeenCalled()
    expect(form.queryByRole('link', { name: '前往季面板' })).not.toBeInTheDocument()

    fireEvent.click(epBtn)
    await waitFor(() =>
      expect(createTargetBinding).toHaveBeenCalledWith(200, 'dandanplay', '17617:176170001'),
    )
    expect(await screen.findByRole('article', { name: '剧场版正片' })).toBeInTheDocument()
  })

  it('贴共享作品链接先呈现多源切换，切源立即清空旧源分集；剧集显示前往季面板提示且超 12 条支持本地筛选', async () => {
    const manyItems = Array.from({ length: 14 }, (_, i) => ({
      episodeNumber: String(i + 1),
      title: i === 12 ? '特别总集篇' : `第 ${i + 1} 话`,
      target: `ani-${i + 1}`,
    }))
    vi.mocked(resolveSourceLink).mockImplementation(async (_link, adapter) => {
      if (!adapter) {
        return {
          kind: 'adapters',
          adapters: [
            { id: 'animeko', name: 'Animeko' },
            { id: 'dandanplay', name: '弹弹play' },
          ],
        }
      }
      if (adapter === 'animeko') {
        return {
          kind: 'collection',
          adapter: 'animeko',
          adapterName: 'Animeko',
          title: '葬送的芙莉莲',
          groups: [{ group: 'MAIN', groupLabel: '本篇', items: manyItems }],
        }
      }
      return {
        kind: 'collection',
        adapter: 'dandanplay',
        adapterName: '弹弹play',
        title: '葬送的芙莉莲',
        groups: [
          {
            group: 'MAIN',
            groupLabel: '本篇',
            items: [{ episodeNumber: '1', title: '弹弹正片', target: 'dd-1' }],
          },
        ],
      }
    })

    renderRoutes('/catalog/1/11/110')
    fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
    const form = within(await screen.findByRole('region', { name: '绑定链接' }))
    const input = form.getByRole('textbox', { name: '弹幕源链接' })
    fireEvent.change(input, { target: { value: 'https://bgm.tv/subject/400602' } })
    fireEvent.click(form.getByRole('button', { name: '绑定' }))

    // 命中多源先呈现选择组
    const toggle = within(await form.findByRole('group', { name: '选择弹幕源' }))
    fireEvent.click(toggle.getByRole('button', { name: 'Animeko' }))

    // TV 剧集展示前往季面板提示，且 >12 条显示本地过滤框
    expect(await form.findByRole('link', { name: '前往季面板' })).toHaveAttribute(
      'href',
      '/catalog/1/11',
    )
    const filterInput = form.getByRole('textbox', { name: '筛选分集' })
    expect(filterInput.closest('form')).toBeNull()
    fireEvent.change(filterInput, { target: { value: '总集' } })
    fireEvent.keyDown(filterInput, { key: 'Enter' })
    expect(form.getByRole('button', { name: /13.*特别总集篇/ })).toBeInTheDocument()
    expect(form.queryByRole('button', { name: /第 1 话/ })).not.toBeInTheDocument()

    // 切到弹弹play：立即清空旧源列表并展示弹弹play 分集
    const nextResolve = deferred<Awaited<ReturnType<typeof resolveSourceLink>>>()
    vi.mocked(resolveSourceLink).mockReturnValueOnce(nextResolve.promise)
    fireEvent.click(toggle.getByRole('button', { name: '弹弹play' }))
    expect(form.queryByText('特别总集篇')).not.toBeInTheDocument()

    nextResolve.resolve({
      kind: 'collection',
      adapter: 'dandanplay',
      adapterName: '弹弹play',
      title: '葬送的芙莉莲',
      groups: [
        {
          group: 'MAIN',
          groupLabel: '本篇',
          items: [{ episodeNumber: '1', title: '弹弹正片', target: 'dd-1' }],
        },
      ],
    })
    expect(await form.findByRole('button', { name: /1.*弹弹正片/ })).toBeInTheDocument()
    // 少于等于 12 条时不展示过滤框
    expect(form.queryByRole('textbox', { name: '筛选分集' })).not.toBeInTheDocument()

    // 编辑链接时清理展开态与选源组
    fireEvent.change(input, { target: { value: 'https://bgm.tv/subject/1' } })
    expect(form.queryByRole('group', { name: '选择弹幕源' })).not.toBeInTheDocument()
    expect(form.queryByRole('button', { name: /弹弹正片/ })).not.toBeInTheDocument()
  })

  it('电影「从 Bangumi 绑定」多源弹菜单选源后自动展开，单源一键直展，无 Bangumi ID 时不渲染', async () => {
    all.push(movieWithBangumi(400999))
    vi.mocked(resolveSourceLink).mockResolvedValue({
      kind: 'collection',
      adapter: 'animeko',
      adapterName: 'Animeko',
      title: '铃芽之旅',
      groups: [
        {
          group: 'MAIN',
          groupLabel: '本篇',
          items: [{ episodeNumber: '1', title: '剧场版', target: '9001' }],
        },
      ],
    })

    // 多源（Animeko + 弹弹play）：弹出二选一菜单，点选 Animeko 自动发起只读解析
    renderRoutes('/catalog/2')
    expect(await screen.findAllByRole('link', { name: 'Bangumi #400999' })).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: '从 Bangumi 绑定' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Animeko' }))

    const multiForm = within(await screen.findByRole('region', { name: '绑定链接' }))
    expect(multiForm.getByRole('textbox', { name: '弹幕源链接' })).toHaveValue(
      'https://bgm.tv/subject/400999',
    )
    await waitFor(() =>
      expect(resolveSourceLink).toHaveBeenCalledWith(
        'https://bgm.tv/subject/400999',
        'animeko',
        expect.any(AbortSignal),
      ),
    )
    expect(await multiForm.findByRole('button', { name: /1.*剧场版/ })).toBeInTheDocument()
    cleanup()

    // 单源（仅 Animeko）：一键直达并自动展开
    vi.mocked(resolveSourceLink).mockClear()
    vi.mocked(getSettings).mockResolvedValue(
      settings({ sources: [animekoSource, dandanUnconfigured] }),
    )
    renderRoutes('/catalog/2')
    fireEvent.click(await screen.findByRole('button', { name: '从 Bangumi 绑定' }))
    await waitFor(() =>
      expect(resolveSourceLink).toHaveBeenCalledWith(
        'https://bgm.tv/subject/400999',
        undefined,
        expect.any(AbortSignal),
      ),
    )
    expect(await screen.findByRole('button', { name: /1.*剧场版/ })).toBeInTheDocument()
    cleanup()

    // 无 Bangumi Subject ID 的电影：不渲染 Bangumi 外链与快捷按钮
    all[1] = movieWithBangumi(null)
    renderRoutes('/catalog/2')
    expect(await screen.findByRole('heading', { name: '正片' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Bangumi #/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '从 Bangumi 绑定' })).not.toBeInTheDocument()
  })

  it('解析在途时卸载表单会主动中止 AbortSignal，过期单集响应不会触发幽灵创建绑定', async () => {
    const pending = deferred<Awaited<ReturnType<typeof resolveSourceLink>>>()
    let capturedSignal: AbortSignal | undefined
    vi.mocked(resolveSourceLink).mockImplementation((_link, _adapter, signal) => {
      capturedSignal = signal
      return pending.promise
    })

    renderRoutes('/catalog/1/11/110')
    fireEvent.click(await screen.findByRole('button', { name: '绑定链接' }))
    const form = within(await screen.findByRole('region', { name: '绑定链接' }))
    fireEvent.change(form.getByRole('textbox', { name: '弹幕源链接' }), {
      target: { value: 'https://bgm.tv/ep/1227087' },
    })
    fireEvent.click(form.getByRole('button', { name: '绑定' }))

    await waitFor(() => expect(capturedSignal).toBeInstanceOf(AbortSignal))
    expect(capturedSignal?.aborted).toBe(false)

    // 卸载表单（如切集/离开页面）后立即中止在途解析请求
    cleanup()
    expect(capturedSignal?.aborted).toBe(true)

    // 即使旧响应随后返回 episode，也不会幽灵触发创建绑定
    pending.resolve({ kind: 'episode', adapter: 'animeko', target: '1227087' })
    await Promise.resolve()
    expect(createTargetBinding).not.toHaveBeenCalled()
  })
})
