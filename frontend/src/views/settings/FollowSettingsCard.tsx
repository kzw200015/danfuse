import type { Settings } from '@/api/settings'
import { followRuleText } from '@/lib/follow'
import { formatSeconds } from '@/lib/time'
import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'

/** 季绑定追更调优卡片（默认折叠；只读占位，后续由追更在线编辑替换） */
export function FollowSettingsCard({ settings }: { settings: Settings }) {
  const { follow } = settings
  const summary = `扫描 ${formatSeconds(follow.scanInterval)} / 检查 ${formatSeconds(follow.checkInterval)}`

  return (
    <CollapsibleSettingsCard title="季绑定追更" summary={summary}>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
        <dt className="text-muted-foreground">后台扫描间隔</dt>
        <dd>{formatSeconds(follow.scanInterval)}</dd>
        <dt className="text-muted-foreground">合集检查周期</dt>
        <dd>{formatSeconds(follow.checkInterval)}</dd>
        <dt className="text-muted-foreground">当前规则</dt>
        <dd>{followRuleText(follow)}</dd>
      </dl>
    </CollapsibleSettingsCard>
  )
}
