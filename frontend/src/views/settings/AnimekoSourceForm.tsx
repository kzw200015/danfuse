import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateAnimekoSourceSettings,
  type AnimekoSourceConfig,
  type UpdateAnimekoSourceParams,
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

import { useSettingsDraft } from './use-settings-draft'

interface AnimekoDraft {
  baseUrl: string
  rateLimit: string
  proxy: string
  clearProxy: boolean
}

function toDraft(config: AnimekoSourceConfig): AnimekoDraft {
  return {
    baseUrl: config.baseUrl,
    rateLimit: String(config.rateLimitMs),
    proxy: initialProxyDraft(config.proxy, config.proxyHasCredentials),
    clearProxy: false,
  }
}

function configSignature(config: AnimekoSourceConfig): string {
  return [
    config.baseUrl,
    config.rateLimitMs,
    config.proxy,
    config.proxyHasCredentials ? '1' : '0',
  ].join('|')
}

/** Animeko 远端弹幕源在线编辑表单：服务端地址、毫秒级最小请求间隔与独立代理三态编辑 */
export function AnimekoSourceForm({ config }: { config: AnimekoSourceConfig }) {
  const queryClient = useQueryClient()
  const baseUrlId = useId()
  const rateLimitId = useId()
  const proxyId = useId()

  const [validationError, setValidationError] = useState<string | null>(null)
  const { draft, patchDraft, syncFromServer } = useSettingsDraft(
    config,
    toDraft,
    configSignature(config),
    () => setValidationError(null),
  )

  const save = useMutation({
    mutationFn: (params: UpdateAnimekoSourceParams) => updateAnimekoSourceSettings(params),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextCfg = next.sources.find((s) => s.id === 'animeko')?.animeko
      if (nextCfg) {
        syncFromServer(nextCfg, configSignature(nextCfg))
      }
      toast.success('Animeko 设置已保存')
    },
  })

  function clearErrors() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function updateDraft(patch: Partial<AnimekoDraft>) {
    patchDraft(patch)
    clearErrors()
  }

  const dirty =
    draft.baseUrl.trim() !== config.baseUrl ||
    draft.rateLimit !== String(config.rateLimitMs) ||
    isProxyDirty(config.proxy, config.proxyHasCredentials, draft.proxy, draft.clearProxy)

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const baseUrl = draft.baseUrl.trim()
    if (baseUrl === '') {
      setValidationError('服务端地址不能为空')
      return
    }
    const rateLimitMs = Number(draft.rateLimit)
    if (!Number.isInteger(rateLimitMs) || rateLimitMs < 1) {
      setValidationError('最小请求间隔必须为不小于 1 的整数（单位毫秒）')
      return
    }

    const params: UpdateAnimekoSourceParams = {
      baseUrl,
      rateLimitMs,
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
      <div className="grid gap-3 sm:grid-cols-[1fr_11rem]">
        <div className="grid gap-1.5">
          <label htmlFor={baseUrlId} className="text-sm font-medium">
            服务端地址
          </label>
          <Input
            id={baseUrlId}
            type="text"
            autoComplete="off"
            value={draft.baseUrl}
            onChange={(e) => updateDraft({ baseUrl: e.target.value })}
            placeholder="https://api.animeko.org"
            className="font-mono"
          />
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={rateLimitId} className="text-sm font-medium">
            最小请求间隔
          </label>
          <div className="flex items-center gap-2">
            <Input
              id={rateLimitId}
              type="number"
              inputMode="numeric"
              step="1"
              min="1"
              value={draft.rateLimit}
              onChange={(e) => updateDraft({ rateLimit: e.target.value })}
              className="min-w-0 flex-1"
            />
            <span className="shrink-0 text-xs text-muted-foreground">毫秒</span>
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
