import type { FollowSettings, ScheduledFetchSettings } from '@/api/settings'
import { formatSeconds } from '@/lib/time'

/** 追更开关的说明，例如"每 12 小时检查一次合集、目录同步进来新的集后 1 分钟内补建" */
export function followRuleText(follow: FollowSettings) {
  return `${followCostText(follow)}、目录同步进来新的集后 ${formatSeconds(follow.scanInterval)}内补建`
}

/** 开着追更的代价：定期检查合集 */
export function followCostText(follow: FollowSettings) {
  return `每 ${formatSeconds(follow.checkInterval)}检查一次合集`
}

/** 定时拉取的阶梯规则与自动收敛说明 */
export function scheduledFetchRuleText(sf: ScheduledFetchSettings) {
  if (sf.window <= 0) return '关闭'
  const base = sf.interval
  const days = sf.window % 86400 === 0 ? `${sf.window / 86400} 天` : formatSeconds(sf.window)
  return `绑定建出后 ${days}内按前密后疏阶梯拉取（0–3 天每 ${formatSeconds(base)}、3–7 天每 ${formatSeconds(base * 2)}、7–14 天每 ${formatSeconds(base * 4)}、14 天后每 ${formatSeconds(base * 8)}），连续 3 次无新增自动停止`
}
