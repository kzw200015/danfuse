import { useState } from 'react'
import { FolderUpIcon, PlusIcon } from 'lucide-react'

import { seasonExportUrl } from '@/api/export'
import { deleteSeason, type Season, type SeriesDetail } from '@/api/series'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { useSeries } from '@/hooks/use-series'
import {
  bangumiCollectionSources,
  hasSourceCapability,
  usableSearchSources,
  useSettings,
} from '@/hooks/use-settings'

import { BatchRefetchButton, BatchRefetchMenuItems, useBatchRefetch } from './BatchRefetchButton'
import { bangumiSubjectUrl, bindingStats, hasDanmaku, seasonName } from './catalog'
import { AddCollectionForm } from './CollectionForm'
import DeleteButton from './DeleteButton'
import ExportButton, { ExportMenuItems } from './ExportButton'
import { AddFolderForm } from './FolderForm'
import SeasonBindingCard from './SeasonBindingCard'
import { BangumiQuickLink, OverflowMenu, useCatalogPath } from './shared'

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
  const { data: settings } = useSettings()
  const canCollection =
    hasSourceCapability(settings, 'collectionLink') || usableSearchSources(settings).length > 0
  const bangumiSources = bangumiCollectionSources(settings)
  // 展开的添加表单；父级以 season.id 为 key，切季时组件自然重置
  const [adding, setAdding] = useState<
    | { kind: 'collection'; initialLink?: string; initialAdapter?: string; seq: number }
    | { kind: 'folder' }
    | null
  >(null)
  const open = adding !== null && (adding.kind !== 'collection' || canCollection) ? adding : null
  const close = () => setAdding(null)
  const openCollection = (initialLink?: string, initialAdapter?: string) =>
    setAdding((prev) => ({
      kind: 'collection',
      initialLink,
      initialAdapter,
      seq: prev?.kind === 'collection' ? prev.seq + 1 : 1,
    }))

  const batchRefetch = useBatchRefetch({
    seasonId: season.id,
    remoteCount,
    deadCount: stats.dead,
    subjectLabel: '这一季',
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
          {season.episodes.length} 集 · 已绑定 {stats.bound} 集 · 季 ID {season.id}
        </div>
        <BangumiQuickLink
          id={season.bangumiSubjectId}
          urlOf={bangumiSubjectUrl}
          bindIcon={<PlusIcon />}
          sources={bangumiSources.length > 1 ? bangumiSources : undefined}
          onBind={canCollection ? openCollection : undefined}
        />
      </div>

      <section aria-label="季绑定" className="grid gap-3 border-t pt-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-medium">季绑定（{season.seasonBindings.length}）</h3>
          <div className="flex flex-wrap items-center gap-1">
            <div className="hidden items-center gap-1 @md:flex">
              <BatchRefetchButton
                options={batchRefetch.options}
                open={batchRefetch.menuOpen}
                onOpenChange={batchRefetch.setMenuOpen}
                isPending={batchRefetch.isPending}
                onSelect={batchRefetch.trigger}
              />
              <ExportButton
                label="导出 ZIP"
                title="导出这一季各集的弹幕（可选原始按绑定拆分或合并每集单 XML）"
                disabled={!canExport}
                options={exportOptions}
              />
            </div>
            {canCollection && (
              <Button
                variant={open?.kind === 'collection' ? 'secondary' : 'outline'}
                size="sm"
                aria-pressed={open?.kind === 'collection'}
                onClick={() => (open?.kind === 'collection' ? close() : openCollection())}
              >
                <PlusIcon />
                绑定合集
              </Button>
            )}
            <Button
              variant={open?.kind === 'folder' ? 'secondary' : 'outline'}
              size="sm"
              aria-pressed={open?.kind === 'folder'}
              onClick={() => setAdding(open?.kind === 'folder' ? null : { kind: 'folder' })}
            >
              <FolderUpIcon />
              上传弹幕文件夹
            </Button>
            <OverflowMenu
              label="本季更多操作"
              loading={batchRefetch.isPending}
              contentClassName="w-auto min-w-56"
            >
              <BatchRefetchMenuItems
                options={batchRefetch.options}
                isPending={batchRefetch.isPending}
                onSelect={batchRefetch.trigger}
              />
              <ExportMenuItems label="导出 ZIP" options={exportOptions} disabled={!canExport} />
            </OverflowMenu>
          </div>
        </div>
        {batchRefetch.error && (
          <ErrorNote onClose={batchRefetch.resetError}>{batchRefetch.error.message}</ErrorNote>
        )}
        <p className="text-xs text-muted-foreground">
          {canCollection
            ? '把合集绑到这一季上，按集号对应在后台为各集建出绑定，开着追更时自动补建新出的集；手上有整季的弹幕存档时上传弹幕文件夹。季绑定建出的绑定只能在这里改。'
            : '手上有整季的弹幕存档时上传弹幕文件夹，按集号对应当场为各集建出绑定。季绑定建出的绑定只能在这里改。'}
        </p>
        {open?.kind === 'collection' && (
          <AddCollectionForm
            key={open.seq}
            seasonId={season.id}
            episodes={season.episodes}
            seriesTitle={series.title}
            originalTitle={series.originalTitle}
            initialLink={open.initialLink}
            initialAdapter={open.initialAdapter}
            onClose={close}
          />
        )}
        {open?.kind === 'folder' && (
          <AddFolderForm seasonId={season.id} episodes={season.episodes} onClose={close} />
        )}
        {season.seasonBindings.map((sb) => (
          <SeasonBindingCard
            key={sb.id}
            binding={sb}
            summaryUpdatedAt={dataUpdatedAt}
            seriesId={series.id}
            seriesTitle={series.title}
            originalTitle={series.originalTitle}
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
