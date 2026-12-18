import {
  memo,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useState,
  type ComponentProps,
  type UIEvent,
} from 'react'
import { useMutation } from '@tanstack/react-query'
import { BanIcon, CopyIcon, CrosshairIcon, Loader2Icon, MessageSquareTextIcon } from 'lucide-react'
import { toast } from 'sonner'

import type { Binding, DanmakuItem, DanmakuMode } from '@/api/bindings'
import { createBlockedWord } from '@/api/blocked-words'
import { ErrorNote } from '@/components/ErrorNote'
import { SearchInput } from '@/components/SearchInput'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useBindingDanmaku } from '@/hooks/use-bindings'
import { useReloadBlockedWords } from '@/hooks/use-blocked-words'
import { copyText } from '@/lib/clipboard'
import { formatDurationMs } from '@/lib/time'
import { cn } from '@/lib/utils'

import { isIntermediateOffset, parseOffset } from './catalog'
import DanmakuAlignCalculator from './DanmakuAlignCalculator'
import DanmakuTimeControls from './DanmakuTimeControls'

/** 离列表底部不到这么多像素时加载下一页 */
const LOAD_MORE_THRESHOLD = 200

/** 关键词搜索防抖间隔 */
const SEARCH_DEBOUNCE_MS = 300

/** 不是滚动的类型显示的标签 */
const modeLabels: Partial<Record<DanmakuMode, string>> = { 4: '底部', 5: '顶部', 6: '逆向' }

const WHITE = 0xffffff

/**
 * 绑定卡片上的弹幕条数（"弹幕 N 条"，有弹幕时做成按钮），点开是这个绑定保存的弹幕的表格：
 * 支持时间跳转、关键词搜索、展示源时间与偏移校正后本地时间（< 0 弱化标注）、点选对轴一键计算并保存偏移、
 * 复制正文与快捷加入屏蔽词。
 */
export default function BindingDanmakuDialog({
  binding,
  savingOffset = false,
  onApplyOffset,
}: {
  binding: Binding
  savingOffset?: boolean
  onApplyOffset?: (offset: number) => Promise<unknown>
}) {
  const count = `弹幕 ${binding.danmakuCount.toLocaleString()} 条`
  if (binding.danmakuCount === 0) return <span>{count}</span>
  return (
    <Dialog>
      <DialogTrigger
        render={<Button variant="outline" size="xs" className="-my-1" title="查看弹幕" />}
      >
        <MessageSquareTextIcon />
        {count}
      </DialogTrigger>
      {/* 贴顶显示：弹幕区域高度随内容伸缩；按 dvh 限高，避免移动端软键盘遮挡 */}
      <DialogContent className="top-3 flex max-h-[calc(100dvh-1.5rem)] translate-y-0 flex-col sm:top-[8vh] sm:max-h-[84dvh] sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>弹幕</DialogTitle>
          <DialogDescription className="break-all">
            {binding.title} · 共 {binding.danmakuCount.toLocaleString()} 条
          </DialogDescription>
        </DialogHeader>
        <DanmakuList binding={binding} savingOffset={savingOffset} onApplyOffset={onApplyOffset} />
      </DialogContent>
    </Dialog>
  )
}

/** 偏移联动栏、搜索与时间跳转控件、对轴计算器和弹幕表格 */
function DanmakuList({
  binding,
  savingOffset,
  onApplyOffset,
}: {
  binding: Binding
  savingOffset: boolean
  onApplyOffset?: (offset: number) => Promise<unknown>
}) {
  const [fromMs, setFromMs] = useState<number | null>(null)
  const [submittedSearch, setSubmittedSearch] = useState('')
  const [alignSelection, setAlignSelection] = useState<{ item: DanmakuItem; seq: number } | null>(
    null,
  )
  const [actionError, setActionError] = useState<string | null>(null)

  const submitOffset = useCallback(
    async (next: number, closeAlign = false) => {
      if (!onApplyOffset || savingOffset) return
      setActionError(null)
      try {
        await onApplyOffset(next)
        if (closeAlign) setAlignSelection(null)
      } catch (e) {
        setActionError(e instanceof Error ? e.message : '保存偏移失败')
      }
    },
    [onApplyOffset, savingOffset],
  )

  const handleSelectAlign = useCallback((item: DanmakuItem) => {
    setAlignSelection((prev) => ({ item, seq: (prev?.seq ?? 0) + 1 }))
  }, [])

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <DanmakuSearchInput submitted={submittedSearch} onSearchChange={setSubmittedSearch} />
        {onApplyOffset && (
          <DialogOffsetControl
            key={binding.offset}
            offset={binding.offset}
            saving={savingOffset}
            onSubmit={submitOffset}
          />
        )}
      </div>

      {actionError && <ErrorNote onClose={() => setActionError(null)}>{actionError}</ErrorNote>}

      <DanmakuTimeControls maxTimeMs={binding.maxTimeMs} fromMs={fromMs} onJump={setFromMs} />

      {alignSelection && onApplyOffset && (
        <DanmakuAlignCalculator
          key={`${alignSelection.seq}:${binding.offset}`}
          item={alignSelection.item}
          currentOffset={binding.offset}
          saving={savingOffset}
          onClose={() => setAlignSelection(null)}
          onApply={(next) => void submitOffset(next, true)}
        />
      )}

      <DanmakuTable
        binding={binding}
        fromMs={fromMs}
        query={submittedSearch}
        canAlign={Boolean(onApplyOffset)}
        onActionError={setActionError}
        onSelectAlign={handleSelectAlign}
      />
    </div>
  )
}

