import { Fragment } from 'react'
import { TriangleAlertIcon } from 'lucide-react'
import { Link, useLocation, useNavigate } from 'react-router'

import { deleteSeries, type Episode, type Season, type SeriesDetail } from '@/api/series'
import { Tip } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { formatDuration } from '@/lib/time'
import { cn } from '@/lib/utils'

import {
  bahamutSearchUrl,
  bangumiSearchUrl,
  bangumiSubjectUrl,
  bilibiliSearchUrl,
  seasonLabel,
  seasonName,
  seasonStatusSummary,
  seriesDetailMeta,
  tmdbUrl,
  type Selection,
} from './catalog'
import DeleteButton from './DeleteButton'
import SeasonPanel from './SeasonPanel'
import {
  CatalogDrawerButton,
  DrillHeader,
  Hint,
  Poster,
  scrollIntoView,
  SourceLink,
  useCatalogPath,
} from './shared'

/** 平台搜索外链（B 站 / 动画疯 / Bangumi），有不同原名时附带原名搜索链接；中栏头部与窄屏集/季面板共用 */
export function PlatformSearchLinks({
  title,
  originalTitle,
  className,
}: {
  title: string
  originalTitle: string | null
  className?: string
}) {
  const hasOriginal = Boolean(originalTitle && originalTitle.trim() && originalTitle !== title)
  const items = [
    { href: bilibiliSearchUrl(title), label: 'B 站' },
    { href: bahamutSearchUrl(title), label: '动画疯' },
    { href: bangumiSearchUrl(title), label: 'Bangumi' },
    ...(hasOriginal
      ? [
          { href: bilibiliSearchUrl(originalTitle!), label: '原名搜 B 站' },
          { href: bahamutSearchUrl(originalTitle!), label: '原名搜动画疯' },
          { href: bangumiSearchUrl(originalTitle!), label: '原名搜 Bangumi' },
        ]
      : []),
  ]
  return (
    <span className={cn('inline-flex flex-wrap items-center gap-1', className)}>
      {items.map(({ href, label }, i) => (
        <Fragment key={label}>
          {i > 0 && <span>·</span>}
          <SourceLink
            href={href}
            className="font-normal break-normal whitespace-nowrap coarse:py-1"
          >
            {label}
          </SourceLink>
        </Fragment>
      ))}
    </span>
  )
}

/** 剧的头部信息：海报、标题与原名、类型/年份/首播日期、无 TMDB ID 警告、外链与删除；剧集的中栏与电影合并工作区共用 */
export function SeriesHeader({
  series,
  asHeading = true,
  className,
}: {
  series: SeriesDetail
  /** 中栏用 h2 标剧名；电影合并面板已有「正片」h2，避免重复标题层级 */
  asHeading?: boolean
  className?: string
}) {
  const path = useCatalogPath()
  const tmdb = tmdbUrl(series)
  const movieBangumiSubjectId =
    series.type === 'movie' ? (series.seasons[0]?.bangumiSubjectId ?? null) : null
  const metaLinks = [
    // 核对 Jellyfin 识别得对不对；同步按 TMDB ID 对应这部剧
    tmdb && { href: tmdb, label: 'TMDB' },
    // 电影没有单独的季面板，直接在剧头展示同步到的 Bangumi 条目外链
    movieBangumiSubjectId !== null && {
      href: bangumiSubjectUrl(movieBangumiSubjectId),
      label: `Bangumi #${movieBangumiSubjectId}`,
    },
    // 回到目录源里这部剧的页面
    series.sourceLink && { href: series.sourceLink.url, label: series.sourceLink.label },
  ].filter((link) => !!link)
  const TitleTag = asHeading ? 'h2' : 'div'
  return (
    <div className={cn('flex items-start gap-3', className)}>
      <Poster seriesId={series.id} posterHash={series.posterHash} className="w-16" />
      <div className="min-w-0 flex-1">
        <TitleTag className="font-semibold">{series.title}</TitleTag>
        {series.originalTitle && (
          <div className="truncate text-xs text-muted-foreground">{series.originalTitle}</div>
        )}
        <div className="text-xs text-muted-foreground">{seriesDetailMeta(series)}</div>
        {series.tmdbId === null && (
          <div className="mt-1.5 flex items-start gap-1 rounded-md bg-amber-500/10 px-2 py-1 text-xs text-amber-700 dark:text-amber-400">
            <TriangleAlertIcon className="mt-0.5 size-3 shrink-0" />
            <span>无 TMDB ID：媒体库改标题或年份会新建剧</span>
          </div>
        )}
        {/* 外链单独一行；中栏窄，放不下时整个外链换到下一行，不在单词中间断开 */}
        <div className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
          {metaLinks.map(({ href, label }, i) => (
            <Fragment key={label}>
              {i > 0 && <span>·</span>}
              <SourceLink
                href={href}
                className="font-normal break-normal whitespace-nowrap coarse:py-1"
              >
                {label}
              </SourceLink>
            </Fragment>
          ))}
          {metaLinks.length > 0 && <span>·</span>}
          <PlatformSearchLinks title={series.title} originalTitle={series.originalTitle} />
        </div>
        <DeleteButton
          key={series.id}
          className="mt-2 -ml-2.5 md:mt-1"
          label="删除这部剧"
          name={`「${series.title}」`}
          target={series}
          remove={() => deleteSeries(series.id)}
          backTo={path()}
        />
      </div>
    </div>
  )
}

