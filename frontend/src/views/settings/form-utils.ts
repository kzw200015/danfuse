export const MS_PER_SECOND = 1_000
export const MS_PER_MINUTE = 60_000
export const MS_PER_HOUR = 3_600_000
export const MS_PER_DAY = 86_400_000

/** 将整数毫秒按展示单位格式化为去除尾随零的数值字符串 */
export function formatDurationUnit(ms: number, unitMs: number, fractionDigits = 4): string {
  return String(Number((ms / unitMs).toFixed(fractionDigits)))
}

/** 将输入框中的单位数值换算为精确整数毫秒；空串或非有限数返回 null */
export function parseDurationMs(raw: string, unitMs: number): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  const value = Number(trimmed)
  if (!Number.isFinite(value)) return null
  return Math.round(value * unitMs)
}

/** 解析不小于 1 且不超过上界（默认安全整数上限）的正整数字符串 */
export function parsePositiveInt(raw: string, max = Number.MAX_SAFE_INTEGER): number | null {
  const trimmed = raw.trim()
  if (!/^[1-9]\d*$/.test(trimmed)) return null
  const num = Number(trimmed)
  if (!Number.isSafeInteger(num) || num < 1 || num > max) return null
  return num
}
