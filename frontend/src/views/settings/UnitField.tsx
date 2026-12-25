import { useId, type ComponentProps, type ReactNode } from 'react'

import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

interface UnitFieldProps extends Omit<ComponentProps<typeof Input>, 'id' | 'onChange' | 'value'> {
  label: string
  unit: string
  value: string
  onValueChange: (value: string) => void
  helperText?: ReactNode
  labelClassName?: string
  unitClassName?: string
  inputRowClassName?: string
}

/** 带单位后缀的数值/文本设置输入项（内置独立 id 与 label 绑定） */
export function UnitField({
  label,
  unit,
  value,
  onValueChange,
  helperText,
  labelClassName,
  unitClassName,
  inputRowClassName,
  className,
  ...inputProps
}: UnitFieldProps) {
  const id = useId()
  return (
    <div className="grid gap-1.5">
      <label htmlFor={id} className={cn('text-sm font-medium', labelClassName)}>
        {label}
      </label>
      <div className={cn('flex items-center gap-2', inputRowClassName)}>
        <Input
          id={id}
          value={value}
          onChange={(e) => onValueChange(e.target.value)}
          className={cn('min-w-0 flex-1', className)}
          {...inputProps}
        />
        <span className={cn('shrink-0 text-xs text-muted-foreground', unitClassName)}>{unit}</span>
      </div>
      {helperText}
    </div>
  )
}
