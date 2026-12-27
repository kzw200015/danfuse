import { onTestFinished, vi } from 'vitest'
import { act, render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createMemoryRouter, RouterProvider } from 'react-router'

import { matchWidthQuery, VIEWPORT_WIDTHS, type ViewportTier } from '@/__tests__/media-query'
import type { FileBinding, RemoteBinding } from '@/api/bindings'
import { ApiError } from '@/api/request'
import type { CollectionSeasonBinding, FolderSeasonBinding } from '@/api/season-bindings'
import { getSeries, listSeries, type SeriesDetail, type SeriesSummary } from '@/api/series'
import { getSettings, type Settings } from '@/api/settings'
import { getLatestSyncRun, getSyncRun, listSyncRuns, type SyncRunDetail } from '@/api/sync'
import { seriesKeys } from '@/hooks/use-series'
import { routes } from '@/router/routes'
import { seasonStatusSummary } from '@/views/catalog/catalog'

/** 每个用例新建的 QueryClient，与应用的一样失败不重试 */
export function newQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } })
}

/** 在 path 渲染完整的路由（根布局加页面），每次用新的 QueryClient */
export function renderRoutes(path: string) {
  const queryClient = newQueryClient()
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  return { queryClient, router }
}

/** 一次同步记录，默认是成功结束、没有警告的手动同步 */
export function syncRun(id: number, patch: Partial<SyncRunDetail> = {}): SyncRunDetail {
  return {
    id,
    trigger: 'manual',
    status: 'succeeded',
    startedAt: '2026-10-05T08:00:00Z',
    finishedAt: '2026-10-05T08:01:30Z',
    total: 5,
    done: 5,
    createdSeries: 0,
    createdSeasons: 0,
    createdEpisodes: 0,
    warningCount: 0,
    warnings: [],
    error: null,
    ...patch,
  }
}

/**
 * 假的同步记录接口，在 beforeEach 里调用；测试文件要先 vi.mock('@/api/sync')。
 * listSyncRuns、getSyncRun、getLatestSyncRun 按返回对象的 runs（服务端的同步记录，新的在前）返回，用例改 runs 来推进同步。
 */
export function mockSyncRuns() {
  const server = {
    runs: [] as SyncRunDetail[],
    /** 把最新的那次同步改成 patch 后的样子 */
    updateLatest(patch: Partial<SyncRunDetail>) {
      server.runs[0] = { ...server.runs[0]!, ...patch }
    },
  }
  vi.mocked(listSyncRuns).mockImplementation(async () => structuredClone(server.runs))
  vi.mocked(getLatestSyncRun).mockImplementation(async () =>
    server.runs[0] ? structuredClone(server.runs[0]) : null,
  )
  vi.mocked(getSyncRun).mockImplementation(async (id) => {
    const run = server.runs.find((r) => r.id === id)
    if (!run) throw new ApiError('同步记录不存在', 1, 404)
    return structuredClone(run)
  })
  return server
}

/** 推进假时间（vi.useFakeTimers），期间到点的轮询照常触发 */
export const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

/** 配置，默认是什么都没配置（远端源保留默认 B 站占位以匹配默认后端注册） */
export function settings(patch: Partial<Settings> = {}): Settings {
  return {
    dandanplayToken: null,
    chConvert: 'follow',
    catalogSource: null,
    sync: { intervalMs: 0, keepRuns: 20 },
    sources: [
      {
        id: 'bilibili',
        name: 'B 站',
        capabilities: { link: true, collectionLink: true, search: false },
        auth: {
          configured: false,
          detail: '以未登录的身份拉取，弹幕可能不全',
          checkable: true,
        },
        bilibili: {
          sessdataConfigured: false,
          requestsPerSecond: 3,
          burst: 10,
          fetchConcurrency: 10,
          requestTimeoutMs: 10_000,
        },
      },
    ],
    danmakuFile: {
      extensions: ['.xml', '.json'],
      maxFiles: 50,
      maxFileMb: 10,
      maxUploadMb: 50,
      seasonMaxFiles: 500,
      seasonMaxUploadMb: 200,
    },
    follow: { scanIntervalMs: 60_000, checkIntervalMs: 43_200_000 },
    scheduledFetch: { intervalMs: 43_200_000, windowMs: 5_184_000_000 },
    ...patch,
  }
}

