import {
  useEffect,
  useRef,
  useState,
  type ComponentProps,
  type PointerEvent,
  type UIEvent,
} from 'react'
import { Slider } from '@base-ui/react/slider'
import { useMutation } from '@tanstack/react-query'
import {
  BanIcon,
  CopyIcon,
  CrosshairIcon,
  Loader2Icon,
  MessageSquareTextIcon,
  SearchIcon,
  XIcon,
} from 'lucide-react'
import { toast } from 'sonner'

import type { Binding, DanmakuItem, DanmakuMode } from '@/api/bindings'
import { createBlockedWord } from '@/api/blocked-words'
import { ErrorNote } from '@/components/ErrorNote'
import { InfoTip } from '@/components/InfoTip'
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
import { formatDuration } from '@/lib/time'
import { cn } from '@/lib/utils'

import { computeOffsetForTarget, parseOffset, parseTimestamp } from './catalog'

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
  const [searchText, setSearchText] = useState('')
  const [submittedSearch, setSubmittedSearch] = useState('')
  const [syncedOffset, setSyncedOffset] = useState(binding.offset)
  const [offsetDraft, setOffsetDraft] = useState(String(binding.offset))
  if (syncedOffset !== binding.offset) {
    setSyncedOffset(binding.offset)
    setOffsetDraft(String(binding.offset))
  }
  const [alignRef, setAlignRef] = useState<DanmakuItem | null>(null)
  const [targetTimeText, setTargetTimeText] = useState('')
  const [actionError, setActionError] = useState<string | null>(null)

  const submitOffset = async (next: number, closeAlign = false) => {
    if (!onApplyOffset || savingOffset) return
    setActionError(null)
    try {
      await onApplyOffset(next)
      if (closeAlign) {
        setAlignRef(null)
        setTargetTimeText('')
      }
    } catch (e) {
      setActionError(e instanceof Error ? e.message : '保存偏移失败')
    }
  }

  useEffect(() => {
    const trimmed = searchText.trim()
    if (trimmed === submittedSearch) return
    const timer = setTimeout(() => setSubmittedSearch(trimmed), SEARCH_DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [searchText, submittedSearch])

  const parsedOffset = parseOffset(offsetDraft)
  const offsetDirty = parsedOffset !== null && parsedOffset !== binding.offset

  const parsedTargetMs = parseTimestamp(targetTimeText)
  const computedOffset =
    alignRef && parsedTargetMs !== null
      ? computeOffsetForTarget(alignRef.timeMs, parsedTargetMs)
      : null
  const alignChanged = computedOffset !== null && computedOffset !== binding.offset

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[10rem] flex-1">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label="搜索弹幕正文"
            placeholder="搜索弹幕正文（如 OP、片头、台词）"
            className={cn('h-7 pl-7 text-xs', searchText && 'pr-7')}
            value={searchText}
            onChange={(e) => setSearchText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') setSubmittedSearch(searchText.trim())
            }}
          />
          {searchText && (
            <button
              type="button"
              aria-label="清除搜索"
              onClick={() => {
                setSearchText('')
                setSubmittedSearch('')
              }}
              className="absolute top-1/2 right-1.5 inline-flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:text-foreground"
            >
              <XIcon className="size-3" />
            </button>
          )}
        </div>
        {onApplyOffset && (
          <div className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
            <label htmlFor="danmaku-dialog-offset">当前偏移</label>
            <Input
              id="danmaku-dialog-offset"
              aria-label="当前偏移（秒）"
              className="h-7 w-20 text-right tabular-nums"
              inputMode="decimal"
              aria-invalid={parsedOffset === null}
              value={offsetDraft}
              disabled={savingOffset}
              onChange={(e) => setOffsetDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && offsetDirty && parsedOffset !== null && !savingOffset) {
                  void submitOffset(parsedOffset)
                }
              }}
            />
            <span>秒</span>
            {offsetDirty && (
              <Button
                type="button"
                size="xs"
                disabled={savingOffset}
                onClick={() => parsedOffset !== null && void submitOffset(parsedOffset)}
              >
                应用
              </Button>
            )}
          </div>
        )}
      </div>

      {actionError && <ErrorNote onClose={() => setActionError(null)}>{actionError}</ErrorNote>}

      <JumpControls maxTimeMs={binding.maxTimeMs} fromMs={fromMs} onJump={setFromMs} />

      {alignRef && onApplyOffset && (
        <div
          aria-label="对轴计算器"
          className="grid gap-1.5 rounded-md border bg-muted/40 p-2 text-xs"
        >
          <div className="flex items-start justify-between gap-2">
            <span className="min-w-0 flex-1 break-all">
              对轴参考：
              <span className="font-medium tabular-nums">{formatTimePrecise(alignRef.timeMs)}</span>
              「{alignRef.text}」
            </span>
            <button
              type="button"
              aria-label="关闭对轴"
              className="text-muted-foreground hover:text-foreground"
              onClick={() => {
                setAlignRef(null)
                setTargetTimeText('')
              }}
            >
              <XIcon className="size-3.5" />
            </button>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <label htmlFor="align-target-time" className="text-muted-foreground">
              本地视频应出现于
            </label>
            <Input
              id="align-target-time"
              aria-label="目标本地时间"
              className="h-7 w-28 tabular-nums"
              placeholder="m:ss 或秒"
              aria-invalid={targetTimeText.trim() !== '' && computedOffset === null}
              value={targetTimeText}
              onChange={(e) => setTargetTimeText(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && alignChanged && !savingOffset) {
                  void submitOffset(computedOffset, true)
                }
              }}
            />
            {alignChanged && (
              <span className="text-muted-foreground tabular-nums">
                → 偏移 <strong className="text-foreground">{computedOffset}</strong> 秒
              </span>
            )}
            <Button
              type="button"
              size="xs"
              disabled={savingOffset || !alignChanged}
              onClick={() => {
                if (!alignChanged) return
                void submitOffset(computedOffset, true)
              }}
            >
              {savingOffset && <Loader2Icon className="size-3 animate-spin" />}
              应用偏移
            </Button>
          </div>
        </div>
      )}

      <DanmakuTable
        binding={binding}
        fromMs={fromMs}
        query={submittedSearch}
        canAlign={Boolean(onApplyOffset)}
        onActionError={setActionError}
        onSelectAlign={(item) => {
          setAlignRef(item)
          const corrected = item.timeMs + Math.round(binding.offset * 1000)
          setTargetTimeText(corrected >= 0 ? formatTimePrecise(corrected) : '')
        }}
      />
    </div>
  )
}

