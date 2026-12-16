import { useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  ChevronDownIcon,
  ChevronRightIcon,
  Loader2Icon,
  PencilIcon,
  RefreshCwIcon,
  SlidersHorizontalIcon,
} from 'lucide-react'
import { Link } from 'react-router'
import { toast } from 'sonner'

import { isApiStatus } from '@/api/request'
import {
  backfillSeasonBinding,
  deleteSeasonBinding,
  setFollow,
  updateSeasonBindingOffset,
  type SeasonBinding,
  type SeasonBindingDetail,
  type SeasonBindingOffsetMode,
} from '@/api/season-bindings'
import type { Season } from '@/api/series'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ErrorNote } from '@/components/ErrorNote'
import { InfoTip } from '@/components/InfoTip'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Switch } from '@/components/ui/switch'
import { useElapsed } from '@/hooks/use-elapsed'
import { isRunning, useSeasonBinding, useWatchSeasonBinding } from '@/hooks/use-season-bindings'
import { useReloadSeries } from '@/hooks/use-series'
import { useSettings } from '@/hooks/use-settings'
import { followRuleText } from '@/lib/follow'
import { formatAgo, formatDateTime } from '@/lib/time'
import { cn } from '@/lib/utils'

import { MAX_OFFSET, parseOffset } from './catalog'
import { EditCollectionForm } from './CollectionForm'
import { EditFolderForm } from './FolderForm'
import { ItemTable, itemStatusClass } from './PreviewTable'
import { episodeText, itemStatusText, mappingHint, seasonBindingName } from './season-binding'
import { RelativeTime, SourceLink, StatusBadge, useCatalogPath } from './shared'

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
  season,
}: {
  /** 剧详情里的这个季绑定 */
  binding: SeasonBinding
  /** 剧详情取到的时间，与轮询到的详情比较哪个新 */
  summaryUpdatedAt: number
  seriesId: number
  season: Season
}) {
  const [expanded, setExpanded] = useState(false)
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const clearError = () => setError(null)
  const showError = (e: Error) => setError(e.message)
  // 显示剧详情与轮询到的详情里较新的那一份：补建进行中建出的绑定数等逐条更新
  const {
    view,
    detail,
    error: detailError,
    refetch,
  } = useSeasonBinding(binding, summaryUpdatedAt, expanded)
  const running = isRunning(view)
  const elapsed = useElapsed(running)
  const watch = useWatchSeasonBinding()
  const reload = useReloadSeries()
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
  return (
    <article
      aria-label={name}
      className={cn(
        'grid gap-2 rounded-lg border p-3',
        (dead || failedCount > 0) && 'border-destructive/40',
      )}
    >
      <div className="flex items-start gap-2">
        {collection && (
          <div className="flex shrink-0 items-center gap-1">
            <StatusBadge dead={dead} deadTitle={deadCollectionTip} />
            {dead && <InfoTip label="失效状态说明" content={deadCollectionTip} />}
          </div>
        )}
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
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
              <Badge
                variant="destructive"
                className="h-4 px-1.5 text-[10px]"
                title="上次补建中有条目失败，展开条目表查看具体原因"
              >
                {failedCount} 项补建失败
              </Badge>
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
            <label
              className="flex shrink-0 items-center gap-1.5 text-xs coarse:min-h-9 coarse:gap-2"
              title={settings && `开着时${followRuleText(settings.follow)}`}
            >
              <Switch
                size="sm"
                checked={collection.follow}
                disabled={follow.isPending || busy}
                onCheckedChange={(on) => follow.mutate(on)}
              />
              追更
            </label>
            {settings && (
              <InfoTip label="追更说明" content={`开着时${followRuleText(settings.follow)}`} />
            )}
          </div>
        )}
      </div>

      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <span title={mappingHint(collection ? '合集' : '')}>
          {collection ? '合集' : ''}第 {view.mappingFrom} 集 = 本地第 {view.mappingTo} 集
        </span>
        <span>建出 {n} 个绑定</span>
        {view.defaultOffset !== 0 && (
          <span className="tabular-nums">默认偏移 {view.defaultOffset} 秒</span>
        )}
        {collection &&
          (collection.lastCheckedAt ? (
            <RelativeTime
              prefix="上次检查"
              at={collection.lastCheckedAt}
              formatAgoFn={formatAgo}
              formatFullFn={formatDateTime}
            />
          ) : (
            <span>还没有检查</span>
          ))}
        {!collection && <span>上传于 {formatDateTime(view.createdAt)}</span>}
        {collection?.lastError && (
          <span className="text-destructive">上次检查：{collection.lastError}</span>
        )}
        {running && (
          <span className="inline-flex items-center gap-1 text-foreground">
            <Loader2Icon className="size-3 animate-spin" />
            补建中 {elapsed}s
          </span>
        )}
      </div>

      <div className="flex flex-wrap items-center justify-end gap-1">
        <BatchOffsetPopover binding={view} disabled={busy} />
        <Button
          variant="outline"
          size="sm"
          disabled={editing || busy}
          title={
            collection
              ? '换合集、改集号规则和集号对应，先预览再保存'
              : '换文件夹、改集号规则和集号对应，先预览再保存'
          }
          onClick={() => {
            clearError()
            setEditing(true)
          }}
        >
          <PencilIcon />
          编辑
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={backfill.isPending || busy}
          title={
            collection
              ? '现在检查一次合集，为缺的集补建绑定；追更关着时也能用'
              : '按保存的条目为缺的集建出绑定'
          }
          onClick={() => backfill.mutate()}
        >
          {backfill.isPending ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
          立即补建
        </Button>
        <div className="ml-1 border-l pl-1">
          <ConfirmButton
            trigger={
              <Button variant="ghost" size="sm" className="text-destructive" disabled={busy}>
                {busy && <Loader2Icon className="animate-spin" />}
                删除
              </Button>
            }
            title="删除这个季绑定？"
            confirmLabel="删除"
            onConfirm={() => remove.mutate()}
          >
            <p>
              它建出的 {n} 个绑定会连同弹幕一起删除
              {collection ? '' : '，上传的文件也一起删除'}，无法恢复。
            </p>
            {running && <p>正在进行的补建会随即停下。</p>}
          </ConfirmButton>
        </div>
      </div>

      {editing &&
        (view.kind === 'collection' ? (
          <EditCollectionForm binding={view} onClose={() => setEditing(false)} />
        ) : (
          <EditFolderForm binding={view} onClose={() => setEditing(false)} />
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
      {expanded && <EntryTable detail={detail} error={detailError} episodeLink={episodeLink} />}

      {error && <ErrorNote onClose={clearError}>{error}</ErrorNote>}
    </article>
  )
}

/** 批量调整季绑定默认偏移与已建槽位偏移 */
function BatchOffsetPopover({ binding, disabled }: { binding: SeasonBinding; disabled: boolean }) {
  const [open, setOpen] = useState(false)
  const [mode, setMode] = useState<SeasonBindingOffsetMode>('set')
  const [text, setText] = useState(String(binding.defaultOffset))
  const [updateDefault, setUpdateDefault] = useState(true)
  const [applyToSlots, setApplyToSlots] = useState(true)
  const watch = useWatchSeasonBinding()

  const parsed = parseOffset(text)
  const save = useMutation({
    mutationFn: () =>
      updateSeasonBindingOffset(binding.id, {
        mode,
        value: parsed!,
        updateDefault,
        applyToSlots,
      }),
    onSuccess: (detail) => {
      toast.success(
        mode === 'set' ? `已批量设置偏移为 ${parsed} 秒` : `已批量增减偏移 ${parsed} 秒`,
      )
      setOpen(false)
      return watch(detail)
    },
  })

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (next) {
          setText(mode === 'set' ? String(binding.defaultOffset) : '')
          save.reset()
        }
      }}
    >
      <PopoverTrigger
        render={
          <Button
            variant="outline"
            size="sm"
            disabled={disabled}
            title="批量调整默认偏移或全部已建槽位绑定的偏移"
          />
        }
      >
        <SlidersHorizontalIcon />
        批量偏移
      </PopoverTrigger>
      <PopoverContent align="end" className="grid w-72 gap-2.5 text-xs">
        <PopoverHeader>
          <PopoverTitle>批量调整偏移</PopoverTitle>
        </PopoverHeader>
        <div role="group" aria-label="偏移模式" className="flex gap-1">
          <Button
            type="button"
            size="xs"
            variant={mode === 'set' ? 'secondary' : 'outline'}
            aria-pressed={mode === 'set'}
            onClick={() => {
              setMode('set')
              setText(String(binding.defaultOffset))
            }}
          >
            统一设为
          </Button>
          <Button
            type="button"
            size="xs"
            variant={mode === 'delta' ? 'secondary' : 'outline'}
            aria-pressed={mode === 'delta'}
            onClick={() => {
              setMode('delta')
              setText('')
            }}
          >
            增减偏移
          </Button>
        </div>
        <div className="flex items-center gap-1.5">
          <Input
            aria-label="批量偏移（秒）"
            className="h-7 flex-1 text-right tabular-nums"
            inputMode="decimal"
            placeholder={mode === 'set' ? '例如 -3.5' : '例如 +2 或 -1.5'}
            aria-invalid={text.trim() !== '' && parsed === null}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
          <span className="text-muted-foreground">秒</span>
        </div>
        <p className="text-[11px] text-muted-foreground">
          正数表示弹幕延后，负数表示提前（范围 ±{MAX_OFFSET} 秒）。
        </p>
        <div className="grid gap-1.5">
          <label className="flex cursor-pointer items-center gap-2">
            <Checkbox checked={applyToSlots} onCheckedChange={(v) => setApplyToSlots(v)} />
            应用到已建出的 {binding.bindingCount} 个槽位绑定
          </label>
          <label className="flex cursor-pointer items-center gap-2">
            <Checkbox checked={updateDefault} onCheckedChange={(v) => setUpdateDefault(v)} />
            同步更新默认偏移（新补建或替换时继承）
          </label>
        </div>
        {save.error && <ErrorNote onClose={save.reset}>{save.error.message}</ErrorNote>}
        <div className="flex justify-end gap-1.5">
          <Button type="button" size="xs" variant="ghost" onClick={() => setOpen(false)}>
            取消
          </Button>
          <Button
            type="button"
            size="xs"
            disabled={save.isPending || parsed === null || (!updateDefault && !applyToSlots)}
            onClick={() => save.mutate()}
          >
            {save.isPending && <Loader2Icon className="size-3 animate-spin" />}
            应用
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  )
}

/**
 * 条目表：各条目按补建的语义逐条显示状态，上次补建失败的标红并写出原因；
 * 表下用黄色提示列出没有条目、绑定还留着的槽位（补建不删，保存一次表单会删掉）。
 * 集号可直接点击跳转到对应单集面板。
 */
function EntryTable({
  detail,
  error,
  episodeLink,
}: {
  detail?: SeasonBindingDetail
  error: Error | null
  episodeLink: (episodeNumber: number) => string | undefined
}) {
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
            className: item.lastError ? 'text-destructive' : itemStatusClass[item.status],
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
            {detail.emptySlots.map((slot) => {
              const to = episodeLink(slot.episodeNumber)
              return (
                <li key={slot.bindingId}>
                  {to ? (
                    <>
                      <Link to={to} className="underline underline-offset-2">
                        第 {slot.episodeNumber} 集
                      </Link>
                      {' · '}
                      {slot.title}
                    </>
                  ) : (
                    episodeText(slot.episodeNumber, slot.title)
                  )}
                  {slot.dead && '（失效）'}
                </li>
              )
            })}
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
