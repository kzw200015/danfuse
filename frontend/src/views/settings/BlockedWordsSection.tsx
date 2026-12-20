import { memo, useEffect, useId, useRef, useState } from 'react'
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
import { Tip } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { useBlockedWords, useReloadBlockedWords } from '@/hooks/use-blocked-words'
import { BLOCKED_WORDS_SECTION_ID, EPISODE_QUERY_PARAM, parseId } from '@/lib/route'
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

/** 设置页中的「屏蔽词」管理卡片：支持录入、搜索、删除撤销、按需展开试测与批量导入 */
export function BlockedWordsSection() {
  const [searchParams] = useSearchParams()
  const episodeParam = searchParams.get(EPISODE_QUERY_PARAM)
  const defaultEpisodeId = episodeParam !== null ? parseId(episodeParam) : undefined

  const [kind, setKind] = useState<BlockedWordKind>('keyword')
  const [pattern, setPattern] = useState('')
  const [tool, setTool] = useState<'none' | 'test' | 'batch'>(
    defaultEpisodeId !== undefined ? 'test' : 'none',
  )
  const [prevDefaultEpisodeId, setPrevDefaultEpisodeId] = useState(defaultEpisodeId)
  if (defaultEpisodeId !== prevDefaultEpisodeId) {
    setPrevDefaultEpisodeId(defaultEpisodeId)
    if (defaultEpisodeId !== undefined) setTool('test')
  }

  const cardRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const reload = useReloadBlockedWords()

  // 从弹幕查看器携 ?episode= 跳转进来时自动滚动到屏蔽词卡片
  useEffect(() => {
    if (defaultEpisodeId !== undefined) {
      cardRef.current?.scrollIntoView?.({ block: 'start' })
    }
  }, [defaultEpisodeId])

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
    <Card
      ref={cardRef}
      id={BLOCKED_WORDS_SECTION_ID}
      size="sm"
      className="scroll-mt-[calc(var(--app-topbar-h)+1rem)]"
    >
      <CardHeader>
        <CardTitle>屏蔽词</CardTitle>
        <CardDescription>{BLOCKED_WORDS_DESCRIPTION}</CardDescription>
      </CardHeader>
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
            <div className="flex items-center gap-1">
              <Button
                type="button"
                size="xs"
                variant={tool === 'test' ? 'secondary' : 'ghost'}
                aria-expanded={tool === 'test'}
                onClick={() => setTool((cur) => (cur === 'test' ? 'none' : 'test'))}
              >
                <FlaskConicalIcon className="size-3.5" />
                试测
              </Button>
              <Button
                type="button"
                size="xs"
                variant={tool === 'batch' ? 'secondary' : 'ghost'}
                aria-expanded={tool === 'batch'}
                onClick={() => setTool((cur) => (cur === 'batch' ? 'none' : 'batch'))}
              >
                <ListPlusIcon className="size-3.5" />
                批量添加
              </Button>
            </div>
          </div>

          {tool !== 'batch' ? (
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
              {create.error && <ErrorNote onClose={create.reset}>{create.error.message}</ErrorNote>}
            </form>
          ) : (
            <BatchImportPanel
              kind={kind}
              onImported={() => {
                setTool('none')
                return reload()
              }}
              onCancel={() => setTool('none')}
            />
          )}

          {tool === 'test' && (
            <DryRunTestPanel
              key={defaultEpisodeId ?? ''}
              kind={kind}
              pattern={pattern}
              defaultEpisodeId={defaultEpisodeId}
            />
          )}
        </div>

        <BlockedWordList />
      </CardContent>
    </Card>
  )
}

const BlockedWordList = memo(function BlockedWordList() {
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
                <Tip content="删除">
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-label={`删除屏蔽词 ${word.pattern}`}
                    disabled={deleting}
                    onClick={() => remove.mutate(word)}
                  >
                    {deleting ? <Loader2Icon className="animate-spin" /> : <Trash2Icon />}
                  </Button>
                </Tip>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
})

/** 批量粘贴导入屏蔽词面板（自持输入与导入请求状态） */
function BatchImportPanel({
  kind,
  onImported,
  onCancel,
}: {
  kind: BlockedWordKind
  onImported: () => Promise<unknown>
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
      setBatchText('')
      return onImported()
    },
  })

  return (
    <div className="grid gap-2 rounded-md border bg-muted/20 p-2.5">
      <textarea
        aria-label="批量屏蔽词"
        rows={4}
        className={cn(
          'w-full resize-y rounded-md border bg-background px-2.5 py-1.5 text-base outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 md:text-sm',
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
function DryRunTestPanel({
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

  const dryRun = useMutation({
    mutationFn: ({ k, p, epId }: { k: BlockedWordKind; p: string; epId: number }) =>
      testBlockedWord(k, p, epId),
  })
  const matchesCurrent =
    dryRun.variables !== undefined &&
    dryRun.variables.k === kind &&
    dryRun.variables.p === pattern &&
    dryRun.variables.epId === parsedEpId

  return (
    <div className="grid gap-2 rounded-md border bg-muted/20 p-2.5 text-xs">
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
