import type { FollowSettings, ScheduledFetchSettings } from '@/api/settings'
import { formatMillis } from '@/lib/time'

const MS_PER_DAY = 86_400_000

/** 追更开关的说明，例如"每 12 小时检查一次合集、目录同步进来新的集后 1 分钟内补建" */
export function followRuleText(follow: FollowSettings) {
  return `${followCostText(follow)}、目录同步进来新的集后 ${formatMillis(follow.scanIntervalMs)}内补建`
}

/** 开着追更的代价：定期检查合集 */
function followCostText(follow: FollowSettings) {
  return `每 ${formatMillis(follow.checkIntervalMs)}检查一次合集`
}

/** 定时拉取的阶梯规则与自动收敛说明 */
export function scheduledFetchRuleText(sf: ScheduledFetchSettings) {
  if (sf.windowMs <= 0) return '关闭'
  const base = sf.intervalMs
  const days =
    sf.windowMs % MS_PER_DAY === 0 ? `${sf.windowMs / MS_PER_DAY} 天` : formatMillis(sf.windowMs)
  return `绑定建出后 ${days}内按前密后疏阶梯拉取（0–3 天每 ${formatMillis(base)}、3–7 天每 ${formatMillis(base * 2)}、7–14 天每 ${formatMillis(base * 4)}、14 天后每 ${formatMillis(base * 8)}），连续 3 次无新增自动停止`
}
