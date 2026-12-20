import { useRef, useState, type PointerEvent } from 'react'
import { Slider } from '@base-ui/react/slider'

import { InfoTip } from '@/components/InfoTip'
import { Tip } from '@/components/Tip'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatDurationMs } from '@/lib/time'

import { parseTimestamp } from './catalog'

/**
 * 拖动条与时间输入框：拖动时输入框跟着显示时间，松手时跳转；输入时间点跳转或回车，清空后回到开头。
 * 拖动、输入中的状态留在这里，不让表格跟着每次拖动重新渲染。
 */
export default function DanmakuTimeControls({
  maxTimeMs,
  fromMs,
  onJump,
}: {
  maxTimeMs: number
  fromMs: number | null
  onJump: (fromMs: number | null) => void
}) {
  // 移动端折叠控件重新展开时，输入框需与外部当前的 fromMs 对齐
  const [text, setText] = useState(() => (fromMs === null ? '' : formatDurationMs(fromMs)))
  // 拖动中的位置，没在拖动时为 null
  const [dragMs, setDragMs] = useState<number | null>(null)

  const jump = (ms: number | null) => {
    setDragMs(null)
    setText(ms === null ? '' : formatDurationMs(ms))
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
            setText(formatDurationMs(value))
          }}
          // 拖回 0 即回到开头（也包括时间为负的弹幕）
          onCommit={(value) => jump(value > 0 ? value : null)}
        />
      )}
      <div className="flex shrink-0 items-center gap-1.5">
        <Tip content="输入秒、m:ss 或 h:mm:ss，回车或点跳转；清空后回到开头">
          <Input
            aria-label="跳到弹幕源时间"
            className="h-8 w-24 shrink-0 tabular-nums md:h-7 md:w-20"
            placeholder="m:ss"
            aria-invalid={!empty && typed === null}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') submit()
            }}
          />
        </Tip>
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
            getAriaValueText={(_, v) => formatDurationMs(v)}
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
          {formatDurationMs(tip.ms)}
        </span>
      )}
    </div>
  )
}
