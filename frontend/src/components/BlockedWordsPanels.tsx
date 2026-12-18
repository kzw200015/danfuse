import { useId, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import { batchCreateBlockedWords, testBlockedWord, type BlockedWordKind } from '@/api/blocked-words'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { parseId } from '@/lib/route'
import { formatDurationMs } from '@/lib/time'
import { cn } from '@/lib/utils'

/** 批量粘贴导入屏蔽词面板（自持输入与导入请求状态，随面板生命周期清理） */
export function BatchImportPanel({
  kind,
  kindLabel,
  onImported,
  onCancel,
}: {
  kind: BlockedWordKind
  kindLabel: string
  onImported: () => Promise<unknown> | void
  onCancel: () => void
}) {
  const [batchText, setBatchText] = useState('')
  const batchLines = batchText
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)

  const batch = useMutation({
    mutationFn: (lines: string[]) =>
      batchCreateBlockedWords(lines.map((line) => ({ kind, pattern: line }))),
    onSuccess: (res) => {
      toast.success(
        res.skipped > 0
          ? `已新增 ${res.created} 条，跳过重复 ${res.skipped} 条`
          : `已新增 ${res.created} 条屏蔽词`,
      )
      return onImported()
    },
  })

  return (
    <div className="grid gap-1.5 rounded-md border bg-muted/20 p-2.5">
      <textarea
        aria-label="批量屏蔽词"
        rows={4}
        className={cn(
          'w-full resize-y rounded-md border bg-background px-2.5 py-1.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50',
          kind === 'regex' && 'font-mono',
        )}
        placeholder={`每行一条${kindLabel}，空行自动忽略，重复自动跳过`}
        value={batchText}
        onChange={(e) => setBatchText(e.target.value)}
      />
      <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span>共 {batchLines.length} 条</span>
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            size="xs"
            variant="ghost"
            disabled={batch.isPending}
            onClick={onCancel}
          >
            取消
          </Button>
          <Button
            type="button"
            size="xs"
            disabled={batch.isPending || batchLines.length === 0}
            onClick={() => batch.mutate(batchLines)}
          >
            {batch.isPending && <Loader2Icon className="size-3 animate-spin" />}
            导入 {batchLines.length > 0 ? `${batchLines.length} 条` : ''}
          </Button>
        </div>
      </div>
      {batch.error && <ErrorNote onClose={batch.reset}>{batch.error.message}</ErrorNote>}
    </div>
  )
}

/** 按指定集试测一条屏蔽词（不入库，自持集 ID 与试测请求；类型或内容改变后自动失效旧结果） */
export function DryRunTestPanel({
  kind,
  pattern,
  defaultEpisodeId,
}: {
  kind: BlockedWordKind
  pattern: string
  defaultEpisodeId?: number
}) {
  const inputId = useId()
  const [episodeIdText, setEpisodeIdText] = useState(
    defaultEpisodeId ? String(defaultEpisodeId) : '',
  )
  const parsedEpId = parseId(episodeIdText.trim())
  const currentKey = `${kind}\0${pattern}\0${parsedEpId ?? ''}`

  const dryRun = useMutation({
    mutationFn: ({ k, p, epId }: { k: BlockedWordKind; p: string; epId: number }) =>
      testBlockedWord(k, p, epId),
  })
  const matchesCurrent =
    dryRun.variables !== undefined &&
    `${dryRun.variables.k}\0${dryRun.variables.p}\0${dryRun.variables.epId}` === currentKey

  return (
    <div className="grid gap-1.5 rounded-md border bg-muted/20 p-2.5 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <label htmlFor={inputId} className="text-muted-foreground">
          试测集 ID
        </label>
        <Input
          id={inputId}
          aria-label="试测集 ID"
          className="h-7 w-24 tabular-nums"
          inputMode="numeric"
          placeholder="集 ID"
          value={episodeIdText}
          onChange={(e) => setEpisodeIdText(e.target.value)}
        />
        <Button
          type="button"
          size="xs"
          variant="outline"
          disabled={dryRun.isPending || !pattern.trim() || !parsedEpId}
          onClick={() => parsedEpId && dryRun.mutate({ k: kind, p: pattern, epId: parsedEpId })}
        >
          {dryRun.isPending && <Loader2Icon className="size-3 animate-spin" />}
          开始试测
        </Button>
      </div>
      {matchesCurrent && dryRun.error && (
        <ErrorNote onClose={dryRun.reset}>{dryRun.error.message}</ErrorNote>
      )}
      {matchesCurrent && dryRun.data && (
        <div className="grid gap-1">
          <p className="text-muted-foreground">
            命中 <span className="font-medium text-foreground">{dryRun.data.matched}</span> /{' '}
            {dryRun.data.total} 条弹幕
            {dryRun.data.matched > dryRun.data.samples.length &&
              `（仅展示前 ${dryRun.data.samples.length} 条）`}
          </p>
          {dryRun.data.samples.length > 0 && (
            <ul className="max-h-32 divide-y overflow-y-auto rounded border bg-background">
              {dryRun.data.samples.map((s, i) => (
                <li key={i} className="flex gap-2 px-2 py-1">
                  <span className="shrink-0 text-muted-foreground tabular-nums">
                    {formatDurationMs(s.timeMs)}
                  </span>
                  <span className="min-w-0 flex-1 break-all">{s.text}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}
