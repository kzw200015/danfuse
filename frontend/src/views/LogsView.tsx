import { memo, useDeferredValue, useMemo, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  ArrowDownUpIcon,
  CopyIcon,
  Loader2Icon,
  PauseIcon,
  PlayIcon,
  RefreshCwIcon,
  Trash2Icon,
} from 'lucide-react'
import { toast } from 'sonner'

import { clearLogs, type LogEntry, type LogLevel } from '@/api/logs'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ErrorNote } from '@/components/ErrorNote'
import { SearchInput } from '@/components/SearchInput'
import { StickyHeader } from '@/components/StickyHeader'
import { Tip } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCopyFeedback } from '@/hooks/use-copy'
import { logKeys, useLogs } from '@/hooks/use-logs'
import { useBelowBreakpoint } from '@/hooks/use-media-query'
import {
  countLogsByLevel,
  filterAndSortLogs,
  formatLogLine,
  formatLogTimes,
  LOG_LEVELS,
  type LogLevelFilter,
  type LogSortOrder,
} from '@/lib/logs'
import { cn } from '@/lib/utils'

const LOGS_DESCRIPTION = '仅保存在内存中，超出上限自动覆盖最早日志，重启后清空'

const levelBadgeProps: Record<
  LogLevel,
  { variant: 'secondary' | 'destructive'; className?: string }
> = {
  debug: { variant: 'secondary', className: 'text-muted-foreground' },
  info: {
    variant: 'secondary',
    className: 'bg-sky-500/10 text-sky-700 dark:bg-sky-500/20 dark:text-sky-400',
  },
  warn: {
    variant: 'secondary',
    className: 'bg-amber-500/15 text-amber-700 dark:bg-amber-500/20 dark:text-amber-400',
  },
  error: { variant: 'destructive' },
}

export default function LogsView() {
  const isMobile = useBelowBreakpoint('md')
  const queryClient = useQueryClient()
  const [autoRefresh, setAutoRefresh] = useState(false)
  const [level, setLevel] = useState<LogLevelFilter>('all')
  const [search, setSearch] = useState('')
  const deferredSearch = useDeferredValue(search)
  const [order, setOrder] = useState<LogSortOrder>('desc')
  const { copy, error: copyError, clearError: clearCopyError } = useCopyFeedback()

  const logs = useLogs(autoRefresh)

  const clear = useMutation({
    mutationFn: clearLogs,
    onSuccess: () => {
      toast.success('已清空内存日志')
      return queryClient.invalidateQueries({ queryKey: logKeys.list })
    },
  })

  const entries = logs.data?.entries
  const counts = useMemo(() => countLogsByLevel(entries ?? []), [entries])
  const visible = useMemo(
    () => filterAndSortLogs(entries ?? [], level, deferredSearch, order),
    [entries, level, deferredSearch, order],
  )
  const totalCount = entries?.length ?? 0
  const isFiltered = level !== 'all' || deferredSearch.trim() !== ''

  const refreshControls = (
    <>
      <Button
        type="button"
        size="xs"
        variant={autoRefresh ? 'secondary' : 'outline'}
        aria-pressed={autoRefresh}
        onClick={() => setAutoRefresh((v) => !v)}
      >
        {autoRefresh ? <PauseIcon className="size-3.5" /> : <PlayIcon className="size-3.5" />}
        自动刷新
      </Button>
      <Button
        type="button"
        size="xs"
        variant="outline"
        disabled={logs.isFetching}
        onClick={() => void logs.refetch()}
      >
        <RefreshCwIcon className={cn('size-3.5', logs.isFetching && 'animate-spin')} />
        刷新
      </Button>
    </>
  )

  const secondaryControls = (
    <>
      <Button
        type="button"
        size="xs"
        variant="outline"
        onClick={() => setOrder((cur) => (cur === 'desc' ? 'asc' : 'desc'))}
      >
        <ArrowDownUpIcon className="size-3.5" />
        {order === 'desc' ? '最新在前' : '时间正序'}
      </Button>
      <Button
        type="button"
        size="xs"
        variant="outline"
        disabled={visible.length === 0}
        onClick={() =>
          void copy(visible.map(formatLogLine).join('\n'), `已复制 ${visible.length} 条日志`)
        }
      >
        <CopyIcon className="size-3.5" />
        复制
      </Button>
      <ConfirmButton
        title="清空内存日志"
        confirmLabel="确认清空"
        onConfirm={() => clear.mutate()}
        trigger={
          <Button
            type="button"
            size="xs"
            variant="outline"
            disabled={clear.isPending || totalCount === 0}
          >
            {clear.isPending ? (
              <Loader2Icon className="size-3.5 animate-spin" />
            ) : (
              <Trash2Icon className="size-3.5" />
            )}
            清空
          </Button>
        }
      >
        将清空内存中的所有日志记录，无法恢复；不影响已输出到标准输出的日志。
      </ConfirmButton>
    </>
  )

  const summaryLine = logs.data && (
    <p className="text-xs text-muted-foreground tabular-nums">
      当前 {totalCount} / {logs.data.capacity} 条
      {logs.data.dropped > 0 && ` · 已淘汰 ${logs.data.dropped} 条`}
      {' · '}服务端级别 {logs.data.level.toUpperCase()}
      {isFiltered && ` · 命中 ${visible.length} 条`}
    </p>
  )

  const descriptionLine = <p className="text-xs text-muted-foreground">{LOGS_DESCRIPTION}</p>

  const filterBar = (
    <div className="flex flex-wrap items-center gap-2">
      <div
        role="group"
        aria-label="日志级别"
        className="flex flex-wrap items-center gap-0.5 rounded-md border p-0.5"
      >
        <Button
          type="button"
          size="xs"
          variant={level === 'all' ? 'secondary' : 'ghost'}
          aria-pressed={level === 'all'}
          onClick={() => setLevel('all')}
        >
          全部
          {logs.data && <span className="text-muted-foreground tabular-nums">{totalCount}</span>}
        </Button>
        {LOG_LEVELS.map((lvl) => (
          <Button
            key={lvl}
            type="button"
            size="xs"
            variant={level === lvl ? 'secondary' : 'ghost'}
            aria-pressed={level === lvl}
            onClick={() => setLevel(lvl)}
          >
            {lvl.toUpperCase()}
            {counts[lvl] > 0 && (
              <span className="text-muted-foreground tabular-nums">{counts[lvl]}</span>
            )}
          </Button>
        ))}
      </div>
      <SearchInput
        size="sm"
        containerClassName="min-w-44 flex-1"
        aria-label="筛选日志"
        placeholder="筛选日志消息或字段"
        clearLabel="清除日志筛选"
        value={search}
        onValueChange={setSearch}
      />
    </div>
  )

  const feedbackNotes = (
    <>
      {logs.error && <ErrorNote>{logs.error.message}</ErrorNote>}
      {clear.error && <ErrorNote onClose={clear.reset}>{clear.error.message}</ErrorNote>}
      {copyError && <ErrorNote onClose={clearCopyError}>{copyError}</ErrorNote>}
    </>
  )

  const listContent = !logs.data ? (
    logs.error ? null : (
      <p className="py-12 text-center text-sm text-muted-foreground">加载中…</p>
    )
  ) : totalCount === 0 ? (
    <p className="rounded-lg border py-12 text-center text-sm text-muted-foreground">暂无日志</p>
  ) : visible.length === 0 ? (
    <p className="rounded-lg border py-12 text-center text-sm text-muted-foreground">
      没有匹配的日志
    </p>
  ) : (
    <LogList entries={visible} />
  )

  if (isMobile) {
    return (
      <div>
        <StickyHeader className="px-4" contentClassName="justify-between">
          <h1 className="text-base font-semibold">日志</h1>
          <div className="flex items-center gap-1.5">{refreshControls}</div>
        </StickyHeader>
        <div className="grid grid-cols-1 gap-3 px-4 py-4">
          <div className="grid gap-1">
            {summaryLine}
            {descriptionLine}
          </div>
          {filterBar}
          <div className="flex flex-wrap items-center gap-1.5">{secondaryControls}</div>
          {feedbackNotes}
          {listContent}
        </div>
      </div>
    )
  }

  return (
    <div className="flex h-[calc(100dvh-var(--app-topbar-h))] flex-col overflow-hidden">
      <div className="shrink-0 border-b px-5 py-3.5">
        <div className="grid gap-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h1 className="text-lg font-semibold">日志</h1>
              {summaryLine}
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {refreshControls}
              {secondaryControls}
            </div>
          </div>
          {filterBar}
          {descriptionLine}
          {feedbackNotes}
        </div>
      </div>
      <section aria-label="日志内容" className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
        {listContent}
      </section>
    </div>
  )
}

