import type { Settings } from '@/api/settings'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatSeconds } from '@/lib/time'

/** 定时同步卡片（只读占位，后续由定时同步在线编辑替换） */
export function SyncSettingsCard({ settings }: { settings: Settings }) {
  return (
    <Card size="sm" role="region" aria-label="定时同步">
      <CardHeader>
        <CardTitle>定时同步</CardTitle>
      </CardHeader>
      <CardContent>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
          <dt className="text-muted-foreground">同步间隔</dt>
          <dd>
            {settings.sync.interval > 0 ? `每 ${formatSeconds(settings.sync.interval)}` : '关闭'}
          </dd>
          <dt className="text-muted-foreground">保留记录</dt>
          <dd>{settings.sync.keepRuns} 次</dd>
        </dl>
      </CardContent>
    </Card>
  )
}
