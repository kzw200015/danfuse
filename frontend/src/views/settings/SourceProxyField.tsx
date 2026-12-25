import { useId } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

/**
 * 三态独立代理草稿值：
 *   - null：已标记清除，保存时提交空串；
 *   - string：当前输入内容（含账密原值时初始为空串，明文原值时初始为原代理串）。
 */
export type ProxyDraft = string | null

/** 代理输入框初始值：含账密时留空防止脱敏占位误写回库，不含账密时直接回显原地址 */
export function initialProxyDraft(proxy: string, hasCredentials: boolean): string {
  return hasCredentials ? '' : proxy
}

/** 代理字段是否有未保存修改 */
export function isProxyDirty(proxy: string, hasCredentials: boolean, value: ProxyDraft): boolean {
  if (value === null) return true
  const trimmed = value.trim()
  if (hasCredentials) return trimmed !== ''
  return trimmed !== proxy
}

/** 计算提交给后端的三态 proxy 字段：未修改返回 undefined（省略键），清除返回空串，修改返回规整后的新地址 */
export function resolveProxyPayload(
  proxy: string,
  hasCredentials: boolean,
  value: ProxyDraft,
): string | undefined {
  if (value === null) return ''
  const trimmed = value.trim()
  if (hasCredentials) return trimmed !== '' ? trimmed : undefined
  return trimmed !== proxy ? trimmed : undefined
}

/** 远端弹幕源共用的独立代理三态编辑字段：明文代理原样回显，含账密代理仅展示脱敏占位并防误覆写 */
export function SourceProxyField({
  proxy,
  hasCredentials,
  value,
  disabled,
  onChange,
}: {
  proxy: string
  hasCredentials: boolean
  value: ProxyDraft
  disabled: boolean
  onChange: (next: ProxyDraft) => void
}) {
  const id = useId()
  const clearing = value === null
  const text = value ?? ''

  const placeholder = clearing
    ? '保存后将清除已配置的独立代理'
    : hasCredentials
      ? '已配置（含账密），留空保持不变'
      : '留空沿用系统代理（如 http://127.0.0.1:7890）'

  const showClearButton =
    !clearing &&
    ((hasCredentials && text.trim() === '') ||
      (!hasCredentials && proxy !== '' && text.trim() !== ''))

  return (
    <div className="grid gap-1.5">
      <label htmlFor={id} className="text-sm font-medium">
        独立代理
      </label>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          id={id}
          type="text"
          autoComplete="off"
          value={text}
          onChange={(e) => {
            const next = e.target.value
            onChange(clearing && next.trim() === '' ? null : next)
          }}
          placeholder={placeholder}
          className="min-w-0 flex-1 font-mono"
        />
        {showClearButton && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() => onChange(null)}
          >
            清除代理
          </Button>
        )}
        {clearing && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() => onChange(initialProxyDraft(proxy, hasCredentials))}
          >
            撤销清除
          </Button>
        )}
      </div>
      <p className="text-xs text-muted-foreground">
        {clearing ? (
          '保存后将清除已配置的独立代理'
        ) : hasCredentials ? (
          <>
            当前已配置：<span className="font-mono">{proxy}</span>
            （账密已隐藏，留空保持不变；支持 http/https/socks5/socks5h）
          </>
        ) : (
          '可选，支持 http://、https://、socks5://、socks5h://；留空沿用系统代理环境变量'
        )}
      </p>
    </div>
  )
}
