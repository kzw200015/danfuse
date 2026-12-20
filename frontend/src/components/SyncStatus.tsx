import {
  CircleCheckIcon,
  CircleSlashIcon,
  CircleXIcon,
  Loader2Icon,
  TriangleAlertIcon,
  type LucideIcon,
  type LucideProps,
} from 'lucide-react'

import type { SyncRun, SyncStatus } from '@/api/sync'
import { Tip } from '@/components/Tip'
import { runStatusText } from '@/lib/sync'
import { cn } from '@/lib/utils'

const statusIcons: Record<SyncStatus, { Icon: LucideIcon; className: string }> = {
  running: { Icon: Loader2Icon, className: 'animate-spin text-sky-600 dark:text-sky-400' },
  succeeded: { Icon: CircleCheckIcon, className: 'text-emerald-600 dark:text-emerald-400' },
  failed: { Icon: CircleXIcon, className: 'text-destructive' },
  interrupted: { Icon: CircleSlashIcon, className: 'text-amber-600 dark:text-amber-400' },
}

export function RunStatusIcon({
  status,
  className,
  ...props
}: LucideProps & { status: SyncStatus }) {
  const { Icon, className: statusClassName } = statusIcons[status]
  return <Icon className={cn('size-4 shrink-0', statusClassName, className)} {...props} />
}

/** "同步"导航项上的状态：进行中显示进度，失败、中断显示图标，有警告显示条数，正常结束不显示 */
export function SyncNavStatus({ run }: { run: SyncRun | undefined }) {
  if (!run) return null
  if (run.status === 'running') {
    return (
      <Tip content={run.total === null ? '正在列出媒体库' : '正在同步'}>
        <span className="inline-flex items-center gap-1 text-xs text-sky-700 tabular-nums dark:text-sky-400">
          <RunStatusIcon status="running" className="size-3.5" />
          {run.total === null ? '…' : `${run.done}/${run.total}`}
        </span>
      </Tip>
    )
  }
  if (run.status === 'failed' || run.status === 'interrupted') {
    const label = `最近一次同步${runStatusText[run.status]}`
    return (
      <Tip content={label}>
        <span role="img" aria-label={label} className="inline-flex">
          <RunStatusIcon status={run.status} className="size-3.5" aria-hidden="true" />
        </span>
      </Tip>
    )
  }
  if (run.warningCount > 0) {
    return (
      <Tip content={`最近一次同步有 ${run.warningCount} 条警告`}>
        <span className="inline-flex items-center gap-0.5 text-xs text-amber-700 tabular-nums dark:text-amber-400">
          <TriangleAlertIcon className="size-3" />
          {run.warningCount}
        </span>
      </Tip>
    )
  }
  return null
}