/**
 * 根布局会取最近一次同步和设置：设置为默认的什么都没配置，一次都没同步过。
 * 在 beforeEach 里调用；测试文件要先 vi.mock('@/api/settings') 和 vi.mock('@/api/sync')。
 */
export function mockRootLayout() {
  vi.mocked(getSettings).mockResolvedValue(settings())
  vi.mocked(getLatestSyncRun).mockResolvedValue(null)
}

/** 一个绑定，默认是正常的 B 站投稿 */
export function binding(id: number, patch: Partial<RemoteBinding> = {}): RemoteBinding {
  return {
    id,
    kind: 'remote',
    adapter: 'bilibili',
    sourceUrl: `https://www.bilibili.com/video/BV1xx411c7X${id}`,
    sourceLabel: `B 站投稿 BV1xx411c7X${id}`,
    title: `弹幕源 ${id}`,
    duration: 1420,
    offset: 0,
    status: 'active',
    danmakuCount: 1234,
    contentVersion: 1,
    maxTimeMs: 1_420_500,
    lastFetchedAt: '2026-10-05T08:00:00Z',
    fetchAttemptedAt: '2026-10-05T08:00:00Z',
    lastError: null,
    seasonBindingId: null,
    ...patch,
  }
}

/** 一个用弹幕文件建的绑定：没有适配器、链接和时长 */
export function fileBinding(id: number, patch: Partial<FileBinding> = {}): FileBinding {
  return {
    id,
    kind: 'file',
    adapter: null,
    sourceUrl: null,
    sourceLabel: '弹幕文件 · 2 份',
    title: '20130709',
    duration: null,
    offset: 0,
    status: 'active',
    danmakuCount: 3000,
    contentVersion: 1,
    maxTimeMs: 1_420_500,
    lastFetchedAt: null,
    fetchAttemptedAt: null,
    lastError: null,
    seasonBindingId: null,
    ...patch,
  }
}

/** 默认的集号规则（假的，只要是两条） */
export const defaultPatterns = ['第(\\d+)集', 'EP(\\d+)']

/** 一个合集的季绑定，默认是季 11 上开着追更的 B 站番剧，建出了 1 个绑定 */
export function seasonBinding(
  id: number,
  patch: Partial<CollectionSeasonBinding> = {},
): CollectionSeasonBinding {
  return {
    id,
    kind: 'collection',
    seasonId: 11,
    adapter: 'bilibili',
    link: 'https://b23.tv/ss41410',
    sourceUrl: 'https://www.bilibili.com/bangumi/play/ss41410',
    sourceLabel: 'B 站番剧 ss41410',
    title: '星海旅人 第一季',
    mappingFrom: 1,
    mappingTo: 1,
    overrides: [],
    defaultOffset: 0,
    numberedByRule: false,
    finished: false,
    episodePatterns: defaultPatterns,
    follow: true,
    status: 'active',
    lastError: null,
    lastCheckedAt: '2026-10-05T08:00:00Z',
    running: false,
    refetching: false,
    failedItemCount: 0,
    bindingCount: 1,
    createdAt: '2026-10-01T08:00:00Z',
    ...patch,
  }
}

/** 一个文件夹的季绑定：季 11 上上传的「来自新世界」文件夹，1 个条目，建出了 1 个绑定 */
export function folderSeasonBinding(
  id: number,
  patch: Partial<FolderSeasonBinding> = {},
): FolderSeasonBinding {
  return {
    id,
    kind: 'folder',
    seasonId: 11,
    title: '来自新世界',
    episodePatterns: defaultPatterns,
    mappingFrom: 1,
    mappingTo: 1,
    overrides: [],
    defaultOffset: 0,
    entryCount: 1,
    bindingCount: 1,
    createdAt: '2026-10-03T08:00:00Z',
    ...patch,
  }
}

