import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import { updateFollowSettings, type FollowSettings, type Settings } from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { settingsKeys } from '@/hooks/use-settings'
import { followRuleText } from '@/lib/follow'
import { formatMillis } from '@/lib/time'

import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'
import { formatDurationUnit, MS_PER_HOUR, MS_PER_MINUTE, parseDurationMs } from './form-utils'
import { useSettingsDraft } from './use-settings-draft'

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

function followSignature(follow: FollowSettings): string {
  return `${follow.scanIntervalMs}|${follow.checkIntervalMs}`
}

/** 季绑定追更调优卡片（默认折叠，支持分钟/小时数值编辑与独立保存） */
export function FollowSettingsCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const scanId = useId()
  const checkId = useId()
  const { follow } = settings

  const saved = toDraft(follow)
  const [validationError, setValidationError] = useState<string | null>(null)
  const { draft, patchDraft, syncFromServer } = useSettingsDraft(
    follow,
    toDraft,
    followSignature(follow),
    () => setValidationError(null),
  )

  const save = useMutation({
    mutationFn: (next: FollowSettings) => updateFollowSettings(next),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      syncFromServer(next.follow, followSignature(next.follow))
      toast.success('季绑定追更设置已保存')
    },
  })

  const dirty = draft.scan !== saved.scan || draft.check !== saved.check
  const summary = `扫描 ${formatMillis(follow.scanIntervalMs)} / 检查 ${formatMillis(follow.checkIntervalMs)}`
  const errorMessage = validationError ?? save.error?.message ?? null

  function clearError() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    // 未改动输入框时直接提交后端原始精确毫秒，避免展示位截断篡改未编辑字段
    let scanIntervalMs: number
    if (draft.scan === saved.scan) {
      scanIntervalMs = follow.scanIntervalMs
    } else {
      const parsed = parseDurationMs(draft.scan, MS_PER_MINUTE)
      if (parsed === null || parsed < 1) {
        setValidationError('后台扫描间隔必须大于 0')
        return
      }
      scanIntervalMs = parsed
    }

    let checkIntervalMs: number
    if (draft.check === saved.check) {
      checkIntervalMs = follow.checkIntervalMs
    } else {
      const parsed = parseDurationMs(draft.check, MS_PER_HOUR)
      if (parsed === null || parsed < 1) {
        setValidationError('合集检查周期必须大于 0')
        return
      }
      checkIntervalMs = parsed
    }

    setValidationError(null)
    save.mutate({ scanIntervalMs, checkIntervalMs })
  }

  return (
    <CollapsibleSettingsCard title="季绑定追更" summary={summary}>
      <form className="grid gap-3" noValidate onSubmit={handleSubmit}>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <label htmlFor={scanId} className="text-sm font-medium">
              后台扫描间隔
            </label>
            <div className="flex items-center gap-2">
              <Input
                id={scanId}
                type="number"
                min={0}
                step="any"
                inputMode="decimal"
                value={draft.scan}
                disabled={save.isPending}
                onChange={(e) => {
                  patchDraft({ scan: e.target.value })
                  clearError()
                }}
                className="min-w-0 flex-1 tabular-nums"
              />
              <span className="shrink-0 text-sm text-muted-foreground">分钟</span>
            </div>
            <p className="text-xs text-muted-foreground">目录同步进来新的集后最迟多久触发补建</p>
          </div>

          <div className="grid gap-1.5">
            <label htmlFor={checkId} className="text-sm font-medium">
              合集检查周期
            </label>
            <div className="flex items-center gap-2">
              <Input
                id={checkId}
                type="number"
                min={0}
                step="any"
                inputMode="decimal"
                value={draft.check}
                disabled={save.isPending}
                onChange={(e) => {
                  patchDraft({ check: e.target.value })
                  clearError()
                }}
                className="min-w-0 flex-1 tabular-nums"
              />
              <span className="shrink-0 text-sm text-muted-foreground">小时</span>
            </div>
            <p className="text-xs text-muted-foreground">开启追更时定期重新检查合集更新的周期</p>
          </div>
        </div>

        <p className="text-xs text-muted-foreground">当前规则：{followRuleText(follow)}</p>

        <div className="flex items-center justify-end">
          <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
            {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
            保存
          </Button>
        </div>

        {errorMessage && <ErrorNote onClose={clearError}>{errorMessage}</ErrorNote>}
      </form>
    </CollapsibleSettingsCard>
  )
}
