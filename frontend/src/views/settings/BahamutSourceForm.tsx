import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateBahamutSourceSettings,
  type BahamutSourceConfig,
  type UpdateBahamutSourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { settingsKeys } from '@/hooks/use-settings'
import {
  initialProxyDraft,
  isProxyDirty,
  resolveProxyPayload,
  SourceProxyField,
} from '@/views/settings/SourceProxyField'

import { formatDurationUnit, MS_PER_SECOND, parseDurationMs } from './form-utils'
import { useSettingsDraft } from './use-settings-draft'

interface BahamutDraft {
  rps: string
  burst: string
  timeout: string
  proxy: string
  clearProxy: boolean
}

function toDraft(config: BahamutSourceConfig): BahamutDraft {
  return {
    rps: String(config.requestsPerSecond),
    burst: String(config.burst),
    timeout: formatDurationUnit(config.requestTimeoutMs, MS_PER_SECOND),
    proxy: initialProxyDraft(config.proxy, config.proxyHasCredentials),
    clearProxy: false,
  }
}

function configSignature(config: BahamutSourceConfig): string {
  return [
    config.requestsPerSecond,
    config.burst,
    config.requestTimeoutMs,
    config.proxy,
    config.proxyHasCredentials ? '1' : '0',
  ].join('|')
}

/** 动画疯远端弹幕源在线编辑表单：限流速率、突发上限、秒级请求超时与独立代理三态编辑 */
export function BahamutSourceForm({ config }: { config: BahamutSourceConfig }) {
  const queryClient = useQueryClient()
  const rpsId = useId()
  const burstId = useId()
  const timeoutId = useId()
  const proxyId = useId()

  const saved = toDraft(config)
  const [validationError, setValidationError] = useState<string | null>(null)
  const { draft, patchDraft, syncFromServer } = useSettingsDraft(
    config,
    toDraft,
    configSignature(config),
    () => setValidationError(null),
  )

  const save = useMutation({
    mutationFn: (params: UpdateBahamutSourceParams) => updateBahamutSourceSettings(params),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextCfg = next.sources.find((s) => s.id === 'bahamut')?.bahamut
      if (nextCfg) {
        syncFromServer(nextCfg, configSignature(nextCfg))
      }
      toast.success('动画疯设置已保存')
    },
  })

  function clearErrors() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function updateDraft(patch: Partial<BahamutDraft>) {
    patchDraft(patch)
    clearErrors()
  }

  const dirty =
    draft.rps !== saved.rps ||
    draft.burst !== saved.burst ||
    draft.timeout !== saved.timeout ||
    isProxyDirty(config.proxy, config.proxyHasCredentials, draft.proxy, draft.clearProxy)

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
    const requestTimeoutMs =
      draft.timeout === saved.timeout
        ? config.requestTimeoutMs
        : parseDurationMs(draft.timeout, MS_PER_SECOND)
    if (requestTimeoutMs === null || requestTimeoutMs < 1) {
      setValidationError('单次请求超时必须大于 0')
      return
    }

    const params: UpdateBahamutSourceParams = {
      requestsPerSecond: rps,
      burst,
      requestTimeoutMs,
    }
    const proxyPayload = resolveProxyPayload(
      config.proxy,
      config.proxyHasCredentials,
      draft.proxy,
      draft.clearProxy,
    )
    if (proxyPayload !== undefined) {
      params.proxy = proxyPayload
    }

    setValidationError(null)
    save.mutate(params)
  }

  const errorMessage = validationError ?? save.error?.message ?? null

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <div className="grid gap-3 sm:grid-cols-3">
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

      <SourceProxyField
        id={proxyId}
        proxy={config.proxy}
        hasCredentials={config.proxyHasCredentials}
        draft={draft.proxy}
        clearing={draft.clearProxy}
        disabled={save.isPending}
        onDraftChange={(next) =>
          updateDraft({
            proxy: next,
            clearProxy: draft.clearProxy && next !== '' ? false : draft.clearProxy,
          })
        }
        onClear={() => updateDraft({ clearProxy: true, proxy: '' })}
        onUndoClear={() =>
          updateDraft({
            clearProxy: false,
            proxy: initialProxyDraft(config.proxy, config.proxyHasCredentials),
          })
        }
      />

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