/** 电影「长夜灯塔」（剧 2）：唯一的一集（集 200）没有绑定 */
export function lighthouse(): SeriesDetail {
  return {
    id: 2,
    type: 'movie',
    title: '长夜灯塔',
    originalTitle: null,
    year: 2020,
    premiereDate: null,
    tmdbId: null,
    posterHash: null,
    sourceLink: null,
    seasons: [
      {
        id: 20,
        number: 1,
        title: null,
        bangumiSubjectId: null,
        seasonBindings: [],
        episodes: [
          {
            id: 200,
            number: 1,
            title: null,
            duration: 5400,
            bangumiEpisodeId: null,
            bindings: [],
          },
        ],
      },
    ],
  }
}

/** 剧列表的一项，统计由剧详情现算 */
function summarize({ seasons, ...series }: SeriesDetail): SeriesSummary {
  const episodes = seasons.flatMap((se) => se.episodes)
  const bindings = episodes.flatMap((e) => e.bindings)
  return {
    ...series,
    seasonCount: seasons.length,
    episodeCount: episodes.length,
    boundEpisodeCount: episodes.filter((e) => e.bindings.length > 0).length,
    bindingCount: bindings.length,
    deadSourceCount:
      bindings.filter((b) => b.status === 'dead').length +
      seasons.reduce(
        (sum, se) =>
          sum +
          se.seasonBindings.filter((sb) => sb.kind === 'collection' && sb.status === 'dead').length,
        0,
      ),
    seasonBindingFailureCount: seasons.reduce(
      (sum, se) => sum + seasonStatusSummary(se).failureCount,
      0,
    ),
    following: seasons.some((se) =>
      se.seasonBindings.some((sb) => sb.kind === 'collection' && sb.follow),
    ),
  }
}

/**
 * 假的目录接口，在 beforeEach 里调用；测试文件要先 vi.mock('@/api/series')。
 * listSeries、getSeries 每次按 all() 返回的剧（服务端的目录）现算，用例改目录来模拟后端的变化。
 */
export function mockCatalog(all: () => SeriesDetail[]) {
  vi.mocked(listSeries).mockImplementation(async () => all().map(summarize))
  vi.mocked(getSeries).mockImplementation(async (id) => {
    const series = all().find((s) => s.id === id)
    if (!series) throw new ApiError('剧不存在', 1, 404)
    return structuredClone(series)
  })
}

/** 预放目录页的查询（剧列表和打开的那部剧），返回一个函数，取它们是否已失效 */
export function seedSeries(queryClient: QueryClient) {
  queryClient.setQueryData(seriesKeys.list, [])
  queryClient.setQueryData(seriesKeys.detail(7), {})
  return () =>
    [seriesKeys.list, seriesKeys.detail(7)].map(
      (key) => queryClient.getQueryState(key)?.isInvalidated,
    )
}

/** 名称为 name 的卡片（绑定或季绑定） */
export const card = async (name: string) => within(await screen.findByRole('article', { name }))

/** 目录选择选出的一份文件：jsdom 不实现 webkitRelativePath，手动补上 */
export function picked(path: string) {
  const file = new File(['<i></i>'], path.split('/').at(-1)!, { type: 'text/xml' })
  Object.defineProperty(file, 'webkitRelativePath', { value: path })
  return file
}

export { VIEWPORT_WIDTHS, type ViewportTier }

