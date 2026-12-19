import { useCallback, useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { PanelLeftOpenIcon, XIcon } from 'lucide-react'
import { useNavigate, useParams } from 'react-router'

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
import SeriesColumn, { type MobileSeasonTab } from './catalog/SeriesColumn'
import SeriesList from './catalog/SeriesList'
import { CatalogDrawerButton, DrillHeader, Hint, NotFound, useCatalogPath } from './catalog/shared'

/**
 * 目录页：剧列表 | 选中的剧 | 集面板或季面板，桌面与平板占满顶栏以下高度并分栏独立滚动。
 * 响应式策略：>= xl 可折叠三栏（左栏偏好持久化），md ~ xl 未选剧全区列表、选剧后中右常驻双栏 + 左抽屉，
 * < md 单栏工作区 + 左抽屉；电影跳过中栏直接合并呈现剧头与正片绑定。
 * 选中的剧、季、集都在地址栏里：/catalog[/:seriesId[/:seasonId[/:episodeId]]]（兼容历史 /season 尾段）
 */
export default function CatalogView() {
  const { seriesId, seasonId, episodeId } = useParams()
  const id = seriesId === undefined ? undefined : parseId(seriesId)
  const isDesktopXl = useMinBreakpoint('xl')
  const isMobile = useBelowBreakpoint('md')
  const desktopSidebarOpen = useLayoutStore((s) => s.desktopSidebarOpen)
  const toggleDesktopSidebar = useLayoutStore((s) => s.toggleDesktopSidebar)
  const inlineSearchInputRef = useRef<HTMLInputElement>(null)
  const drawerSearchInputRef = useRef<HTMLInputElement>(null)
  const seriesListScrollTopRef = useRef(0)
  const [pendingSearchFocus, setPendingSearchFocus] = useState(false)
  const clearSearchFocus = useCallback(() => setPendingSearchFocus(false), [])

  // 剧列表是否以固定列或主区直接展示在页面内（非抽屉模式）
  const seriesListInline = isDesktopXl ? desktopSidebarOpen : seriesId === undefined

  useEffect(() => () => useLayoutStore.getState().setDrawerOpen(false), [])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return
      if (isEditableTarget(e.target)) return
      e.preventDefault()
      if (seriesListInline) {
        inlineSearchInputRef.current?.focus()
      } else if (useLayoutStore.getState().drawerOpen) {
        drawerSearchInputRef.current?.focus()
      } else {
        setPendingSearchFocus(true)
        useLayoutStore.getState().setDrawerOpen(true)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [seriesListInline])

  return (
    <>
      <div className="flex min-w-0 flex-col md:h-[calc(100dvh-var(--app-topbar-h))] md:flex-row md:overflow-hidden">
        {seriesListInline ? (
          <SeriesList
            selectedId={id}
            searchInputRef={inlineSearchInputRef}
            scrollTopRef={seriesListScrollTopRef}
            onCollapse={isDesktopXl ? toggleDesktopSidebar : undefined}
            className={cn(
              isDesktopXl
                ? 'w-[17rem] shrink-0 border-r'
                : isMobile
                  ? 'w-full'
                  : 'mx-auto min-h-0 w-full max-w-3xl md:border-x',
            )}
          />
        ) : (
          !isMobile && (
            <div className="flex w-10 shrink-0 flex-col items-center border-r bg-muted/20 py-2">
              {isDesktopXl ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label="展开剧列表"
                  title="展开剧列表"
                  aria-expanded={false}
                  onClick={toggleDesktopSidebar}
                >
                  <PanelLeftOpenIcon />
                </Button>
              ) : (
                <CatalogDrawerButton />
              )}
            </div>
          )
        )}
        {seriesId === undefined ? (
          isDesktopXl && (
            <MiddleColumn>
              <Hint>选择一部剧</Hint>
            </MiddleColumn>
          )
        ) : id === undefined ? (
          <MiddleColumn>
            {isMobile && <DrillHeader leading={<CatalogDrawerButton />} title="目录" />}
            <SeriesNotFound />
          </MiddleColumn>
        ) : (
          <SelectedSeries id={id} seasonId={seasonId} episodeId={episodeId} compact={isMobile} />
        )}
      </div>

      <CatalogDrawer
        selectedId={id}
        seriesListInline={seriesListInline}
        searchInputRef={drawerSearchInputRef}
        scrollTopRef={seriesListScrollTopRef}
        pendingSearchFocus={pendingSearchFocus}
        onClearSearchFocus={clearSearchFocus}
      />
    </>
  )
}