const LogList = memo(function LogList({ entries }: { entries: readonly LogEntry[] }) {
  return (
    <ul
      aria-label="日志列表"
      className="min-w-0 divide-y rounded-lg border bg-card font-mono text-xs"
    >
      {entries.map((entry) => (
        <LogRow key={entry.seq} entry={entry} />
      ))}
    </ul>
  )
})

const LogRow = memo(function LogRow({ entry }: { entry: LogEntry }) {
  const { short, full } = formatLogTimes(entry.time)
  const badge = levelBadgeProps[entry.level]

  return (
    <li
      className={cn(
        'flex flex-col gap-1 px-3 py-2 leading-relaxed md:flex-row md:items-baseline md:gap-2.5',
        entry.level === 'error' && 'bg-destructive/5',
        entry.level === 'warn' && 'bg-amber-500/5',
      )}
    >
      <div className="flex shrink-0 items-center gap-2">
        <Tip content={full}>
          <time dateTime={entry.time} className="text-muted-foreground tabular-nums">
            {short}
          </time>
        </Tip>
        <Badge variant={badge.variant} className={cn('w-12 px-1 text-[11px]', badge.className)}>
          {entry.level.toUpperCase()}
        </Badge>
      </div>
      <div className="min-w-0 flex-1 break-words">
        <span className="font-medium text-foreground">{entry.message}</span>
        {entry.attrs.length > 0 && (
          <span className="mt-0.5 flex flex-wrap gap-x-2.5 gap-y-0.5 md:mt-0 md:ml-2.5 md:inline-flex">
            {entry.attrs.map((attr, idx) => (
              <span key={`${attr.key}-${idx}`} className="break-all">
                <span className="text-muted-foreground">{attr.key}=</span>
                <span className="text-foreground/90">{attr.value}</span>
              </span>
            ))}
          </span>
        )}
      </div>
    </li>
  )
})
