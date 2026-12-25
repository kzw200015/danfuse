import type { FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import {
  updateScheduledFetchSettings,
  type ScheduledFetchSettings,
  type Settings,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { scheduledFetchRuleText } from '@/lib/follow'
import { formatMillis, MS_PER_DAY, MS_PER_HOUR } from '@/lib/time'

import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'
import { formatDurationUnit, resolveDurationMs } from './form-utils'
import { UnitField } from './UnitField'
import { useSettingsForm } from './use-settings-form'

interface ScheduledFetchDraft {
  interval: string
  window: string
}

function toDraft(sf: ScheduledFetchSettings): ScheduledFetchDraft {
  return {
    interval: formatDurationUnit(sf.intervalMs, MS_PER_HOUR),
    window: formatDurationUnit(sf.windowMs, MS_PER_DAY),
  }
}

/** 定时拉取调优卡片（默认折叠，支持小时/天数值编辑与独立保存，窗口设为 0 关闭） */
export function ScheduledFetchCard({ settings }: { settings: Settings }) {
  const sf = settings.scheduledFetch
  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<ScheduledFetchSettings, ScheduledFetchDraft, ScheduledFetchSettings>({
      server: sf,
      toDraft,
      mutationFn: updateScheduledFetchSettings,
      selectServer: (next) => next.scheduledFetch,
      successMessage: '定时拉取设置已保存',
    })

  const dirty = draft.interval !== saved.interval || draft.window !== saved.window
  const summary = sf.windowMs > 0 ? `有效窗口 ${formatMillis(sf.windowMs)}` : '关闭'

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const intervalMs = resolveDurationMs(draft.interval, saved.interval, sf.intervalMs, MS_PER_HOUR)
    if (intervalMs === null) {
      setValidationError('定时拉取间隔必须大于 0')
      return
    }

    const windowMs = resolveDurationMs(draft.window, saved.window, sf.windowMs, MS_PER_DAY, 0)
    if (windowMs === null) {
      setValidationError('定时拉取有效窗口不能为负数（设为 0 关闭）')
      return
    }

    setValidationError(null)
    save.mutate({ intervalMs, windowMs })
  }

  return (
    <CollapsibleSettingsCard title="定时拉取" summary={summary}>
      <form className="grid gap-3" noValidate onSubmit={handleSubmit}>
        <div className="grid gap-3 sm:grid-cols-2">
          <UnitField
            label="基础间隔"
            unit="小时"
            type="number"
            min={0}
            step="any"
            inputMode="decimal"
            value={draft.interval}
            disabled={save.isPending}
            onValueChange={(value) => updateDraft({ interval: value })}
            className="tabular-nums"
            unitClassName="text-sm"
            helperText={
              <p className="text-xs text-muted-foreground">
                绑定建出后按 1× / 2× / 4× / 8× 阶梯放宽的基础间隔
              </p>
            }
          />

          <UnitField
            label="有效窗口"
            unit="天"
            type="number"
            min={0}
            step="any"
            inputMode="decimal"
            value={draft.window}
            disabled={save.isPending}
            onValueChange={(value) => updateDraft({ window: value })}
            className="tabular-nums"
            unitClassName="text-sm"
            helperText={
              <p className="text-xs text-muted-foreground">
                绑定建出后多久内参与定时拉取，设为 0 关闭定时拉取
              </p>
            }
          />
        </div>

        <p className="text-xs text-muted-foreground">当前规则：{scheduledFetchRuleText(sf)}</p>

        <div className="flex items-center justify-end">
          <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
            {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
            保存
          </Button>
        </div>

        {errorMessage && <ErrorNote onClose={clearErrors}>{errorMessage}</ErrorNote>}
      </form>
    </CollapsibleSettingsCard>
  )
}