/** 弹幕正文搜索框：输入态留在局部并做 300ms 防抖，避免每次按键重渲染表格 */
function DanmakuSearchInput({
  submitted,
  onSearchChange,
}: {
  submitted: string
  onSearchChange: (q: string) => void
}) {
  const [text, setText] = useState(submitted)

  useEffect(() => {
    const trimmed = text.trim()
    if (trimmed === submitted) return
    const timer = setTimeout(() => onSearchChange(trimmed), SEARCH_DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [text, submitted, onSearchChange])

  return (
    <SearchInput
      size="sm"
      containerClassName="min-w-[10rem] flex-1"
      aria-label="搜索弹幕正文"
      placeholder="搜索弹幕正文（如 OP、片头、台词）"
      value={text}
      onValueChange={setText}
      onClear={() => onSearchChange('')}
      onKeyDown={(e) => {
        if (e.key === 'Enter') onSearchChange(text.trim())
      }}
    />
  )
}

/** 弹窗顶部的偏移输入栏：外部偏移变更时通过 key 重置草稿 */
function DialogOffsetControl({
  offset,
  saving,
  onSubmit,
}: {
  offset: number
  saving: boolean
  onSubmit: (next: number) => Promise<void>
}) {
  const inputId = useId()
  const [draft, setDraft] = useState(String(offset))
  const parsed = parseOffset(draft)
  const dirty = parsed !== null && parsed !== offset
  const invalid = parsed === null && !isIntermediateOffset(draft)

  return (
    <div className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
      <label htmlFor={inputId}>当前偏移</label>
      <Input
        id={inputId}
        aria-label="当前偏移（秒）"
        className="h-7 w-20 text-right tabular-nums"
        inputMode="decimal"
        aria-invalid={invalid}
        value={draft}
        disabled={saving}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && dirty && parsed !== null && !saving) {
            void onSubmit(parsed)
          }
        }}
      />
      <span>秒</span>
      {dirty && (
        <Button
          type="button"
          size="xs"
          disabled={saving}
          onClick={() => parsed !== null && void onSubmit(parsed)}
        >
          应用
        </Button>
      )}
    </div>
  )
}

const DanmakuTable = memo(function DanmakuTable({
  binding,
  fromMs,
  query,
  canAlign,
  onActionError,
  onSelectAlign,
}: {
  binding: Binding
  fromMs: number | null
  query: string
  canAlign: boolean
  onActionError: (message: string | null) => void
  onSelectAlign: (item: DanmakuItem) => void
}) {
  const { data, error, hasNextPage, isFetchingNextPage, isPlaceholderData, fetchNextPage } =
    useBindingDanmaku(binding.id, binding.contentVersion, fromMs, query)
  const reloadBlockedWords = useReloadBlockedWords()
  const quickBlock = useMutation({
    mutationFn: (text: string) => createBlockedWord('keyword', text),
    onMutate: () => {
      onActionError(null)
    },
    onSuccess: (word) => {
      toast.success(`已加入屏蔽词「${word.pattern}」`)
      return reloadBlockedWords()
    },
    onError: (e) => {
      onActionError(e.message)
    },
  })

  const items = useMemo(() => data?.pages.flatMap((p) => p.items) ?? [], [data])

  if (!data) {
    return (
      <TableBox>
        {error ? (
          <ErrorNote>{error.message}</ErrorNote>
        ) : (
          <p className="text-xs text-muted-foreground">加载中…</p>
        )}
      </TableBox>
    )
  }

  const loadMore = () => {
    if (hasNextPage && !isFetchingNextPage && !isPlaceholderData) void fetchNextPage()
  }
  const onScroll = (e: UIEvent<HTMLElement>) => {
    const el = e.currentTarget
    if (el.scrollHeight - el.scrollTop - el.clientHeight < LOAD_MORE_THRESHOLD) loadMore()
  }
  if (items.length === 0) {
    return (
      <TableBox>
        <p className="text-xs text-muted-foreground">
          {query ? '没有匹配的弹幕' : '这个时间之后没有弹幕'}
        </p>
      </TableBox>
    )
  }
  const offsetMs = Math.round(binding.offset * 1000)
  return (
    // 换了查询（跳转、搜索、内容版本变了）时滚动区域重新挂载，滚动回到顶部；改偏移时不重置滚动位置。
    <TableBox
      key={`${binding.contentVersion}:${fromMs}:${query}`}
      aria-busy={isPlaceholderData}
      className={cn('overflow-auto transition-opacity', isPlaceholderData && 'opacity-50')}
      onScroll={onScroll}
    >
      <Table aria-label="弹幕" className="text-xs" containerClassName="overflow-visible">
        <TableHeader className="sticky top-0 z-10 bg-popover">
          <TableRow>
            <TableHead className="w-16 px-1.5 sm:w-20 sm:px-2">弹幕源时间</TableHead>
            <TableHead className="w-16 px-1.5 sm:w-20 sm:px-2">本地时间</TableHead>
            <TableHead className="w-10 px-1.5 sm:w-12 sm:px-2">类型</TableHead>
            <TableHead className="w-8 px-1.5 sm:w-10 sm:px-2">颜色</TableHead>
            <TableHead className="px-1.5 sm:px-2">内容</TableHead>
            <TableHead className="w-20 px-1.5 text-right sm:px-2">操作</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((d, i) => (
            <DanmakuRow
              key={i}
              item={d}
              offsetMs={offsetMs}
              canAlign={canAlign}
              blocking={quickBlock.isPending}
              onAlign={() => onSelectAlign(d)}
              onCopy={() => void copyContent(d.text, onActionError)}
              onBlock={() => {
                if (!quickBlock.isPending) quickBlock.mutate(d.text)
              }}
            />
          ))}
        </TableBody>
      </Table>
      {hasNextPage && (
        <div className="py-1 text-center">
          {/* 列表不够高、滚不动时也能手动加载 */}
          <Button variant="ghost" size="sm" disabled={isFetchingNextPage} onClick={loadMore}>
            {isFetchingNextPage && <Loader2Icon className="animate-spin" />}
            加载更多
          </Button>
        </div>
      )}
      {/* 翻页失败时保留已加载的，提示在列表末尾 */}
      {error && <ErrorNote>{error.message}</ErrorNote>}
    </TableBox>
  )
})

