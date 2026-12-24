import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from 'react'
import {
  ListFilterIcon,
  PanelLeftCloseIcon,
  RadioTowerIcon,
  TriangleAlertIcon,
  XIcon,
} from 'lucide-react'
import { Link, useLocation, useSearchParams } from 'react-router'

import { ResponsivePopover } from '@/components/ResponsivePopover'
import { SearchInput } from '@/components/SearchInput'
import { Tip } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { useSeriesList } from '@/hooks/use-series'
import { cn } from '@/lib/utils'

import {
  categorySearch,
  defaultSeriesFilters,
  filterSeries,
  parseCatalogQuery,
  seriesCategories,
  seriesFilterOptions,
  seriesMeta,
  seriesSorts,
  updateCatalogSearch,
  type SeriesFilters,
  type SeriesSort,
} from './catalog'
import { Hint, Poster, scrollIntoView, useCatalogPath } from './shared'

/**
 * 左栏：剧列表，按分类、搜索词、筛选条件与排序过滤（全部保存在 URL 查询参数中，切页或刷新保留）。
 * 支持按 "/" 快捷键聚焦搜索框；空目录提供前往同步页的引导。
 */
export default function SeriesList({
  selectedId,
  inDrawer = false,
  searchInputRef,
  scrollTopRef,
  onSelectSeries,
  onCollapse,
  className,
}: {
  selectedId?: number
  inDrawer?: boolean
  searchInputRef: RefObject<HTMLInputElement | null>
  /** 由目录页持有的滚动位置 ref，在固定列与抽屉切换时原地恢复且避免每帧触发重渲染 */
  scrollTopRef: RefObject<number>
  onSelectSeries?: () => void
  /** 宽屏桌面固定左栏时提供收起按钮，放在左栏自身顶部以符合页面层级 */
  onCollapse?: () => void
  className?: string
}) {
  const { pathname } = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const { keyword, category, filters, sort } = useMemo(
    () => parseCatalogQuery(searchParams),
    [searchParams],
  )
  // setSearchParams 经 React Router 的 startTransition 调度，直接把 URL keyword 绑给受控 input
  // 会在离散输入事件结束时被 React 回写旧值，打断中文输入法（IME）组合态；组合期间也暂不写 URL。
  const [inputValue, setInputValue] = useState(keyword)
  const composingRef = useRef(false)
  const lastSubmittedRef = useRef(keyword)
  const path = useCatalogPath()
  const { data, error } = useSeriesList()
  const listRef = useRef<HTMLUListElement>(null)
  const restoredScrollRef = useRef(false)
  const hasData = Boolean(data)

  useEffect(() => {
    if (keyword === lastSubmittedRef.current) return
    composingRef.current = false
    lastSubmittedRef.current = keyword
    setInputValue(keyword)
  }, [keyword])

  const list = useMemo(
    () => (data ? filterSeries(data, { keyword, category, ...filters, sort }) : []),
    [data, keyword, category, filters, sort],
  )

  useLayoutEffect(() => {
    if (!hasData || restoredScrollRef.current) return
    const el = listRef.current
    if (!el) return
    restoredScrollRef.current = true
    if (scrollTopRef.current > 0) {
      el.scrollTop = scrollTopRef.current
    }
  }, [hasData, scrollTopRef])

  const scrollSelectedIntoView = useCallback(
    (el: HTMLElement | null) => {
      if (el && scrollTopRef.current === 0) scrollIntoView(el)
    },
    [scrollTopRef],
  )

  const updateQuery = (
    patch: Parameters<typeof updateCatalogSearch>[1],
    { replace = false }: { replace?: boolean } = {},
  ) => {
    setSearchParams((prev) => updateCatalogSearch(prev, patch), { replace })
  }

  const commitKeyword = (next: string) => {
    if (next === lastSubmittedRef.current) return
    lastSubmittedRef.current = next
    updateQuery({ keyword: next }, { replace: true })
  }

  const activeFilterChips = seriesFilterOptions.filter((o) => filters[o.key])
  const hasActiveConstraints =
    keyword.trim().length > 0 ||
    category !== 'all' ||
    activeFilterChips.length > 0 ||
    sort !== 'premiere'

  const clearAll = () => {
    composingRef.current = false
    lastSubmittedRef.current = ''
    setInputValue('')
    updateQuery({
      keyword: '',
      category: 'all',
      filters: defaultSeriesFilters,
      sort: 'premiere',
    })
  }

  return (
    <aside className={cn('flex min-h-0 flex-col', className)}>
      <div
        className={cn(
          !inDrawer &&
            'max-md:sticky max-md:top-0 max-md:z-20 max-md:border-b max-md:bg-background/95 max-md:pt-[env(safe-area-inset-top)] max-md:backdrop-blur',
        )}
      >
        <div className="flex items-center gap-1 p-2">
          <SearchInput
            ref={searchInputRef}
            containerClassName="min-w-0 flex-1"
            placeholder="筛选剧名 / 原名"
            aria-label="筛选剧名或原名"
            shortcut="/"
            value={inputValue}
            onValueChange={(value) => {
              setInputValue(value)
              if (!composingRef.current) commitKeyword(value)
            }}
            onClear={() => {
              composingRef.current = false
              commitKeyword('')
            }}
            onCompositionStart={() => {
              composingRef.current = true
            }}
            onCompositionEnd={(e) => {
              composingRef.current = false
              const value = e.currentTarget.value
              setInputValue(value)
              commitKeyword(value)
            }}
          />
          <FiltersPopover
            filters={filters}
            sort={sort}
            onChangeFilters={(next) => updateQuery({ filters: next })}
            onChangeSort={(next) => updateQuery({ sort: next })}
          />
          {onCollapse && (
            <Tip content="收起剧列表">
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label="收起剧列表"
                aria-expanded={true}
                onClick={onCollapse}
              >
                <PanelLeftCloseIcon />
              </Button>
            </Tip>
          )}
        </div>
        <nav aria-label="分类" className="px-2 pb-2">
          <div className="grid grid-cols-3 rounded-lg bg-muted p-0.5">
            {seriesCategories.map((c) => {
              const selected = c.value === category
              return (
                <Link
                  key={c.value}
                  to={{ pathname, search: categorySearch(searchParams, c.value) }}
                  aria-current={selected ? 'true' : undefined}
                  className={cn(
                    'inline-flex h-6 items-center justify-center rounded-md text-xs font-medium whitespace-nowrap transition-all outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 coarse:h-8',
                    selected
                      ? 'bg-background text-foreground shadow-xs dark:bg-input/60'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  {c.label}
                </Link>
              )
            })}
          </div>
        </nav>
      </div>
      {(activeFilterChips.length > 0 || sort !== 'premiere') && (
        <div className="flex flex-wrap items-center gap-1 px-2 pb-2" aria-label="生效条件">
          {activeFilterChips.map((chip) => (
            <Badge key={chip.key} variant="secondary" className="gap-1 pr-1 text-[11px]">
              {chip.label}
              <button
                type="button"
                aria-label={`移除筛选 ${chip.label}`}
                className="rounded-full p-0.5 hover:bg-muted-foreground/20"
                onClick={() => updateQuery({ filters: { ...filters, [chip.key]: false } })}
              >
                <XIcon className="size-2.5" />
              </button>
            </Badge>
          ))}
          {sort !== 'premiere' && (
            <Badge variant="outline" className="gap-1 pr-1 text-[11px]">
              排序：{seriesSorts.find((s) => s.value === sort)?.label}
              <button
                type="button"
                aria-label="恢复默认排序"
                className="rounded-full p-0.5 hover:bg-muted-foreground/20"
                onClick={() => updateQuery({ sort: 'premiere' })}
              >
                <XIcon className="size-2.5" />
              </button>
            </Badge>
          )}
          <button
            type="button"
            className="text-[11px] text-muted-foreground hover:text-foreground"
            onClick={clearAll}
          >
            清空
          </button>
        </div>
      )}
      {data ? (
        <>
          <div className="flex items-center justify-between px-3 pb-1 text-xs text-muted-foreground tabular-nums">
            <span>
              {hasActiveConstraints && list.length !== data.length
                ? `${list.length} / ${data.length} 部`
                : `${list.length} 部`}
            </span>
          </div>
          {list.length === 0 && (
            <div className="grid justify-items-start gap-2 px-4 py-4">
              <p className="text-sm text-muted-foreground">
                {data.length === 0
                  ? '目录是空的，同步之后会出现在这里。'
                  : keyword.trim()
                    ? '没有匹配的剧'
                    : activeFilterChips.length > 0
                      ? '没有符合筛选条件的剧'
                      : `没有${seriesCategories.find((c) => c.value === category)?.label}`}
              </p>
              {data.length === 0 ? (
                <Link to="/sync" className={buttonVariants({ variant: 'outline', size: 'sm' })}>
                  前往同步页
                </Link>
              ) : (
                hasActiveConstraints && (
                  <Button variant="outline" size="xs" onClick={clearAll}>
                    清除筛选条件
                  </Button>
                )
              )}
            </div>
          )}
          <ul
            ref={listRef}
            onScroll={(e) => {
              scrollTopRef.current = e.currentTarget.scrollTop
            }}
            className={cn('min-h-0 flex-1', inDrawer ? 'overflow-y-auto' : 'md:overflow-y-auto')}
          >
            {list.map((s) => {
              const selected = s.id === selectedId
              return (
                <li key={s.id}>
                  <Link
                    to={path(s.id)}
                    ref={selected ? scrollSelectedIntoView : undefined}
                    aria-current={selected ? 'true' : undefined}
                    onClick={onSelectSeries}
                    className={cn(
                      'flex items-center gap-2.5 px-3 py-2.5 hover:bg-muted/60 md:py-1.5',
                      selected && 'bg-muted',
                    )}
                  >
                    <Poster seriesId={s.id} posterHash={s.posterHash} className="w-8 rounded-sm" />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1">
                        <span className="truncate text-sm font-medium">{s.title}</span>
                        {s.following && (
                          <Tip content="追更中">
                            <span role="img" aria-label="追更中" className="shrink-0">
                              <RadioTowerIcon className="size-3 text-emerald-700 dark:text-emerald-400" />
                            </span>
                          </Tip>
                        )}
                        {s.tmdbId === null && (
                          <Tip content="没有 TMDB ID：同步时按标题和年份对应，标题或年份变了会多出一部剧">
                            <span role="img" aria-label="没有 TMDB ID" className="shrink-0">
                              <TriangleAlertIcon className="size-3 text-amber-700 dark:text-amber-400" />
                            </span>
                          </Tip>
                        )}
                      </div>
                      <div className="text-xs text-muted-foreground">
                        {seriesMeta(s)}
                        {s.type === 'tv' && ` · ${s.seasonCount} 季`}
                      </div>
                    </div>
                    <div className="shrink-0 text-right text-xs text-muted-foreground tabular-nums">
                      <Tip content="已绑定集数 / 总集数">
                        <div>
                          {s.boundEpisodeCount}/{s.episodeCount}
                        </div>
                      </Tip>
                      {s.seasonBindingFailureCount > 0 && (
                        <Tip content={`共 ${s.seasonBindingFailureCount} 处季绑定补建或检查失败`}>
                          <div className="text-amber-700 dark:text-amber-400">
                            {s.seasonBindingFailureCount} 失败
                          </div>
                        </Tip>
                      )}
                    </div>
                  </Link>
                </li>
              )
            })}
          </ul>
        </>
      ) : (
        <Hint error={!!error}>{error ? error.message : '加载中…'}</Hint>
      )}
    </aside>
  )
}

/** 筛选与排序：放在弹出层里，有筛选或非默认排序时按钮高亮 */
function FiltersPopover({
  filters,
  sort,
  onChangeFilters,
  onChangeSort,
}: {
  filters: SeriesFilters
  sort: SeriesSort
  onChangeFilters: (value: SeriesFilters) => void
  onChangeSort: (value: SeriesSort) => void
}) {
  const activeCount =
    seriesFilterOptions.filter((o) => filters[o.key]).length + (sort !== 'premiere' ? 1 : 0)
  const active = activeCount > 0
  return (
    <ResponsivePopover
      align="end"
      title="筛选条件"
      triggerTip="筛选与排序"
      popoverClassName="w-60 gap-2.5"
      sheetBodyClassName="grid gap-3"
      trigger={
        <Button
          variant={active ? 'secondary' : 'ghost'}
          size="icon"
          className="relative"
          aria-label="筛选条件"
        >
          <ListFilterIcon />
          {active && (
            <span
              aria-hidden="true"
              className="absolute -top-0.5 -right-0.5 flex size-4 items-center justify-center rounded-full bg-primary text-[10px] font-medium text-primary-foreground tabular-nums"
            >
              {activeCount}
            </span>
          )}
        </Button>
      }
    >
      <div className="grid gap-1.5">
        {seriesFilterOptions.map((o) => (
          <label
            key={o.key}
            className="flex cursor-pointer items-center gap-2 text-sm max-md:min-h-10 coarse:min-h-10"
          >
            <Checkbox
              checked={filters[o.key]}
              onCheckedChange={(checked) => onChangeFilters({ ...filters, [o.key]: checked })}
            />
            {o.optionLabel}
          </label>
        ))}
      </div>
      <div className="grid gap-1.5 border-t pt-2.5">
        <div className="text-xs font-medium">排序方式</div>
        <div role="group" aria-label="排序方式" className="flex flex-wrap gap-1.5">
          {seriesSorts.map((s) => (
            <Button
              key={s.value}
              type="button"
              size="xs"
              className="max-md:h-8 max-md:px-3"
              variant={sort === s.value ? 'secondary' : 'outline'}
              aria-pressed={sort === s.value}
              onClick={() => onChangeSort(s.value)}
            >
              {s.label}
            </Button>
          ))}
        </div>
      </div>
      <div className="grid gap-1 border-t pt-2.5 text-xs text-muted-foreground">
        <div className="flex items-center gap-1.5">
          <RadioTowerIcon className="size-3 shrink-0 text-emerald-700 dark:text-emerald-400" />
          <span>追更中（已开启合集追更）</span>
        </div>
        <div className="flex items-start gap-1.5">
          <TriangleAlertIcon className="mt-0.5 size-3 shrink-0 text-amber-700 dark:text-amber-400" />
          <span>无 TMDB ID（改标题或年份会新建剧）</span>
        </div>
      </div>
    </ResponsivePopover>
  )
}
