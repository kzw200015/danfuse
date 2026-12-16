import type { ComponentProps } from 'react'
import { SearchIcon, XIcon } from 'lucide-react'

import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

export interface SearchInputProps extends Omit<
  ComponentProps<'input'>,
  'value' | 'onChange' | 'size'
> {
  value: string
  onValueChange: (value: string) => void
  /** 点击清除按钮时在 onValueChange('') 之后额外执行的回调 */
  onClear?: () => void
  clearLabel?: string
  size?: 'sm' | 'default'
  containerClassName?: string
}

/** 带左侧搜索图标和右侧一键清除按钮（含触屏扩展热区）的搜索输入框 */
export function SearchInput({
  value,
  onValueChange,
  onClear,
  clearLabel = '清除搜索',
  size = 'default',
  containerClassName,
  className,
  ...props
}: SearchInputProps) {
  const sm = size === 'sm'
  return (
    <div className={cn('relative', containerClassName)}>
      <SearchIcon
        className={cn(
          'pointer-events-none absolute top-1/2 left-2 -translate-y-1/2 text-muted-foreground',
          sm ? 'size-3.5' : 'size-4',
        )}
      />
      <Input
        {...props}
        value={value}
        onChange={(e) => onValueChange(e.target.value)}
        className={cn(sm ? 'h-7 pl-7 text-xs' : 'pl-8', value && (sm ? 'pr-7' : 'pr-8'), className)}
      />
      {value && (
        <button
          type="button"
          aria-label={clearLabel}
          title={clearLabel}
          onClick={() => {
            onValueChange('')
            onClear?.()
          }}
          className={cn(
            "absolute top-1/2 right-1.5 inline-flex -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground coarse:after:absolute coarse:after:-inset-2 coarse:after:content-['']",
            sm ? 'size-5' : 'size-6',
          )}
        >
          <XIcon className={sm ? 'size-3' : 'size-3.5'} />
        </button>
      )}
    </div>
  )
}
