import { useEffect, useRef, type ReactNode } from 'react'
import { XIcon } from 'lucide-react'
import { useParams } from 'react-router'

import { isApiStatus } from '@/api/request'
import type { SeriesDetail } from '@/api/series'
import { Button } from '@/components/ui/button'
import { Sheet, SheetClose, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { useBelowBreakpoint, useMinBreakpoint } from '@/hooks/use-media-query'
import { useSeries } from '@/hooks/use-series'
import { parseId } from '@/lib/route'
import { cn } from '@/lib/utils'
import { useLayoutStore } from '@/stores/layout'

import { isEditableTarget, resolveSelection, seasonName, type Selection } from './catalog/catalog'
import EpisodePanel from './catalog/EpisodePanel'
import SeasonPanel from './catalog/SeasonPanel'
import SeriesColumn from './catalog/SeriesColumn'
import SeriesList from './catalog/SeriesList'
import { CatalogDrawerButton, DrillHeader, Hint, NotFound, useCatalogPath } from './catalog/shared'

/**
 * 目录页：剧列表 | 选中的剧 | 集面板或季面板，桌面与平板占满顶栏以下高度并分栏独立滚动。
 * 响应式策略：>= xl 可折叠三栏（左栏偏好持久化），md ~ xl 未选剧全区列表、选剧后中右常驻双栏 + 左抽屉，
 * < md 单栏工作区 + 左抽屉；电影跳过中栏直接合并呈现剧头与正片绑定。
 * 选中的剧、季、集都在地址栏里：/catalog[/:seriesId[/:seasonId[/:episodeId | /season]]]
 */
export default function CatalogView() {
  const { seriesId, seasonId, episodeId } = useParams()
  const id = seriesId === undefined ? undefined : parseId(seriesId)
  const isDesktopXl = useMinBreakpoint('xl')
  const isMobile = useBelowBreakpoint('md')
  const desktopSidebarOpen = useLayoutStore((s) => s.desktopSidebarOpen)
  const drawerOpen = useLayoutStore((s) => s.drawerOpen)
  const setDrawerOpen = useLayoutStore((s) => s.setDrawerOpen)
  const pendingSearchFocus = useLayoutStore((s) => s.pendingSearchFocus)
  const openDrawerForSearch = useLayoutStore((s) => s.openDrawerForSearch)
  const inlineSearchInputRef = useRef<HTMLInputElement>(null)
  const drawerSearchInputRef = useRef<HTMLInputElement>(null)

  // 剧列表是否以固定列或主区直接展示在页面内（非抽屉模式）
  const seriesListInline = isDesktopXl ? desktopSidebarOpen : seriesId === undefined
  const showDrawer = !seriesListInline && drawerOpen

  useEffect(() => {
    if (seriesListInline && drawerOpen) {
      setDrawerOpen(false)
    }
  }, [seriesListInline, drawerOpen, setDrawerOpen])

  useEffect(() => () => useLayoutStore.getState().setDrawerOpen(false), [])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return
      if (isEditableTarget(e.target)) return
      e.preventDefault()
      if (seriesListInline) {
        inlineSearchInputRef.current?.focus()
      } else if (drawerOpen) {
        drawerSearchInputRef.current?.focus()
      } else {
        openDrawerForSearch()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [seriesListInline, drawerOpen, openDrawerForSearch])

  return (
    <>
      <div className="flex min-w-0 flex-col md:h-[calc(100dvh-3rem-env(safe-area-inset-top))] md:flex-row md:overflow-hidden">
        {seriesListInline && (
          <SeriesList
            selectedId={id}
            searchInputRef={inlineSearchInputRef}
            className={cn(
              isDesktopXl
                ? 'w-[17rem] shrink-0 border-r'
                : isMobile
                  ? 'w-full'
                  : 'mx-auto min-h-0 w-full max-w-3xl md:border-x',
            )}
          />
        )}
        {seriesId === undefined ? (
          isDesktopXl && (
            <MiddleColumn className="flex-1">
              <Hint>选择一部剧</Hint>
            </MiddleColumn>
          )
        ) : id === undefined ? (
          <MiddleColumn className="flex-1">
            {isMobile && <DrillHeader leading={<CatalogDrawerButton />} title="目录" />}
            <SeriesNotFound />
          </MiddleColumn>
        ) : (
          <SelectedSeries id={id} seasonId={seasonId} episodeId={episodeId} />
        )}
      </div>

      <Sheet open={showDrawer} onOpenChange={setDrawerOpen}>
        <SheetContent
          side="left"
          showCloseButton={false}
          initialFocus={pendingSearchFocus ? drawerSearchInputRef : undefined}
          className="w-[min(20rem,85vw)] gap-0 p-0 pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] sm:max-w-xs"
        >
          <SheetHeader className="flex-row items-center justify-between border-b px-3 py-2.5">
            <SheetTitle className="text-sm">剧列表</SheetTitle>
            <SheetClose render={<Button variant="ghost" size="icon-sm" aria-label="关闭剧列表" />}>
              <XIcon />
            </SheetClose>
          </SheetHeader>
          <SeriesList
            selectedId={id}
            inDrawer
            searchInputRef={drawerSearchInputRef}
            onSelectSeries={() => setDrawerOpen(false)}
            className="min-h-0 flex-1"
          />
        </SheetContent>
      </Sheet>
    </>
  )
}

/** 中栏与右栏：加载选中的剧，按地址栏选中季和集 */
function SelectedSeries({
  id,
  seasonId,
  episodeId,
}: {
  id: number
  seasonId?: string
  episodeId?: string
}) {
  // < md（48rem）单栏下钻；md 及以上中栏与右栏常驻双栏
  const compact = useBelowBreakpoint('md')
  const { data: series, error } = useSeries(id)

  if (isApiStatus(error, 404)) {
    return (
      <MiddleColumn className="flex-1">
        {compact && <DrillHeader leading={<CatalogDrawerButton />} title="目录" />}
        <SeriesNotFound />
      </MiddleColumn>
    )
  }
  if (!series) {
    return (
      <MiddleColumn className="flex-1">
        {compact && <DrillHeader leading={<CatalogDrawerButton />} title="目录" />}
        <Hint error={!!error}>{error ? error.message : '加载中…'}</Hint>
      </MiddleColumn>
    )
  }

  const selection = resolveSelection(series, seasonId, episodeId)
  // 电影只有正片一集：跳过中栏，直接合并呈现剧头信息与正片绑定管理区
  if (series.type === 'movie') {
    return (
      <section className="min-h-0 min-w-0 flex-1 md:overflow-y-auto">
        <RightPanel series={series} selection={selection} compact={compact} />
      </section>
    )
  }
  // 手机端 (< md) 下，只有显式进入 /season、选中单集或错误页时才切入右栏
  const rightPanelActive = Boolean(selection.missing || selection.episode || episodeId === 'season')
  return (
    <>
      {(!compact || !rightPanelActive) && (
        <SeriesColumn
          series={series}
          selection={selection}
          compact={compact}
          className="md:w-72 md:shrink-0 md:border-r lg:w-80"
        />
      )}
      {(!compact || rightPanelActive) && (
        <section className="min-h-0 min-w-0 flex-1 md:overflow-y-auto">
          <RightPanel series={series} selection={selection} compact={compact} />
        </section>
      )}
    </>
  )
}

/** 右栏：集面板、季面板，或季、集已经不存在时的提示 */
function RightPanel({
  series,
  selection,
  compact,
}: {
  series: SeriesDetail
  selection: Selection
  compact: boolean
}) {
  const path = useCatalogPath()
  const { season, episode } = selection
  if (selection.missing === 'season') {
    return (
      <>
        {compact && <DrillHeader leading={<CatalogDrawerButton />} title={series.title} />}
        <NotFound what="这一季" backTo={path(series.id)} backLabel={series.title} />
      </>
    )
  }
  if (selection.missing === 'episode') {
    // 电影在界面上没有季，返回这部电影
    const movie = series.type === 'movie'
    return (
      <>
        {compact && <DrillHeader leading={<CatalogDrawerButton />} title={series.title} />}
        <NotFound
          what="这一集"
          backTo={movie ? path(series.id) : path(series.id, selection.season.id)}
          backLabel={movie ? series.title : seasonName(selection.season)}
        />
      </>
    )
  }
  if (season && episode) {
    return (
      <EpisodePanel
        key={episode.id}
        series={series}
        season={season}
        episode={episode}
        compact={compact}
      />
    )
  }
  return season ? (
    <SeasonPanel key={season.id} series={series} season={season} compact={compact} />
  ) : null
}

function MiddleColumn({ children, className }: { children: ReactNode; className?: string }) {
  return <section className={cn('min-h-0 md:overflow-y-auto', className)}>{children}</section>
}

function SeriesNotFound() {
  const path = useCatalogPath()
  return <NotFound what="这部剧" backTo={path()} backLabel="目录" />
}