/** 手机端季页分段 Tab：集列表 / 整季绑定 */
type MobileSeasonTab = 'episodes' | 'bindings'

/** 中栏（>= md）或手机端季页（< md）：剧头、季选择器，以及集列表（手机端配「集列表 / 整季绑定」分段 Tab） */
export default function SeriesColumn({
  series,
  selection: { season, episode, missing },
  compact,
  className,
}: {
  series: SeriesDetail
  selection: Selection
  /** < md 时为手机端单栏季页，同页提供「集列表 / 整季绑定」分段 Tab */
  compact: boolean
  className?: string
}) {
  const path = useCatalogPath()
  const location = useLocation()
  const navigate = useNavigate()
  const stateTab = (location.state as { seasonTab?: MobileSeasonTab } | null)?.seasonTab
  const mobileSeasonTab: MobileSeasonTab = stateTab === 'bindings' ? 'bindings' : 'episodes'
  const seasonPanelOpen = !episode && !missing

  return (
    <section className={cn('flex min-h-0 flex-col', className)}>
      {compact && <DrillHeader leading={<CatalogDrawerButton />} title={series.title} />}
      <SeriesHeader series={series} className="border-b p-3" />

      {series.seasons.length === 0 ? (
        <Hint>这部剧没有季</Hint>
      ) : (
        <>
          <nav
            aria-label="季"
            className="flex flex-nowrap gap-1 overflow-x-auto border-b px-2 [scrollbar-width:thin]"
          >
            {series.seasons.map((se) => {
              const selected = se.id === season?.id
              const status = seasonStatusSummary(se)
              const tipParts = [
                seasonName(se),
                `已绑 ${status.bound}/${status.total}`,
                status.following && '追更中',
                status.failureCount > 0 && `${status.failureCount} 处补建/检查失败`,
              ].filter(Boolean)
              return (
                <Tip key={se.id} content={tipParts.join(' · ')}>
                  <Link
                    ref={selected ? scrollIntoView : undefined}
                    to={path(series.id, se.id)}
                    state={
                      compact && mobileSeasonTab === 'bindings'
                        ? { seasonTab: 'bindings' }
                        : undefined
                    }
                    aria-current={selected ? 'true' : undefined}
                    className={cn(
                      'relative inline-flex h-8 shrink-0 items-center gap-1 px-2 text-xs font-medium whitespace-nowrap transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset coarse:h-10',
                      selected
                        ? 'text-foreground after:absolute after:inset-x-1 after:bottom-0 after:h-0.5 after:rounded-full after:bg-foreground'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {seasonLabel(se)}
                    {status.failureCount > 0 && (
                      <span aria-hidden="true" className="size-1.5 rounded-full bg-amber-500" />
                    )}
                    {status.following && (
                      <span
                        aria-hidden="true"
                        className="size-1.5 rounded-full bg-emerald-600 dark:bg-emerald-400"
                      />
                    )}
                  </Link>
                </Tip>
              )
            })}
          </nav>
          {season &&
            (compact ? (
              <Tabs
                value={mobileSeasonTab}
                onValueChange={(value) => {
                  if (value === 'episodes' || value === 'bindings') {
                    // 写回当前 history entry 的 state，确保手机端进单集后浏览器后退或跨断点缩放都能恢复 Tab
                    void navigate(
                      { pathname: location.pathname, search: location.search, hash: location.hash },
                      { replace: true, state: { seasonTab: value } },
                    )
                  }
                }}
                className="min-h-0 flex-1 gap-0"
              >
                <div className="border-b px-3 py-2">
                  <TabsList className="w-full">
                    <TabsTrigger value="episodes">集列表</TabsTrigger>
                    <TabsTrigger value="bindings">整季绑定</TabsTrigger>
                  </TabsList>
                </div>
                <TabsContent value="episodes" className="min-h-0">
                  <EpisodeList
                    seriesId={series.id}
                    season={season}
                    selectedEpisodeId={episode?.id}
                  />
                </TabsContent>
                <TabsContent value="bindings" className="min-h-0">
                  <SeasonPanel key={season.id} series={series} season={season} embedded />
                </TabsContent>
              </Tabs>
            ) : (
              <>
                {/* 季标题行：打开季面板 */}
                <Link
                  to={path(series.id, season.id)}
                  aria-current={seasonPanelOpen ? 'true' : undefined}
                  className={cn(
                    'flex items-center gap-2 px-3 py-2 text-xs hover:bg-muted/60',
                    seasonPanelOpen && 'bg-muted',
                  )}
                >
                  <span className="shrink-0 whitespace-nowrap font-medium">
                    {seasonName(season)}
                  </span>
                  {season.title && (
                    <span className="min-w-0 truncate text-muted-foreground">{season.title}</span>
                  )}
                  <span className="shrink-0 whitespace-nowrap text-muted-foreground">
                    · {season.episodes.length} 集
                  </span>
                  <span className="ml-auto shrink-0 whitespace-nowrap text-muted-foreground">
                    整季 ›
                  </span>
                </Link>
                <EpisodeList seriesId={series.id} season={season} selectedEpisodeId={episode?.id} />
              </>
            ))}
        </>
      )}
    </section>
  )
}

function EpisodeList({
  seriesId,
  season,
  selectedEpisodeId,
}: {
  seriesId: number
  season: Season
  selectedEpisodeId?: number
}) {
  const path = useCatalogPath()
  return (
    <ul className="min-h-0 flex-1 md:overflow-y-auto">
      {season.episodes.map((e) => {
        const selected = e.id === selectedEpisodeId
        return (
          <li key={e.id}>
            <Link
              to={path(seriesId, season.id, e.id)}
              ref={selected ? scrollIntoView : undefined}
              aria-current={selected ? 'true' : undefined}
              className={cn(
                'flex min-h-11 items-center gap-2 px-3 py-2 text-sm hover:bg-muted/60 md:min-h-0 md:py-1.5',
                selected && 'bg-muted',
              )}
            >
              <span className="w-8 shrink-0 text-right text-xs text-muted-foreground tabular-nums">
                {e.number}
              </span>
              <span className="min-w-0 flex-1 truncate">{e.title ?? '—'}</span>
              <span className="text-xs text-muted-foreground tabular-nums">
                {formatDuration(e.duration)}
              </span>
              <BindingCount episode={e} />
            </Link>
          </li>
        )
      })}
    </ul>
  )
}

/** 集列表里一集的绑定数，保持中性样式；没有绑定时留空 */
function BindingCount({ episode }: { episode: Episode }) {
  const total = episode.bindings.length
  const dead = episode.bindings.filter((b) => b.status === 'dead').length
  return (
    <span className="flex w-6 shrink-0 justify-end">
      {total > 0 && (
        <Tip content={dead > 0 ? `${total} 个绑定，含 ${dead} 个已失效` : `${total} 个绑定`}>
          <Badge variant="secondary" className="h-4 px-1.5 text-[10px] tabular-nums">
            {total}
          </Badge>
        </Tip>
      )}
    </span>
  )
}
