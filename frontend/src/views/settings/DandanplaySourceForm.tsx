import { useId, useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  updateDandanplaySourceSettings,
  type DandanplaySourceConfig,
  type UpdateDandanplaySourceParams,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { settingsKeys } from '@/hooks/use-settings'
import {
  initialProxyDraft,
  isProxyDirty,
  resolveProxyPayload,
  SourceProxyField,
} from '@/views/settings/SourceProxyField'

import { isSecretDirty, resolveSecretPayload, SecretField } from './SecretField'
import { useSettingsDraft } from './use-settings-draft'

interface DandanplayDraft {
  appId: string
  clearAppId: boolean
  appSecret: string
  clearAppSecret: boolean
  withRelated: boolean
  baseUrl: string
  rateLimit: string
  proxy: string
  clearProxy: boolean
}

function toDraft(config: DandanplaySourceConfig): DandanplayDraft {
  return {
    appId: '',
    clearAppId: false,
    appSecret: '',
    clearAppSecret: false,
    withRelated: config.withRelated,
    baseUrl: config.baseUrl,
    rateLimit: String(config.rateLimitMs),
    proxy: initialProxyDraft(config.proxy, config.proxyHasCredentials),
    clearProxy: false,
  }
}

function configSignature(config: DandanplaySourceConfig): string {
  return [
    config.appIdConfigured ? '1' : '0',
    config.appSecretConfigured ? '1' : '0',
    config.withRelated ? '1' : '0',
    config.baseUrl,
    config.rateLimitMs,
    config.proxy,
    config.proxyHasCredentials ? '1' : '0',
  ].join('|')
}

/** 弹弹play 远端弹幕源在线编辑表单：AppId/AppSecret 三态编辑、withRelated 开关、服务端地址、毫秒间隔与独立代理 */
export function DandanplaySourceForm({ config }: { config: DandanplaySourceConfig }) {
  const queryClient = useQueryClient()
  const appIdFieldId = useId()
  const appSecretFieldId = useId()
  const withRelatedId = useId()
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
    mutationFn: (params: UpdateDandanplaySourceParams) => updateDandanplaySourceSettings(params),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextCfg = next.sources.find((s) => s.id === 'dandanplay')?.dandanplay
      if (nextCfg) {
        syncFromServer(nextCfg, configSignature(nextCfg))
      }
      toast.success('弹弹play 设置已保存')
    },
  })

  function clearErrors() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function updateDraft(patch: Partial<DandanplayDraft>) {
    patchDraft(patch)
    clearErrors()
  }

  const dirty =
    isSecretDirty(draft.appId, draft.clearAppId) ||
    isSecretDirty(draft.appSecret, draft.clearAppSecret) ||
    draft.withRelated !== config.withRelated ||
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

    const params: UpdateDandanplaySourceParams = {
      withRelated: draft.withRelated,
      baseUrl,
      rateLimitMs,
    }
    const appId = resolveSecretPayload(draft.appId, draft.clearAppId)
    if (appId !== undefined) {
      params.appId = appId
    }
    const appSecret = resolveSecretPayload(draft.appSecret, draft.clearAppSecret)
    if (appSecret !== undefined) {
      params.appSecret = appSecret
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
      <div className="grid gap-3 sm:grid-cols-2">
        <SecretField
          id={appIdFieldId}
          label="AppId"
          configured={config.appIdConfigured}
          value={draft.appId}
          clearing={draft.clearAppId}
          disabled={save.isPending}
          clearLabel="清除 AppId"
          undoLabel="撤销清除 AppId"
          clearingPlaceholder="保存后将清除已配置的 AppId"
          onValueChange={(next) =>
            updateDraft({
              appId: next,
              clearAppId: draft.clearAppId && next !== '' ? false : draft.clearAppId,
            })
          }
          onClear={() => updateDraft({ clearAppId: true })}
          onUndoClear={() => updateDraft({ clearAppId: false })}
        />

        <SecretField
          id={appSecretFieldId}
          label="AppSecret"
          configured={config.appSecretConfigured}
          value={draft.appSecret}
          clearing={draft.clearAppSecret}
          disabled={save.isPending}
          clearLabel="清除 AppSecret"
          undoLabel="撤销清除 AppSecret"
          clearingPlaceholder="保存后将清除已配置的 AppSecret"
          onValueChange={(next) =>
            updateDraft({
              appSecret: next,
              clearAppSecret: draft.clearAppSecret && next !== '' ? false : draft.clearAppSecret,
            })
          }
          onClear={() => updateDraft({ clearAppSecret: true })}
          onUndoClear={() => updateDraft({ clearAppSecret: false })}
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
            placeholder="https://api.dandanplay.net"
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
