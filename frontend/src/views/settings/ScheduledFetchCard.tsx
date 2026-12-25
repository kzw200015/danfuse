import type { Settings } from '@/api/settings'
import { scheduledFetchRuleText } from '@/lib/follow'
import { formatSeconds } from '@/lib/time'
import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'

/** 定时拉取调优卡片（默认折叠；只读占位，后续由定时拉取在线编辑替换） */
export function ScheduledFetchCard({ settings }: { settings: Settings }) {
  const sf = settings.scheduledFetch
  const summary = sf.window > 0 ? `有效窗口 ${formatSeconds(sf.window)}` : '关闭'

  return (
    <CollapsibleSettingsCard title="定时拉取" summary={summary}>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
        <dt className="text-muted-foreground">拉取规则</dt>
        <dd>{scheduledFetchRuleText(sf)}</dd>
        <dt className="text-muted-foreground">基础间隔</dt>
        <dd>{formatSeconds(sf.interval)}</dd>
        <dt className="text-muted-foreground">有效窗口</dt>
        <dd>{sf.window > 0 ? formatSeconds(sf.window) : '关闭'}</dd>
      </dl>
    </CollapsibleSettingsCard>
  )
}
