import { useMemo, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  ChevronDownIcon,
  ChevronRightIcon,
  Loader2Icon,
  PencilIcon,
  RefreshCwIcon,
  SlidersHorizontalIcon,
  Trash2Icon,
} from 'lucide-react'
import { toast } from 'sonner'

import { refetchSeasonBinding, type SeasonBindingRefetchScope } from '@/api/bindings'
import { isApiStatus } from '@/api/request'
import {
  backfillSeasonBinding,
  deleteSeasonBinding,
  setFollow,
  type SeasonBinding,
  type SeasonBindingDetail,
} from '@/api/season-bindings'
import type { Season } from '@/api/series'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { ErrorNote } from '@/components/ErrorNote'
import { InfoTip } from '@/components/InfoTip'
import { Tip } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'
import { useElapsed } from '@/hooks/use-elapsed'
import {
  isRefetching,
  isRunning,
  useSeasonBinding,
  useWatchSeasonBinding,
} from '@/hooks/use-season-bindings'
import { useReloadSeries } from '@/hooks/use-series'
import { useSettings } from '@/hooks/use-settings'
import { followRuleText } from '@/lib/follow'
import { formatDateTime } from '@/lib/time'

import BatchOffsetPopover from './BatchOffsetPopover'
import { EditCollectionForm } from './CollectionForm'
import { EditFolderForm } from './FolderForm'
import { EpisodeStatusLink, ItemTable, itemStatusClass } from './PreviewTable'
import { episodeText, itemStatusText, seasonBindingName } from './season-binding'
import {
  OverflowMenu,
  RefetchSplitButton,
  RelativeTime,
  SourceLink,
  StatusBadge,
  useCatalogPath,
} from './shared'

const deadCollectionTip =
  '上次检查时合集已不存在或已下架；已经建出的绑定不受影响，追更开着时照常检查，恢复后自动变回正常'

/**
 * 一个季绑定的卡片，两种季绑定共用：名称与来源、集号对应、默认偏移、建出的绑定数；
 * 合集另有状态、完结标记、失败/待补建计数、追更开关、上次检查与补建进度。
 * 支持批量调整偏移、编辑、立即补建、删除，以及带集号直达链接的条目表。
 */
