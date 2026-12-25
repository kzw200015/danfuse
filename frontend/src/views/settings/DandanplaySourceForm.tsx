import { useId, type FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import {
  updateDandanplaySourceSettings,
  type DandanplaySourceConfig,
  type UpdateDandanplaySourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'

import { isSecretDirty, resolveSecretPayload, SecretField, type SecretDraft } from './SecretField'
import { SourceEndpointFields, validateSourceEndpoint } from './SourceCommonFields'
import {
  initialProxyDraft,
  isProxyDirty,
  resolveProxyPayload,
  SourceProxyField,
  type ProxyDraft,
} from './SourceProxyField'
import { useSettingsForm } from './use-settings-form'

interface DandanplayDraft {
  appId: SecretDraft
  appSecret: SecretDraft
  withRelated: boolean
  baseUrl: string
  rateLimit: string
  proxy: ProxyDraft
}

function toDraft(config: DandanplaySourceConfig): DandanplayDraft {
  return {
    appId: '',
    appSecret: '',
    withRelated: config.withRelated,
    baseUrl: config.baseUrl,
    rateLimit: String(config.rateLimitMs),
    proxy: initialProxyDraft(config.proxy, config.proxyHasCredentials),
  }
}

/** 弹弹play 远端弹幕源在线编辑表单：AppId/AppSecret 三态编辑、withRelated 开关、服务端地址、毫秒间隔与独立代理 */
export function DandanplaySourceForm({ config }: { config: DandanplaySourceConfig }) {
  const withRelatedId = useId()
  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<DandanplaySourceConfig, DandanplayDraft, UpdateDandanplaySourceParams>({
      server: config,
      toDraft,
      mutationFn: updateDandanplaySourceSettings,
      selectServer: (next) => next.sources.find((s) => s.id === 'dandanplay')?.dandanplay,
      successMessage: '弹弹play 设置已保存',
    })

  const dirty =
    isSecretDirty(draft.appId) ||
    isSecretDirty(draft.appSecret) ||
    draft.withRelated !== config.withRelated ||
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

    const params: UpdateDandanplaySourceParams = {
      withRelated: draft.withRelated,
      ...endpoint,
    }
    const appId = resolveSecretPayload(draft.appId)
    if (appId !== undefined) {
      params.appId = appId
    }
    const appSecret = resolveSecretPayload(draft.appSecret)
    if (appSecret !== undefined) {
      params.appSecret = appSecret
    }
    const proxyPayload = resolveProxyPayload(config.proxy, config.proxyHasCredentials, draft.proxy)
    if (proxyPayload !== undefined) {
      params.proxy = proxyPayload
    }

    setValidationError(null)
    save.mutate(params)
  }

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <div className="grid gap-3 sm:grid-cols-2">
        <SecretField
          label="AppId"
          configured={config.appIdConfigured}
          value={draft.appId}
          disabled={save.isPending}
          clearLabel="清除 AppId"
          undoLabel="撤销清除 AppId"
          clearingPlaceholder="保存后将清除已配置的 AppId"
          onChange={(next) => updateDraft({ appId: next })}
        />

        <SecretField
          label="AppSecret"
          configured={config.appSecretConfigured}
          value={draft.appSecret}
          disabled={save.isPending}
          clearLabel="清除 AppSecret"
          undoLabel="撤销清除 AppSecret"
          clearingPlaceholder="保存后将清除已配置的 AppSecret"
          onChange={(next) => updateDraft({ appSecret: next })}
        />
      </div>

      <p className="text-xs text-muted-foreground">
        同时配置 AppId 与 AppSecret 后启用弹弹play 作品搜索与 Bangumi
        多源绑定；变更凭据、服务端地址或代理将重置凭据健康状态
      </p>

      <div className="flex items-center justify-between gap-3 rounded-md border bg-muted/30 px-3 py-2">
        <div className="grid gap-0.5">
          <label htmlFor={withRelatedId} className="cursor-pointer text-sm font-medium">
            拉取关联第三方弹幕
          </label>
          <span className="text-xs text-muted-foreground">
            开启后拉取弹弹play 弹幕时一并拉取关联的第三方平台弹幕
          </span>
        </div>
        <Switch
          id={withRelatedId}
          checked={draft.withRelated}
          disabled={save.isPending}
          onCheckedChange={(checked) => updateDraft({ withRelated: checked })}
        />
      </div>

      <SourceEndpointFields
        baseUrl={draft.baseUrl}
        rateLimit={draft.rateLimit}
        placeholder="https://api.dandanplay.net"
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
