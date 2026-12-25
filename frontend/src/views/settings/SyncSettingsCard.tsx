import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateSyncSettings,
  type Settings,
  type SyncSettings,
  type UpdateSyncSettingsRequest,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { settingsKeys } from '@/hooks/use-settings'

import { formatUnit, parsePositiveInt, parseSeconds, SECONDS_PER_HOUR } from './form-utils'

const DEFAULT_INTERVAL_HOURS = '24'
const MAX_INT32 = 2147483647

interface SyncDraft {
  enabled: boolean
  intervalHours: string
  keepRuns: string
}

function secondsToHoursInput(seconds: number): string {
  if (seconds <= 0) return DEFAULT_INTERVAL_HOURS
  return formatUnit(seconds, SECONDS_PER_HOUR, 6)
}

function draftFromSettings(sync: SyncSettings): SyncDraft {
  return {
    enabled: sync.interval > 0,
    intervalHours: secondsToHoursInput(sync.interval),
    keepRuns: String(sync.keepRuns),
  }
}

/** 定时同步在线配置与独立保存卡片 */
export function SyncSettingsCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const enableId = useId()
  const intervalId = useId()
  const keepRunsId = useId()

  const { sync } = settings
  const saved = draftFromSettings(sync)
  const [prevSync, setPrevSync] = useState({ interval: sync.interval, keepRuns: sync.keepRuns })
  const [draft, setDraft] = useState<SyncDraft>(saved)
  const [validationError, setValidationError] = useState<string | null>(null)

  if (sync.interval !== prevSync.interval || sync.keepRuns !== prevSync.keepRuns) {
    setPrevSync({ interval: sync.interval, keepRuns: sync.keepRuns })
    setDraft(saved)
    setValidationError(null)
  }

  const save = useMutation({
    mutationFn: (payload: UpdateSyncSettingsRequest) => updateSyncSettings(payload),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      setPrevSync({ interval: next.sync.interval, keepRuns: next.sync.keepRuns })
      setDraft(draftFromSettings(next.sync))
      setValidationError(null)
      toast.success('定时同步设置已保存')
    },
  })

  const dirty =
    draft.enabled !== saved.enabled ||
    draft.keepRuns !== saved.keepRuns ||
    (draft.enabled && draft.intervalHours !== saved.intervalHours)

  function clearErrors() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function updateDraft(patch: Partial<SyncDraft>) {
    setDraft((prev) => ({ ...prev, ...patch }))
    clearErrors()
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    let interval = 0
    if (draft.enabled) {
      // 原本已开启且未改动间隔输入框时，直接保留后端原始精确秒数，避免小数位截断覆写原值
      if (saved.enabled && draft.intervalHours === saved.intervalHours) {
        interval = sync.interval
      } else {
        const parsed = parseSeconds(draft.intervalHours, SECONDS_PER_HOUR)
        if (parsed === null || parsed < 0.001) {
          setValidationError('同步间隔必须为大于 0 的数字')
          return
        }
        interval = parsed
      }
    }

    const keepRuns = parsePositiveInt(draft.keepRuns, MAX_INT32)
    if (keepRuns === null) {
      setValidationError('保留记录数必须为大于等于 1 的整数')
      return
    }

    setValidationError(null)
    save.mutate({ interval, keepRuns })
  }

  const errorMessage = validationError ?? save.error?.message ?? null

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
              <div className="grid gap-1.5">
                <label htmlFor={intervalId} className="text-sm font-medium">
                  同步间隔
                </label>
                <div className="flex items-center gap-1.5">
                  <Input
                    id={intervalId}
                    type="text"
                    inputMode="decimal"
                    value={draft.intervalHours}
                    onChange={(e) => updateDraft({ intervalHours: e.target.value })}
                    className="min-w-0 flex-1 font-mono"
                  />
                  <span className="shrink-0 text-xs text-muted-foreground">小时</span>
                </div>
              </div>
            )}

            <div className="grid gap-1.5">
              <label htmlFor={keepRunsId} className="text-sm font-medium">
                保留记录
              </label>
              <div className="flex items-center gap-1.5">
                <Input
                  id={keepRunsId}
                  type="text"
                  inputMode="numeric"
                  value={draft.keepRuns}
                  onChange={(e) => updateDraft({ keepRuns: e.target.value })}
                  className="min-w-0 flex-1 font-mono"
                />
                <span className="shrink-0 text-xs text-muted-foreground">次</span>
              </div>
            </div>
          </div>

          <p className="text-xs text-muted-foreground">
            {draft.enabled
              ? settings.catalogSource === null
                ? '未启用目录源时定时同步保持休眠，启用目录源后将自动按此间隔执行同步。'
                : '保存后立即重新计算下一次同步时间，不会打断正在进行的同步。'
              : '已关闭定时同步，仍可在「同步」页手动触发同步；保留记录数同样适用于手动同步。'}
          </p>

          {errorMessage && (
            <ErrorNote
              onClose={() => {
                setValidationError(null)
                save.reset()
              }}
            >
              {errorMessage}
            </ErrorNote>
          )}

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
