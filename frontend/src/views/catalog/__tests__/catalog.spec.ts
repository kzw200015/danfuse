import { describe, expect, it } from 'vitest'

import type { Binding, BindingStatus } from '@/api/bindings'
import type { CollectionSeasonBinding } from '@/api/season-bindings'
import type { Episode, Season, SeriesDetail, SeriesSummary, SeriesType } from '@/api/series'
import {
  appendFilesMessage,
  bangumiEpisodeUrl,
  bangumiSearchUrl,
  bangumiSubjectUrl,
  bindingStats,
  categorySearch,
  computeOffsetForTarget,
  defaultSeason,
  defaultSeriesFilters,
  deletionImpact,
  durationMismatch,
  filterSeries,
  formatFileSize,
  parseCatalogQuery,
  parseCategory,
  parseOffset,
  parseTimestamp,
  resolveSelection,
  seasonStatusSummary,
  tmdbUrl,
  updateCatalogSearch,
  type Selection,
} from '../catalog'

function summary(
  id: number,
  title: string,
  originalTitle: string | null,
  year: number | null,
  type: SeriesType = 'tv',
) {
  return {
    id,
    type,
    title,
    originalTitle,
    year,
    premiereDate: null,
    tmdbId: null,
    posterHash: null,
    seasonCount: 1,
    episodeCount: 1,
    boundEpisodeCount: 0,
    bindingCount: 0,
    deadSourceCount: 0,
    seasonBindingFailureCount: 0,
    following: false,
  } satisfies SeriesSummary
}

function season(id: number, number: number, episodeIds: number[] = []): Season {
  return {
    id,
    number,
    title: null,
    bangumiSubjectId: null,
    seasonBindings: [],
    episodes: episodeIds.map((e, i) => ({
      id: e,
      number: i + 1,
      title: null,
      duration: null,
      bangumiEpisodeId: null,
      bindings: [],
    })),
  }
}

function remoteBinding(
  id: number,
  status: BindingStatus,
  lastError: string | null = null,
): Binding {
  return {
    id,
    kind: 'remote',
    adapter: 'bilibili',
    sourceUrl: null,
    sourceLabel: 'B 站投稿',
    seasonBindingId: null,
    title: `源 ${id}`,
    duration: null,
    offset: 0,
    danmakuCount: 1,
    maxTimeMs: 0,
    contentVersion: 1,
    status,
    lastFetchedAt: '2026-01-01T00:00:00Z',
    fetchAttemptedAt: '2026-01-01T00:00:00Z',
    lastError,
  }
}

function collectionBinding(patch: Partial<CollectionSeasonBinding> = {}): CollectionSeasonBinding {
  return {
    id: 1,
    seasonId: 1,
    kind: 'collection',
    title: '合集',
    mappingFrom: 1,
    mappingTo: 1,
    episodePatterns: [],
    overrides: [],
    defaultOffset: 0,
    bindingCount: 0,
    createdAt: '2026-01-01T00:00:00Z',
    adapter: 'bilibili',
    link: null,
    sourceUrl: null,
    sourceLabel: 'B 站番剧',
    numberedByRule: false,
    finished: false,
    follow: true,
    status: 'active',
    lastError: null,
    lastCheckedAt: null,
    running: false,
    failedItemCount: 0,
    pendingItemCount: 0,
    ...patch,
  }
}

describe('parseCategory / categorySearch', () => {
  it.each([
    ['', 'all'],
    ['?type=tv', 'tv'],
    ['?type=movie', 'movie'],
    ['?type=anime', 'all'],
  ] as const)('读出 %j', (search, want) => {
    expect(parseCategory(new URLSearchParams(search))).toBe(want)
  })

  it.each([
    ['', 'movie', '?type=movie'],
    ['?type=movie', 'tv', '?type=tv'],
    ['?type=movie', 'all', ''],
    ['?x=1&type=tv', 'all', '?x=1'],
  ] as const)('%j 选中 %s', (search, category, want) => {
    expect(categorySearch(new URLSearchParams(search), category)).toBe(want)
  })
})