/**
 * 拖动条与时间输入框：拖动时输入框跟着显示时间，松手时跳转；输入时间点跳转或回车，清空后回到开头。
 * 拖动、输入中的状态留在这里，不让表格跟着每次拖动重新渲染。
 */
function JumpControls({
  maxTimeMs,
  fromMs,
  onJump,
}: {
  maxTimeMs: number
  fromMs: number | null
  onJump: (fromMs: number | null) => void
}) {
  const [text, setText] = useState('')
  // 拖动中的位置，没在拖动时为 null
  const [dragMs, setDragMs] = useState<number | null>(null)

  const jump = (ms: number | null) => {
    setDragMs(null)
    setText(ms === null ? '' : formatTime(ms))
    onJump(ms)
  }
  const typed = parseTimestamp(text)
  const empty = text.trim() === ''
  const submit = () => {
    if (empty) jump(null)
    else if (typed !== null) jump(typed)
  }
  return (
    <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap sm:gap-3">
      {maxTimeMs > 0 && (
        <TimeSlider
          max={Math.ceil(maxTimeMs / 1000) * 1000}
          value={dragMs ?? fromMs ?? 0}
          dragging={dragMs !== null}
          onDrag={(value) => {
            setDragMs(value)
            setText(formatTime(value))
          }}
          // 拖回 0 即回到开头（也包括时间为负的弹幕）
          onCommit={(value) => jump(value > 0 ? value : null)}
        />
      )}
      <div className="flex shrink-0 items-center gap-1.5">
        <Input
          aria-label="跳到弹幕源时间"
          title="输入秒、m:ss 或 h:mm:ss，回车或点跳转；清空后回到开头"
          className="h-7 w-20 shrink-0 tabular-nums"
          placeholder="m:ss"
          aria-invalid={!empty && typed === null}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') submit()
          }}
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!empty && typed === null}
          onClick={submit}
        >
          跳转
        </Button>
        <InfoTip
          label="跳转格式说明"
          content="输入秒、m:ss 或 h:mm:ss，点击跳转或按回车；留空点击跳转可回到开头"
        />
      </div>
    </div>
  )
}

