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
import { formatSeconds } from '@/lib/time'

import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'
import { formatUnit, parseSeconds, SECONDS_PER_HOUR, SECONDS_PER_MINUTE } from './form-utils'

/** 季绑定追更调优卡片（默认折叠，支持分钟/小时数值编辑与独立保存） */
export function FollowSettingsCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const scanId = useId()
  const checkId = useId()
  const { follow } = settings

  const savedScan = formatUnit(follow.scanInterval, SECONDS_PER_MINUTE)
  const savedCheck = formatUnit(follow.checkInterval, SECONDS_PER_HOUR)

  const [scanDraft, setScanDraft] = useState(savedScan)
  const [checkDraft, setCheckDraft] = useState(savedCheck)
  const [prevSaved, setPrevSaved] = useState({
    scanInterval: follow.scanInterval,
    checkInterval: follow.checkInterval,
  })
  const [validationError, setValidationError] = useState<string | null>(null)

  if (
    follow.scanInterval !== prevSaved.scanInterval ||
    follow.checkInterval !== prevSaved.checkInterval
  ) {
    setPrevSaved({ scanInterval: follow.scanInterval, checkInterval: follow.checkInterval })
    setScanDraft(savedScan)
    setCheckDraft(savedCheck)
    setValidationError(null)
  }

  const save = useMutation({
    mutationFn: (next: FollowSettings) => updateFollowSettings(next),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextFollow = next.follow
      setPrevSaved({
        scanInterval: nextFollow.scanInterval,
        checkInterval: nextFollow.checkInterval,
      })
      setScanDraft(formatUnit(nextFollow.scanInterval, SECONDS_PER_MINUTE))
      setCheckDraft(formatUnit(nextFollow.checkInterval, SECONDS_PER_HOUR))
      setValidationError(null)
      toast.success('季绑定追更设置已保存')
    },
  })

  const dirty = scanDraft !== savedScan || checkDraft !== savedCheck
  const summary = `扫描 ${formatSeconds(follow.scanInterval)} / 检查 ${formatSeconds(follow.checkInterval)}`
  const errorMessage = validationError ?? save.error?.message ?? null

  function clearError() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    // 未改动输入框时直接提交后端原始精确秒数，避免展示位截断篡改未编辑字段
    let scanInterval: number
    if (scanDraft === savedScan) {
      scanInterval = follow.scanInterval
    } else {
      const parsed = parseSeconds(scanDraft, SECONDS_PER_MINUTE)
      if (parsed === null || parsed < 0.001) {
        setValidationError('后台扫描间隔必须大于 0')
        return
      }
      scanInterval = parsed
    }

    let checkInterval: number
    if (checkDraft === savedCheck) {
      checkInterval = follow.checkInterval
    } else {
      const parsed = parseSeconds(checkDraft, SECONDS_PER_HOUR)
      if (parsed === null || parsed < 0.001) {
        setValidationError('合集检查周期必须大于 0')
        return
      }
      checkInterval = parsed
    }

    setValidationError(null)
    save.mutate({ scanInterval, checkInterval })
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
                value={scanDraft}
                disabled={save.isPending}
                onChange={(e) => {
                  setScanDraft(e.target.value)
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
                value={checkDraft}
                disabled={save.isPending}
                onChange={(e) => {
                  setCheckDraft(e.target.value)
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