describe('filterSeries', () => {
  const list = [
    summary(1, '星海旅人', 'Star Voyager', 2023),
    summary(2, '雾港谜案', null, 2021),
    summary(3, '星海旅人', 'Star Voyager', 2019),
    summary(4, '青石巷日常', null, null),
  ]
  const titles = (keyword: string) =>
    filterSeries(list, { keyword }).map((s) => `${s.title} ${s.year ?? '-'}`)

  it.each([
    ['', ['星海旅人 2023', '雾港谜案 2021', '星海旅人 2019', '青石巷日常 -']],
    ['  ', ['星海旅人 2023', '雾港谜案 2021', '星海旅人 2019', '青石巷日常 -']],
    ['星海', ['星海旅人 2023', '星海旅人 2019']],
    [' VOYAGER ', ['星海旅人 2023', '星海旅人 2019']],
    ['谜案', ['雾港谜案 2021']],
    ['不存在', []],
  ])('筛选 %j', (keyword, want) => {
    expect(titles(keyword)).toEqual(want)
  })

  it('只看追更中：与关键词同时生效', () => {
    const mixed = [
      { ...summary(1, '星海旅人', 'Star Voyager', 2023), following: true },
      summary(2, '雾港谜案', null, 2021),
      { ...summary(3, '雾港日常', null, null), following: true },
    ]
    expect(filterSeries(mixed, { followingOnly: true }).map((s) => s.id)).toEqual([1, 3])
    expect(filterSeries(mixed, { keyword: '雾港', followingOnly: true }).map((s) => s.id)).toEqual([
      3,
    ])
    expect(filterSeries(mixed, { keyword: '雾港' }).map((s) => s.id)).toEqual([2, 3])
  })

  it('只看没有 TMDB ID 的：与只看追更中同时生效', () => {
    const mixed = [
      { ...summary(1, '星海旅人', null, 2023), tmdbId: 60735, following: true },
      summary(2, '雾港谜案', null, 2021),
      { ...summary(3, '雾港日常', null, null), following: true },
    ]
    expect(filterSeries(mixed, { noTmdbIdOnly: true }).map((s) => s.id)).toEqual([2, 3])
    expect(
      filterSeries(mixed, { noTmdbIdOnly: true, followingOnly: true }).map((s) => s.id),
    ).toEqual([3])
  })

  it('按分类筛选：与关键词同时生效', () => {
    const mixed = [
      summary(1, '星海旅人', null, 2023),
      summary(2, '星海旅人 剧场版', null, 2024, 'movie'),
      summary(3, '雾港谜案 剧场版', null, 2021, 'movie'),
    ]
    expect(filterSeries(mixed, { category: 'all' }).map((s) => s.id)).toEqual([2, 1, 3])
    expect(filterSeries(mixed, { category: 'tv' }).map((s) => s.id)).toEqual([1])
    expect(filterSeries(mixed, { category: 'movie' }).map((s) => s.id)).toEqual([2, 3])
    expect(filterSeries(mixed, { category: 'movie', keyword: '星海' }).map((s) => s.id)).toEqual([
      2,
    ])
  })

  it('按首播日期倒序：没有日期的按年份排在那一年有日期的后面，有日期时不看年份', () => {
    const dated = (id: number, title: string, year: number | null, premiereDate: string) => ({
      ...summary(id, title, null, year),
      premiereDate,
    })
    const mixed = [
      summary(1, '只有年份 2021', null, 2021),
      dated(2, '2021 年初', 2021, '2021-01-08'),
      dated(3, '2021 年末', 2021, '2021-12-30'),
      summary(4, '什么都没有', null, null),
      dated(5, '制作年份 2020、上映 2022', 2020, '2022-03-01'),
      summary(6, '只有年份 2022', null, 2022),
    ]
    expect(filterSeries(mixed).map((s) => s.title)).toEqual([
      '制作年份 2020、上映 2022',
      '只有年份 2022',
      '2021 年末',
      '2021 年初',
      '只有年份 2021',
      '什么都没有',
    ])
  })

  it('同一年的按标题排，标题里的数字按数值排序', () => {
    const numbered = [summary(1, '物语 10', null, 2020), summary(2, '物语 2', null, 2020)]
    expect(filterSeries(numbered).map((s) => s.title)).toEqual(['物语 2', '物语 10'])
  })

  it('不改动传入的列表', () => {
    filterSeries(list)
    expect(list.map((s) => s.id)).toEqual([1, 2, 3, 4])
  })
})

describe('defaultSeason', () => {
  it.each([
    ['有第 1 季时选第 1 季', [season(10, 0), season(11, 1), season(12, 2)], 11],
    ['没有第 1 季时选第一个季', [season(10, 0), season(12, 2)], 10],
    ['没有季', [], undefined],
  ])('%s', (_, seasons, want) => {
    expect(defaultSeason(seasons)?.id).toBe(want)
  })
})

/** 选中结果写成一行，便于比较 */
function selected(sel: Selection) {
  return sel.missing
    ? `missing ${sel.missing}`
    : `season ${sel.season?.id ?? '-'} episode ${sel.episode?.id ?? '-'}`
}

