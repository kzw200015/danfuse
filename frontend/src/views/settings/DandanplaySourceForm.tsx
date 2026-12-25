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

  const sig = configSignature(config)
  const [prevSig, setPrevSig] = useState(sig)
  const [appIdDraft, setAppIdDraft] = useState('')
  const [clearAppId, setClearAppId] = useState(false)
  const [appSecretDraft, setAppSecretDraft] = useState('')
  const [clearAppSecret, setClearAppSecret] = useState(false)
  const [withRelatedDraft, setWithRelatedDraft] = useState(config.withRelated)
  const [baseUrlDraft, setBaseUrlDraft] = useState(config.baseUrl)
  const [rateLimitDraft, setRateLimitDraft] = useState(String(config.rateLimitMs))
  const [proxyDraft, setProxyDraft] = useState(() =>
    initialProxyDraft(config.proxy, config.proxyHasCredentials),
  )
  const [clearProxy, setClearProxy] = useState(false)
  const [validationError, setValidationError] = useState<string | null>(null)

  if (sig !== prevSig) {
    setPrevSig(sig)
    setAppIdDraft('')
    setClearAppId(false)
    setAppSecretDraft('')
    setClearAppSecret(false)
    setWithRelatedDraft(config.withRelated)
    setBaseUrlDraft(config.baseUrl)
    setRateLimitDraft(String(config.rateLimitMs))
    setProxyDraft(initialProxyDraft(config.proxy, config.proxyHasCredentials))
    setClearProxy(false)
    setValidationError(null)
  }

  const save = useMutation({
    mutationFn: (params: UpdateDandanplaySourceParams) => updateDandanplaySourceSettings(params),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextCfg = next.sources.find((s) => s.id === 'dandanplay')?.dandanplay
      if (nextCfg) {
        setPrevSig(configSignature(nextCfg))
        setWithRelatedDraft(nextCfg.withRelated)
        setBaseUrlDraft(nextCfg.baseUrl)
        setRateLimitDraft(String(nextCfg.rateLimitMs))
        setProxyDraft(initialProxyDraft(nextCfg.proxy, nextCfg.proxyHasCredentials))
      }
      setAppIdDraft('')
      setClearAppId(false)
      setAppSecretDraft('')
      setClearAppSecret(false)
      setClearProxy(false)
      setValidationError(null)
      toast.success('弹弹play 设置已保存')
    },
  })

  const clearErrors = () => {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  const dirty =
    clearAppId ||
    appIdDraft.trim() !== '' ||
    clearAppSecret ||
    appSecretDraft.trim() !== '' ||
    withRelatedDraft !== config.withRelated ||
    baseUrlDraft.trim() !== config.baseUrl ||
    rateLimitDraft !== String(config.rateLimitMs) ||
    isProxyDirty(config.proxy, config.proxyHasCredentials, proxyDraft, clearProxy)

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const baseUrl = baseUrlDraft.trim()
    if (baseUrl === '') {
      setValidationError('服务端地址不能为空')
      return
    }
    const rateLimitMs = Number(rateLimitDraft)
    if (!Number.isInteger(rateLimitMs) || rateLimitMs < 1) {
      setValidationError('最小请求间隔必须为不小于 1 的整数（单位毫秒）')
      return
    }

    const params: UpdateDandanplaySourceParams = {
      withRelated: withRelatedDraft,
      baseUrl,
      rateLimitMs,
    }
    const trimmedAppId = appIdDraft.trim()
    if (clearAppId) {
      params.appId = ''
    } else if (trimmedAppId !== '') {
      params.appId = trimmedAppId
    }
    const trimmedAppSecret = appSecretDraft.trim()
    if (clearAppSecret) {
      params.appSecret = ''
    } else if (trimmedAppSecret !== '') {
      params.appSecret = trimmedAppSecret
    }
    const proxyPayload = resolveProxyPayload(
      config.proxy,
      config.proxyHasCredentials,
      proxyDraft,
      clearProxy,
    )
    if (proxyPayload !== undefined) {
      params.proxy = proxyPayload
    }

    setValidationError(null)
    save.mutate(params)
  }

  const appIdPlaceholder = clearAppId
    ? '保存后将清除已配置的 AppId'
    : config.appIdConfigured
      ? '已配置，留空保持不变'
      : '未配置'

  const appSecretPlaceholder = clearAppSecret
    ? '保存后将清除已配置的 AppSecret'
    : config.appSecretConfigured
      ? '已配置，留空保持不变'
      : '未配置'

  const errorMessage = validationError ?? save.error?.message ?? null

  return (
    <form noValidate className="grid gap-3.5" onSubmit={handleSubmit}>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="grid gap-1.5">
          <label htmlFor={appIdFieldId} className="text-sm font-medium">
            AppId
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              id={appIdFieldId}
              type="password"
              autoComplete="off"
              value={appIdDraft}
              onChange={(e) => {
                setAppIdDraft(e.target.value)
                if (clearAppId && e.target.value !== '') setClearAppId(false)
                clearErrors()
              }}
              placeholder={appIdPlaceholder}
              className="min-w-0 flex-1 font-mono"
            />
            {config.appIdConfigured && !clearAppId && appIdDraft === '' && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={save.isPending}
                onClick={() => {
                  setClearAppId(true)
                  clearErrors()
                }}
              >
                清除 AppId
              </Button>
            )}
            {clearAppId && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={save.isPending}
                onClick={() => {
                  setClearAppId(false)
                  clearErrors()
                }}
              >
                撤销清除 AppId
              </Button>
            )}
          </div>
        </div>

        <div className="grid gap-1.5">
          <label htmlFor={appSecretFieldId} className="text-sm font-medium">
            AppSecret
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              id={appSecretFieldId}
              type="password"
              autoComplete="off"
              value={appSecretDraft}
              onChange={(e) => {
                setAppSecretDraft(e.target.value)
                if (clearAppSecret && e.target.value !== '') setClearAppSecret(false)
                clearErrors()
              }}
              placeholder={appSecretPlaceholder}
              className="min-w-0 flex-1 font-mono"
            />
            {config.appSecretConfigured && !clearAppSecret && appSecretDraft === '' && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={save.isPending}
                onClick={() => {
                  setClearAppSecret(true)
                  clearErrors()
                }}
              >
                清除 AppSecret
              </Button>
            )}
            {clearAppSecret && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={save.isPending}
                onClick={() => {
                  setClearAppSecret(false)
                  clearErrors()
                }}
              >
                撤销清除 AppSecret
              </Button>
            )}
          </div>
        </div>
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
          checked={withRelatedDraft}
          disabled={save.isPending}
          onCheckedChange={(checked) => {
            setWithRelatedDraft(checked)
            clearErrors()
          }}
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
            value={baseUrlDraft}
            onChange={(e) => {
              setBaseUrlDraft(e.target.value)
              clearErrors()
            }}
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
              value={rateLimitDraft}
              onChange={(e) => {
                setRateLimitDraft(e.target.value)
                clearErrors()
              }}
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
        draft={proxyDraft}
        clearing={clearProxy}
        disabled={save.isPending}
        onDraftChange={(next) => {
          setProxyDraft(next)
          if (clearProxy && next !== '') setClearProxy(false)
          clearErrors()
        }}
        onClear={() => {
          setClearProxy(true)
          setProxyDraft('')
          clearErrors()
        }}
        onUndoClear={() => {
          setClearProxy(false)
          setProxyDraft(initialProxyDraft(config.proxy, config.proxyHasCredentials))
          clearErrors()
        }}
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
