import type { FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import {
  updateBilibiliSourceSettings,
  type BilibiliSourceConfig,
  type UpdateBilibiliSourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { MS_PER_SECOND } from '@/lib/time'

import { formatDurationUnit, parsePositiveInt } from './form-utils'
import { isSecretDirty, resolveSecretPayload, SecretField, type SecretDraft } from './SecretField'
import { validateSourceRateLimit } from './SourceCommonFields'
import { UnitField } from './UnitField'
import { useSettingsForm } from './use-settings-form'

interface BilibiliDraft {
  sessdata: SecretDraft
  rps: string
  burst: string
  concurrency: string
  timeout: string
}

function toDraft(config: BilibiliSourceConfig): BilibiliDraft {
  return {
    sessdata: '',
    rps: String(config.requestsPerSecond),
    burst: String(config.burst),
    concurrency: String(config.fetchConcurrency),
    timeout: formatDurationUnit(config.requestTimeoutMs, MS_PER_SECOND),
  }
}

/** B 站远端弹幕源在线编辑表单：SESSDATA 三态输入与清除、限流与秒级请求超时及独立保存 */
export function BilibiliSourceForm({ config }: { config: BilibiliSourceConfig }) {
  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<BilibiliSourceConfig, BilibiliDraft, UpdateBilibiliSourceParams>({
      server: config,
      toDraft,
      mutationFn: updateBilibiliSourceSettings,
      selectServer: (next) => next.sources.find((s) => s.id === 'bilibili')?.bilibili,
      successMessage: 'B 站设置已保存',
    })

  const dirty =
    isSecretDirty(draft.sessdata) ||
    draft.rps !== saved.rps ||
    draft.burst !== saved.burst ||
    draft.concurrency !== saved.concurrency ||
    draft.timeout !== saved.timeout

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const rate = validateSourceRateLimit(
      draft.rps,
      draft.burst,
      draft.timeout,
      saved.timeout,
      config.requestTimeoutMs,
    )
    if ('error' in rate) {
      setValidationError(rate.error)
      return
    }
    const fetchConcurrency = parsePositiveInt(draft.concurrency)
    if (fetchConcurrency === null) {
      setValidationError('拉取并发数必须为不小于 1 的整数')
      return
    }

    const params: UpdateBilibiliSourceParams = {
      ...rate,
      fetchConcurrency,
    }
    const sessdata = resolveSecretPayload(draft.sessdata)
    if (sessdata !== undefined) {
      params.sessdata = sessdata
    }

    setValidationError(null)
    save.mutate(params)
  }

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <SecretField
        label="SESSDATA"
        configured={config.sessdataConfigured}
        value={draft.sessdata}
        disabled={save.isPending}
        clearLabel="清除凭据"
        undoLabel="撤销清除"
        clearingPlaceholder="保存后将清除已配置的 SESSDATA"
        helperText={
          <p className="text-xs text-muted-foreground">
            {draft.sessdata === null
              ? '保存后将清除已配置的 SESSDATA'
              : '浏览器 Cookie 中的 SESSDATA 原值；留空保持不变，保存后将重置该源的凭据健康状态'}
          </p>
        }
        onChange={(next) => updateDraft({ sessdata: next })}
      />

      <div className="grid gap-3 sm:grid-cols-2">
        <UnitField
          label="平均请求速率"
          unit="次/秒"
          type="number"
          inputMode="decimal"
          step="any"
          min="0"
          value={draft.rps}
          onValueChange={(value) => updateDraft({ rps: value })}
        />

        <UnitField
          label="突发上限"
          unit="次"
          type="number"
          inputMode="numeric"
          step="1"
          min="1"
          value={draft.burst}
          onValueChange={(value) => updateDraft({ burst: value })}
        />

        <UnitField
          label="拉取并发数"
          unit="个"
          type="number"
          inputMode="numeric"
          step="1"
          min="1"
          value={draft.concurrency}
          onValueChange={(value) => updateDraft({ concurrency: value })}
        />

        <UnitField
          label="单次请求超时"
          unit="秒"
          type="number"
          inputMode="decimal"
          step="any"
          min="0"
          value={draft.timeout}
          onValueChange={(value) => updateDraft({ timeout: value })}
        />
      </div>

      {errorMessage && <ErrorNote onClose={clearErrors}>{errorMessage}</ErrorNote>}

      <div className="flex justify-end">
        <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
          {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
          保存
        </Button>
      </div>
    </form>
  )
}
