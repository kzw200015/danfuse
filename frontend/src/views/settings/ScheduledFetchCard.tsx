import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateScheduledFetchSettings,
  type ScheduledFetchSettings,
  type Settings,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { settingsKeys } from '@/hooks/use-settings'
import { scheduledFetchRuleText } from '@/lib/follow'
import { formatMillis } from '@/lib/time'

import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'
import { formatDurationUnit, MS_PER_DAY, MS_PER_HOUR, parseDurationMs } from './form-utils'
import { useSettingsDraft } from './use-settings-draft'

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

function sfSignature(sf: ScheduledFetchSettings): string {
  return `${sf.intervalMs}|${sf.windowMs}`
}

/** 定时拉取调优卡片（默认折叠，支持小时/天数值编辑与独立保存，窗口设为 0 关闭） */
export function ScheduledFetchCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const intervalId = useId()
  const windowId = useId()
  const sf = settings.scheduledFetch

  const saved = toDraft(sf)
  const [validationError, setValidationError] = useState<string | null>(null)
  const { draft, patchDraft, syncFromServer } = useSettingsDraft(sf, toDraft, sfSignature(sf), () =>
    setValidationError(null),
  )

  const save = useMutation({
    mutationFn: (next: ScheduledFetchSettings) => updateScheduledFetchSettings(next),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      syncFromServer(next.scheduledFetch, sfSignature(next.scheduledFetch))
      toast.success('定时拉取设置已保存')
    },
  })

  const dirty = draft.interval !== saved.interval || draft.window !== saved.window
  const summary = sf.windowMs > 0 ? `有效窗口 ${formatMillis(sf.windowMs)}` : '关闭'
  const errorMessage = validationError ?? save.error?.message ?? null

  function clearError() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    // 未改动输入框时直接提交后端原始精确毫秒，避免展示位截断篡改未编辑字段
    let intervalMs: number
    if (draft.interval === saved.interval) {
      intervalMs = sf.intervalMs
    } else {
      const parsed = parseDurationMs(draft.interval, MS_PER_HOUR)
      if (parsed === null || parsed < 1) {
        setValidationError('定时拉取间隔必须大于 0')
        return
      }
      intervalMs = parsed
    }

    let windowMs: number
    if (draft.window === saved.window) {
      windowMs = sf.windowMs
    } else {
      const parsed = parseDurationMs(draft.window, MS_PER_DAY)
      if (parsed === null || parsed < 0) {
        setValidationError('定时拉取有效窗口不能为负数（设为 0 关闭）')
        return
      }
      windowMs = parsed
    }

    setValidationError(null)
    save.mutate({ intervalMs, windowMs })
  }

  return (
    <CollapsibleSettingsCard title="定时拉取" summary={summary}>
      <form className="grid gap-3" noValidate onSubmit={handleSubmit}>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <label htmlFor={intervalId} className="text-sm font-medium">
              基础间隔
            </label>
            <div className="flex items-center gap-2">
              <Input
                id={intervalId}
                type="number"
                min={0}
                step="any"
                inputMode="decimal"
                value={draft.interval}
                disabled={save.isPending}
                onChange={(e) => {
                  patchDraft({ interval: e.target.value })
                  clearError()
                }}
                className="min-w-0 flex-1 tabular-nums"
              />
              <span className="shrink-0 text-sm text-muted-foreground">小时</span>
            </div>
            <p className="text-xs text-muted-foreground">
              绑定建出后按 1× / 2× / 4× / 8× 阶梯放宽的基础间隔
            </p>
          </div>

          <div className="grid gap-1.5">
            <label htmlFor={windowId} className="text-sm font-medium">
              有效窗口
            </label>
            <div className="flex items-center gap-2">
              <Input
                id={windowId}
                type="number"
                min={0}
                step="any"
                inputMode="decimal"
                value={draft.window}
                disabled={save.isPending}
                onChange={(e) => {
                  patchDraft({ window: e.target.value })
                  clearError()
                }}
                className="min-w-0 flex-1 tabular-nums"
              />
              <span className="shrink-0 text-sm text-muted-foreground">天</span>
            </div>
            <p className="text-xs text-muted-foreground">
              绑定建出后多久内参与定时拉取，设为 0 关闭定时拉取
            </p>
          </div>
        </div>

        <p className="text-xs text-muted-foreground">当前规则：{scheduledFetchRuleText(sf)}</p>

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
