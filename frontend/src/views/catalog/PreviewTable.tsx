import { useMemo, useState, type ReactNode } from 'react'
import { Link } from 'react-router'

import type { Candidate, EntryOverride, Item, ItemStatus } from '@/api/season-bindings'
import type { Episode } from '@/api/series'
import { Tip } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { cn } from '@/lib/utils'

import {
  episodeText,
  matchSourceLabel,
  parseMappingNumber,
  previewStatusText,
} from './season-binding'

/** 条目状态的颜色：新建绿、替换蓝、对不上黄，其余灰。条目表与预览表共用 */
export const itemStatusClass: Record<ItemStatus, string> = {
  keep: 'text-muted-foreground',
  create: 'text-emerald-700 dark:text-emerald-400',
  replace: 'text-sky-700 dark:text-sky-400',
  alreadyBound: 'text-muted-foreground',
  unmatched: 'text-amber-700 dark:text-amber-400',
  beforeStart: 'text-muted-foreground',
  noEpisode: 'text-muted-foreground',
  ignored: 'text-muted-foreground',
}

/** 一条条目的状态展示：调用方只描述一次，由 ItemTable 分别适配桌面表格与移动端双行卡片 */
export interface ItemStatusDisplay {
  text: string
  className?: string
  title?: string
  rowClassName?: string
}

/** 预览表手动指定本地集号时的本季可选集 */
export type EpisodeOption = Pick<Episode, 'id' | 'number' | 'title'>

/** 预览表的行内条目覆盖控件所需的上下文与回调 */
export interface OverrideControls {
  episodes: EpisodeOption[]
  overrides: EntryOverride[]
  pinConflictEpisodes: Set<number>
  disabled?: boolean
  onPin: (entryKey: string, episode: number) => void
  onIgnore: (entryKey: string) => void
  onClear: (entryKey: string) => void
}

function isPinConflictItem(item: Item) {
  return item.matchSource === 'override' && item.status === 'unmatched'
}

/** 非自动匹配来源的徽标（Bangumi 匹配 / 手动指定） */
function MatchSourceBadge({ item }: { item: Item }) {
  const label = matchSourceLabel(item)
  if (!label) return null
  const isBangumi = item.matchSource === 'bangumiId'
  return (
    <Badge
      variant={!isBangumi && isPinConflictItem(item) ? 'destructive' : 'secondary'}
      className={cn(
        'mr-1.5 h-4 px-1.5 text-[10px]',
        isBangumi && 'bg-violet-100 text-violet-800 dark:bg-violet-950/60 dark:text-violet-300',
      )}
    >
      {label}
    </Badge>
  )
}

/** 把状态文本里的"第 N 集"渲染成直达该集面板的链接（仅当该集存在时） */
export function EpisodeStatusLink({
  text,
  episodeNumber,
  episodeLink,
}: {
  text: string
  episodeNumber: number | null
  episodeLink?: (episodeNumber: number) => string | undefined
}) {
  if (episodeNumber === null || !episodeLink) return text
  const to = episodeLink(episodeNumber)
  const prefix = `第 ${episodeNumber} 集`
  if (!to || !text.startsWith(prefix)) return text
  return (
    <>
      <Link to={to} className="underline underline-offset-2 hover:text-foreground">
        {prefix}
      </Link>
      {text.slice(prefix.length)}
    </>
  )
}

/**
 * 条目的表格，预览表与条目表共用：序号 | 条目 | statusHead（可选：操作）；
 * 响应自身容器宽度（@md）：宽容器下限高滚动并固定表头，窄容器下切为限高滚动的紧凑双行卡片。
 */
