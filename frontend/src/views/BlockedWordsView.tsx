import { useId, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { FlaskConicalIcon, ListPlusIcon, Loader2Icon, PlusIcon, Trash2Icon } from 'lucide-react'
import { useSearchParams } from 'react-router'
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
import { SearchInput } from '@/components/SearchInput'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { useBlockedWords, useReloadBlockedWords } from '@/hooks/use-blocked-words'
import { useBelowBreakpoint, useMinBreakpoint } from '@/hooks/use-media-query'
import { parseId } from '@/lib/route'
import { formatDurationMs } from '@/lib/time'
import { cn } from '@/lib/utils'

const blockedWordKindLabels: Record<BlockedWordKind, string> = {
  keyword: '关键词',
  regex: '正则',
}

const placeholders: Record<BlockedWordKind, string> = {
  keyword: '包含这段文字即屏蔽，不分大小写、全半角，忽略空白',
  regex: '对原始正文匹配（RE2 语法），忽略大小写时写 (?i)',
}

const BLOCKED_WORDS_DESCRIPTION =
  '正文命中的弹幕不由弹弹 API 输出，播放器下次取弹幕时生效。保存的弹幕不受影响，删掉屏蔽词后照常输出。'

/** 独立「屏蔽词」一级页面：宽屏左右双区展示列表与试测/批量导入工具区，中窄屏单栏流式布局 */
export default function BlockedWordsView() {
  const isMobile = useBelowBreakpoint('md')
  const isWide = useMinBreakpoint('lg')
  const [searchParams] = useSearchParams()
  const episodeParam = searchParams.get('episode')
  const defaultEpisodeId = episodeParam !== null ? parseId(episodeParam) : undefined

  const [kind, setKind] = useState<BlockedWordKind>('keyword')
  const [pattern, setPattern] = useState('')
  const [narrowTool, setNarrowTool] = useState<'none' | 'test' | 'batch'>(
    defaultEpisodeId !== undefined ? 'test' : 'none',
  )
  const [prevDefaultEpisodeId, setPrevDefaultEpisodeId] = useState(defaultEpisodeId)
  if (defaultEpisodeId !== prevDefaultEpisodeId) {
    setPrevDefaultEpisodeId(defaultEpisodeId)
    if (defaultEpisodeId !== undefined) setNarrowTool('test')
  }
  const inputRef = useRef<HTMLInputElement>(null)
  const reload = useReloadBlockedWords()

  const create = useMutation({
    mutationFn: ({ k, p }: { k: BlockedWordKind; p: string }) => createBlockedWord(k, p),
    onSuccess: (word) => {
      toast.success(`已添加屏蔽词「${word.pattern}」`)
      setPattern('')
      inputRef.current?.focus()
      return reload()
    },
  })

  return (
    <>
      {isMobile && (
        <div className="sticky top-0 z-20 border-b bg-background/95 px-4 pt-[env(safe-area-inset-top)] backdrop-blur supports-[backdrop-filter]:bg-background/80">
          <div className="flex h-12 items-center">
            <h1 className="text-base font-semibold">屏蔽词</h1>
          </div>
        </div>
      )}

      <div
        className={cn(
          'mx-auto grid gap-4 px-4 py-4 md:gap-5 md:p-5',
          isWide ? 'max-w-6xl' : 'max-w-3xl',
        )}
      >
        <div className="grid gap-1">
          {!isMobile && <h1 className="text-lg font-semibold">屏蔽词</h1>}
          <p className="text-sm text-muted-foreground">{BLOCKED_WORDS_DESCRIPTION}</p>
        </div>

        <div
          className={cn(
            'grid gap-4 lg:gap-5',
            isWide && 'lg:grid-cols-[minmax(0,1fr)_24rem] lg:items-start',
          )}
        >
          <Card size="sm">
            <CardContent className="grid gap-4">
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
                        onClick={() => setKind(k)}
                      >
                        {blockedWordKindLabels[k]}
                      </Button>
                    ))}
                  </div>
                  {!isWide && (
                    <div className="flex items-center gap-1">
                      <Button
                        type="button"
                        size="xs"
                        variant={narrowTool === 'test' ? 'secondary' : 'ghost'}
                        aria-expanded={narrowTool === 'test'}
                        onClick={() => setNarrowTool((cur) => (cur === 'test' ? 'none' : 'test'))}
                      >
                        <FlaskConicalIcon className="size-3.5" />
                        试测
                      </Button>
                      <Button
                        type="button"
                        size="xs"
                        variant={narrowTool === 'batch' ? 'secondary' : 'ghost'}
                        aria-expanded={narrowTool === 'batch'}
                        onClick={() => setNarrowTool((cur) => (cur === 'batch' ? 'none' : 'batch'))}
                      >
                        <ListPlusIcon className="size-3.5" />
                        批量添加
                      </Button>
                    </div>
                  )}
                </div>

                {isWide || narrowTool !== 'batch' ? (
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
                        onChange={(e) => setPattern(e.target.value)}
                      />
                      <Button type="submit" disabled={create.isPending || !pattern.trim()}>
                        {create.isPending ? <Loader2Icon className="animate-spin" /> : <PlusIcon />}
                        添加
                      </Button>
                    </div>
                    {create.error && (
                      <ErrorNote onClose={create.reset}>{create.error.message}</ErrorNote>
                    )}
                  </form>
                ) : (
                  <BatchImportPanel
                    bordered
                    kind={kind}
                    kindLabel={blockedWordKindLabels[kind]}
                    onImported={() => {
                      setNarrowTool('none')
                      return reload()
                    }}
                    onCancel={() => setNarrowTool('none')}
                  />
                )}

                {!isWide && narrowTool === 'test' && (
                  <DryRunTestPanel
                    bordered
                    kind={kind}
                    pattern={pattern}
                    defaultEpisodeId={defaultEpisodeId}
                  />
                )}
              </div>

              <BlockedWordList />
            </CardContent>
          </Card>

          {isWide && (
            <aside aria-label="工具区" className="grid gap-4 lg:sticky lg:top-16">
              <Card size="sm">
                <CardHeader>
                  <CardTitle>按集试测</CardTitle>
                  <CardDescription>
                    使用左侧当前类型和输入的屏蔽词，试测在指定集中的命中效果（不入库）
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  <DryRunTestPanel
                    kind={kind}
                    pattern={pattern}
                    defaultEpisodeId={defaultEpisodeId}
                  />
                </CardContent>
              </Card>

              <Card size="sm">
                <CardHeader>
                  <CardTitle>批量添加</CardTitle>
                  <CardDescription>
                    按左侧当前类型（{blockedWordKindLabels[kind]}）批量粘贴导入
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  <BatchImportPanel
                    kind={kind}
                    kindLabel={blockedWordKindLabels[kind]}
                    onImported={reload}
                  />
                </CardContent>
              </Card>
            </aside>
          )}
        </div>
      </div>
    </>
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
    <div className="grid gap-2">
      {remove.error && <ErrorNote onClose={remove.reset}>{remove.error.message}</ErrorNote>}
      {restore.error && <ErrorNote onClose={restore.reset}>{restore.error.message}</ErrorNote>}
      {data.length > 0 && (
        <div className="flex items-center gap-2">
          <SearchInput
            size="sm"
            containerClassName="min-w-0 flex-1"
            aria-label="搜索屏蔽词"
            placeholder="搜索已添加的屏蔽词"
            value={search}
            onValueChange={setSearch}
          />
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
        <ul aria-label="屏蔽词列表" className="divide-y rounded-md border">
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

/** 批量粘贴导入屏蔽词面板（自持输入与导入请求状态） */
function BatchImportPanel({
  kind,
  kindLabel,
  onImported,
  onCancel,
  bordered = false,
}: {
  kind: BlockedWordKind
  kindLabel: string
  onImported: () => Promise<unknown> | void
  onCancel?: () => void
  bordered?: boolean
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
      setBatchText('')
      return onImported()
    },
  })

  return (
    <div className={cn('grid gap-2', bordered && 'rounded-md border bg-muted/20 p-2.5')}>
      <textarea
        aria-label="批量屏蔽词"
        rows={4}
        className={cn(
          'w-full resize-y rounded-md border bg-background px-2.5 py-1.5 text-base outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 md:text-sm',
          kind === 'regex' && 'font-mono',
        )}
        placeholder={`每行一条${kindLabel}，空行自动忽略，重复自动跳过`}
        value={batchText}
        onChange={(e) => setBatchText(e.target.value)}
      />
      <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span>共 {batchLines.length} 条</span>
        <div className="flex items-center gap-1.5">
          {onCancel && (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              disabled={batch.isPending}
              onClick={onCancel}
            >
              取消
            </Button>
          )}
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
function DryRunTestPanel({
  kind,
  pattern,
  defaultEpisodeId,
  bordered = false,
}: {
  kind: BlockedWordKind
  pattern: string
  defaultEpisodeId?: number
  bordered?: boolean
}) {
  const inputId = useId()
  const [episodeIdText, setEpisodeIdText] = useState(
    defaultEpisodeId ? String(defaultEpisodeId) : '',
  )
  const [prevDefaultEpisodeId, setPrevDefaultEpisodeId] = useState(defaultEpisodeId)
  if (defaultEpisodeId !== prevDefaultEpisodeId) {
    setPrevDefaultEpisodeId(defaultEpisodeId)
    setEpisodeIdText(defaultEpisodeId ? String(defaultEpisodeId) : '')
  }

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
    <div className={cn('grid gap-2 text-xs', bordered && 'rounded-md border bg-muted/20 p-2.5')}>
      <div className="flex flex-wrap items-center gap-2">
        <label htmlFor={inputId} className="text-muted-foreground">
          试测集 ID
        </label>
        <Input
          id={inputId}
          aria-label="试测集 ID"
          className="h-8 w-24 tabular-nums md:h-7"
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
            <ul className="max-h-48 divide-y overflow-y-auto rounded border bg-background">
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
