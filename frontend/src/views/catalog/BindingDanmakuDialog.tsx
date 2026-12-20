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
import {
  BanIcon,
  ChevronDownIcon,
  CopyIcon,
  CrosshairIcon,
  FlaskConicalIcon,
  Loader2Icon,
  MessageSquareTextIcon,
  SlidersHorizontalIcon,
  XIcon,
} from 'lucide-react'
import { Link } from 'react-router'
import { toast } from 'sonner'

import type { Binding, DanmakuItem, DanmakuMode } from '@/api/bindings'
import { createBlockedWord } from '@/api/blocked-words'
import { ErrorNote } from '@/components/ErrorNote'
import { SearchInput } from '@/components/SearchInput'
import { Tip, TipScope } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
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
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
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
import { useBelowBreakpoint } from '@/hooks/use-media-query'
import { copyText } from '@/lib/clipboard'
import { blockedWordsTestPath } from '@/lib/route'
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
  episodeId,
  savingOffset,
  onApplyOffset,
}: {
  binding: Binding
  episodeId: number
  savingOffset: boolean
  onApplyOffset: (offset: number) => Promise<unknown>
}) {
  const count = `弹幕 ${binding.danmakuCount.toLocaleString()} 条`
  if (binding.danmakuCount === 0) return <span>{count}</span>
  return (
    <BindingDanmakuDialogInner
      binding={binding}
      episodeId={episodeId}
      count={count}
      savingOffset={savingOffset}
      onApplyOffset={onApplyOffset}
    />
  )
}

function BindingDanmakuDialogInner({
  binding,
  episodeId,
  count,
  savingOffset,
  onApplyOffset,
}: {
  binding: Binding
  episodeId: number
  count: string
  savingOffset: boolean
  onApplyOffset: (offset: number) => Promise<unknown>
}) {
  const isMobile = useBelowBreakpoint('md')
  const [open, setOpen] = useState(false)

  const trigger = (
    <Button variant="outline" size="xs" className="-my-1">
      <MessageSquareTextIcon />
      {count}
    </Button>
  )
  const summary = `${binding.title} · 共 ${binding.danmakuCount.toLocaleString()} 条`
  const blockedWordsTestLink = (
    <Tip content="携带当前集 ID 前往设置页试测屏蔽词">
      <Link
        to={blockedWordsTestPath(episodeId)}
        className={buttonVariants({ variant: 'outline', size: 'xs' })}
        onClick={() => setOpen(false)}
      >
        <FlaskConicalIcon className="size-3.5" />
        屏蔽词试测
      </Link>
    </Tip>
  )

  if (isMobile) {
    return (
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetTrigger render={trigger} />
        {/* 覆写 SheetContent 的 data-[side=bottom] 变体类，以全屏覆盖面板最大化首屏列表空间 */}
        <SheetContent
          side="bottom"
          showCloseButton={false}
          className="gap-0 p-0 data-[side=bottom]:inset-0 data-[side=bottom]:h-dvh data-[side=bottom]:border-0"
        >
          <TipScope>
            <SheetHeader className="shrink-0 gap-1 border-b px-3 pt-[calc(0.75rem+env(safe-area-inset-top))] pb-2.5">
              <div className="flex items-center justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <SheetTitle className="leading-tight">弹幕</SheetTitle>
                  <SheetDescription className="truncate text-xs">{summary}</SheetDescription>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  {blockedWordsTestLink}
                  <SheetClose render={<Button variant="ghost" size="icon-sm" aria-label="关闭" />}>
                    <XIcon />
                  </SheetClose>
                </div>
              </div>
            </SheetHeader>
            <DanmakuList
              binding={binding}
              savingOffset={savingOffset}
              onApplyOffset={onApplyOffset}
              isMobile
            />
          </TipScope>
        </SheetContent>
      </Sheet>
    )
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger render={trigger} />
      {/* 贴顶显示：弹幕区域高度随内容伸缩；按 dvh 限高 */}
      <DialogContent className="top-[8vh] flex max-h-[84dvh] translate-y-0 flex-col md:max-w-2xl">
        <TipScope>
          <DialogHeader className="pr-8">
            <div className="flex items-center justify-between gap-2">
              <DialogTitle>弹幕</DialogTitle>
              {blockedWordsTestLink}
            </div>
            <DialogDescription className="break-all">{summary}</DialogDescription>
          </DialogHeader>
          <DanmakuList
            binding={binding}
            savingOffset={savingOffset}
            onApplyOffset={onApplyOffset}
            isMobile={false}
          />
        </TipScope>
      </DialogContent>
    </Dialog>
  )
}