describe('resolveSelection', () => {
  const tv: SeriesDetail = {
    id: 1,
    type: 'tv',
    title: '星海旅人',
    originalTitle: null,
    year: 2019,
    premiereDate: null,
    tmdbId: null,
    posterHash: null,
    sourceLink: null,
    seasons: [season(10, 0, [100]), season(11, 1, [110, 111])],
  }
  const movie: SeriesDetail = {
    ...tv,
    id: 2,
    type: 'movie',
    seasons: [season(20, 1, [200])],
  }
  it.each([
    ['剧：默认第 1 季，不选集', tv, undefined, undefined, 'season 11 episode -'],
    ['剧：选中季', tv, '10', undefined, 'season 10 episode -'],
    ['剧：选中集', tv, '11', '111', 'season 11 episode 111'],
    ['剧：季不在这部剧里', tv, '20', undefined, 'missing season'],
    ['剧：季 ID 不是数字', tv, 'abc', undefined, 'missing season'],
    ['剧：集不在这一季里', tv, '10', '110', 'missing episode'],
    ['剧：没有季', { ...tv, seasons: [] }, undefined, undefined, 'season - episode -'],
    ['电影：直接选中唯一那一集', movie, undefined, undefined, 'season 20 episode 200'],
    ['电影：给了季也选中那一集', movie, '20', undefined, 'season 20 episode 200'],
    ['电影：季不存在', movie, '10', undefined, 'missing season'],
  ])('%s', (_, series, seasonId, episodeId, want) => {
    expect(selected(resolveSelection(series, seasonId, episodeId))).toBe(want)
  })
})

describe('tmdbUrl', () => {
  it('电视剧和电影各走各的路径，没有 TMDB ID 时为 null', () => {
    expect(tmdbUrl({ type: 'tv', tmdbId: 60735 })).toBe('https://www.themoviedb.org/tv/60735')
    expect(tmdbUrl({ type: 'movie', tmdbId: 9 })).toBe('https://www.themoviedb.org/movie/9')
    expect(tmdbUrl({ type: 'tv', tmdbId: null })).toBeNull()
  })
})

describe('Bangumi 链接', () => {
  it('构造动画搜索、条目与单集外链', () => {
    expect(bangumiSearchUrl('星海旅人')).toBe(
      'https://bgm.tv/subject_search/%E6%98%9F%E6%B5%B7%E6%97%85%E4%BA%BA?cat=2',
    )
    expect(bangumiSubjectUrl(400101)).toBe('https://bgm.tv/subject/400101')
    expect(bangumiEpisodeUrl(800101)).toBe('https://bgm.tv/ep/800101')
  })
})

/** 一集，按给出的状态各带一个绑定 */
function episodeWithStatuses(...statuses: BindingStatus[]): Episode {
  return {
    ...season(1, 1, [1]).episodes[0]!,
    bindings: statuses.map((status, id) => ({ id, status }) as Binding),
  }
}

describe('bindingStats', () => {
  it.each([
    ['没有集', [], { bound: 0, dead: 0 }],
    ['都没有绑定', [episodeWithStatuses(), episodeWithStatuses()], { bound: 0, dead: 0 }],
    [
      '一集有多个绑定只算一个已绑定集，失效按绑定计',
      [episodeWithStatuses('active', 'dead'), episodeWithStatuses(), episodeWithStatuses('dead')],
      { bound: 2, dead: 2 },
    ],
  ])('%s', (_, episodes, want) => {
    expect(bindingStats(episodes)).toEqual(want)
  })
})

describe('deletionImpact', () => {
  /** 一集，各绑定的弹幕条数按给出的数 */
  function episode(id: number, ...danmakuCounts: number[]): Episode {
    return {
      ...season(1, 1, [id]).episodes[0]!,
      bindings: danmakuCounts.map((danmakuCount, i) => ({ id: i, danmakuCount }) as Binding),
    }
  }
  const s1: Season = { ...season(11, 1), episodes: [episode(110, 1234, 0), episode(111)] }
  const s2: Season = { ...season(12, 2), episodes: [episode(120, 5000)] }
  const tv: SeriesDetail = {
    id: 1,
    type: 'tv',
    title: '星海旅人',
    originalTitle: null,
    year: 2019,
    premiereDate: null,
    tmdbId: null,
    posterHash: null,
    sourceLink: null,
    seasons: [season(10, 0), s1, s2],
  }

  it.each([
    [
      '剧：季数、集数（没有集的季也算）',
      tv,
      '将一起删除 3 季、3 集、3 个绑定（共 6,234 条弹幕），无法恢复。',
    ],
    [
      '电影：界面上没有季和集，只写绑定',
      { ...tv, type: 'movie', seasons: [s2] } satisfies SeriesDetail,
      '将一起删除 1 个绑定（共 5,000 条弹幕），无法恢复。',
    ],
    ['没有季的剧', { ...tv, seasons: [] }, '将一起删除 0 季、0 集、0 个绑定，无法恢复。'],
    ['季：集数', s1, '将一起删除 2 集、2 个绑定（共 1,234 条弹幕），无法恢复。'],
    ['没有集的季', season(10, 0), '将一起删除 0 集、0 个绑定，无法恢复。'],
    ['集', s1.episodes[0]!, '将一起删除 2 个绑定（共 1,234 条弹幕），无法恢复。'],
    ['没有绑定的集', s1.episodes[1]!, '将一起删除 0 个绑定，无法恢复。'],
  ])('%s', (_, node, want) => {
    expect(deletionImpact(node)).toBe(want)
  })
})

