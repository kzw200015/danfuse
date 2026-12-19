import type { LogAttr, LogEntry, LogLevel } from '@/api/logs'

export const LOG_LEVELS: readonly LogLevel[] = ['debug', 'info', 'warn', 'error']

export type LogLevelFilter = 'all' | LogLevel
export type LogSortOrder = 'desc' | 'asc'

export function countLogsByLevel(entries: readonly LogEntry[]): Record<LogLevel, number> {
  const counts: Record<LogLevel, number> = { debug: 0, info: 0, warn: 0, error: 0 }
  for (const entry of entries) {
    counts[entry.level] += 1
  }
  return counts
}

function matchesQuery(entry: LogEntry, q: string, hasEq: boolean): boolean {
  if (entry.message.toLowerCase().includes(q)) return true
  if (entry.level.includes(q)) return true
  if (hasEq) {
    return entry.attrs.some((attr) => `${attr.key}=${attr.value}`.toLowerCase().includes(q))
  }
  return entry.attrs.some(
    (attr) => attr.key.toLowerCase().includes(q) || attr.value.toLowerCase().includes(q),
  )
}

/** 按级别与关键词筛选日志，并按目标顺序返回新数组（原数组顺序为从旧到新） */
export function filterAndSortLogs(
  entries: readonly LogEntry[],
  level: LogLevelFilter,
  query: string,
  order: LogSortOrder,
): LogEntry[] {
  const q = query.trim().toLowerCase()
  const hasEq = q.includes('=')
  const result: LogEntry[] = []
  const start = order === 'desc' ? entries.length - 1 : 0
  const end = order === 'desc' ? -1 : entries.length
  const step = order === 'desc' ? -1 : 1
  for (let i = start; i !== end; i += step) {
    const entry = entries[i]!
    if (level !== 'all' && entry.level !== level) continue
    if (q && !matchesQuery(entry, q, hasEq)) continue
    result.push(entry)
  }
  return result
}

function pad(n: number, len = 2) {
  return String(n).padStart(len, '0')
}

/** 单次解析 ISO 时间，同时返回本地短格式（MM/DD HH:mm:ss.SSS）与完整时间；非法时间原样返回 */
export function formatLogTimes(iso: string): { short: string; full: string } {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return { short: iso, full: iso }
  const short = `${pad(d.getMonth() + 1)}/${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`
  return { short, full: `${d.getFullYear()}/${short}` }
}

function formatAttrForCopy(attr: LogAttr): string {
  const val = /\s/.test(attr.value) ? JSON.stringify(attr.value) : attr.value
  return `${attr.key}=${val}`
}

/** 格式化为便于复制与粘贴排查的单行纯文本 */
export function formatLogLine(entry: LogEntry): string {
  const base = `${formatLogTimes(entry.time).full} [${entry.level.toUpperCase()}] ${entry.message}`
  if (entry.attrs.length === 0) return base
  return `${base} ${entry.attrs.map(formatAttrForCopy).join(' ')}`
}