export function ItemTable({
  label,
  items,
  statusHead,
  getStatus,
  removed = [],
  episodeLink,
  renderAction,
}: {
  /** 表格的无障碍名称 */
  label: string
  items: Item[]
  statusHead: string
  getStatus: (item: Item) => ItemStatusDisplay
  /** 保存后要删的槽位，接在表尾标红划掉 */
  removed?: Candidate['removed']
  /** 提供时把对到的本地集号渲染成跳转链接 */
  episodeLink?: (episodeNumber: number) => string | undefined
  /** 提供时为每条条目渲染行内操作列（如指定本地集号 / 忽略 / 恢复默认） */
  renderAction?: (item: Item) => ReactNode
}) {
  const rows = items.map((item) => ({
    item,
    status: getStatus(item),
    action: renderAction?.(item),
  }))
  return (
    <div className="@container min-w-0">
      <div className="hidden max-h-[48dvh] overflow-auto rounded-md border @md:block">
        <Table aria-label={label} className="text-xs" containerClassName="overflow-visible">
          <TableHeader className="sticky top-0 z-10 bg-background">
            <TableRow>
              <TableHead className="w-12 text-right">序号</TableHead>
              <TableHead>条目</TableHead>
              <TableHead>{statusHead}</TableHead>
              {renderAction && <TableHead className="w-36 text-right">操作</TableHead>}
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map(({ item, status, action }, i) => (
              // 条目名称在一组里不重复，但后端给出的顺序就是位置，按位置作 key
              <TableRow key={i} className={status.rowClassName}>
                <TableCell className="text-right tabular-nums">{item.number ?? '—'}</TableCell>
                <TableCell className="whitespace-normal">{item.label}</TableCell>
                <TableCell className={cn('whitespace-normal', status.className)}>
                  <Tip content={status.title}>
                    <span className="inline">
                      <MatchSourceBadge item={item} />
                      <EpisodeStatusLink
                        text={status.text}
                        episodeNumber={item.episodeNumber}
                        episodeLink={episodeLink}
                      />
                    </span>
                  </Tip>
                </TableCell>
                {renderAction && <TableCell className="text-right">{action}</TableCell>}
              </TableRow>
            ))}
            {removed.map((slot) => (
              <TableRow
                key={`removed-${slot.bindingId}`}
                className="bg-destructive/5 text-destructive"
              >
                <TableCell className="text-right">—</TableCell>
                <TableCell className="whitespace-normal line-through">{slot.title}</TableCell>
                <TableCell className="whitespace-normal">
                  <EpisodeStatusLink
                    text={episodeText(slot.episodeNumber, '删除（没有条目对到这一集）')}
                    episodeNumber={slot.episodeNumber}
                    episodeLink={episodeLink}
                  />
                </TableCell>
                {renderAction && <TableCell />}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <ul
        className="max-h-[45dvh] divide-y overflow-y-auto rounded-md border text-xs @md:hidden"
        aria-label={`${label}（移动端列表）`}
      >
        {rows.map(({ item, status, action }, i) => (
          <li key={i} className={cn('grid gap-1 px-2.5 py-2', status.rowClassName)}>
            <div className="flex items-start gap-2">
              <Badge variant="secondary" className="shrink-0 tabular-nums">
                {item.number ?? '—'}
              </Badge>
              <span className="min-w-0 flex-1 font-medium break-all">{item.label}</span>
            </div>
            <Tip content={status.title}>
              <div className={cn('pl-0.5 break-words', status.className)}>
                <MatchSourceBadge item={item} />
                <EpisodeStatusLink
                  text={status.text}
                  episodeNumber={item.episodeNumber}
                  episodeLink={episodeLink}
                />
              </div>
            </Tip>
            {renderAction && <div className="flex flex-wrap gap-1 pt-0.5">{action}</div>}
          </li>
        ))}
        {removed.map((slot) => (
          <li
            key={`removed-${slot.bindingId}`}
            className="grid gap-1 bg-destructive/5 px-2.5 py-2 text-destructive"
          >
            <div className="flex items-start gap-2">
              <Badge variant="destructive" className="shrink-0">
                删
              </Badge>
              <span className="min-w-0 flex-1 break-all line-through">{slot.title}</span>
            </div>
            <div>
              <EpisodeStatusLink
                text={episodeText(slot.episodeNumber, '删除（没有条目对到这一集）')}
                episodeNumber={slot.episodeNumber}
                episodeLink={episodeLink}
              />
            </div>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** 弹层内容仅在展开时挂载，避免预览表关闭态为每行重复渲染本季集列表与输入状态 */
function PinEpisodePopoverBody({
  initialEpisode,
  episodes,
  onSelect,
}: {
  initialEpisode?: number
  episodes: EpisodeOption[]
  onSelect: (episode: number) => void
}) {
  const [customText, setCustomText] = useState(
    initialEpisode !== undefined ? String(initialEpisode) : '',
  )
  const parsedCustom = parseMappingNumber(customText)
  return (
    <>
      <div className="text-xs font-medium">指定本地集号</div>
      {episodes.length > 0 && (
        <div className="grid max-h-40 gap-0.5 overflow-y-auto">
          {episodes.map((ep) => (
            <button
              key={ep.id}
              type="button"
              className={cn(
                'flex items-center justify-between gap-2 rounded px-2 py-1 text-left text-xs hover:bg-muted',
                initialEpisode === ep.number && 'bg-muted font-medium',
              )}
              onClick={() => onSelect(ep.number)}
            >
              <span className="shrink-0 tabular-nums">第 {ep.number} 集</span>
              {ep.title && <span className="truncate text-muted-foreground">{ep.title}</span>}
            </button>
          ))}
        </div>
      )}
      <form
        className="flex items-center gap-1.5 border-t pt-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (parsedCustom === null) return
          onSelect(parsedCustom)
        }}
      >
        <Input
          aria-label="目标本地集号"
          placeholder="输入非负整数集号"
          inputMode="numeric"
          className="h-7 text-xs tabular-nums"
          value={customText}
          aria-invalid={customText.trim() !== '' && parsedCustom === null}
          onChange={(e) => setCustomText(e.target.value)}
        />
        <Button type="submit" size="xs" disabled={parsedCustom === null}>
          确定
        </Button>
      </form>
    </>
  )
}

/** 预览表行内条目覆盖控件：指定本地集号（本季已有集快捷选择 + 非负整数输入）、忽略、恢复默认 */
function OverrideActionCell({
  item,
  override,
  episodes,
  pinConflict,
  disabled,
  onPin,
  onIgnore,
  onClear,
}: {
  item: Item
  override?: EntryOverride
  episodes: EpisodeOption[]
  pinConflict: boolean
  disabled?: boolean
  onPin: (entryKey: string, episode: number) => void
  onIgnore: (entryKey: string) => void
  onClear: (entryKey: string) => void
}) {
  const [open, setOpen] = useState(false)
  const [openSeq, setOpenSeq] = useState(0)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) setOpenSeq((n) => n + 1)
  }

  return (
    <div className="inline-flex flex-wrap items-center justify-end gap-1">
      <Popover open={open} onOpenChange={handleOpenChange}>
        <PopoverTrigger
          render={
            <Button
              type="button"
              size="xs"
              variant={
                override?.action === 'pin' ? (pinConflict ? 'destructive' : 'secondary') : 'ghost'
              }
              disabled={disabled}
            />
          }
        >
          {override?.action === 'pin' ? `第 ${override.episode} 集` : '指定集号'}
        </PopoverTrigger>
        <PopoverContent align="end" className="grid w-60 gap-2 p-2.5">
          <PinEpisodePopoverBody
            key={openSeq}
            initialEpisode={override?.action === 'pin' ? override.episode : undefined}
            episodes={episodes}
            onSelect={(ep) => {
              onPin(item.entryKey, ep)
              setOpen(false)
            }}
          />
        </PopoverContent>
      </Popover>
      {override?.action !== 'ignore' && (
        <Button
          type="button"
          size="xs"
          variant="ghost"
          disabled={disabled}
          onClick={() => onIgnore(item.entryKey)}
        >
          忽略
        </Button>
      )}
      {override && (
        <Button
          type="button"
          size="xs"
          variant="ghost"
          disabled={disabled}
          onClick={() => onClear(item.entryKey)}
        >
          恢复默认
        </Button>
      )}
    </div>
  )
}

/**
 * 预览表：序号 | 条目 | 保存后（对到第几集和状态，替换写出原来的绑定）| 操作（行内条目覆盖）。
 * 支持按"全部 / 仅变更与异常"筛选，保存后要删的槽位接在表尾标红划掉。
 */
export default function PreviewTable({
  candidate,
  overrideControls,
}: {
  candidate: Candidate
  overrideControls: OverrideControls
}) {
  const [changesOnly, setChangesOnly] = useState(false)
  const overrideByKey = useMemo(() => {
    const map = new Map<string, EntryOverride>()
    for (const ov of overrideControls.overrides) map.set(ov.entryKey, ov)
    return map
  }, [overrideControls.overrides])
  const changedItems = candidate.items.filter(
    (it) => it.status !== 'keep' || overrideByKey.has(it.entryKey),
  )
  const hasKeep = candidate.items.length > changedItems.length
  const visibleItems = changesOnly ? changedItems : candidate.items
  const isRowPinConflict = (item: Item, ov?: EntryOverride) =>
    isPinConflictItem(item) ||
    (ov?.action === 'pin' && overrideControls.pinConflictEpisodes.has(ov.episode))

  return (
    <div className="grid gap-1.5">
      {hasKeep && (
        <div className="flex items-center gap-1" role="group" aria-label="预览筛选">
          <Button
            type="button"
            size="xs"
            variant={!changesOnly ? 'secondary' : 'ghost'}
            aria-pressed={!changesOnly}
            onClick={() => setChangesOnly(false)}
          >
            全部（{candidate.items.length + candidate.removed.length}）
          </Button>
          <Button
            type="button"
            size="xs"
            variant={changesOnly ? 'secondary' : 'ghost'}
            aria-pressed={changesOnly}
            onClick={() => setChangesOnly(true)}
          >
            仅变更与异常（{changedItems.length + candidate.removed.length}）
          </Button>
        </div>
      )}
      {visibleItems.length === 0 && candidate.removed.length === 0 ? (
        <p className="text-xs text-muted-foreground">没有变更或异常条目。</p>
      ) : (
        <ItemTable
          label="预览表"
          items={visibleItems}
          statusHead="保存后"
          getStatus={(item) => {
            const conflict = isRowPinConflict(item, overrideByKey.get(item.entryKey))
            return {
              text: previewStatusText(item),
              className: conflict ? 'text-destructive' : itemStatusClass[item.status],
              rowClassName: conflict ? 'bg-destructive/5' : undefined,
            }
          }}
          removed={candidate.removed}
          renderAction={(item) => {
            const ov = overrideByKey.get(item.entryKey)
            return (
              <OverrideActionCell
                item={item}
                override={ov}
                episodes={overrideControls.episodes}
                pinConflict={isRowPinConflict(item, ov)}
                disabled={overrideControls.disabled}
                onPin={overrideControls.onPin}
                onIgnore={overrideControls.onIgnore}
                onClear={overrideControls.onClear}
              />
            )
          }}
        />
      )}
    </div>
  )
}