describe('durationMismatch', () => {
  it.each([
    ['相同', 1420, 1420, null],
    ['相差不到 3 秒', 1422, 1420, null],
    ['长 3 秒', 1423, 1420, 3],
    ['短 7 秒', 1413, 1420, -7],
    ['本集没有时长', 1420, null, null],
  ])('%s', (_, source, episode, want) => {
    expect(durationMismatch(source, episode)).toBe(want)
  })
})

describe('parseOffset', () => {
  it.each([
    ['1.5', 1.5],
    ['1.234', 1.234],
    ['-0.5', -0.5],
    [' -2 ', -2],
    ['+3', 3],
    ['.5', 0.5],
    ['7.', 7],
    ['0', 0],
    ['86400', 86400],
    ['-86400', -86400],
  ])('%j 合法', (text, want) => {
    expect(parseOffset(text)).toBe(want)
  })

  it.each([
    '',
    '  ',
    'abc',
    '1,5',
    '1.2.3',
    '--1',
    '86400.1',
    '-86401',
    '1e3',
    'Infinity',
    'NaN',
    '0x10',
    // 小数最多到毫秒
    '0.0001',
    '.1234',
  ])('%j 不合法', (text) => {
    expect(parseOffset(text)).toBeNull()
  })
})

describe('formatFileSize', () => {
  it.each([
    [0, '0 B'],
    [1023, '1023 B'],
    [1024, '1.0 KB'],
    [12_600, '12.3 KB'],
    [1024 * 1024, '1.0 MB'],
    [809_839, '790.9 KB'],
  ])('%d 字节', (bytes, want) => {
    expect(formatFileSize(bytes)).toBe(want)
  })
})

describe('appendFilesMessage', () => {
  it.each([
    ['都是新的', { files: 2, skipped: 0, added: 1234 }, '已加入 2 份文件，新增 1,234 条弹幕'],
    [
      '有已在绑定里的',
      { files: 1, skipped: 2, added: 0 },
      '已加入 1 份文件，新增 0 条弹幕；2 份已在绑定里，跳过',
    ],
    ['全部已在绑定里', { files: 0, skipped: 3, added: 0 }, '没有新文件：3 份都已在这个绑定里'],
  ])('%s', (_, result, want) => {
    expect(appendFilesMessage(result)).toBe(want)
  })
})

describe('parseTimestamp', () => {
  it.each([
    ['0', 0],
    ['90', 90_000],
    ['1.5', 1_500],
    ['0:00.281', 281],
    ['1:30', 90_000],
    ['1:30.05', 90_050],
    [' 1:05 ', 65_000],
    ['1:5', 65_000],
    ['1:02:03', 3_723_000],
    ['1:02:03.4', 3_723_400],
    ['120:00', 7_200_000],
  ])('%j 合法', (text, want) => {
    expect(parseTimestamp(text)).toBe(want)
  })

  it.each(['', 'abc', '1:60', '1:2:3:4', ':30', '1:', '-1', '.5', '1.', '1.1234', '600:00:00'])(
    '%j 不合法',
    (text) => {
      expect(parseTimestamp(text)).toBeNull()
    },
  )
})

