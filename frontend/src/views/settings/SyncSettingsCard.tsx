import { useId, type FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import { updateSyncSettings, type Settings, type SyncSettings } from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Switch } from '@/components/ui/switch'
import { MS_PER_HOUR } from '@/lib/time'

import { formatDurationUnit, parsePositiveInt, resolveDurationMs } from './form-utils'
import { UnitField } from './UnitField'
import { useSettingsForm } from './use-settings-form'

const DEFAULT_INTERVAL_HOURS = '24'
const MAX_INT32 = 2147483647

interface SyncDraft {
  enabled: boolean
  intervalHours: string
  keepRuns: string
}

function msToHoursInput(ms: number): string {
  if (ms <= 0) return DEFAULT_INTERVAL_HOURS
  return formatDurationUnit(ms, MS_PER_HOUR, 6)
}

function draftFromSettings(sync: SyncSettings): SyncDraft {
  return {
    enabled: sync.intervalMs > 0,
    intervalHours: msToHoursInput(sync.intervalMs),
    keepRuns: String(sync.keepRuns),
  }
}

/** 定时同步在线配置与独立保存卡片 */
export function SyncSettingsCard({ settings }: { settings: Settings }) {
  const enableId = useId()
  const { sync } = settings

  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<SyncSettings, SyncDraft, SyncSettings>({
      server: sync,
      toDraft: draftFromSettings,
      mutationFn: updateSyncSettings,
      selectServer: (next) => next.sync,
      successMessage: '定时同步设置已保存',
    })

  const dirty =
    draft.enabled !== saved.enabled ||
    draft.keepRuns !== saved.keepRuns ||
    (draft.enabled && draft.intervalHours !== saved.intervalHours)

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    let intervalMs = 0
    if (draft.enabled) {
      const parsed = resolveDurationMs(
        draft.intervalHours,
        saved.enabled ? saved.intervalHours : null,
        saved.enabled ? sync.intervalMs : null,
        MS_PER_HOUR,
      )
      if (parsed === null) {
        setValidationError('同步间隔必须为大于 0 的数字')
        return
      }
      intervalMs = parsed
    }

    const keepRuns = parsePositiveInt(draft.keepRuns, MAX_INT32)
    if (keepRuns === null) {
      setValidationError('保留记录数必须为大于等于 1 的整数')
      return
    }

    setValidationError(null)
    save.mutate({ intervalMs, keepRuns })
  }

  return (
    <Card size="sm" role="region" aria-label="定时同步">
      <CardHeader>
        <CardTitle>定时同步</CardTitle>
        <CardAction>
          <label
            htmlFor={enableId}
            className="inline-flex cursor-pointer items-center gap-2 text-xs text-muted-foreground select-none"
          >
            <span>开启定时同步</span>
            <Switch
              id={enableId}
              checked={draft.enabled}
              disabled={save.isPending}
              onCheckedChange={(checked) =>
                updateDraft({
                  enabled: checked,
                  intervalHours:
                    checked && draft.intervalHours.trim() === ''
                      ? DEFAULT_INTERVAL_HOURS
                      : draft.intervalHours,
                })
              }
            />
          </label>
        </CardAction>
      </CardHeader>

      <CardContent>
        <form className="grid gap-4" noValidate onSubmit={handleSubmit}>
          <div className="grid gap-3 sm:grid-cols-2">
            {draft.enabled && (
              <UnitField
                label="同步间隔"
                unit="小时"
                type="text"
                inputMode="decimal"
                value={draft.intervalHours}
                onValueChange={(value) => updateDraft({ intervalHours: value })}
                className="font-mono"
                inputRowClassName="gap-1.5"
              />
            )}

            <UnitField
              label="保留记录"
              unit="次"
              type="text"
              inputMode="numeric"
              value={draft.keepRuns}
              onValueChange={(value) => updateDraft({ keepRuns: value })}
              className="font-mono"
              inputRowClassName="gap-1.5"
            />
          </div>

          <p className="text-xs text-muted-foreground">
            {draft.enabled
              ? settings.catalogSource === null
                ? '未启用目录源时定时同步保持休眠，启用目录源后将自动按此间隔执行同步。'
                : '保存后立即重新计算下一次同步时间，不会打断正在进行的同步。'
              : '已关闭定时同步，仍可在「同步」页手动触发同步；保留记录数同样适用于手动同步。'}
          </p>

          {errorMessage && <ErrorNote onClose={clearErrors}>{errorMessage}</ErrorNote>}

          <div className="flex justify-end">
            <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
              {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
              保存
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
