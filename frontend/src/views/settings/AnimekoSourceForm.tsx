import type { FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import {
  updateAnimekoSourceSettings,
  type AnimekoSourceConfig,
  type UpdateAnimekoSourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'

import { SourceEndpointFields, validateSourceEndpoint } from './SourceCommonFields'
import {
  initialProxyDraft,
  isProxyDirty,
  resolveProxyPayload,
  SourceProxyField,
  type ProxyDraft,
} from './SourceProxyField'
import { useSettingsForm } from './use-settings-form'

interface AnimekoDraft {
  baseUrl: string
  rateLimit: string
  proxy: ProxyDraft
}

function toDraft(config: AnimekoSourceConfig): AnimekoDraft {
  return {
    baseUrl: config.baseUrl,
    rateLimit: String(config.rateLimitMs),
    proxy: initialProxyDraft(config.proxy, config.proxyHasCredentials),
  }
}

/** Animeko 远端弹幕源在线编辑表单：服务端地址、毫秒级最小请求间隔与独立代理三态编辑 */
export function AnimekoSourceForm({ config }: { config: AnimekoSourceConfig }) {
  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<AnimekoSourceConfig, AnimekoDraft, UpdateAnimekoSourceParams>({
      server: config,
      toDraft,
      mutationFn: updateAnimekoSourceSettings,
      selectServer: (next) => next.sources.find((s) => s.id === 'animeko')?.animeko,
      successMessage: 'Animeko 设置已保存',
    })

  const dirty =
    draft.baseUrl.trim() !== config.baseUrl ||
    draft.rateLimit !== saved.rateLimit ||
    isProxyDirty(config.proxy, config.proxyHasCredentials, draft.proxy)

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const endpoint = validateSourceEndpoint(draft.baseUrl, draft.rateLimit)
    if ('error' in endpoint) {
      setValidationError(endpoint.error)
      return
    }

    const params: UpdateAnimekoSourceParams = { ...endpoint }
    const proxyPayload = resolveProxyPayload(config.proxy, config.proxyHasCredentials, draft.proxy)
    if (proxyPayload !== undefined) {
      params.proxy = proxyPayload
    }

    setValidationError(null)
    save.mutate(params)
  }

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <SourceEndpointFields
        baseUrl={draft.baseUrl}
        rateLimit={draft.rateLimit}
        placeholder="https://api.animeko.org"
        onBaseUrlChange={(value) => updateDraft({ baseUrl: value })}
        onRateLimitChange={(value) => updateDraft({ rateLimit: value })}
      />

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
