import { useState, type ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { ArrowLeftIcon, CopyIcon, Loader2Icon, TriangleAlertIcon } from 'lucide-react'
import { Link, useSearchParams } from 'react-router'
import { toast } from 'sonner'

import { triggerSync, type SyncRun, type SyncRunDetail } from '@/api/sync'
import { ErrorNote } from '@/components/ErrorNote'
import { SearchInput } from '@/components/SearchInput'
import { RunStatusIcon } from '@/components/SyncStatus'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { useElapsed } from '@/hooks/use-elapsed'
import { useBelowBreakpoint } from '@/hooks/use-media-query'
import { useSettings } from '@/hooks/use-settings'
import { useReloadSyncRuns, useSyncRun, useSyncRuns } from '@/hooks/use-sync-runs'
import { copyText } from '@/lib/clipboard'
import { parseId } from '@/lib/route'
import {
  progressValue,
  runProgressText,
  runStatusText,
  scheduleText,
  triggerText,
} from '@/lib/sync'
import { formatAgo, formatDateTime, formatSeconds, secondsBetween } from '@/lib/time'
import { cn } from '@/lib/utils'

export default function SyncView() {
  const [searchParams, setSearchParams] = useSearchParams()
  const isCompact = useBelowBreakpoint('lg')
  const isMobile = useBelowBreakpoint('md')
  const runs = useSyncRuns()
  const latest = runs.data?.[0]

  // ?run=:id 定位某次同步；非法 ID 不发请求，与后端 404 一样提示不存在
  const runParam = searchParams.get('run')
  const parsedRunId = runParam === null ? undefined : parseId(runParam)
  const handleSelect = (id: number) => setSearchParams({ run: String(id) })

  if (isCompact) {
    if (runParam !== null) {
      return (
        <div>
          <div
            className={cn(
              'sticky z-20 border-b bg-background/95 px-2 backdrop-blur supports-[backdrop-filter]:bg-background/80',
              isMobile
                ? 'top-0 pt-[env(safe-area-inset-top)]'
                : 'top-[calc(3rem+1px+env(safe-area-inset-top))]',
            )}
          >
            <div className="flex h-12 items-center gap-2">
              <Link
                to="/sync"
                className={buttonVariants({ variant: 'ghost', size: 'sm', className: 'px-2' })}
              >
                <ArrowLeftIcon className="shrink-0" />
                返回同步列表
              </Link>
            </div>
          </div>
          <section aria-label="同步详情" className="p-4 md:p-5">
            {parsedRunId !== undefined ? (
              <SyncRunPanel id={parsedRunId} />
            ) : (
              <ErrorNote>同步记录不存在</ErrorNote>
            )}
          </section>
        </div>
      )
    }

    return (
      <CompactSyncList
        latest={latest}
        isMobile={isMobile}
        runs={runs.data}
        runsError={runs.error}
        onSelect={handleSelect}
      />
    )
  }

  // 桌面端（>= lg）未指定 ?run 时默认高亮并展示最近一次同步
  const selectedId = runParam === null ? latest?.id : parsedRunId

  return (
    <div className="flex h-[calc(100dvh-3rem-1px-env(safe-area-inset-top))] flex-col overflow-hidden">
      <div className="shrink-0 border-b px-5 py-3.5">
        <SyncHeader latest={latest} onTriggered={handleSelect} />
      </div>
      <div className="grid min-h-0 flex-1 grid-cols-[21rem_minmax(0,1fr)] xl:grid-cols-[23rem_minmax(0,1fr)]">
        <section aria-label="同步记录" className="min-h-0 overflow-y-auto border-r p-4">
          <div className="grid gap-3">
            {runs.error && <ErrorNote>{runs.error.message}</ErrorNote>}
            {runs.data && (
              <SyncRunList runs={runs.data} selectedId={selectedId} onSelect={handleSelect} />
            )}
          </div>
        </section>
        <section aria-label="同步详情" className="min-h-0 overflow-y-auto p-5">
          {selectedId !== undefined ? (
            <SyncRunPanel id={selectedId} showBackLinkOnError={runParam !== null} />
          ) : runParam !== null ? (
            <SyncRunError message="同步记录不存在" showBackLink />
          ) : (
            runs.data?.length === 0 && (
              <p className="py-12 text-center text-sm text-muted-foreground">还没有同步记录</p>
            )
          )}
        </section>
      </div>
    </div>
  )
}

/** 立即同步按钮与定时规则摘要的状态逻辑 */
function useSyncHeaderState(latest: SyncRun | undefined, onTriggered: (id: number) => void) {
  const reloadSyncRuns = useReloadSyncRuns()
  const { data: settings } = useSettings()
  const unconfigured = settings?.catalogSource === null
  const trigger = useMutation({
    mutationFn: triggerSync,
    onSuccess: ({ id }) => {
      toast.success(`已开始同步 #${id}`)
      onTriggered(id)
      return reloadSyncRuns()
    },
  })
  const running = latest?.status === 'running'
  const busy = trigger.isPending || running

  const scheduleSummary = settings && (
    <span
      className={cn(
        'text-sm text-muted-foreground',
        unconfigured && 'text-amber-700 dark:text-amber-400',
      )}
    >
      {scheduleText(settings)}
      {latest && `，最近一次开始于 ${formatAgo(latest.startedAt)}`}
    </span>
  )

  const syncButton = (
    <Button
      size="sm"
      className="ml-auto shrink-0"
      disabled={unconfigured || busy}
      onClick={() => trigger.mutate()}
    >
      {busy && <Loader2Icon className="animate-spin" />}
      {trigger.isPending ? '提交中…' : running ? '同步中…' : '立即同步'}
    </Button>
  )

  return { scheduleSummary, syncButton, trigger }
}

/** 中窄屏（< lg）列表视图：手机端带单层粘性页头，平板端位于全局顶栏下方 */
function CompactSyncList({
  latest,
  isMobile,
  runs,
  runsError,
  onSelect,
}: {
  latest: SyncRun | undefined
  isMobile: boolean
  runs: SyncRun[] | undefined
  runsError: Error | null
  onSelect: (id: number) => void
}) {
  const { scheduleSummary, syncButton, trigger } = useSyncHeaderState(latest, onSelect)

  return (
    <div>
      {isMobile && (
        <div className="sticky top-0 z-20 border-b bg-background/95 px-4 pt-[env(safe-area-inset-top)] backdrop-blur supports-[backdrop-filter]:bg-background/80">
          <div className="flex h-12 items-center gap-2">
            <h1 className="text-base font-semibold">同步</h1>
            {syncButton}
          </div>
        </div>
      )}
      <div className="grid gap-4 p-4 md:p-5">
        {isMobile ? (
          <>
            {scheduleSummary}
            {trigger.error && (
              <ErrorNote onClose={trigger.reset}>{trigger.error.message}</ErrorNote>
            )}
          </>
        ) : (
          <SyncHeaderBar
            scheduleSummary={scheduleSummary}
            syncButton={syncButton}
            error={trigger.error}
            onResetError={trigger.reset}
          />
        )}
        {runsError && <ErrorNote>{runsError.message}</ErrorNote>}
        <section aria-label="同步记录">
          {runs && <SyncRunList runs={runs} selectedId={undefined} onSelect={onSelect} />}
        </section>
      </div>
    </div>
  )
}

/** 非手机端同步标题行（平板列表页与桌面端顶栏共用） */
function SyncHeaderBar({
  scheduleSummary,
  syncButton,
  error,
  onResetError,
}: {
  scheduleSummary: ReactNode
  syncButton: ReactNode
  error: Error | null
  onResetError: () => void
}) {
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h1 className="text-lg font-semibold">同步</h1>
        {scheduleSummary}
        {syncButton}
      </div>
      {error && <ErrorNote onClose={onResetError}>{error.message}</ErrorNote>}
    </div>
  )
}

