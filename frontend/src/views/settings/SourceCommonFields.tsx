import { useId } from 'react'

import { Input } from '@/components/ui/input'
import { MS_PER_SECOND } from '@/lib/time'

import { parsePositiveInt, parsePositiveNumber, resolveDurationMs } from './form-utils'
import { UnitField } from './UnitField'

/** 校验服务端地址与毫秒级最小请求间隔（Animeko、弹弹play 共用） */
export function validateSourceEndpoint(
  rawBaseUrl: string,
  rawRateLimit: string,
): { baseUrl: string; rateLimitMs: number } | { error: string } {
  const baseUrl = rawBaseUrl.trim()
  if (baseUrl === '') {
    return { error: '服务端地址不能为空' }
  }
  const rateLimitMs = parsePositiveInt(rawRateLimit)
  if (rateLimitMs === null) {
    return { error: '最小请求间隔必须为不小于 1 的整数（单位毫秒）' }
  }
  return { baseUrl, rateLimitMs }
}

/** 校验平均请求速率、突发上限与秒级单次请求超时（B 站、动画疯共用） */
export function validateSourceRateLimit(
  rawRps: string,
  rawBurst: string,
  rawTimeout: string,
  savedTimeoutRaw: string,
  savedTimeoutMs: number,
): { requestsPerSecond: number; burst: number; requestTimeoutMs: number } | { error: string } {
  const requestsPerSecond = parsePositiveNumber(rawRps)
  if (requestsPerSecond === null) {
    return { error: '平均请求速率必须为大于 0 的数值' }
  }
  const burst = parsePositiveInt(rawBurst)
  if (burst === null) {
    return { error: '突发上限必须为不小于 1 的整数' }
  }
  const requestTimeoutMs = resolveDurationMs(
    rawTimeout,
    savedTimeoutRaw,
    savedTimeoutMs,
    MS_PER_SECOND,
  )
  if (requestTimeoutMs === null) {
    return { error: '单次请求超时必须大于 0' }
  }
  return { requestsPerSecond, burst, requestTimeoutMs }
}

/** 服务端地址 + 毫秒级最小请求间隔公共输入组（Animeko、弹弹play 共用） */
export function SourceEndpointFields({
  baseUrl,
  rateLimit,
  placeholder,
  onBaseUrlChange,
  onRateLimitChange,
}: {
  baseUrl: string
  rateLimit: string
  placeholder: string
  onBaseUrlChange: (next: string) => void
  onRateLimitChange: (next: string) => void
}) {
  const baseUrlId = useId()
  return (
    <div className="grid gap-3 sm:grid-cols-[1fr_11rem]">
      <div className="grid gap-1.5">
        <label htmlFor={baseUrlId} className="text-sm font-medium">
          服务端地址
        </label>
        <Input
          id={baseUrlId}
          type="text"
          autoComplete="off"
          value={baseUrl}
          onChange={(e) => onBaseUrlChange(e.target.value)}
          placeholder={placeholder}
          className="font-mono"
        />
      </div>

      <UnitField
        label="最小请求间隔"
        unit="毫秒"
        type="number"
        inputMode="numeric"
        step="1"
        min="1"
        value={rateLimit}
        onValueChange={onRateLimitChange}
      />
    </div>
  )
}
