import { useId, useRef, useState } from 'react'

import { Tip } from '@/components/Tip'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { isIntermediateOffset, MAX_OFFSET, parseOffset } from './catalog'

/** 同时阻止 pointerdown 与 mousedown 转移焦点，避免点 ± 或保存时先触发 input.onBlur 提交旧值 */
function keepFocus(e: { preventDefault: () => void }) {
  e.preventDefault()
}

/** 偏移输入框：支持回车/失焦/保存提交、方向键步进（Shift 0.1s）与 Esc 撤销恢复 */
export default function OffsetInput({
  offset,
  disabled,
  onCommit,
}: {
  offset: number
  disabled: boolean
  onCommit: (text: string) => void
}) {
  const inputId = useId()
  const [text, setText] = useState(String(offset))
  const [focused, setFocused] = useState(false)
  const cancelingRef = useRef(false)
  const parsed = parseOffset(text)
  const dirty = parsed !== null && parsed !== offset
  const invalid = parsed === null && !isIntermediateOffset(text)

  const flipSign = () => {
    const trimmed = text.trim()
    if (!trimmed) {
      setText('-')
      return
    }
    if (trimmed.startsWith('-')) setText(trimmed.slice(1))
    else if (Number(trimmed) === 0) setText('-')
    else if (trimmed.startsWith('+')) setText(`-${trimmed.slice(1)}`)
    else setText(`-${trimmed}`)
  }

  const stepOffset = (delta: number) => {
    const base = parsed ?? offset
    const next = Math.min(
      MAX_OFFSET,
      Math.max(-MAX_OFFSET, Math.round((base + delta) * 1000) / 1000),
    )
    setText(String(next === 0 ? 0 : next))
  }

  return (
    <div className="grid gap-1 text-xs text-muted-foreground">
      <div className="flex flex-wrap items-center gap-1.5">
        <Tip content="正数表示弹幕延后，负数表示提前；可用 ↑↓ 键微调">
          <label htmlFor={inputId}>偏移</label>
        </Tip>
        <Tip content="切换正负号">
          <Button
            type="button"
            variant="outline"
            size="xs"
            className="hidden coarse:inline-flex"
            aria-label="切换偏移正负号"
            disabled={disabled}
            onPointerDown={keepFocus}
            onMouseDown={keepFocus}
            onClick={flipSign}
          >
            ±
          </Button>
        </Tip>
        <Input
          id={inputId}
          aria-label="偏移（秒）"
          className="h-8 w-20 text-right tabular-nums md:h-7"
          inputMode="decimal"
          aria-invalid={invalid}
          value={text}
          disabled={disabled}
          onFocus={() => setFocused(true)}
          onChange={(e) => setText(e.target.value)}
          onBlur={() => {
            setFocused(false)
            if (cancelingRef.current) {
              cancelingRef.current = false
              return
            }
            onCommit(text)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.currentTarget.blur()
            } else if (e.key === 'Escape') {
              e.preventDefault()
              cancelingRef.current = true
              setText(String(offset))
              e.currentTarget.blur()
            } else if (e.key === 'ArrowUp') {
              e.preventDefault()
              stepOffset(e.shiftKey ? 0.1 : 1)
            } else if (e.key === 'ArrowDown') {
              e.preventDefault()
              stepOffset(e.shiftKey ? -0.1 : -1)
            }
          }}
        />
        <span>秒</span>
        {dirty && (
          <Button
            type="button"
            size="xs"
            disabled={disabled}
            onPointerDown={keepFocus}
            onMouseDown={keepFocus}
            onClick={() => onCommit(text)}
          >
            保存
          </Button>
        )}
      </div>
      {focused && (
        <p className="text-[11px] text-muted-foreground">
          正数弹幕延后、负数提前；↑↓ 步进 1 秒（Shift 0.1 秒），Esc 撤销
        </p>
      )}
    </div>
  )
}
