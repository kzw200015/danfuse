/** 将整数毫秒按展示单位格式化为去除尾随零的数值字符串 */
export function formatDurationUnit(ms: number, unitMs: number, fractionDigits = 4): string {
  return String(Number((ms / unitMs).toFixed(fractionDigits)))
}

/** 将输入框中的单位数值换算为精确整数毫秒；空串、非有限数或溢出安全整数范围返回 null */
export function parseDurationMs(raw: string, unitMs: number): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  const value = Number(trimmed)
  if (!Number.isFinite(value)) return null
  const ms = Math.round(value * unitMs)
  if (!Number.isSafeInteger(ms)) return null
  return ms
}

/**
 * 解析时长输入框：未改动输入框且存在服务端原值时直接沿用原精确毫秒（避免展示位截断篡改未编辑字段），
 * 否则按 unitMs 换算并校验不小于 minMs（默认 1ms）。
 */
export function resolveDurationMs(
  raw: string,
  savedRaw: string | null,
  savedMs: number | null,
  unitMs: number,
  minMs = 1,
): number | null {
  if (savedRaw !== null && savedMs !== null && raw === savedRaw) {
    return savedMs
  }
  const parsed = parseDurationMs(raw, unitMs)
  return parsed !== null && parsed >= minMs ? parsed : null
}

/** 解析大于 0 的有限浮点数；空串或非正数返回 null */
export function parsePositiveNumber(raw: string): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  const num = Number(trimmed)
  if (!Number.isFinite(num) || num <= 0) return null
  return num
}

/** 解析不小于 1 且不超过上界（默认安全整数上限）的正整数字符串（兼容原生数字输入框的前导零） */
export function parsePositiveInt(raw: string, max = Number.MAX_SAFE_INTEGER): number | null {
  const trimmed = raw.trim()
  if (!/^\d+$/.test(trimmed)) return null
  const num = Number(trimmed)
  if (!Number.isSafeInteger(num) || num < 1 || num > max) return null
  return num
}