async function copyContent(text: string, onActionError: (message: string | null) => void) {
  onActionError(null)
  if (await copyText(text)) toast.success('已复制弹幕正文')
  else onActionError('浏览器不允许写剪贴板')
}

/** 表格所在的区域：占满弹窗剩余高度并在区域内滚动；加载中、出错、没有弹幕的提示也放在这里 */
function TableBox({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('min-h-0 flex-1', className)} {...props} />
}

/** 一行弹幕：弹幕源时间、本地时间（< 0 弱化标注播放时跳过）、类型、颜色、内容与快捷操作 */
function DanmakuRow({
  item,
  offsetMs,
  canAlign,
  blocking,
  onAlign,
  onCopy,
  onBlock,
}: {
  item: DanmakuItem
  offsetMs: number
  canAlign: boolean
  blocking: boolean
  onAlign: () => void
  onCopy: () => void
  onBlock: () => void
}) {
  const color = `#${item.color.toString(16).padStart(6, '0')}`
  const localMs = item.timeMs + offsetMs
  const skipped = localMs < 0

  return (
    <TableRow className={cn(skipped && 'opacity-50')}>
      <TableCell className="px-1.5 text-muted-foreground tabular-nums sm:px-2">
        {formatDurationMs(item.timeMs)}
      </TableCell>
      <TableCell className="px-1.5 tabular-nums sm:px-2">
        <span>{formatDurationMs(localMs)}</span>
        {skipped && (
          <Badge variant="outline" className="ml-1 h-4 px-1 text-[10px]">
            播放时跳过
          </Badge>
        )}
      </TableCell>
      <TableCell className="px-1.5 sm:px-2">{modeLabels[item.mode]}</TableCell>
      <TableCell className="px-1.5 sm:px-2">
        {item.color !== WHITE && (
          <span
            aria-label={`颜色 ${color}`}
            title={color}
            className="inline-block size-2.5 rounded-full ring-1 ring-foreground/20"
            style={{ backgroundColor: color }}
          />
        )}
      </TableCell>
      <TableCell className="px-1.5 whitespace-normal break-all sm:px-2">{item.text}</TableCell>
      <TableCell className="px-1.5 text-right sm:px-2">
        <div className="inline-flex items-center justify-end gap-0.5">
          {canAlign && (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              aria-label="设为对轴参考"
              title="设为对轴参考"
              onClick={onAlign}
            >
              <CrosshairIcon className="size-3" />
            </Button>
          )}
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            aria-label="复制正文"
            title="复制正文"
            onClick={onCopy}
          >
            <CopyIcon className="size-3" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            aria-label="快捷屏蔽"
            title="加入关键词屏蔽词"
            disabled={blocking}
            onClick={onBlock}
          >
            <BanIcon className="size-3" />
          </Button>
        </div>
      </TableCell>
    </TableRow>
  )
}
