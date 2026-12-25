import { useId, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

/**
 * 三态敏感凭据草稿值：
 *   - null：已标记清除，保存时提交空串；
 *   - ''（或纯空白）：保持数据库原值不变；
 *   - 非空串：写入新凭据。
 */
export type SecretDraft = string | null

/** 判断三态敏感凭据字段是否有未保存修改 */
export function isSecretDirty(value: SecretDraft): boolean {
  return value === null || value.trim() !== ''
}

/**
 * 解析三态敏感凭据字段应提交的载荷值：
 *   - undefined：省略字段，保持数据库原值不变；
 *   - ''：显式清空数据库原值；
 *   - 非空串：写入新凭据。
 */
export function resolveSecretPayload(value: SecretDraft): string | undefined {
  if (value === null) return ''
  const trimmed = value.trim()
  return trimmed !== '' ? trimmed : undefined
}

interface SecretFieldProps {
  label: string
  configured: boolean
  value: SecretDraft
  disabled?: boolean
  clearLabel?: string
  undoLabel?: string
  configuredPlaceholder?: string
  clearingPlaceholder: string
  emptyPlaceholder?: string
  headerRight?: ReactNode
  extraActions?: ReactNode
  helperText?: ReactNode
  onChange: (next: SecretDraft) => void
}

/** 通用三态敏感凭据输入组件（已配置留空保持不变 / 清除与撤销 / 输入新值覆盖） */
export function SecretField({
  label,
  configured,
  value,
  disabled,
  clearLabel = '清除',
  undoLabel = '撤销',
  configuredPlaceholder = '已配置，留空保持不变',
  clearingPlaceholder,
  emptyPlaceholder = '未配置',
  headerRight,
  extraActions,
  helperText,
  onChange,
}: SecretFieldProps) {
  const id = useId()
  const clearing = value === null
  const placeholder = clearing
    ? clearingPlaceholder
    : configured
      ? configuredPlaceholder
      : emptyPlaceholder

  return (
    <div className="grid gap-1.5">
      {headerRight ? (
        <div className="flex items-center justify-between gap-2">
          <label htmlFor={id} className="text-sm font-medium">
            {label}
          </label>
          {headerRight}
        </div>
      ) : (
        <label htmlFor={id} className="text-sm font-medium">
          {label}
        </label>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Input
          id={id}
          type="password"
          autoComplete="off"
          value={value ?? ''}
          onChange={(e) => {
            const next = e.target.value
            onChange(clearing && next.trim() === '' ? null : next)
          }}
          placeholder={placeholder}
          className="min-w-0 flex-1 font-mono"
        />
        {configured && !clearing && value.trim() === '' && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() => onChange(null)}
          >
            {clearLabel}
          </Button>
        )}
        {clearing && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() => onChange('')}
          >
            {undoLabel}
          </Button>
        )}
        {extraActions}
      </div>
      {helperText}
    </div>
  )
}
