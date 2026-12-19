import { useState, type RefObject } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Loader2Icon, SlidersHorizontalIcon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateSeasonBindingOffset,
  type SeasonBinding,
  type SeasonBindingOffsetMode,
  type UpdateSeasonBindingOffsetInput,
} from '@/api/season-bindings'
import { ErrorNote } from '@/components/ErrorNote'
import { ResponsivePopover } from '@/components/ResponsivePopover'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { useWatchSeasonBinding } from '@/hooks/use-season-bindings'

import { isIntermediateOffset, MAX_OFFSET, parseOffset } from './catalog'

/** 批量调整季绑定默认偏移与已建槽位偏移（支持外部受控开关与锚点，供窄容器下拉菜单复用） */
export default function BatchOffsetPopover({
  binding,
  disabled,
  open: controlledOpen,
  onOpenChange,
  anchor,
  triggerClassName,
}: {
  binding: SeasonBinding
  disabled: boolean
  open?: boolean
  onOpenChange?: (open: boolean) => void
  anchor?: RefObject<Element | null>
  triggerClassName?: string
}) {
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false)
  const open = controlledOpen ?? uncontrolledOpen
  const setOpen = onOpenChange ?? setUncontrolledOpen

  return (
    <ResponsivePopover
      open={open}
      onOpenChange={setOpen}
      align="end"
      anchor={anchor}
      title="批量调整偏移"
      popoverClassName="w-72 text-xs"
      sheetBodyClassName="text-sm md:text-xs"
      trigger={
        <Button
          variant="outline"
          size="sm"
          className={triggerClassName}
          disabled={disabled}
          title="批量调整默认偏移或全部已建槽位绑定的偏移"
        >
          <SlidersHorizontalIcon />
          批量偏移
        </Button>
      }
    >
      <BatchOffsetForm binding={binding} onClose={() => setOpen(false)} />
    </ResponsivePopover>
  )
}

function BatchOffsetForm({ binding, onClose }: { binding: SeasonBinding; onClose: () => void }) {
  const [mode, setMode] = useState<SeasonBindingOffsetMode>('set')
  const [text, setText] = useState(String(binding.defaultOffset))
  const [updateDefault, setUpdateDefault] = useState(true)
  const [applyToSlots, setApplyToSlots] = useState(true)
  const watch = useWatchSeasonBinding()

  const parsed = parseOffset(text)
  const invalid = text.trim() !== '' && parsed === null && !isIntermediateOffset(text)
  const save = useMutation({
    mutationFn: (input: UpdateSeasonBindingOffsetInput) =>
      updateSeasonBindingOffset(binding.id, input),
    onSuccess: (detail, vars) => {
      toast.success(
        vars.mode === 'set'
          ? `已批量设置偏移为 ${vars.value} 秒`
          : `已批量增减偏移 ${vars.value} 秒`,
      )
      onClose()
      return watch(detail)
    },
  })

  return (
    <form
      className="grid gap-2.5"
      onSubmit={(e) => {
        e.preventDefault()
        if (save.isPending || parsed === null || (!updateDefault && !applyToSlots)) return
        save.mutate({ mode, value: parsed, updateDefault, applyToSlots })
      }}
    >
      <div role="group" aria-label="偏移模式" className="flex gap-1.5">
        <Button
          type="button"
          size="xs"
          className="max-md:h-8 max-md:px-3"
          variant={mode === 'set' ? 'secondary' : 'outline'}
          aria-pressed={mode === 'set'}
          onClick={() => {
            setMode('set')
            setText(String(binding.defaultOffset))
          }}
        >
          统一设为
        </Button>
        <Button
          type="button"
          size="xs"
          className="max-md:h-8 max-md:px-3"
          variant={mode === 'delta' ? 'secondary' : 'outline'}
          aria-pressed={mode === 'delta'}
          onClick={() => {
            setMode('delta')
            setText('')
          }}
        >
          增减偏移
        </Button>
      </div>
      <div className="flex items-center gap-1.5">
        <Input
          aria-label="批量偏移（秒）"
          className="h-8 flex-1 text-right tabular-nums md:h-7"
          inputMode="decimal"
          placeholder={mode === 'set' ? '例如 -3.5' : '例如 +2 或 -1.5'}
          aria-invalid={invalid}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <span className="text-muted-foreground">秒</span>
      </div>
      <p className="text-[11px] text-muted-foreground">
        正数表示弹幕延后，负数表示提前（范围 ±{MAX_OFFSET} 秒）。
      </p>
      <div className="grid gap-1.5">
        <label className="flex cursor-pointer items-center gap-2 max-md:min-h-10 coarse:min-h-10">
          <Checkbox checked={applyToSlots} onCheckedChange={(v) => setApplyToSlots(v)} />
          应用到已建出的 {binding.bindingCount} 个槽位绑定
        </label>
        <label className="flex cursor-pointer items-center gap-2 max-md:min-h-10 coarse:min-h-10">
          <Checkbox checked={updateDefault} onCheckedChange={(v) => setUpdateDefault(v)} />
          同步更新默认偏移（新补建或替换时继承）
        </label>
      </div>
      {save.error && <ErrorNote onClose={save.reset}>{save.error.message}</ErrorNote>}
      <div className="flex justify-end gap-1.5">
        <Button
          type="button"
          size="xs"
          variant="ghost"
          className="max-md:h-9 max-md:px-3"
          onClick={onClose}
        >
          取消
        </Button>
        <Button
          type="submit"
          size="xs"
          className="max-md:h-9 max-md:px-3"
          disabled={save.isPending || parsed === null || (!updateDefault && !applyToSlots)}
        >
          {save.isPending && <Loader2Icon className="size-3 animate-spin" />}
          应用
        </Button>
      </div>
    </form>
  )
}