/** 偏移联动栏、搜索与时间跳转控件、对轴计算器和弹幕列表 */
function DanmakuList({
  binding,
  savingOffset,
  onApplyOffset,
  isMobile,
}: {
  binding: Binding
  savingOffset: boolean
  onApplyOffset: (offset: number) => Promise<unknown>
  isMobile: boolean
}) {
  const controlsId = useId()
  const [fromMs, setFromMs] = useState<number | null>(null)
  const [submittedSearch, setSubmittedSearch] = useState('')
  const [controlsOpen, setControlsOpen] = useState(false)
  const [alignSelection, setAlignSelection] = useState<{ item: DanmakuItem; seq: number } | null>(
    null,
  )
  const [actionError, setActionError] = useState<string | null>(null)

  const submitOffset = useCallback(
    async (next: number, closeAlign = false) => {
      if (savingOffset) return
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

  const offsetControl = (
    <DialogOffsetControl
      key={binding.offset}
      offset={binding.offset}
      saving={savingOffset}
      onSubmit={submitOffset}
    />
  )
  const timeControls = (
    <DanmakuTimeControls maxTimeMs={binding.maxTimeMs} fromMs={fromMs} onJump={setFromMs} />
  )
  const errorNote = actionError && (
    <ErrorNote onClose={() => setActionError(null)}>{actionError}</ErrorNote>
  )

  return (
    <div className={cn('flex min-h-0 flex-1 flex-col', isMobile ? 'gap-0' : 'gap-2')}>
      {isMobile ? (
        <div className="shrink-0 space-y-2 border-b bg-popover px-3 py-2">
          <div className="flex items-center gap-2">
            <DanmakuSearchInput
              submitted={submittedSearch}
              onSearchChange={setSubmittedSearch}
              compact
            />
            <Button
              type="button"
              variant={controlsOpen ? 'secondary' : 'outline'}
              size="sm"
              className="shrink-0"
              aria-expanded={controlsOpen}
              aria-controls={controlsId}
              onClick={() => setControlsOpen((v) => !v)}
            >
              <SlidersHorizontalIcon className="size-3.5" />
              偏移与时间跳转
              <ChevronDownIcon
                className={cn('size-3.5 transition-transform', controlsOpen && 'rotate-180')}
              />
            </Button>
          </div>

          {controlsOpen && (
            <div id={controlsId} className="grid gap-2 border-t pt-2">
              {offsetControl}
              {timeControls}
            </div>
          )}

          {errorNote}
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <DanmakuSearchInput submitted={submittedSearch} onSearchChange={setSubmittedSearch} />
            {offsetControl}
          </div>

          {errorNote}

          {timeControls}
        </>
      )}

      {alignSelection && (
        <div className={cn('shrink-0', isMobile && 'border-b bg-popover px-3 py-2')}>
          <DanmakuAlignCalculator
            key={`${alignSelection.seq}:${binding.offset}`}
            item={alignSelection.item}
            currentOffset={binding.offset}
            saving={savingOffset}
            onClose={() => setAlignSelection(null)}
            onApply={(next) => void submitOffset(next, true)}
          />
        </div>
      )}

      <DanmakuTable
        bindingId={binding.id}
        contentVersion={binding.contentVersion}
        offsetMs={Math.round(binding.offset * 1000)}
        fromMs={fromMs}
        query={submittedSearch}
        isMobile={isMobile}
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
  compact = false,
}: {
  submitted: string
  onSearchChange: (q: string) => void
  compact?: boolean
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
      containerClassName={compact ? 'min-w-0 flex-1' : 'min-w-[10rem] flex-1'}
      aria-label="搜索弹幕正文"
      placeholder={compact ? '搜索弹幕正文' : '搜索弹幕正文（如 OP、片头、台词）'}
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
        className="h-8 w-20 text-right tabular-nums md:h-7"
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
  bindingId,
  contentVersion,
  offsetMs,
  fromMs,
  query,
  isMobile,
  onActionError,
  onSelectAlign,
}: {
  bindingId: number
  contentVersion: number
  offsetMs: number
  fromMs: number | null
  query: string
  isMobile: boolean
  onActionError: (message: string | null) => void
  onSelectAlign: (item: DanmakuItem) => void
}) {
  const isCompactList = useBelowBreakpoint('sm')
  const { data, error, hasNextPage, isFetchingNextPage, isPlaceholderData, fetchNextPage } =
    useBindingDanmaku(bindingId, contentVersion, fromMs, query)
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
  const { mutate: mutateQuickBlock, isPending: blocking } = quickBlock
  const handleCopy = useCallback(
    (text: string) => {
      void copyContent(text, onActionError)
    },
    [onActionError],
  )
  const handleBlock = useCallback(
    (text: string) => {
      mutateQuickBlock(text)
    },
    [mutateQuickBlock],
  )

  const items = useMemo(() => data?.pages.flatMap((p) => p.items) ?? [], [data])

  if (!data) {
    return (
      <TableBox className={cn(isMobile && 'px-3 py-3')}>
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
      <TableBox className={cn(isMobile && 'px-3 py-3')}>
        <p className="text-xs text-muted-foreground">
          {query ? '没有匹配的弹幕' : '这个时间之后没有弹幕'}
        </p>
      </TableBox>
    )
  }
  return (
    // 换了查询（跳转、搜索、内容版本变了）时滚动区域重新挂载，滚动回到顶部；改偏移时不重置滚动位置。
    <TableBox
      key={`${contentVersion}:${fromMs}:${query}`}
      aria-busy={isPlaceholderData}
      className={cn(
        'overflow-auto transition-opacity',
        isMobile && 'pb-[calc(0.75rem+env(safe-area-inset-bottom))]',
        isPlaceholderData && 'opacity-50',
      )}
      onScroll={onScroll}
    >
      {isCompactList ? (
        <ul aria-label="弹幕" className="divide-y">
          {items.map((d, i) => (
            <DanmakuCompactItem
              key={i}
              item={d}
              offsetMs={offsetMs}
              blocking={blocking}
              onAlign={onSelectAlign}
              onCopy={handleCopy}
              onBlock={handleBlock}
            />
          ))}
        </ul>
      ) : (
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
                blocking={blocking}
                onAlign={onSelectAlign}
                onCopy={handleCopy}
                onBlock={handleBlock}
              />
            ))}
          </TableBody>
        </Table>
      )}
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
      {error && (
        <div className={cn(isMobile && 'px-3 py-2')}>
          <ErrorNote>{error.message}</ErrorNote>
        </div>
      )}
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

interface DanmakuItemViewProps {
  item: DanmakuItem
  offsetMs: number
  blocking: boolean
  onAlign: (item: DanmakuItem) => void
  onCopy: (text: string) => void
  onBlock: (text: string) => void
}

/** 计算单条弹幕在列表中的派生展示数据：十六进制颜色、本地时间、跳过标记与模式标签 */
function deriveDanmakuDisplay(item: DanmakuItem, offsetMs: number) {
  const color = `#${item.color.toString(16).padStart(6, '0')}`
  const localMs = item.timeMs + offsetMs
  return {
    color,
    showColor: item.color !== WHITE,
    localMs,
    skipped: localMs < 0,
    modeLabel: modeLabels[item.mode],
  }
}

/** 弹幕行快捷操作：设为对轴参考、复制正文、快捷屏蔽（宽表与窄屏卡片共用） */
function DanmakuQuickActions({
  item,
  blocking,
  compact = false,
  onAlign,
  onCopy,
  onBlock,
}: {
  item: DanmakuItem
  blocking: boolean
  compact?: boolean
  onAlign: (item: DanmakuItem) => void
  onCopy: (text: string) => void
  onBlock: (text: string) => void
}) {
  const size = compact ? 'icon-sm' : 'icon-xs'
  const buttonClass = compact ? 'size-8 coarse:size-9' : undefined
  const iconClass = compact ? 'size-3.5' : 'size-3'
  return (
    <div
      className={
        compact
          ? 'flex shrink-0 items-center gap-1'
          : 'inline-flex items-center justify-end gap-0.5'
      }
    >
      <Tip content="设为对轴参考">
        <Button
          type="button"
          variant="ghost"
          size={size}
          className={buttonClass}
          aria-label="设为对轴参考"
          onClick={() => onAlign(item)}
        >
          <CrosshairIcon className={iconClass} />
        </Button>
      </Tip>
      <Tip content="复制正文">
        <Button
          type="button"
          variant="ghost"
          size={size}
          className={buttonClass}
          aria-label="复制正文"
          onClick={() => onCopy(item.text)}
        >
          <CopyIcon className={iconClass} />
        </Button>
      </Tip>
      <Tip content="加入关键词屏蔽词">
        <Button
          type="button"
          variant="ghost"
          size={size}
          className={buttonClass}
          aria-label="快捷屏蔽"
          disabled={blocking}
          onClick={() => onBlock(item.text)}
        >
          <BanIcon className={iconClass} />
        </Button>
      </Tip>
    </div>
  )
}

/** 窄屏（< sm）双行紧凑弹幕卡片：首行源时间/本地时间/标记与三个易点触按钮，次行完整换行正文 */
const DanmakuCompactItem = memo(function DanmakuCompactItem({
  item,
  offsetMs,
  blocking,
  onAlign,
  onCopy,
  onBlock,
}: DanmakuItemViewProps) {
  const { color, showColor, localMs, skipped, modeLabel } = deriveDanmakuDisplay(item, offsetMs)

  return (
    <li className={cn('grid min-w-0 gap-1 px-3 py-2', skipped && 'opacity-50')}>
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs tabular-nums">
          <span className="text-muted-foreground">{formatDurationMs(item.timeMs)}</span>
          <span aria-hidden="true" className="text-muted-foreground/60">
            →
          </span>
          <span className="font-medium text-foreground">{formatDurationMs(localMs)}</span>
          {skipped && (
            <Badge variant="outline" className="h-4 px-1 text-[10px]">
              播放时跳过
            </Badge>
          )}
          {modeLabel && (
            <Badge variant="secondary" className="h-4 px-1 text-[10px]">
              {modeLabel}
            </Badge>
          )}
          {showColor && (
            <Tip content={color}>
              <span
                aria-label={`颜色 ${color}`}
                className="inline-block size-2.5 shrink-0 rounded-full ring-1 ring-foreground/20"
                style={{ backgroundColor: color }}
              />
            </Tip>
          )}
        </div>
        <DanmakuQuickActions
          compact
          item={item}
          blocking={blocking}
          onAlign={onAlign}
          onCopy={onCopy}
          onBlock={onBlock}
        />
      </div>
      <p className="text-sm leading-snug break-words whitespace-normal">{item.text}</p>
    </li>
  )
})

/** 一行弹幕：弹幕源时间、本地时间（< 0 弱化标注播放时跳过）、类型、颜色、内容与快捷操作 */
const DanmakuRow = memo(function DanmakuRow({
  item,
  offsetMs,
  blocking,
  onAlign,
  onCopy,
  onBlock,
}: DanmakuItemViewProps) {
  const { color, showColor, localMs, skipped, modeLabel } = deriveDanmakuDisplay(item, offsetMs)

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
      <TableCell className="px-1.5 sm:px-2">{modeLabel}</TableCell>
      <TableCell className="px-1.5 sm:px-2">
        {showColor && (
          <Tip content={color}>
            <span
              aria-label={`颜色 ${color}`}
              className="inline-block size-2.5 rounded-full ring-1 ring-foreground/20"
              style={{ backgroundColor: color }}
            />
          </Tip>
        )}
      </TableCell>
      <TableCell className="px-1.5 whitespace-normal break-all sm:px-2">{item.text}</TableCell>
      <TableCell className="px-1.5 text-right sm:px-2">
        <DanmakuQuickActions
          item={item}
          blocking={blocking}
          onAlign={onAlign}
          onCopy={onCopy}
          onBlock={onBlock}
        />
      </TableCell>
    </TableRow>
  )
})
