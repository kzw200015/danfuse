export const SECONDS_PER_MINUTE = 60
export const SECONDS_PER_HOUR = 3600
export const SECONDS_PER_DAY = 86400

/** 将秒数按展示单位格式化为去除尾随零的数值字符串 */
export function formatUnit(seconds: number, unitSeconds: number, fractionDigits = 4): string {
  return String(Number((seconds / unitSeconds).toFixed(fractionDigits)))
}

/** 将输入框中的单位数值换算为毫秒精度的秒数；空串或非有限数返回 null */
export function parseSeconds(raw: string, unitSeconds: number): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  const value = Number(trimmed)
  if (!Number.isFinite(value)) return null
  return Math.round(value * unitSeconds * 1000) / 1000
}

/** 解析不小于 1 且不超过上界（默认安全整数上限）的正整数字符串 */
export function parsePositiveInt(raw: string, max = Number.MAX_SAFE_INTEGER): number | null {
  const trimmed = raw.trim()
  if (!/^[1-9]\d*$/.test(trimmed)) return null
  const num = Number(trimmed)
  if (!Number.isSafeInteger(num) || num < 1 || num > max) return null
  return num
}
