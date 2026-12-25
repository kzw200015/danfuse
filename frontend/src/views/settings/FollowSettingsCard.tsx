import type { FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import { updateFollowSettings, type FollowSettings, type Settings } from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { followRuleText } from '@/lib/follow'
import { formatMillis, MS_PER_HOUR, MS_PER_MINUTE } from '@/lib/time'

import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'
import { formatDurationUnit, resolveDurationMs } from './form-utils'
import { UnitField } from './UnitField'
import { useSettingsForm } from './use-settings-form'

interface FollowDraft {
  scan: string
  check: string
}

function toDraft(follow: FollowSettings): FollowDraft {
  return {
    scan: formatDurationUnit(follow.scanIntervalMs, MS_PER_MINUTE),
    check: formatDurationUnit(follow.checkIntervalMs, MS_PER_HOUR),
  }
}

/** 季绑定追更调优卡片（默认折叠，支持分钟/小时数值编辑与独立保存） */
export function FollowSettingsCard({ settings }: { settings: Settings }) {
  const { follow } = settings
  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<FollowSettings, FollowDraft, FollowSettings>({
      server: follow,
      toDraft,
      mutationFn: updateFollowSettings,
      selectServer: (next) => next.follow,
      successMessage: '季绑定追更设置已保存',
    })

  const dirty = draft.scan !== saved.scan || draft.check !== saved.check
  const summary = `扫描 ${formatMillis(follow.scanIntervalMs)} / 检查 ${formatMillis(follow.checkIntervalMs)}`

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const scanIntervalMs = resolveDurationMs(
      draft.scan,
      saved.scan,
      follow.scanIntervalMs,
      MS_PER_MINUTE,
    )
    if (scanIntervalMs === null) {
      setValidationError('后台扫描间隔必须大于 0')
      return
    }

    const checkIntervalMs = resolveDurationMs(
      draft.check,
      saved.check,
      follow.checkIntervalMs,
      MS_PER_HOUR,
    )
    if (checkIntervalMs === null) {
      setValidationError('合集检查周期必须大于 0')
      return
    }

    setValidationError(null)
    save.mutate({ scanIntervalMs, checkIntervalMs })
  }

  return (
    <CollapsibleSettingsCard title="季绑定追更" summary={summary}>
      <form className="grid gap-3" noValidate onSubmit={handleSubmit}>
        <div className="grid gap-3 sm:grid-cols-2">
          <UnitField
            label="后台扫描间隔"
            unit="分钟"
            type="number"
            min={0}
            step="any"
            inputMode="decimal"
            value={draft.scan}
            disabled={save.isPending}
            onValueChange={(value) => updateDraft({ scan: value })}
            className="tabular-nums"
            unitClassName="text-sm"
            helperText={
              <p className="text-xs text-muted-foreground">目录同步进来新的集后最迟多久触发补建</p>
            }
          />

          <UnitField
            label="合集检查周期"
            unit="小时"
            type="number"
            min={0}
            step="any"
            inputMode="decimal"
            value={draft.check}
            disabled={save.isPending}
            onValueChange={(value) => updateDraft({ check: value })}
            className="tabular-nums"
            unitClassName="text-sm"
            helperText={
              <p className="text-xs text-muted-foreground">开启追更时定期重新检查合集更新的周期</p>
            }
          />
        </div>

        <p className="text-xs text-muted-foreground">当前规则：{followRuleText(follow)}</p>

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