/** 临时覆写 window.matchMedia 以覆盖响应式断点分支，支持动态更新并派发 change 事件；用例结束时自动还原 */
export function mockMatchMedia(initialMatch: (query: string) => boolean) {
  const original = window.matchMedia
  let matcher = initialMatch
  const entries = new Map<
    string,
    {
      mql: MediaQueryList
      setMatches: (next: boolean) => void
      listeners: Set<EventListenerOrEventListenerObject>
    }
  >()

  function getEntry(query: string) {
    const existing = entries.get(query)
    if (existing) return existing

    let matches = matcher(query)
    const listeners = new Set<EventListenerOrEventListenerObject>()
    const mql: MediaQueryList = {
      get matches() {
        return matches
      },
      media: query,
      onchange: null,
      addEventListener: (type: string, listener: EventListenerOrEventListenerObject | null) => {
        if (type === 'change' && listener) listeners.add(listener)
      },
      removeEventListener: (type: string, listener: EventListenerOrEventListenerObject | null) => {
        if (type === 'change' && listener) listeners.delete(listener)
      },
      addListener: (listener) => {
        if (listener) listeners.add(listener as EventListener)
      },
      removeListener: (listener) => {
        if (listener) listeners.delete(listener as EventListener)
      },
      dispatchEvent: () => false,
    }
    const entry = {
      mql,
      setMatches: (next: boolean) => {
        matches = next
      },
      listeners,
    }
    entries.set(query, entry)
    return entry
  }

  window.matchMedia = (query: string) => getEntry(query).mql
  onTestFinished(() => {
    window.matchMedia = original
  })

  return {
    update(nextMatch: (query: string) => boolean) {
      matcher = nextMatch
      act(() => {
        for (const [query, entry] of entries) {
          const next = matcher(query)
          if (next === entry.mql.matches) continue
          entry.setMatches(next)
          const event = Object.assign(new Event('change'), {
            matches: next,
            media: query,
          }) as MediaQueryListEvent
          entry.mql.onchange?.(event)
          for (const listener of entry.listeners) {
            if (typeof listener === 'function') listener(event)
            else listener.handleEvent(event)
          }
        }
      })
    },
  }
}

function resolveViewportWidth(target: ViewportTier | number) {
  return typeof target === 'number' ? target : VIEWPORT_WIDTHS[target]
}

/** 按语义化视口档位或像素宽度模拟 window.matchMedia，支持在单个用例内动态切换并派发断点变更事件 */
export function mockViewport(initial: ViewportTier | number = 'desktop') {
  let width = resolveViewportWidth(initial)
  const controller = mockMatchMedia((query) => matchWidthQuery(query, width))
  return {
    set(next: ViewportTier | number) {
      width = resolveViewportWidth(next)
      controller.update((query) => matchWidthQuery(query, width))
    },
  }
}

/** 临时覆写剪贴板（navigator.clipboard / document.execCommand），用例结束时自动还原 */
export function mockClipboard({
  writeText,
  execCommand,
}: {
  writeText?: (text: string) => Promise<void>
  execCommand?: (commandId: string) => boolean
}) {
  if (writeText !== undefined) {
    const hadOwn = Object.prototype.hasOwnProperty.call(navigator, 'clipboard')
    const prevDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    onTestFinished(() => {
      if (hadOwn && prevDescriptor) {
        Object.defineProperty(navigator, 'clipboard', prevDescriptor)
      } else {
        Reflect.deleteProperty(navigator, 'clipboard')
      }
    })
  }
  if (execCommand !== undefined) {
    const hadOwn = Object.prototype.hasOwnProperty.call(document, 'execCommand')
    const prevDescriptor = Object.getOwnPropertyDescriptor(document, 'execCommand')
    Object.defineProperty(document, 'execCommand', { value: execCommand, configurable: true })
    onTestFinished(() => {
      if (hadOwn && prevDescriptor) {
        Object.defineProperty(document, 'execCommand', prevDescriptor)
      } else {
        Reflect.deleteProperty(document, 'execCommand')
      }
    })
  }
}

/** 一个可手动控制完成时机的 Promise */
export function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}
