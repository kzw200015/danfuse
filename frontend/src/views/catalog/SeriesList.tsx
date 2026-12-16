import { useEffect, useRef } from 'react'
import { ListFilterIcon, RadioTowerIcon, SearchIcon, TriangleAlertIcon, XIcon } from 'lucide-react'
import { Link, useLocation, useSearchParams } from 'react-router'

import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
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
  className,
}: {
  selectedId?: number
  className?: string
}) {
  const { pathname } = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const { keyword, category, filters, sort } = parseCatalogQuery(searchParams)
  const path = useCatalogPath()
  const { data, error } = useSeriesList()
  const searchInputRef = useRef<HTMLInputElement>(null)

  const list = data ? filterSeries(data, { keyword, category, ...filters, sort }) : []

  const updateQuery = (
    patch: Parameters<typeof updateCatalogSearch>[1],
    { replace = false }: { replace?: boolean } = {},
  ) => {
    setSearchParams(updateCatalogSearch(searchParams, patch), { replace })
  }

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return
      const target = e.target as HTMLElement | null
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        return
      }
      if (!searchInputRef.current || searchInputRef.current.offsetParent === null) return
      e.preventDefault()
      searchInputRef.current.focus()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  const activeFilterChips = seriesFilterOptions.filter((o) => filters[o.key])
  const hasActiveConstraints =
    keyword.trim().length > 0 ||
    category !== 'all' ||
    activeFilterChips.length > 0 ||
    sort !== 'premiere'

  const clearAll = () => {
    updateQuery({
      keyword: '',
      category: 'all',
      filters: defaultSeriesFilters,
      sort: 'premiere',
    })
  }

  return (
    <aside className={cn('flex min-h-0 flex-col md:border-r', className)}>
      <div className="flex items-center gap-1 p-2">
        <div className="relative min-w-0 flex-1">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            ref={searchInputRef}
            className={cn('pl-8', keyword && 'pr-8')}
            placeholder="筛选剧名 / 原名（/）"
            aria-label="筛选剧名或原名"
            value={keyword}
            onChange={(e) => updateQuery({ keyword: e.target.value }, { replace: true })}
          />
          {keyword && (
            <button
              type="button"
              aria-label="清除搜索"
              title="清除搜索"
              onClick={() => updateQuery({ keyword: '' }, { replace: true })}
              className="absolute top-1/2 right-1.5 inline-flex size-6 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground coarse:after:absolute coarse:after:-inset-2 coarse:after:content-['']"
            >
              <XIcon className="size-3.5" />
            </button>
          )}
        </div>
        <FiltersPopover
          filters={filters}
          sort={sort}
          onChangeFilters={(next) => updateQuery({ filters: next })}
          onChangeSort={(next) => updateQuery({ sort: next })}
        />
      </div>
      <nav aria-label="分类" className="flex gap-1 px-2 pb-2">
        {seriesCategories.map((c) => {
          const selected = c.value === category
          return (
            <Link
              key={c.value}
              to={{ pathname, search: categorySearch(searchParams, c.value) }}
              aria-current={selected ? 'true' : undefined}
              className={buttonVariants({
                size: 'xs',
                variant: selected ? 'secondary' : 'ghost',
              })}
            >
              {c.label}
            </Link>
          )
        })}
      </nav>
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
          <ul className="min-h-0 flex-1 overflow-y-auto">
            {list.map((s) => {
              const selected = s.id === selectedId
              const totalIssues = s.deadBindingCount + s.seasonBindingErrorCount
              return (
                <li key={s.id}>
                  <Link
                    to={path(s.id)}
                    ref={selected ? scrollIntoView : undefined}
                    aria-current={selected ? 'true' : undefined}
                    className={cn(
                      'flex items-center gap-2.5 px-3 py-2.5 hover:bg-muted/60 md:py-1.5',
                      selected && 'bg-muted',
                    )}
                  >
                    <Poster imageId={s.posterImageId} className="w-8 rounded-sm" />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1">
                        <span className="truncate text-sm font-medium">{s.title}</span>
                        {s.following && (
                          <span role="img" aria-label="追更中" title="追更中" className="shrink-0">
                            <RadioTowerIcon className="size-3 text-emerald-700 dark:text-emerald-400" />
                          </span>
                        )}
                        {s.tmdbId === null && (
                          <span
                            role="img"
                            aria-label="没有 TMDB ID"
                            title="没有 TMDB ID：同步时按标题和年份对应，标题或年份变了会多出一部剧"
                            className="shrink-0"
                          >
                            <TriangleAlertIcon className="size-3 text-amber-700 dark:text-amber-400" />
                          </span>
                        )}
                      </div>
                      <div className="text-xs text-muted-foreground">
                        {seriesMeta(s)}
                        {s.type === 'tv' && ` · ${s.seasonCount} 季`}
                      </div>
                    </div>
                    <div className="shrink-0 text-right text-xs text-muted-foreground tabular-nums">
                      <div title="已绑定集数 / 总集数">
                        {s.boundEpisodeCount}/{s.episodeCount}
                      </div>
                      {s.deadBindingCount > 0 && (
                        <div className="text-destructive">{s.deadBindingCount} 失效</div>
                      )}
                      {s.seasonBindingErrorCount > 0 && (
                        <div
                          className="text-destructive"
                          title={`共 ${s.seasonBindingErrorCount} 处季绑定合集失效或补建失败`}
                        >
                          {s.seasonBindingErrorCount} 季异常
                        </div>
                      )}
                      {totalIssues === 0 && null}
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
    <Popover>
      <PopoverTrigger
        render={
          <Button
            variant={active ? 'secondary' : 'ghost'}
            size="icon"
            className="relative"
            aria-label="筛选条件"
            title="筛选与排序"
          />
        }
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
      </PopoverTrigger>
      <PopoverContent align="end" className="w-60 gap-2.5">
        <PopoverHeader>
          <PopoverTitle>筛选条件</PopoverTitle>
        </PopoverHeader>
        <div className="grid gap-1.5">
          {seriesFilterOptions.map((o) => (
            <label
              key={o.key}
              className="flex cursor-pointer items-center gap-2 text-sm coarse:min-h-10"
            >
              <Checkbox
                checked={filters[o.key]}
                onCheckedChange={(checked) => onChangeFilters({ ...filters, [o.key]: checked })}
              />
              {o.optionLabel}
            </label>
          ))}
        </div>
        <div className="grid gap-1.5 border-t pt-2">
          <div className="text-xs font-medium">排序方式</div>
          <div role="group" aria-label="排序方式" className="flex flex-wrap gap-1">
            {seriesSorts.map((s) => (
              <Button
                key={s.value}
                type="button"
                size="xs"
                variant={sort === s.value ? 'secondary' : 'outline'}
                aria-pressed={sort === s.value}
                onClick={() => onChangeSort(s.value)}
              >
                {s.label}
              </Button>
            ))}
          </div>
        </div>
        <div className="grid gap-1 border-t pt-2 text-xs text-muted-foreground">
          <div className="flex items-center gap-1.5">
            <RadioTowerIcon className="size-3 shrink-0 text-emerald-700 dark:text-emerald-400" />
            <span>追更中（已开启合集追更）</span>
          </div>
          <div className="flex items-start gap-1.5">
            <TriangleAlertIcon className="mt-0.5 size-3 shrink-0 text-amber-700 dark:text-amber-400" />
            <span>无 TMDB ID（改标题或年份会新建剧）</span>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}
