import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateBilibiliSourceSettings,
  type BilibiliSourceConfig,
  type UpdateBilibiliSourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { settingsKeys } from '@/hooks/use-settings'

import { formatDurationUnit, MS_PER_SECOND, parseDurationMs } from './form-utils'
import { isSecretDirty, resolveSecretPayload, SecretField } from './SecretField'
import { useSettingsDraft } from './use-settings-draft'

interface BilibiliDraft {
  sessdata: string
  clearSessdata: boolean
  rps: string
  burst: string
  concurrency: string
  timeout: string
}

function toDraft(config: BilibiliSourceConfig): BilibiliDraft {
  return {
    sessdata: '',
    clearSessdata: false,
    rps: String(config.requestsPerSecond),
    burst: String(config.burst),
    concurrency: String(config.fetchConcurrency),
    timeout: formatDurationUnit(config.requestTimeoutMs, MS_PER_SECOND),
  }
}

function configSignature(config: BilibiliSourceConfig): string {
  return [
    config.sessdataConfigured ? '1' : '0',
    config.requestsPerSecond,
    config.burst,
    config.fetchConcurrency,
    config.requestTimeoutMs,
  ].join('|')
}

/** B 站远端弹幕源在线编辑表单：SESSDATA 三态输入与清除、限流与秒级请求超时及独立保存 */
export function BilibiliSourceForm({ config }: { config: BilibiliSourceConfig }) {
  const queryClient = useQueryClient()
  const sessdataId = useId()
  const rpsId = useId()
  const burstId = useId()
  const concurrencyId = useId()
  const timeoutId = useId()

  const saved = toDraft(config)
  const [validationError, setValidationError] = useState<string | null>(null)
  const { draft, patchDraft, syncFromServer } = useSettingsDraft(
    config,
    toDraft,
    configSignature(config),
    () => setValidationError(null),
  )

  const save = useMutation({
    mutationFn: (params: UpdateBilibiliSourceParams) => updateBilibiliSourceSettings(params),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextCfg = next.sources.find((s) => s.id === 'bilibili')?.bilibili
      if (nextCfg) {
        syncFromServer(nextCfg, configSignature(nextCfg))
      }
      toast.success('B 站设置已保存')
    },
  })

  function clearErrors() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function updateDraft(patch: Partial<BilibiliDraft>) {
    patchDraft(patch)
    clearErrors()
  }

  const dirty =
    isSecretDirty(draft.sessdata, draft.clearSessdata) ||
    draft.rps !== saved.rps ||
    draft.burst !== saved.burst ||
    draft.concurrency !== saved.concurrency ||
    draft.timeout !== saved.timeout

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const rps = Number(draft.rps)
    if (!Number.isFinite(rps) || rps <= 0) {
      setValidationError('平均请求速率必须为大于 0 的数值')
      return
    }
    const burst = Number(draft.burst)
    if (!Number.isInteger(burst) || burst < 1) {
      setValidationError('突发上限必须为不小于 1 的整数')
      return
    }
    const fetchConcurrency = Number(draft.concurrency)
    if (!Number.isInteger(fetchConcurrency) || fetchConcurrency < 1) {
      setValidationError('拉取并发数必须为不小于 1 的整数')
      return
    }
    const requestTimeoutMs =
      draft.timeout === saved.timeout
        ? config.requestTimeoutMs
        : parseDurationMs(draft.timeout, MS_PER_SECOND)
    if (requestTimeoutMs === null || requestTimeoutMs < 1) {
      setValidationError('单次请求超时必须大于 0')
      return
    }

    const params: UpdateBilibiliSourceParams = {
      requestsPerSecond: rps,
      burst,
      fetchConcurrency,
      requestTimeoutMs,
    }
    const sessdata = resolveSecretPayload(draft.sessdata, draft.clearSessdata)
    if (sessdata !== undefined) {
      params.sessdata = sessdata
    }

    setValidationError(null)
    save.mutate(params)
  }

  const errorMessage = validationError ?? save.error?.message ?? null

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <SecretField
        id={sessdataId}
        label="SESSDATA"
        configured={config.sessdataConfigured}
        value={draft.sessdata}
        clearing={draft.clearSessdata}
        disabled={save.isPending}
        clearLabel="清除凭据"
        undoLabel="撤销清除"
        clearingPlaceholder="保存后将清除已配置的 SESSDATA"
        helperText={
          <p className="text-xs text-muted-foreground">
            {draft.clearSessdata
              ? '保存后将清除已配置的 SESSDATA'
              : '浏览器 Cookie 中的 SESSDATA 原值；留空保持不变，保存后将重置该源的凭据健康状态'}
          </p>
        }
        onValueChange={(next) =>
          updateDraft({
            sessdata: next,
            clearSessdata: draft.clearSessdata && next !== '' ? false : draft.clearSessdata,
          })
        }
        onClear={() => updateDraft({ clearSessdata: true })}
        onUndoClear={() => updateDraft({ clearSessdata: false })}
      />

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="grid gap-1.5">
          <label htmlFor={rpsId} className="text-sm font-medium">
            平均请求速率
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={rpsId}
              type="number"
              inputMode="decimal"
              step="any"
              min="0"
              value={draft.rps}
              onChange={(e) => updateDraft({ rps: e.target.value })}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">次/秒</span>
          </div>
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={burstId} className="text-sm font-medium">
            突发上限
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={burstId}
              type="number"
              inputMode="numeric"
              step="1"
              min="1"
              value={draft.burst}
              onChange={(e) => updateDraft({ burst: e.target.value })}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">次</span>
          </div>
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={concurrencyId} className="text-sm font-medium">
            拉取并发数
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={concurrencyId}
              type="number"
              inputMode="numeric"
              step="1"
              min="1"
              value={draft.concurrency}
              onChange={(e) => updateDraft({ concurrency: e.target.value })}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">个</span>
          </div>
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={timeoutId} className="text-sm font-medium">
            单次请求超时
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={timeoutId}
              type="number"
              inputMode="decimal"
              step="any"
              min="0"
              value={draft.timeout}
              onChange={(e) => updateDraft({ timeout: e.target.value })}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">秒</span>
          </div>
        </div>
      </div>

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
  )
}
