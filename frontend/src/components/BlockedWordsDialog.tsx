import { useEffect, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  FlaskConicalIcon,
  ListPlusIcon,
  Loader2Icon,
  PlusIcon,
  SearchIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { toast } from 'sonner'

import {
  batchCreateBlockedWords,
  createBlockedWord,
  deleteBlockedWord,
  testBlockedWord,
  type BlockedWord,
  type BlockedWordKind,
} from '@/api/blocked-words'
import { ErrorNote } from '@/components/ErrorNote'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { useBlockedWords, useReloadBlockedWords } from '@/hooks/use-blocked-words'
import { parseId } from '@/lib/route'
import { formatDuration } from '@/lib/time'
import { cn } from '@/lib/utils'

const blockedWordKindLabels: Record<BlockedWordKind, string> = {
  keyword: '关键词',
  regex: '正则',
}

const placeholders: Record<BlockedWordKind, string> = {
  keyword: '包含这段文字即屏蔽，不分大小写、全半角，忽略空白',
  regex: '对原始正文匹配（RE2 语法），忽略大小写时写 (?i)',
}

/** 管理屏蔽词：支持单条连续录入、按集试测、批量粘贴导入、搜索过滤与误删撤销 */
export default function BlockedWordsDialog({
  open,
  onOpenChange,
  defaultEpisodeId,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** 当前所在集的 ID，用于一键试测屏蔽词 */
  defaultEpisodeId?: number
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* 贴顶显示：列表增删时只有底边动；移动端贴近顶部并按 dvh 限高，避免软键盘遮挡 */}
      <DialogContent className="top-4 flex max-h-[calc(100dvh-2rem)] translate-y-0 flex-col sm:top-[10vh] sm:max-h-[80dvh] sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>屏蔽词</DialogTitle>
          <DialogDescription>
            正文命中的弹幕不由弹弹 API
            输出，播放器下次取弹幕时生效。保存的弹幕不受影响，删掉屏蔽词后照常输出。
          </DialogDescription>
        </DialogHeader>
        <AddBlockedWordForm open={open} defaultEpisodeId={defaultEpisodeId} />
        <BlockedWordList />
      </DialogContent>
    </Dialog>
  )
}

