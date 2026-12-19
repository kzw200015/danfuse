import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  DownloadIcon,
  FolderUpIcon,
  Loader2Icon,
  MoreHorizontalIcon,
  PlusIcon,
  RefreshCwIcon,
} from 'lucide-react'
import { toast } from 'sonner'

import { refetchSeason, type SeasonRefetchScope } from '@/api/bindings'
import { seasonExportUrl } from '@/api/export'
import type { SeasonBindingKind } from '@/api/season-bindings'
import { deleteSeason, type Season, type SeriesDetail } from '@/api/series'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { useReloadSeries, useSeries } from '@/hooks/use-series'
import { hasSourceCapability, useSettings } from '@/hooks/use-settings'

import { bindingStats, hasDanmaku, seasonName } from './catalog'
import { AddCollectionForm } from './CollectionForm'
import DeleteButton from './DeleteButton'
import ExportButton from './ExportButton'
import { AddFolderForm } from './FolderForm'
import SeasonBindingCard from './SeasonBindingCard'
import { useCatalogPath } from './shared'

/**
 * 季面板：这一季的信息、批量重新拉取、季绑定，以及"删除这一季"。
 * 桌面与平板挂在右栏，手机端嵌在季页的「整季绑定」Tab 内（embedded=true 时省略外层已展示的剧名行）。
 */
