import { useId, useState } from 'react'
import { Loader2Icon, XIcon } from 'lucide-react'

import type { DanmakuItem } from '@/api/bindings'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatDuration } from '@/lib/time'

import { computeOffsetForTarget, parseTimestamp } from './catalog'

/** 对轴用精确时间（保留非零毫秒并去掉末尾 0，如 0:00.281、0:00.5、1:30） */
function formatTimePrecise(ms: number) {
  const neg = ms < 0
  const abs = Math.abs(ms)
  const base = formatDuration(Math.trunc(abs / 1000))
  const rem = abs % 1000
  const frac = rem === 0 ? '' : `.${String(rem).padStart(3, '0').replace(/0+$/, '')}`
  return `${neg ? '-' : ''}${base}${frac}`
}

/** 对轴计算器：按参考弹幕源时间与期望本地时间计算新偏移，输入态留在局部 */
export default function DanmakuAlignCalculator({
  item,
  currentOffset,
  saving,
  onClose,
  onApply,
}: {
  item: DanmakuItem
  currentOffset: number
  saving: boolean
  onClose: () => void
  onApply: (offset: number) => void
}) {
  const targetInputId = useId()
  const [targetTimeText, setTargetTimeText] = useState(() => {
    const corrected = item.timeMs + Math.round(currentOffset * 1000)
    return corrected >= 0 ? formatTimePrecise(corrected) : ''
  })

  const parsedTargetMs = parseTimestamp(targetTimeText)
  const computedOffset =
    parsedTargetMs !== null ? computeOffsetForTarget(item.timeMs, parsedTargetMs) : null
  const alignChanged = computedOffset !== null && computedOffset !== currentOffset

  return (
    <section
      aria-label="对轴计算器"
      className="grid gap-1.5 rounded-md border bg-muted/40 p-2 text-xs"
    >
      <div className="flex items-start justify-between gap-2">
        <span className="line-clamp-2 min-w-0 flex-1 break-all">
          对轴参考：
          <span className="font-medium tabular-nums">{formatTimePrecise(item.timeMs)}</span>「
          {item.text}」
        </span>
        <button
          type="button"
          aria-label="关闭对轴"
          className="shrink-0 text-muted-foreground hover:text-foreground"
          onClick={onClose}
        >
          <XIcon className="size-3.5" />
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <label htmlFor={targetInputId} className="text-muted-foreground">
          本地视频应出现于
        </label>
        <Input
          id={targetInputId}
          aria-label="目标本地时间"
          className="h-8 w-28 tabular-nums md:h-7"
          placeholder="m:ss 或秒"
          aria-invalid={targetTimeText.trim() !== '' && computedOffset === null}
          value={targetTimeText}
          onChange={(e) => setTargetTimeText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && alignChanged && !saving) {
              onApply(computedOffset)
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
          disabled={saving || !alignChanged}
          onClick={() => {
            if (!alignChanged) return
            onApply(computedOffset)
          }}
        >
          {saving && <Loader2Icon className="size-3 animate-spin" />}
          应用偏移
        </Button>
      </div>
    </section>
  )
}