/** 单条录入（支持回车连录不失焦）、按集试测与批量导入 */
function AddBlockedWordForm({
  open,
  defaultEpisodeId,
}: {
  open: boolean
  defaultEpisodeId?: number
}) {
  const reload = useReloadBlockedWords()
  const inputRef = useRef<HTMLInputElement>(null)
  const [kind, setKind] = useState<BlockedWordKind>('keyword')
  const [pattern, setPattern] = useState('')
  const [batchOpen, setBatchOpen] = useState(false)
  const [batchText, setBatchText] = useState('')
  const [testOpen, setTestOpen] = useState(false)
  const [syncedEpId, setSyncedEpId] = useState(defaultEpisodeId)
  const [episodeIdText, setEpisodeIdText] = useState(
    defaultEpisodeId ? String(defaultEpisodeId) : '',
  )
  if (syncedEpId !== defaultEpisodeId) {
    setSyncedEpId(defaultEpisodeId)
    if (defaultEpisodeId) setEpisodeIdText(String(defaultEpisodeId))
  }

  useEffect(() => {
    if (open && !batchOpen) {
      queueMicrotask(() => inputRef.current?.focus())
    }
  }, [open, batchOpen])

  const create = useMutation({
    mutationFn: ({ k, p }: { k: BlockedWordKind; p: string }) => createBlockedWord(k, p),
    onSuccess: (word) => {
      toast.success(`已添加屏蔽词「${word.pattern}」`)
      setPattern('')
      queueMicrotask(() => inputRef.current?.focus())
      return reload()
    },
  })

  const batch = useMutation({
    mutationFn: (lines: string[]) =>
      batchCreateBlockedWords(lines.map((line) => ({ kind, pattern: line }))),
    onSuccess: (res) => {
      toast.success(
        res.skipped > 0
          ? `已新增 ${res.created} 条，跳过重复 ${res.skipped} 条`
          : `已新增 ${res.created} 条屏蔽词`,
      )
      setBatchText('')
      setBatchOpen(false)
      return reload()
    },
  })

  const dryRun = useMutation({
    mutationFn: ({ k, p, epId }: { k: BlockedWordKind; p: string; epId: number }) =>
      testBlockedWord(k, p, epId),
  })

  const parsedEpId = parseId(episodeIdText.trim())
  const batchLines = batchText
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)

  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          role="group"
          aria-label="类型"
          className="flex shrink-0 gap-0.5 rounded-md border p-0.5"
        >
          {(['keyword', 'regex'] as const).map((k) => (
            <Button
              key={k}
              type="button"
              size="xs"
              variant={kind === k ? 'secondary' : 'ghost'}
              aria-pressed={kind === k}
              onClick={() => {
                setKind(k)
                dryRun.reset()
              }}
            >
              {blockedWordKindLabels[k]}
            </Button>
          ))}
        </div>
        <div className="flex items-center gap-1">
          <Button
            type="button"
            size="xs"
            variant={testOpen ? 'secondary' : 'ghost'}
            aria-expanded={testOpen}
            onClick={() => {
              setTestOpen((v) => !v)
              dryRun.reset()
            }}
          >
            <FlaskConicalIcon className="size-3.5" />
            试测
          </Button>
          <Button
            type="button"
            size="xs"
            variant={batchOpen ? 'secondary' : 'ghost'}
            aria-expanded={batchOpen}
            onClick={() => {
              setBatchOpen((v) => !v)
              batch.reset()
            }}
          >
            <ListPlusIcon className="size-3.5" />
            批量添加
          </Button>
        </div>
      </div>

      {!batchOpen ? (
        <form
          className="grid gap-1.5"
          onSubmit={(e) => {
            e.preventDefault()
            if (create.isPending || !pattern.trim()) return
            create.mutate({ k: kind, p: pattern })
          }}
        >
          <div className="flex items-center gap-2">
            <Input
              ref={inputRef}
              aria-label="屏蔽词"
              className={cn('min-w-0 flex-1', kind === 'regex' && 'font-mono')}
              placeholder={placeholders[kind]}
              maxLength={100}
              value={pattern}
              onChange={(e) => {
                setPattern(e.target.value)
                if (dryRun.data || dryRun.error) dryRun.reset()
              }}
            />
            <Button type="submit" disabled={create.isPending || !pattern.trim()}>
              {create.isPending ? <Loader2Icon className="animate-spin" /> : <PlusIcon />}
              添加
            </Button>
          </div>
          {create.error && <ErrorNote onClose={create.reset}>{create.error.message}</ErrorNote>}
        </form>
      ) : (
        <div className="grid gap-1.5 rounded-md border bg-muted/20 p-2.5">
          <textarea
            aria-label="批量屏蔽词"
            rows={4}
            className={cn(
              'w-full resize-y rounded-md border bg-background px-2.5 py-1.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50',
              kind === 'regex' && 'font-mono',
            )}
            placeholder={`每行一条${blockedWordKindLabels[kind]}，空行自动忽略，重复自动跳过`}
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
                onClick={() => setBatchOpen(false)}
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
      )}

      {testOpen && !batchOpen && (
        <div className="grid gap-1.5 rounded-md border bg-muted/20 p-2.5 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            <label htmlFor="blockword-test-episode" className="text-muted-foreground">
              试测集 ID
            </label>
            <Input
              id="blockword-test-episode"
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
          {dryRun.error && <ErrorNote onClose={dryRun.reset}>{dryRun.error.message}</ErrorNote>}
          {dryRun.data && (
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
                        {formatDuration(Math.trunc(s.timeMs / 1000))}
                      </span>
                      <span className="min-w-0 flex-1 break-all">{s.text}</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  )
}

function BlockedWordList() {
  const { data, error } = useBlockedWords()
  const reload = useReloadBlockedWords()
  const [search, setSearch] = useState('')

  const restore = useMutation({
    mutationFn: (word: BlockedWord) => createBlockedWord(word.kind, word.pattern),
    onSuccess: (word) => {
      toast.success(`已恢复屏蔽词「${word.pattern}」`)
      return reload()
    },
  })

  const remove = useMutation({
    mutationFn: (word: BlockedWord) => deleteBlockedWord(word.id),
    onSuccess: (_, word) => {
      toast.success(`已删除屏蔽词「${word.pattern}」`, {
        action: {
          label: '撤销',
          onClick: () => restore.mutate(word),
        },
      })
    },
    // 失败（例如已在别处删掉）时也刷新，列表与服务端一致
    onSettled: () => reload(),
  })

  if (error) return <ErrorNote>{error.message}</ErrorNote>
  if (!data) return <p className="text-xs text-muted-foreground">加载中…</p>

  const q = search.trim().toLowerCase()
  const filtered = q ? data.filter((w) => w.pattern.toLowerCase().includes(q)) : data

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-1.5">
      {remove.error && <ErrorNote onClose={remove.reset}>{remove.error.message}</ErrorNote>}
      {restore.error && <ErrorNote onClose={restore.reset}>{restore.error.message}</ErrorNote>}
      {data.length > 0 && (
        <div className="flex items-center gap-2">
          <div className="relative min-w-0 flex-1">
            <SearchIcon className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              aria-label="搜索屏蔽词"
              placeholder="搜索已添加的屏蔽词"
              className={cn('h-7 pl-7 text-xs', search && 'pr-7')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            {search && (
              <button
                type="button"
                aria-label="清除搜索"
                onClick={() => setSearch('')}
                className="absolute top-1/2 right-1.5 inline-flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:text-foreground"
              >
                <XIcon className="size-3" />
              </button>
            )}
          </div>
          <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
            {q ? `${filtered.length} / ${data.length} 条` : `共 ${data.length} 条`}
          </span>
        </div>
      )}
      {data.length === 0 ? (
        <p className="text-xs text-muted-foreground">还没有屏蔽词</p>
      ) : filtered.length === 0 ? (
        <p className="text-xs text-muted-foreground">没有匹配的屏蔽词</p>
      ) : (
        <ul className="min-h-0 flex-1 divide-y overflow-y-auto rounded-md border">
          {filtered.map((word) => {
            const deleting = remove.isPending && remove.variables.id === word.id
            return (
              <li key={word.id} className="flex items-center gap-2 px-2.5 py-1.5 text-sm">
                <Badge variant={word.kind === 'regex' ? 'outline' : 'secondary'}>
                  {blockedWordKindLabels[word.kind]}
                </Badge>
                <span
                  className={cn('min-w-0 flex-1 break-all', word.kind === 'regex' && 'font-mono')}
                >
                  {word.pattern}
                </span>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  title="删除"
                  aria-label={`删除屏蔽词 ${word.pattern}`}
                  disabled={deleting}
                  onClick={() => remove.mutate(word)}
                >
                  {deleting ? <Loader2Icon className="animate-spin" /> : <Trash2Icon />}
                </Button>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