/** 标题行：定时间隔、最近一次同步的开始时间、"立即同步" */
function SyncHeader({
  latest,
  onTriggered,
}: {
  latest: SyncRun | undefined
  onTriggered: (id: number) => void
}) {
  const { scheduleSummary, syncButton, trigger } = useSyncHeaderState(latest, onTriggered)

  return (
    <SyncHeaderBar
      scheduleSummary={scheduleSummary}
      syncButton={syncButton}
      error={trigger.error}
      onResetError={trigger.reset}
    />
  )
}

function SyncRunList({
  runs,
  selectedId,
  onSelect,
}: {
  runs: SyncRun[]
  selectedId: number | undefined
  onSelect: (id: number) => void
}) {
  if (runs.length === 0) {
    return (
      <p className="rounded-lg border py-6 text-center text-sm text-muted-foreground">
        还没有同步过
      </p>
    )
  }

  return (
    <ul className="grid gap-2" aria-label="同步记录列表">
      {runs.map((run) => {
        const selected = run.id === selectedId
        return (
          <li key={run.id}>
            <button
              type="button"
              aria-pressed={selected}
              onClick={() => onSelect(run.id)}
              className={cn(
                'grid w-full gap-1.5 rounded-lg border bg-card p-3 text-left transition-colors',
                selected
                  ? 'border-primary/50 bg-accent/60 ring-1 ring-primary/40'
                  : 'hover:bg-muted/40',
              )}
            >
              <div className="flex items-center justify-between gap-2 text-sm">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                  <span className="font-medium tabular-nums">#{run.id}</span>
                  <span className="text-xs text-muted-foreground">{triggerText[run.trigger]}</span>
                  <span className="inline-flex items-center gap-1 text-xs">
                    <RunStatusIcon status={run.status} className="size-3.5" />
                    {runStatusText[run.status]}
                  </span>
                </div>
                <span
                  className="shrink-0 text-xs text-muted-foreground tabular-nums"
                  title={formatDateTime(run.startedAt)}
                >
                  {formatAgo(run.startedAt)}
                </span>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground tabular-nums">
                <span>
                  进度 {runProgressText(run)} · 新增 {run.createdSeries} / {run.createdSeasons} /{' '}
                  {run.createdEpisodes}
                </span>
                {run.warningCount > 0 && (
                  <span className="inline-flex items-center gap-0.5 font-medium text-amber-700 dark:text-amber-400">
                    <TriangleAlertIcon className="size-3" aria-hidden="true" />
                    {run.warningCount}
                  </span>
                )}
              </div>
            </button>
          </li>
        )
      })}
    </ul>
  )
}

