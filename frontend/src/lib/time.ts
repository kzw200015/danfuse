export const MS_PER_SECOND = 1_000
export const MS_PER_MINUTE = 60_000
export const MS_PER_HOUR = 3_600_000
export const MS_PER_DAY = 86_400_000

/**
 * 把毫秒数写成"1 小时 30 分钟"，与配置里时长的写法（24h、1h30m）对应，不折算成天；不足 1 秒的部分保留小数。
 */
export function formatMillis(ms: number) {
  const whole = Math.round(ms)
  const h = Math.floor(whole / MS_PER_HOUR)
  const m = Math.floor((whole % MS_PER_HOUR) / MS_PER_MINUTE)
  const s = (whole % MS_PER_MINUTE) / MS_PER_SECOND
  const parts = [h > 0 && `${h} 小时`, m > 0 && `${m} 分钟`, s > 0 && `${s} 秒`]
  return parts.filter(Boolean).join(' ') || '0 秒'
}

/** 把秒数写成"1 小时 30 分钟"（按整数毫秒拆分，避免浮点取余误差）。 */
export function formatSeconds(seconds: number) {
  return formatMillis(seconds * 1000)
}

/** 本地时间，例如 2026/10/5 08:30:00 */
export function formatDateTime(iso: string) {
  return new Date(iso).toLocaleString('zh-CN', { hour12: false })
}

/** 距今多久，例如"3 分钟前" */
export function formatAgo(iso: string) {
  const seconds = (Date.now() - Date.parse(iso)) / 1000
  if (seconds < 60) return '刚刚'
  if (seconds < 3600) return `${Math.floor(seconds / 60)} 分钟前`
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} 小时前`
  return `${Math.floor(seconds / 86400)} 天前`
}

/** 两个时间点相隔的秒数，四舍五入到整秒 */
export function secondsBetween(from: string, to: string) {
  return Math.round((Date.parse(to) - Date.parse(from)) / 1000)
}

/** 时长（秒）显示为 m:ss 或 h:mm:ss，负数前面加"-"，没有时显示"—" */
export function formatDuration(seconds: number | null): string {
  if (seconds === null) return '—'
  if (seconds < 0) return `-${formatDuration(-seconds)}`
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const ss = String(seconds % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`
}

/** 弹幕源时间（毫秒）显示为 m:ss 或 h:mm:ss，不足一秒的向零截断；弹幕文件里的时间可能为负 */
export function formatDurationMs(ms: number): string {
  const body = formatDuration(Math.trunc(Math.abs(ms) / 1000))
  return ms < 0 ? `-${body}` : body
}
