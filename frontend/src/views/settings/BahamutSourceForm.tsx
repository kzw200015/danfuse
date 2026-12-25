import type { FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import {
  updateBahamutSourceSettings,
  type BahamutSourceConfig,
  type UpdateBahamutSourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { MS_PER_SECOND } from '@/lib/time'

import { formatDurationUnit } from './form-utils'
import { validateSourceRateLimit } from './SourceCommonFields'
import {
  initialProxyDraft,
  isProxyDirty,
  resolveProxyPayload,
  SourceProxyField,
  type ProxyDraft,
} from './SourceProxyField'
import { UnitField } from './UnitField'
import { useSettingsForm } from './use-settings-form'

interface BahamutDraft {
  rps: string
  burst: string
  timeout: string
  proxy: ProxyDraft
}

function toDraft(config: BahamutSourceConfig): BahamutDraft {
  return {
    rps: String(config.requestsPerSecond),
    burst: String(config.burst),
    timeout: formatDurationUnit(config.requestTimeoutMs, MS_PER_SECOND),
    proxy: initialProxyDraft(config.proxy, config.proxyHasCredentials),
  }
}

/** 动画疯远端弹幕源在线编辑表单：限流速率、突发上限、秒级请求超时与独立代理三态编辑 */
export function BahamutSourceForm({ config }: { config: BahamutSourceConfig }) {
  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<BahamutSourceConfig, BahamutDraft, UpdateBahamutSourceParams>({
      server: config,
      toDraft,
      mutationFn: updateBahamutSourceSettings,
      selectServer: (next) => next.sources.find((s) => s.id === 'bahamut')?.bahamut,
      successMessage: '动画疯设置已保存',
    })

  const dirty =
    draft.rps !== saved.rps ||
    draft.burst !== saved.burst ||
    draft.timeout !== saved.timeout ||
    isProxyDirty(config.proxy, config.proxyHasCredentials, draft.proxy)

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

    const params: UpdateBahamutSourceParams = { ...rate }
    const proxyPayload = resolveProxyPayload(config.proxy, config.proxyHasCredentials, draft.proxy)
    if (proxyPayload !== undefined) {
      params.proxy = proxyPayload
    }

    setValidationError(null)
    save.mutate(params)
  }

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <div className="grid gap-3 sm:grid-cols-3">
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

      <SourceProxyField
        proxy={config.proxy}
        hasCredentials={config.proxyHasCredentials}
        value={draft.proxy}
        disabled={save.isPending}
        onChange={(next) => updateDraft({ proxy: next })}
      />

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