/** 左侧剧列表抽屉：独立订阅 drawerOpen，避免开关抽屉连带重渲染整棵中右栏 */
function CatalogDrawer({
  selectedId,
  seriesListInline,
  searchInputRef,
  scrollTopRef,
  pendingSearchFocus,
  onClearSearchFocus,
}: {
  selectedId?: number
  seriesListInline: boolean
  searchInputRef: RefObject<HTMLInputElement | null>
  scrollTopRef: RefObject<number>
  pendingSearchFocus: boolean
  onClearSearchFocus: () => void
}) {
  const drawerOpen = useLayoutStore((s) => s.drawerOpen)
  const setDrawerOpen = useLayoutStore((s) => s.setDrawerOpen)
  const showDrawer = !seriesListInline && drawerOpen

  useEffect(() => {
    if (seriesListInline && drawerOpen) {
      setDrawerOpen(false)
      onClearSearchFocus()
    }
  }, [seriesListInline, drawerOpen, setDrawerOpen, onClearSearchFocus])

  useEffect(() => {
    if (!showDrawer || !pendingSearchFocus) return
    // 抽屉打开后由 Base UI initialFocus 聚焦，补一次兜底聚焦并清掉待聚焦标记
    const rafId = requestAnimationFrame(() => {
      searchInputRef.current?.focus()
      onClearSearchFocus()
    })
    return () => cancelAnimationFrame(rafId)
  }, [showDrawer, pendingSearchFocus, searchInputRef, onClearSearchFocus])

  const handleOpenChange = (open: boolean) => {
    setDrawerOpen(open)
    if (!open) onClearSearchFocus()
  }

  return (
    <Sheet open={showDrawer} onOpenChange={handleOpenChange}>
      <SheetContent
        side="left"
        showCloseButton={false}
        initialFocus={pendingSearchFocus ? searchInputRef : undefined}
        className="w-[min(20rem,85vw)] gap-0 p-0 pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] sm:max-w-xs"
      >
        <SheetHeader className="flex-row items-center justify-between border-b px-3 py-2.5">
          <SheetTitle className="text-sm">剧列表</SheetTitle>
          <SheetClose render={<Button variant="ghost" size="icon-sm" aria-label="关闭剧列表" />}>
            <XIcon />
          </SheetClose>
        </SheetHeader>
        <SeriesList
          selectedId={selectedId}
          inDrawer
          searchInputRef={searchInputRef}
          scrollTopRef={scrollTopRef}
          onSelectSeries={() => handleOpenChange(false)}
          className="min-h-0 flex-1"
        />
      </SheetContent>
    </Sheet>
  )
}

/** 中栏与右栏：加载选中的剧，按地址栏选中季和集 */
function SelectedSeries({
  id,
  seasonId,
  episodeId,
  compact,
}: {
  id: number
  seasonId?: string
  episodeId?: string
  /** < md（48rem）单栏季页（含分段 Tab）或单集全屏页；md 及以上中栏与右栏常驻双栏 */
  compact: boolean
}) {
  const navigate = useNavigate()
  const path = useCatalogPath()
  const { data: series, error } = useSeries(id)
  const selection = series ? resolveSelection(series, seasonId, episodeId) : undefined
  const legacySeasonId = selection?.legacySeason ? selection.season?.id : undefined
  const seriesType = series?.type
  const resolvedSeriesId = series?.id

  // 历史 /season 尾段平滑规范化为统一季路径（或电影路径），手机端保留「整季绑定」Tab 激活态
  useEffect(() => {
    if (resolvedSeriesId === undefined || legacySeasonId === undefined) return
    if (seriesType === 'movie') {
      void navigate(path(resolvedSeriesId), { replace: true })
    } else {
      void navigate(path(resolvedSeriesId, legacySeasonId), {
        replace: true,
        state: { seasonTab: 'bindings' satisfies MobileSeasonTab },
      })
    }
  }, [legacySeasonId, navigate, path, resolvedSeriesId, seriesType])

  if (isApiStatus(error, 404)) {
    return (
      <MiddleColumn>
        {compact && <DrillHeader leading={<CatalogDrawerButton />} title="目录" />}
        <SeriesNotFound />
      </MiddleColumn>
    )
  }
  if (!series || !selection) {
    return (
      <MiddleColumn>
        {compact && <DrillHeader leading={<CatalogDrawerButton />} title="目录" />}
        <Hint error={!!error}>{error ? error.message : '加载中…'}</Hint>
      </MiddleColumn>
    )
  }

  // 电影只有正片一集：跳过中栏，直接合并呈现剧头信息与正片绑定管理区
  if (series.type === 'movie') {
    return (
      <section className="min-h-0 min-w-0 flex-1 md:overflow-y-auto">
        <RightPanel series={series} selection={selection} compact={compact} />
      </section>
    )
  }

  // 手机端 (< md) 下，季视图同页承载「集列表 / 整季绑定」分段 Tab，仅在选中具体集或错误页时切入右栏
  const rightPanelActive = Boolean(selection.missing || selection.episode)
  return (
    <>
      {(!compact || !rightPanelActive) && (
        <SeriesColumn
          series={series}
          selection={selection}
          compact={compact}
          className="md:w-64 md:shrink-0 md:border-r lg:w-80"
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
  return season ? <SeasonPanel key={season.id} series={series} season={season} /> : null
}

function MiddleColumn({ children }: { children: ReactNode }) {
  return <section className="min-h-0 flex-1 md:overflow-y-auto">{children}</section>
}

function SeriesNotFound() {
  const path = useCatalogPath()
  return <NotFound what="这部剧" backTo={path()} backLabel="目录" />
}
