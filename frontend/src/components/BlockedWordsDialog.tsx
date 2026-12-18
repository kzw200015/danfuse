import { useRef, useState, type RefObject } from 'react'
import { useMutation } from '@tanstack/react-query'
import { FlaskConicalIcon, ListPlusIcon, Loader2Icon, PlusIcon, Trash2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  createBlockedWord,
  deleteBlockedWord,
  type BlockedWord,
  type BlockedWordKind,
} from '@/api/blocked-words'
import { ErrorNote } from '@/components/ErrorNote'
import { BatchImportPanel, DryRunTestPanel } from '@/components/BlockedWordsPanels'
import { SearchInput } from '@/components/SearchInput'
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
  const inputRef = useRef<HTMLInputElement>(null)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {/* 贴顶显示：列表增删时只有底边动；移动端贴近顶部并按 dvh 限高，避免软键盘遮挡 */}
      <DialogContent
        initialFocus={inputRef}
        className="top-4 flex max-h-[calc(100dvh-2rem)] translate-y-0 flex-col sm:top-[10vh] sm:max-h-[80dvh] sm:max-w-lg"
      >
        <DialogHeader>
          <DialogTitle>屏蔽词</DialogTitle>
          <DialogDescription>
            正文命中的弹幕不由弹弹 API
            输出，播放器下次取弹幕时生效。保存的弹幕不受影响，删掉屏蔽词后照常输出。
          </DialogDescription>
        </DialogHeader>
        <AddBlockedWordForm inputRef={inputRef} defaultEpisodeId={defaultEpisodeId} />
        <BlockedWordList />
      </DialogContent>
    </Dialog>
  )
}

/** 单条录入（支持回车连录不失焦）、按集试测与批量导入 */
function AddBlockedWordForm({
  inputRef,
  defaultEpisodeId,
}: {
  inputRef: RefObject<HTMLInputElement | null>
  defaultEpisodeId?: number
}) {
  const reload = useReloadBlockedWords()
  const [kind, setKind] = useState<BlockedWordKind>('keyword')
  const [pattern, setPattern] = useState('')
  const [batchOpen, setBatchOpen] = useState(false)
  const [testOpen, setTestOpen] = useState(false)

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
        {!batchOpen && (
          <div className="flex items-center gap-1">
            <Button
              type="button"
              size="xs"
              variant={testOpen ? 'secondary' : 'ghost'}
              aria-expanded={testOpen}
              onClick={() => setTestOpen((v) => !v)}
            >
              <FlaskConicalIcon className="size-3.5" />
              试测
            </Button>
            <Button type="button" size="xs" variant="ghost" onClick={() => setBatchOpen(true)}>
              <ListPlusIcon className="size-3.5" />
              批量添加
            </Button>
          </div>
        )}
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
              autoFocus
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
          kindLabel={blockedWordKindLabels[kind]}
          onImported={() => {
            setBatchOpen(false)
            return reload()
          }}
          onCancel={() => setBatchOpen(false)}
        />
      )}

      {testOpen && !batchOpen && (
        <DryRunTestPanel kind={kind} pattern={pattern} defaultEpisodeId={defaultEpisodeId} />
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