function SyncRunError({ message, showBackLink }: { message: string; showBackLink?: boolean }) {
  return (
    <div className="grid gap-3">
      <ErrorNote>{message}</ErrorNote>
      {showBackLink && (
        <Link
          to="/sync"
          className={buttonVariants({
            variant: 'outline',
            size: 'sm',
            className: 'justify-self-start',
          })}
        >
          <ArrowLeftIcon />
          返回同步列表
        </Link>
      )}
    </div>
  )
}

/** 选中的那次同步：上方是状态与进度，下方是警告 */
function SyncRunPanel({
  id,
  showBackLinkOnError = false,
}: {
  id: number
  showBackLinkOnError?: boolean
}) {
  const { data: run, error } = useSyncRun(id)
  if (error) return <SyncRunError message={error.message} showBackLink={showBackLinkOnError} />
  if (!run) return null
  return (
    <div className="grid gap-4">
      <Card size="sm">
        <CardHeader>
          <CardTitle>同步 #{run.id}</CardTitle>
        </CardHeader>
        <CardContent>
          <SyncRunSummary run={run} />
        </CardContent>
      </Card>
      <Card size="sm">
        <CardHeader>
          <CardTitle>警告</CardTitle>
          <CardDescription>多是目录源里的命名问题，修好后重新同步</CardDescription>
        </CardHeader>
        <CardContent>
          <WarningList key={run.id} run={run} />
        </CardContent>
      </Card>
    </div>
  )
}

function SyncRunSummary({ run }: { run: SyncRunDetail }) {
  const running = run.status === 'running'
  const elapsed = useElapsed(running, run.startedAt)
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <RunStatusIcon status={run.status} />
        <span className="font-medium">{runStatusText[run.status]}</span>
        <span className="text-xs text-muted-foreground tabular-nums">
          {triggerText[run.trigger]}触发 · {formatDateTime(run.startedAt)} 开始
          {run.finishedAt
            ? `，用时 ${formatSeconds(secondsBetween(run.startedAt, run.finishedAt))}`
            : running
              ? `，已用时 ${formatSeconds(elapsed)}`
              : ''}
        </span>
      </div>
      <Progress value={progressValue(run)} aria-label="同步进度" />
      <div className="flex flex-wrap justify-between gap-x-4 text-xs text-muted-foreground">
        <span>剧（含电影）{runProgressText(run)}</span>
        <span>
          新增 剧 {run.createdSeries} · 季 {run.createdSeasons} · 集 {run.createdEpisodes}
        </span>
      </div>
      {run.status === 'interrupted' && (
        <p className="text-xs text-amber-700 dark:text-amber-400">
          同步被服务关闭或崩溃打断。已提交的部分保留，重新同步即可补齐。
        </p>
      )}
      {run.error && <ErrorNote>失败原因：{run.error}</ErrorNote>}
    </div>
  )
}

/** 警告：后端最多保存 200 条，另记总数；支持关键词过滤与一键复制 */
function WarningList({ run }: { run: SyncRunDetail }) {
  const [filter, setFilter] = useState('')
  const [copyError, setCopyError] = useState<string | null>(null)
  if (run.warningCount === 0) return <p className="text-xs text-muted-foreground">没有警告</p>

  const q = filter.trim().toLowerCase()
  const visible = q ? run.warnings.filter((w) => w.toLowerCase().includes(q)) : run.warnings

  async function copyWarnings() {
    setCopyError(null)
    const ok = await copyText(visible.join('\n'))
    if (ok) toast.success(`已复制 ${visible.length} 条警告`)
    else setCopyError('浏览器不允许写剪贴板，请手动选中复制')
  }

  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-xs font-medium text-amber-700 dark:text-amber-400">
          共 {run.warningCount} 条
          {run.warningCount > run.warnings.length && `，只保存了前 ${run.warnings.length} 条`}
          {q && `（命中 ${visible.length} 条）`}
        </p>
        <Button
          type="button"
          size="xs"
          variant="outline"
          disabled={visible.length === 0}
          onClick={() => void copyWarnings()}
        >
          <CopyIcon className="size-3" />
          复制全部警告
        </Button>
      </div>
      {copyError && <ErrorNote onClose={() => setCopyError(null)}>{copyError}</ErrorNote>}
      <SearchInput
        size="sm"
        aria-label="筛选警告"
        placeholder="筛选警告关键词"
        clearLabel="清除警告筛选"
        value={filter}
        onValueChange={setFilter}
      />
      {visible.length === 0 ? (
        <p className="text-xs text-muted-foreground">没有匹配的警告</p>
      ) : (
        <ul aria-label="警告" className="rounded-md border bg-muted/30 p-2 text-xs leading-relaxed">
          {visible.map((warning, i) => (
            <li key={i}>{warning}</li>
          ))}
        </ul>
      )}
    </div>
  )
}
