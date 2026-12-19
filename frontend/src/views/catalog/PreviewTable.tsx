import { useState } from 'react'
import { Link } from 'react-router'

import type { Candidate, Item, ItemStatus } from '@/api/season-bindings'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { cn } from '@/lib/utils'

import { episodeText, previewStatusText } from './season-binding'

/** 条目状态的颜色：新建绿、替换蓝、对不上黄，其余灰。条目表与预览表共用 */
export const itemStatusClass: Record<ItemStatus, string> = {
  keep: 'text-muted-foreground',
  create: 'text-emerald-700 dark:text-emerald-400',
  replace: 'text-sky-700 dark:text-sky-400',
  alreadyBound: 'text-muted-foreground',
  unmatched: 'text-amber-700 dark:text-amber-400',
  beforeStart: 'text-muted-foreground',
  noEpisode: 'text-muted-foreground',
}

/** 一条条目的状态展示：调用方只描述一次，由 ItemTable 分别适配桌面表格与移动端双行卡片 */
export interface ItemStatusDisplay {
  text: string
  className?: string
  title?: string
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
 * 条目的表格，预览表与条目表共用：序号 | 条目 | statusHead；
 * 响应自身容器宽度（@md）：宽容器下限高滚动并固定表头，窄容器下切为限高滚动的紧凑双行卡片。
 */
export function ItemTable({
  label,
  items,
  statusHead,
  getStatus,
  removed = [],
  episodeLink,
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
}) {
  return (
    <div className="@container min-w-0">
      <div className="hidden max-h-[48dvh] overflow-auto rounded-md border @md:block">
        <Table aria-label={label} className="text-xs" containerClassName="overflow-visible">
          <TableHeader className="sticky top-0 z-10 bg-background">
            <TableRow>
              <TableHead className="w-12 text-right">序号</TableHead>
              <TableHead>条目</TableHead>
              <TableHead>{statusHead}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((item, i) => {
              const status = getStatus(item)
              // 条目名称在一组里不重复，但后端给出的顺序就是位置，按位置作 key
              return (
                <TableRow key={i}>
                  <TableCell className="text-right tabular-nums">{item.number ?? '—'}</TableCell>
                  <TableCell className="whitespace-normal">{item.label}</TableCell>
                  <TableCell
                    className={cn('whitespace-normal', status.className)}
                    title={status.title}
                  >
                    <EpisodeStatusLink
                      text={status.text}
                      episodeNumber={item.episodeNumber}
                      episodeLink={episodeLink}
                    />
                  </TableCell>
                </TableRow>
              )
            })}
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
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <ul
        className="max-h-[45dvh] divide-y overflow-y-auto rounded-md border text-xs @md:hidden"
        aria-label={`${label}（移动端列表）`}
      >
        {items.map((item, i) => {
          const status = getStatus(item)
          return (
            <li key={i} className="grid gap-1 px-2.5 py-2">
              <div className="flex items-start gap-2">
                <Badge variant="secondary" className="shrink-0 tabular-nums">
                  {item.number ?? '—'}
                </Badge>
                <span className="min-w-0 flex-1 font-medium break-all">{item.label}</span>
              </div>
              <div className={cn('pl-0.5 break-words', status.className)} title={status.title}>
                <EpisodeStatusLink
                  text={status.text}
                  episodeNumber={item.episodeNumber}
                  episodeLink={episodeLink}
                />
              </div>
            </li>
          )
        })}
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

/**
 * 预览表：序号 | 条目 | 保存后（对到第几集和状态，替换写出原来的绑定）。
 * 支持按"全部 / 仅变更与异常"筛选，保存后要删的槽位接在表尾标红划掉。
 */
export default function PreviewTable({ candidate }: { candidate: Candidate }) {
  const [changesOnly, setChangesOnly] = useState(false)
  const changedItems = candidate.items.filter((it) => it.status !== 'keep')
  const hasKeep = candidate.items.length > changedItems.length
  const visibleItems = changesOnly ? changedItems : candidate.items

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
          getStatus={(item) => ({
            text: previewStatusText(item),
            className: itemStatusClass[item.status],
          })}
          removed={candidate.removed}
        />
      )}
    </div>
  )
}