describe('parseCatalogQuery / updateCatalogSearch', () => {
  it('往返读写搜索词、分类、拆分后的失败/失效筛选与排序，仅写入非默认值', () => {
    const initial = new URLSearchParams()
    const next = updateCatalogSearch(initial, {
      keyword: '星海',
      category: 'tv',
      sort: 'unbound',
      filters: {
        ...defaultSeriesFilters,
        failuresOnly: true,
        deadOnly: true,
        incompleteOnly: true,
      },
    })
    expect(next.toString()).toContain('q=')
    expect(next.get('type')).toBe('tv')
    expect(next.get('sort')).toBe('unbound')
    expect(next.get('filter')).toBe('incomplete,failures,dead')

    expect(parseCatalogQuery(next)).toEqual({
      keyword: '星海',
      category: 'tv',
      sort: 'unbound',
      filters: {
        ...defaultSeriesFilters,
        failuresOnly: true,
        deadOnly: true,
        incompleteOnly: true,
      },
    })

    const reset = updateCatalogSearch(next, {
      keyword: '',
      category: 'all',
      sort: 'premiere',
      filters: defaultSeriesFilters,
    })
    expect(reset.toString()).toBe('')
  })
})

describe('filterSeries 新增筛选与排序', () => {
  it('将补建/检查失败与失效源独立筛选，互不串扰', () => {
    const a = { ...summary(1, '乙剧', null, 2020), episodeCount: 12, boundEpisodeCount: 12 }
    const b = {
      ...summary(2, '甲剧', null, 2021),
      episodeCount: 12,
      boundEpisodeCount: 2,
      seasonBindingFailureCount: 1,
    }
    const c = {
      ...summary(3, '丙剧', null, 2022),
      episodeCount: 6,
      boundEpisodeCount: 0,
      deadSourceCount: 1,
    }
    expect(filterSeries([a, b, c], { incompleteOnly: true }).map((s) => s.id)).toEqual([3, 2])
    expect(filterSeries([a, b, c], { unboundOnly: true }).map((s) => s.id)).toEqual([3])
    expect(filterSeries([a, b, c], { failuresOnly: true }).map((s) => s.id)).toEqual([2])
    expect(filterSeries([a, b, c], { deadOnly: true }).map((s) => s.id)).toEqual([3])
    expect(filterSeries([a, b, c], { sort: 'title' }).map((s) => s.title)).toEqual([
      '丙剧',
      '甲剧',
      '乙剧',
    ])
    expect(filterSeries([a, b, c], { sort: 'unbound' }).map((s) => s.id)).toEqual([2, 3, 1])
  })
})

describe('computeOffsetForTarget', () => {
  it('计算对轴偏移并限制范围', () => {
    expect(computeOffsetForTarget(90_000, 82_500)).toBe(-7.5)
    expect(computeOffsetForTarget(10_000, 10_000)).toBe(0)
    expect(computeOffsetForTarget(0, 90_000_000)).toBeNull()
  })
})

describe('seasonStatusSummary', () => {
  it.each<{
    name: string
    patch: Partial<Season>
    wantFailureCount: number
    wantFollowing: boolean
  }>([
    {
      name: '单集失效与单集临时重拉失败均不计入季失败数',
      patch: {
        episodes: [
          {
            id: 10,
            number: 1,
            title: null,
            duration: null,
            bangumiEpisodeId: null,
            bindings: [
              remoteBinding(1, 'dead', '视频不存在'),
              remoteBinding(2, 'active', '请求被限流'),
            ],
          },
        ],
      },
      wantFailureCount: 0,
      wantFollowing: false,
    },
    {
      name: '合集失效即使开着追更且带 lastError 也不计入失败数',
      patch: {
        seasonBindings: [
          collectionBinding({ status: 'dead', follow: true, lastError: '合集不存在或已删除' }),
        ],
      },
      wantFailureCount: 0,
      wantFollowing: true,
    },
    {
      name: '已关闭追更的合集历史检查失败不计入失败数',
      patch: {
        seasonBindings: [
          collectionBinding({ status: 'active', follow: false, lastError: '请求被限流' }),
        ],
      },
      wantFailureCount: 0,
      wantFollowing: false,
    },
    {
      name: '追更开启的活跃合集检查失败与条目补建失败合并计入',
      patch: {
        seasonBindings: [
          collectionBinding({
            id: 1,
            status: 'active',
            follow: true,
            lastError: '网络超时',
            failedItemCount: 2,
          }),
          collectionBinding({
            id: 2,
            status: 'active',
            follow: false,
            lastError: '历史错误',
            failedItemCount: 1,
          }),
        ],
      },
      wantFailureCount: 4,
      wantFollowing: true,
    },
  ])('$name', ({ patch, wantFailureCount, wantFollowing }) => {
    const se: Season = { ...season(1, 1, [10, 11]), ...patch }
    const got = seasonStatusSummary(se)
    expect(got.failureCount).toBe(wantFailureCount)
    expect(got.following).toBe(wantFollowing)
  })
})