export default function SeasonPanel({
  series,
  season,
  embedded = false,
}: {
  series: SeriesDetail
  season: Season
  embedded?: boolean
}) {
  const path = useCatalogPath()
  const stats = bindingStats(season.episodes)
  const remoteCount = season.episodes
    .flatMap((e) => e.bindings)
    .filter((b) => b.kind === 'remote').length
  // 与剧详情同一份缓存，不另外请求；季绑定卡片用它判断剧详情和轮询到的详情哪个新
  const { dataUpdatedAt } = useSeries(series.id)
  const reloadSeries = useReloadSeries()
  const { data: settings } = useSettings()
  const canCollection = hasSourceCapability(settings, 'collectionLink')
  // 展开的添加表单；父级以 season.id 为 key，切季时组件自然重置
  const [adding, setAdding] = useState<SeasonBindingKind | null>(null)
  const open = adding !== null && (adding !== 'collection' || canCollection) ? adding : null
  const close = () => setAdding(null)

  const [refetchMenuOpen, setRefetchMenuOpen] = useState(false)
  const batchRefetch = useMutation({
    mutationFn: (scope: SeasonRefetchScope) => refetchSeason(season.id, scope),
    onSuccess: (res, scope) => {
      setRefetchMenuOpen(false)
      if (res.queued === 0) {
        toast.info(scope === 'dead' ? '这一季没有失效的远端绑定' : '这一季没有可重新拉取的远端绑定')
        return
      }
      toast.success(`已在后台开始批量重新拉取 ${res.queued} 个远端绑定`)
      return reloadSeries()
    },
  })

  const canExport = season.episodes.some(hasDanmaku)
  const exportOptions = [
    {
      href: seasonExportUrl(season.id),
      label: '原始导出（ZIP）',
      description: '每集一个子目录，每个绑定一份 XML，保留原文',
    },
    {
      href: seasonExportUrl(season.id, { merged: true }),
      label: '合并导出（ZIP）',
      description: '每集单份 XML（已校正偏移、屏蔽、去重并按设置转简繁）',
    },
  ]

  return (
    <div
      className={
        embedded
          ? '@container mx-auto grid max-w-3xl gap-4 p-3'
          : '@container mx-auto grid max-w-3xl gap-4 p-5'
      }
    >
      <div>
        {!embedded && <div className="text-xs text-muted-foreground">{series.title}</div>}
        <h2 className="text-lg font-semibold">
          {seasonName(season)}
          {season.title && <span className="ml-2 font-normal">{season.title}</span>}
        </h2>
        <div className="text-xs text-muted-foreground">
          {season.episodes.length} 集 · 已绑定 {stats.bound} 集
          {stats.dead > 0 && <span className="text-destructive"> · {stats.dead} 个失效绑定</span>} ·
          季 ID {season.id}
        </div>
      </div>

      <section aria-label="季绑定" className="grid gap-3 border-t pt-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-medium">季绑定（{season.seasonBindings.length}）</h3>
          <div className="flex flex-wrap items-center gap-1">
            <div className="hidden items-center gap-1 @md:flex">
              {remoteCount > 0 && (
                <Popover open={refetchMenuOpen} onOpenChange={setRefetchMenuOpen}>
                  <PopoverTrigger
                    render={
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={batchRefetch.isPending}
                        title="在后台顺序重新拉取本季远端绑定"
                      />
                    }
                  >
                    {batchRefetch.isPending ? (
                      <Loader2Icon className="animate-spin" />
                    ) : (
                      <RefreshCwIcon />
                    )}
                    批量重新拉取
                  </PopoverTrigger>
                  <PopoverContent align="end" className="grid w-56 gap-1 p-1.5">
                    <button
                      type="button"
                      className="grid gap-0.5 rounded-md px-2.5 py-1.5 text-left transition-colors hover:bg-muted"
                      onClick={() => batchRefetch.mutate('all')}
                    >
                      <span className="text-xs font-medium">全部远端绑定（{remoteCount}）</span>
                      <span className="text-[11px] text-muted-foreground">
                        逐个增量拉取新弹幕，不删除已有弹幕
                      </span>
                    </button>
                    {stats.dead > 0 && (
                      <button
                        type="button"
                        className="grid gap-0.5 rounded-md px-2.5 py-1.5 text-left transition-colors hover:bg-muted"
                        onClick={() => batchRefetch.mutate('dead')}
                      >
                        <span className="text-xs font-medium text-destructive">
                          仅重试失效绑定（{stats.dead}）
                        </span>
                        <span className="text-[11px] text-muted-foreground">
                          重新检测失效源，恢复后自动变回正常
                        </span>
                      </button>
                    )}
                  </PopoverContent>
                </Popover>
              )}
              <ExportButton
                label="导出 ZIP"
                title="导出这一季各集的弹幕（可选原始按绑定拆分或合并每集单 XML）"
                disabled={!canExport}
                options={exportOptions}
              />
            </div>
            {canCollection && (
              <Button
                variant={open === 'collection' ? 'secondary' : 'outline'}
                size="sm"
                aria-pressed={open === 'collection'}
                onClick={() => setAdding(open === 'collection' ? null : 'collection')}
              >
                <PlusIcon />
                绑定合集
              </Button>
            )}
            <Button
              variant={open === 'folder' ? 'secondary' : 'outline'}
              size="sm"
              aria-pressed={open === 'folder'}
              onClick={() => setAdding(open === 'folder' ? null : 'folder')}
            >
              <FolderUpIcon />
              上传弹幕文件夹
            </Button>
            <div className="@md:hidden">
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={
                    <Button
                      variant="outline"
                      size="icon-sm"
                      aria-label="本季更多操作"
                      title="更多操作"
                    />
                  }
                >
                  {batchRefetch.isPending ? (
                    <Loader2Icon className="animate-spin" />
                  ) : (
                    <MoreHorizontalIcon />
                  )}
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-auto min-w-56">
                  {remoteCount > 0 && (
                    <>
                      <DropdownMenuGroup>
                        <DropdownMenuLabel>批量重新拉取</DropdownMenuLabel>
                        <DropdownMenuItem
                          disabled={batchRefetch.isPending}
                          className="flex-col items-start gap-0.5 py-1.5"
                          onClick={() => batchRefetch.mutate('all')}
                        >
                          <span className="inline-flex items-center gap-1.5 text-xs font-medium">
                            <RefreshCwIcon className="size-3.5" />
                            全部远端绑定（{remoteCount}）
                          </span>
                          <span className="text-[11px] text-muted-foreground">
                            逐个增量拉取新弹幕，不删除已有弹幕
                          </span>
                        </DropdownMenuItem>
                        {stats.dead > 0 && (
                          <DropdownMenuItem
                            variant="destructive"
                            disabled={batchRefetch.isPending}
                            className="flex-col items-start gap-0.5 py-1.5"
                            onClick={() => batchRefetch.mutate('dead')}
                          >
                            <span className="inline-flex items-center gap-1.5 text-xs font-medium">
                              <RefreshCwIcon className="size-3.5" />
                              仅重试失效绑定（{stats.dead}）
                            </span>
                            <span className="text-[11px] text-muted-foreground">
                              重新检测失效源，恢复后自动变回正常
                            </span>
                          </DropdownMenuItem>
                        )}
                      </DropdownMenuGroup>
                      <DropdownMenuSeparator />
                    </>
                  )}
                  <DropdownMenuGroup>
                    <DropdownMenuLabel>导出 ZIP</DropdownMenuLabel>
                    {exportOptions.map((opt) =>
                      canExport ? (
                        <DropdownMenuItem
                          key={opt.href}
                          render={<a href={opt.href} download />}
                          className="flex-col items-start gap-0.5 py-1.5"
                        >
                          <span className="inline-flex items-center gap-1.5 text-xs font-medium">
                            <DownloadIcon className="size-3.5" />
                            {opt.label}
                          </span>
                          <span className="text-[11px] text-muted-foreground">
                            {opt.description}
                          </span>
                        </DropdownMenuItem>
                      ) : (
                        <DropdownMenuItem
                          key={opt.href}
                          disabled
                          className="flex-col items-start gap-0.5 py-1.5"
                        >
                          <span className="inline-flex items-center gap-1.5 text-xs font-medium">
                            <DownloadIcon className="size-3.5" />
                            {opt.label}
                          </span>
                          <span className="text-[11px] text-muted-foreground">
                            {opt.description}
                          </span>
                        </DropdownMenuItem>
                      ),
                    )}
                  </DropdownMenuGroup>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
        </div>
        {batchRefetch.error && (
          <ErrorNote onClose={batchRefetch.reset}>{batchRefetch.error.message}</ErrorNote>
        )}
        <p className="text-xs text-muted-foreground">
          {canCollection
            ? '把合集绑到这一季上，按集号对应在后台为各集建出绑定，开着追更时自动补建新出的集；手上有整季的弹幕存档时上传弹幕文件夹。季绑定建出的绑定只能在这里改。'
            : '手上有整季的弹幕存档时上传弹幕文件夹，按集号对应当场为各集建出绑定。季绑定建出的绑定只能在这里改。'}
        </p>
        {open === 'collection' && <AddCollectionForm seasonId={season.id} onClose={close} />}
        {open === 'folder' && <AddFolderForm seasonId={season.id} onClose={close} />}
        {season.seasonBindings.map((sb) => (
          <SeasonBindingCard
            key={sb.id}
            binding={sb}
            summaryUpdatedAt={dataUpdatedAt}
            seriesId={series.id}
            season={season}
          />
        ))}
      </section>

      <div className="border-t pt-4">
        <DeleteButton
          label="删除这一季"
          name={seasonName(season)}
          target={season}
          remove={() => deleteSeason(season.id)}
          backTo={path(series.id)}
        />
      </div>
    </div>
  )
}