export default function SeasonBindingCard({
  binding,
  summaryUpdatedAt,
  seriesId,
  seriesTitle = '',
  originalTitle,
  season,
}: {
  /** 剧详情里的这个季绑定 */
  binding: SeasonBinding
  /** 剧详情取到的时间，与轮询到的详情比较哪个新 */
  summaryUpdatedAt: number
  seriesId: number
  seriesTitle?: string
  originalTitle?: string | null
  season: Season
}) {
  const [expanded, setExpanded] = useState(false)
  const [editing, setEditing] = useState(false)
  const [batchOffsetAnchor, setBatchOffsetAnchor] = useState<'button' | 'menu' | null>(null)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [clearRefetchConfirmOpen, setClearRefetchConfirmOpen] = useState(false)
  const moreButtonRef = useRef<HTMLButtonElement>(null)
  const [error, setError] = useState<string | null>(null)
  const clearError = () => setError(null)
  const showError = (e: Error) => setError(e.message)
  // 显示剧详情与轮询到的详情里较新的那一份：补建与批量重拉进度随轮询实时更新
  const {
    view,
    detail,
    error: detailError,
    refetch,
  } = useSeasonBinding(binding, summaryUpdatedAt, expanded)
  const running = isRunning(view)
  const elapsed = useElapsed(running)
  const refetching = isRefetching(view)
  const refetchElapsed = useElapsed(refetching)
  const watch = useWatchSeasonBinding()
  const reload = useReloadSeries()

  const follow = useMutation({
    mutationFn: (on: boolean) => setFollow(binding.id, on),
    onMutate: clearError,
    onSuccess: (d, on) => {
      toast.success(on ? '已打开追更，正在后台补建' : '已关闭追更')
      // 剧列表上的追更标记随之更新
      return watch(d)
    },
    onError: showError,
  })
  const backfill = useMutation({
    mutationFn: () => backfillSeasonBinding(binding.id),
    onMutate: clearError,
    onSuccess: (d) => {
      toast.success(d.kind === 'collection' ? '已开始补建' : '已补建')
      return watch(d)
    },
    onError: async (e) => {
      if (isApiStatus(e, 409)) {
        toast.error(e.message)
        // 正在补建：取一次详情，显示它的进度
        await refetch()
        return
      }
      showError(e)
    },
  })
  const batchRefetch = useMutation({
    mutationFn: (opts: { scope: SeasonBindingRefetchScope; clear: boolean }) =>
      refetchSeasonBinding(binding.id, opts),
    onMutate: clearError,
    onSuccess: async (res, opts) => {
      if (res.queued === 0) {
        toast.info(
          opts.scope === 'dead'
            ? '这个季绑定没有失效的远端绑定'
            : '这个季绑定没有可重新拉取的远端绑定',
        )
        return
      }
      toast.success(
        opts.clear
          ? `已在后台开始清空并重新拉取 ${res.queued} 个远端绑定`
          : `已在后台开始重新拉取 ${res.queued} 个远端绑定`,
      )
      if (res.running) {
        await Promise.all([refetch(), reload()])
      }
    },
    onError: async (e) => {
      if (isApiStatus(e, 409)) {
        toast.error(e.message)
        // 正在批量重新拉取：取一次详情立即进入轮询态
        await refetch()
        return
      }
      showError(e)
    },
  })
  const remove = useMutation({
    mutationFn: () => deleteSeasonBinding(binding.id),
    onMutate: clearError,
    onSuccess: () => {
      toast.success('已删除季绑定')
      return reload()
    },
    onError: (e) => {
      showError(e)
      // 已经不在了（例如在别处删掉了）：重新加载，卡片随之消失
      if (isApiStatus(e, 404)) return reload()
    },
  })
  const busy = remove.isPending
  const { data: settings } = useSettings()

  const collection = view.kind === 'collection' ? view : null
  const dead = collection?.status === 'dead'
  const failedCount = collection?.failedItemCount ?? 0
  const pendingCount = collection?.pendingItemCount ?? 0
  const name = seasonBindingName(view)
  const n = view.bindingCount
  const { remoteCount, deadCount } = useMemo(() => {
    if (!collection) return { remoteCount: 0, deadCount: 0 }
    let remote = 0
    let deadRemote = 0
    for (const ep of season.episodes) {
      for (const b of ep.bindings) {
        if (b.seasonBindingId !== view.id || b.kind !== 'remote') continue
        remote++
        if (b.status === 'dead') deadRemote++
      }
    }
    return { remoteCount: remote, deadCount: deadRemote }
  }, [collection, season.episodes, view.id])
  const refetchDisabled = batchRefetch.isPending || refetching || busy
  return (
    <article aria-label={name} className="@container grid min-w-0 gap-2 rounded-lg border p-3">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 space-y-0.5">
          <div className="flex flex-wrap items-center gap-1.5">
            {collection && <StatusBadge dead={dead} deadTitle={deadCollectionTip} />}
            {collection?.sourceUrl ? (
              <SourceLink href={collection.sourceUrl}>{name}</SourceLink>
            ) : (
              <span className="font-medium break-all">{name}</span>
            )}
            {collection?.finished && (
              <Badge variant="secondary" className="h-4 px-1.5 text-[10px]">
                已完结
              </Badge>
            )}
            {failedCount > 0 && (
              <Tip content="上次补建中有条目失败，展开条目表查看具体原因">
                <Badge
                  variant="outline"
                  className="h-4 border-amber-500/40 bg-amber-500/10 px-1.5 text-[10px] text-amber-700 dark:text-amber-400"
                >
                  {failedCount} 项补建失败
                </Badge>
              </Tip>
            )}
            {pendingCount > 0 && (
              <Badge variant="outline" className="h-4 px-1.5 text-[10px]">
                {pendingCount} 项待补建
              </Badge>
            )}
          </div>
          <div className="text-xs text-muted-foreground">
            {view.kind === 'collection'
              ? view.sourceLabel
              : `上传的弹幕文件夹 · ${view.entryCount} 个条目`}
          </div>
        </div>
        {collection && (
          <div className="flex shrink-0 items-center gap-1.5">
            <Tip content={settings && `开着时${followRuleText(settings.follow)}`}>
              <label className="flex shrink-0 items-center gap-1.5 text-xs coarse:min-h-9 coarse:gap-2">
                <Switch
                  size="sm"
                  checked={collection.follow}
                  disabled={follow.isPending || busy}
                  onCheckedChange={(on) => follow.mutate(on)}
                />
                追更
              </label>
            </Tip>
            {settings && (
              <InfoTip label="追更说明" content={`开着时${followRuleText(settings.follow)}`} />
            )}
          </div>
        )}
      </div>

      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span>
          {collection ? '合集' : ''}第 {view.mappingFrom} 集 = 本地第 {view.mappingTo} 集
        </span>
        <span>建出 {n} 个绑定</span>
        {view.defaultOffset !== 0 && (
          <span className="tabular-nums">默认偏移 {view.defaultOffset} 秒</span>
        )}
        {collection &&
          (collection.lastCheckedAt ? (
            <RelativeTime prefix="上次检查" at={collection.lastCheckedAt} />
          ) : (
            <span>还没有检查</span>
          ))}
        {!collection && <span>上传于 {formatDateTime(view.createdAt)}</span>}
        {collection?.lastError && (
          <span
            className={
              !dead && collection.follow
                ? 'text-amber-700 dark:text-amber-400'
                : 'text-muted-foreground'
            }
          >
            {dead ? `源已失效：${collection.lastError}` : `上次检查：${collection.lastError}`}
          </span>
        )}
        {running && (
          <span className="inline-flex items-center gap-1 text-foreground">
            <Loader2Icon className="size-3 animate-spin" />
            补建中 {elapsed}s
          </span>
        )}
        {refetching && (
          <span className="inline-flex items-center gap-1 text-foreground">
            <Loader2Icon className="size-3 animate-spin" />
            重新拉取中 {refetchElapsed}s
          </span>
        )}
      </div>

      <div className="flex flex-wrap items-center justify-end gap-1">
        <BatchOffsetPopover
          binding={view}
          disabled={busy}
          open={batchOffsetAnchor !== null}
          onOpenChange={(next) => setBatchOffsetAnchor(next ? 'button' : null)}
          anchor={batchOffsetAnchor === 'menu' ? moreButtonRef : undefined}
          triggerClassName="hidden @md:inline-flex"
        />
        <Button
          variant="outline"
          size="sm"
          className="hidden @md:inline-flex"
          disabled={editing || busy}
          onClick={() => {
            clearError()
            setEditing(true)
          }}
        >
          <PencilIcon />
          编辑
        </Button>
        <Tip
          content={
            collection
              ? '现在检查一次合集，为缺的集补建绑定；追更关着时也能用'
              : '按保存的条目为缺的集建出绑定'
          }
        >
          <Button
            variant="outline"
            size="sm"
            disabled={backfill.isPending || busy}
            onClick={() => backfill.mutate()}
          >
            {backfill.isPending ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
            立即补建
          </Button>
        </Tip>
        {collection && remoteCount > 0 && (
          <RefetchSplitButton
            tip="对该季绑定建出的全部远端绑定增量重新拉取，只增不删"
            loading={batchRefetch.isPending}
            disabled={refetchDisabled}
            onRefetch={() => batchRefetch.mutate({ scope: 'all', clear: false })}
          >
            {deadCount > 0 && (
              <DropdownMenuItem
                disabled={refetchDisabled}
                onClick={() => batchRefetch.mutate({ scope: 'dead', clear: false })}
              >
                <RefreshCwIcon />
                仅重试失效绑定（{deadCount}）
              </DropdownMenuItem>
            )}
            <DropdownMenuItem
              variant="destructive"
              disabled={refetchDisabled}
              onClick={() => setClearRefetchConfirmOpen(true)}
            >
              <RefreshCwIcon />
              清空后重新拉取（{remoteCount}）
            </DropdownMenuItem>
          </RefetchSplitButton>
        )}
        <div className="ml-1 hidden border-l pl-1 @md:block">
          <Button
            variant="ghost"
            size="sm"
            className="text-destructive"
            disabled={busy}
            onClick={() => setDeleteConfirmOpen(true)}
          >
            {busy && <Loader2Icon className="animate-spin" />}
            删除
          </Button>
        </div>
        <OverflowMenu triggerRef={moreButtonRef}>
          <DropdownMenuItem disabled={busy} onClick={() => setBatchOffsetAnchor('menu')}>
            <SlidersHorizontalIcon />
            批量调整偏移
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={editing || busy}
            onClick={() => {
              clearError()
              setEditing(true)
            }}
          >
            <PencilIcon />
            编辑
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem
            variant="destructive"
            disabled={busy}
            onClick={() => setDeleteConfirmOpen(true)}
          >
            <Trash2Icon />
            删除
          </DropdownMenuItem>
        </OverflowMenu>
      </div>

      {collection && (
        <ConfirmDialog
          open={clearRefetchConfirmOpen}
          onOpenChange={setClearRefetchConfirmOpen}
          title="清空后重新拉取这个季绑定？"
          confirmLabel="清空并重新拉取"
          onConfirm={() => batchRefetch.mutate({ scope: 'all', clear: true })}
        >
          <p>
            将对该季绑定建出的 {remoteCount}{' '}
            个远端绑定按顺序逐个先完整拉取一遍，成功后清空旧弹幕并写入新弹幕。
          </p>
          <p className="font-medium text-destructive">源上已经删除或不可用的弹幕可能会丢失。</p>
          <p>单条拉取失败时保留该绑定原有弹幕，不删除绑定也不改动偏移。</p>
        </ConfirmDialog>
      )}

      <ConfirmDialog
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title="删除这个季绑定？"
        confirmLabel="删除"
        onConfirm={() => remove.mutate()}
      >
        <p>
          它建出的 {n} 个绑定会连同弹幕一起删除
          {collection ? '' : '，上传的文件也一起删除'}，无法恢复。
        </p>
        {running && <p>正在进行的补建会随即停下。</p>}
        {refetching && <p>正在进行的批量重新拉取会跳过已删除的绑定。</p>}
      </ConfirmDialog>

      {remove.isPending && (
        <p className="inline-flex items-center gap-1 text-xs text-muted-foreground">
          <Loader2Icon className="size-3 animate-spin" />
          正在删除季绑定…
        </p>
      )}

      {editing &&
        (view.kind === 'collection' ? (
          <EditCollectionForm
            binding={view}
            episodes={season.episodes}
            seriesTitle={seriesTitle}
            originalTitle={originalTitle}
            onClose={() => setEditing(false)}
          />
        ) : (
          <EditFolderForm
            binding={view}
            episodes={season.episodes}
            onClose={() => setEditing(false)}
          />
        ))}

      <button
        type="button"
        aria-expanded={expanded}
        className="inline-flex w-fit items-center gap-1 text-xs text-muted-foreground hover:text-foreground coarse:min-h-8"
        onClick={() => setExpanded(!expanded)}
      >
        {expanded ? (
          <ChevronDownIcon className="size-3" />
        ) : (
          <ChevronRightIcon className="size-3" />
        )}
        条目表
      </button>
      {expanded && (
        <EntryTable detail={detail} error={detailError} seriesId={seriesId} season={season} />
      )}

      {error && <ErrorNote onClose={clearError}>{error}</ErrorNote>}
    </article>
  )
}

/**
 * 条目表：各条目按补建的语义逐条显示状态，上次补建失败的以琥珀色写出原因；
 * 表下用黄色提示列出没有条目、绑定还留着的槽位（补建不删，保存一次表单会删掉）。
 * 集号可直接点击跳转到对应单集面板。
 */
function EntryTable({
  detail,
  error,
  seriesId,
  season,
}: {
  detail?: SeasonBindingDetail
  error: Error | null
  seriesId: number
  season: Season
}) {
  const path = useCatalogPath()
  const episodeByNumber = useMemo(() => {
    const map = new Map<number, number>()
    for (const ep of season.episodes) map.set(ep.number, ep.id)
    return map
  }, [season.episodes])

  const episodeLink = (episodeNumber: number) => {
    const epId = episodeByNumber.get(episodeNumber)
    return epId === undefined ? undefined : path(seriesId, season.id, epId)
  }

  if (!detail) {
    return error ? (
      <ErrorNote>{error.message}</ErrorNote>
    ) : (
      <p className="text-xs text-muted-foreground">加载中…</p>
    )
  }
  return (
    <div className="grid gap-2">
      {detail.items.length === 0 ? (
        <p className="text-xs text-muted-foreground">没有条目。</p>
      ) : (
        <ItemTable
          label="条目表"
          items={detail.items}
          statusHead="状态"
          episodeLink={episodeLink}
          getStatus={(item) => ({
            text: `${itemStatusText(item)}${item.lastError ? ` · 上次失败：${item.lastError}` : ''}`,
            className: item.lastError
              ? 'text-amber-700 dark:text-amber-400'
              : itemStatusClass[item.status],
            title: item.lastErrorAt ? `失败于 ${formatDateTime(item.lastErrorAt)}` : undefined,
          })}
        />
      )}
      {detail.emptySlots.length > 0 && (
        <div
          role="note"
          aria-label="没有条目的槽位"
          className="rounded-md bg-amber-50 p-2 text-xs text-amber-900 dark:bg-amber-950/40 dark:text-amber-200"
        >
          <p className="font-medium">没有条目、绑定还留着（{detail.emptySlots.length}）</p>
          <ul>
            {detail.emptySlots.map((slot) => (
              <li key={slot.bindingId}>
                <EpisodeStatusLink
                  text={episodeText(slot.episodeNumber, slot.title)}
                  episodeNumber={slot.episodeNumber}
                  episodeLink={episodeLink}
                />
                {slot.dead && '（失效）'}
              </li>
            ))}
          </ul>
          <p className="mt-1 text-amber-700 dark:text-amber-300">
            {detail.kind === 'collection' ? '合集' : '文件夹'}
            里已经没有对到这些集的条目。补建不会删它们；编辑并保存一次季绑定会删掉。
          </p>
        </div>
      )}
    </div>
  )
}