/** 弹幕源时间轴：每格 1 秒；鼠标悬停或触屏拖动时在上方显示对应时间 */
function TimeSlider({
  max,
  value,
  dragging,
  onDrag,
  onCommit,
}: {
  max: number
  value: number
  dragging: boolean
  onDrag: (ms: number) => void
  onCommit: (ms: number) => void
}) {
  // 悬停的位置：相对拖动条宽度的百分比（0~100）与对应的时间；指针离开时为 null
  const [hover, setHover] = useState<{ percent: number; ms: number } | null>(null)
  const thumbRef = useRef<HTMLDivElement>(null)
  const onPointerMove = (e: PointerEvent<HTMLElement>) => {
    // 触屏拖动由 dragging 状态驱动气泡，忽略 touch 指针避免轻点轨道后悬停气泡残留
    if (e.pointerType === 'touch') return
    const rect = e.currentTarget.getBoundingClientRect()
    if (rect.width <= 0) return
    // 滑块贴边对齐：0 和最大值分别在两端向内半个滑块处
    const thumb = thumbRef.current?.offsetWidth ?? 0
    const x = Math.min(Math.max(e.clientX - rect.left, 0), rect.width)
    const ratio = Math.min(Math.max((x - thumb / 2) / (rect.width - thumb), 0), 1)
    const ms = Math.round((ratio * max) / 1000) * 1000
    setHover({ percent: (x / rect.width) * 100, ms })
  }
  const dragPercent = max > 0 ? Math.min(Math.max((value / max) * 100, 0), 100) : 0
  const tip = dragging ? { percent: dragPercent, ms: value } : hover
  return (
    <div
      className="relative min-w-[12rem] flex-1"
      onPointerMove={onPointerMove}
      onPointerLeave={() => setHover(null)}
      onPointerCancel={() => setHover(null)}
    >
      {/* 直接用 Base UI 的原件拼，样式取自 shadcn 的 slider：只要一个滑块，读屏读出 m:ss，点击区域加大 */}
      <Slider.Root
        min={0}
        max={max}
        step={1000}
        value={value}
        thumbAlignment="edge"
        onValueChange={onDrag}
        onValueCommitted={(v) => {
          setHover(null)
          onCommit(v)
        }}
      >
        {/* 触屏端加厚点击轨道，拖动更稳 */}
        <Slider.Control className="relative flex w-full cursor-pointer touch-none items-center py-2 select-none coarse:py-3">
          <Slider.Track className="relative h-1 w-full grow overflow-hidden rounded-full bg-muted select-none">
            <Slider.Indicator className="h-full bg-primary select-none" />
          </Slider.Track>
          <Slider.Thumb
            ref={thumbRef}
            aria-label="弹幕源时间轴"
            getAriaValueText={(_, v) => formatTime(v)}
            className="relative block size-3 shrink-0 rounded-full border border-ring bg-white ring-ring/50 transition-[color,box-shadow] select-none after:absolute after:-inset-2 hover:ring-3 focus-visible:ring-3 focus-visible:outline-hidden active:ring-3 coarse:size-4 coarse:after:-inset-3"
          />
        </Slider.Control>
      </Slider.Root>
      {tip && (
        // 水平锚点随进度从左对齐 (0%) 线性过渡到右对齐 (-100%)，两端不会溢出轨道或被弹窗边缘裁切
        <span
          role="tooltip"
          className="pointer-events-none absolute bottom-full rounded bg-foreground px-1.5 py-0.5 text-xs text-background tabular-nums"
          style={{ left: `${tip.percent}%`, transform: `translateX(-${tip.percent}%)` }}
        >
          {formatTime(tip.ms)}
        </span>
      )}
    </div>
  )
}

/** 弹幕源时间（毫秒）显示为 m:ss 或 h:mm:ss，不足一秒的舍去；弹幕文件里的时间可能为负 */
function formatTime(ms: number) {
  return formatDuration(Math.trunc(ms / 1000))
}

/** 对轴用精确时间（保留非零毫秒并去掉末尾 0，如 0:00.281、0:00.5、1:30） */
function formatTimePrecise(ms: number) {
  const neg = ms < 0
  const abs = Math.abs(ms)
  const base = formatDuration(Math.trunc(abs / 1000))
  const rem = abs % 1000
  const frac = rem === 0 ? '' : `.${String(rem).padStart(3, '0').replace(/0+$/, '')}`
  return `${neg ? '-' : ''}${base}${frac}`
}

function DanmakuTable({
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
  const items = data.pages.flatMap((p) => p.items)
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
              onAlign={() => onSelectAlign(d)}
              onBlock={() => quickBlock.mutate(d.text)}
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
  onAlign,
  onBlock,
}: {
  item: DanmakuItem
  offsetMs: number
  canAlign: boolean
  onAlign: () => void
  onBlock: () => void
}) {
  const color = `#${item.color.toString(16).padStart(6, '0')}`
  const localMs = item.timeMs + offsetMs
  const skipped = localMs < 0

  async function copyContent() {
    if (await copyText(item.text)) toast.success('已复制弹幕正文')
    else toast.error('浏览器不允许写剪贴板')
  }

  return (
    <TableRow className={cn(skipped && 'opacity-50')}>
      <TableCell className="px-1.5 text-muted-foreground tabular-nums sm:px-2">
        {formatTime(item.timeMs)}
      </TableCell>
      <TableCell className="px-1.5 tabular-nums sm:px-2">
        <span>{formatTime(localMs)}</span>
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
            onClick={() => void copyContent()}
          >
            <CopyIcon className="size-3" />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            aria-label="快捷屏蔽"
            title="加入关键词屏蔽词"
            onClick={onBlock}
          >
            <BanIcon className="size-3" />
          </Button>
        </div>
      </TableCell>
    </TableRow>
  )
}
