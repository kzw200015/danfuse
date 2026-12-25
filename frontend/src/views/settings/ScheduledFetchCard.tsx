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
import { formatSeconds } from '@/lib/time'

import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'

const SECONDS_PER_HOUR = 3600
const SECONDS_PER_DAY = 86400

function formatUnit(seconds: number, unitSeconds: number) {
  return String(Number((seconds / unitSeconds).toFixed(4)))
}

function parseSeconds(raw: string, unitSeconds: number): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  const value = Number(trimmed)
  if (!Number.isFinite(value)) return null
  return Math.round(value * unitSeconds * 1000) / 1000
}

/** 定时拉取调优卡片（默认折叠，支持小时/天数值编辑与独立保存，窗口设为 0 关闭） */
export function ScheduledFetchCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const intervalId = useId()
  const windowId = useId()
  const sf = settings.scheduledFetch

  const savedInterval = formatUnit(sf.interval, SECONDS_PER_HOUR)
  const savedWindow = formatUnit(sf.window, SECONDS_PER_DAY)

  const [intervalDraft, setIntervalDraft] = useState(savedInterval)
  const [windowDraft, setWindowDraft] = useState(savedWindow)
  const [prevSaved, setPrevSaved] = useState({ interval: savedInterval, window: savedWindow })
  const [validationError, setValidationError] = useState<string | null>(null)

  if (savedInterval !== prevSaved.interval || savedWindow !== prevSaved.window) {
    setPrevSaved({ interval: savedInterval, window: savedWindow })
    setIntervalDraft(savedInterval)
    setWindowDraft(savedWindow)
  }

  const save = useMutation({
    mutationFn: (next: ScheduledFetchSettings) => updateScheduledFetchSettings(next),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      toast.success('定时拉取设置已保存')
    },
  })

  const dirty = intervalDraft !== savedInterval || windowDraft !== savedWindow
  const summary = sf.window > 0 ? `有效窗口 ${formatSeconds(sf.window)}` : '关闭'
  const errorMessage = validationError ?? save.error?.message ?? null

  function clearError() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const interval = parseSeconds(intervalDraft, SECONDS_PER_HOUR)
    if (interval === null || interval < 0.001) {
      setValidationError('定时拉取间隔必须大于 0')
      return
    }
    const window = parseSeconds(windowDraft, SECONDS_PER_DAY)
    if (window === null || window < 0 || (window > 0 && window < 0.001)) {
      setValidationError('定时拉取有效窗口不能为负数（设为 0 关闭）')
      return
    }

    setValidationError(null)
    save.mutate({ interval, window })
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
                value={intervalDraft}
                disabled={save.isPending}
                onChange={(e) => {
                  setIntervalDraft(e.target.value)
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
                value={windowDraft}
                disabled={save.isPending}
                onChange={(e) => {
                  setWindowDraft(e.target.value)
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
