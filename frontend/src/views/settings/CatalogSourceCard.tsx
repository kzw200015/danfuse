import { useId, useState, type FormEvent, type KeyboardEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon, PlugZapIcon, PlusIcon, XIcon } from 'lucide-react'

import {
  testCatalogSource,
  updateCatalogSourceSettings,
  type CatalogSourceLibrary,
  type CatalogSourceSettings,
  type Settings,
  type TestCatalogSourceRequest,
  type UpdateCatalogSourceRequest,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { useElapsed } from '@/hooks/use-elapsed'
import { seriesKeys } from '@/hooks/use-series'
import { MS_PER_SECOND } from '@/lib/time'

import { formatDurationUnit, resolveDurationMs } from './form-utils'
import { isSecretDirty, resolveSecretPayload, SecretField, type SecretDraft } from './SecretField'
import { UnitField } from './UnitField'
import { useSettingsForm } from './use-settings-form'

const DEFAULT_LIST_TIMEOUT_SEC = '120'
const DEFAULT_POSTER_TIMEOUT_SEC = '30'

const collectionTypeLabels: Record<string, string> = {
  tvshows: '剧集',
  movies: '电影',
  '': '混合',
  music: '音乐',
  homevideos: '家庭视频',
  books: '书籍',
  boxsets: '合集',
}

interface CatalogSourceDraft {
  enabled: boolean
  url: string
  publicUrl: string
  apiKey: SecretDraft
  libraries: string[]
  listTimeout: string
  posterTimeout: string
}

function draftFromSettings(source: CatalogSourceSettings | null): CatalogSourceDraft {
  if (!source) {
    return {
      enabled: false,
      url: '',
      publicUrl: '',
      apiKey: '',
      libraries: [],
      listTimeout: DEFAULT_LIST_TIMEOUT_SEC,
      posterTimeout: DEFAULT_POSTER_TIMEOUT_SEC,
    }
  }
  return {
    enabled: true,
    url: source.url,
    publicUrl: source.publicUrl,
    apiKey: '',
    libraries: [...source.libraries],
    listTimeout: formatDurationUnit(source.listTimeoutMs, MS_PER_SECOND),
    posterTimeout: formatDurationUnit(source.posterTimeoutMs, MS_PER_SECOND),
  }
}

function sameList(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((item, i) => item === b[i])
}

function libraryTypeLabel(lib: CatalogSourceLibrary): string {
  return collectionTypeLabels[lib.collectionType] ?? lib.collectionType
}

/** 独立承载 useElapsed 读秒定时器，避免连接测试期间每秒重渲染整张目录源卡片 */
function TestConnectionButton({
  pending,
  disabled,
  onClick,
}: {
  pending: boolean
  disabled: boolean
  onClick: () => void
}) {
  const elapsed = useElapsed(pending)
  return (
    <Button type="button" size="sm" variant="outline" disabled={disabled} onClick={onClick}>
      {pending ? (
        <Loader2Icon className="size-3.5 animate-spin" />
      ) : (
        <PlugZapIcon className="size-3.5" />
      )}
      {pending ? (elapsed > 0 ? `测试中 ${elapsed}s` : '测试中…') : '测试连接'}
    </Button>
  )
}

/** 独立承载手动输入媒体库草稿状态，避免输入时重渲染目录源主表单 */
function CatalogLibrariesField({
  libraries,
  discovered,
  onToggle,
  onAdd,
}: {
  libraries: string[]
  discovered: CatalogSourceLibrary[] | null
  onToggle: (name: string, checked: boolean) => void
  onAdd: (name: string) => void
}) {
  const manualLibId = useId()
  const [manualLibrary, setManualLibrary] = useState('')

  function addManualLibrary() {
    const name = manualLibrary.trim()
    if (!name) return
    setManualLibrary('')
    onAdd(name)
  }

  function handleKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Enter') {
      e.preventDefault()
      addManualLibrary()
    }
  }

  return (
    <>
      {discovered !== null && (
        <div className="grid gap-2 rounded-lg border bg-muted/30 p-3">
          <div className="text-xs font-medium text-muted-foreground">
            已发现的媒体库（勾选要同步的媒体库）
          </div>
          {discovered.length === 0 ? (
            <p className="text-xs text-muted-foreground">连接成功，未发现任何媒体库。</p>
          ) : (
            <div className="grid gap-2 sm:grid-cols-2">
              {discovered.map((lib) => {
                const checked = libraries.includes(lib.name)
                return (
                  <label
                    key={lib.name}
                    className={`flex items-center gap-2 rounded-md border bg-background px-2.5 py-1.5 text-sm ${
                      lib.supported ? 'cursor-pointer' : 'cursor-not-allowed opacity-60'
                    }`}
                  >
                    <Checkbox
                      checked={checked}
                      disabled={!lib.supported}
                      onCheckedChange={(next) => onToggle(lib.name, next === true)}
                    />
                    <span className="min-w-0 flex-1 truncate">{lib.name}</span>
                    <Badge variant="secondary" className="text-[11px]">
                      {libraryTypeLabel(lib)}
                    </Badge>
                    {!lib.supported && (
                      <span className="text-xs text-muted-foreground">不支持</span>
                    )}
                  </label>
                )
              })}
            </div>
          )}
        </div>
      )}

      <div className="grid gap-2">
        <span className="text-sm font-medium">同步媒体库</span>
        {libraries.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            尚未选择媒体库，可点击「测试连接」勾选或在下方手动添加。
          </p>
        ) : (
          <div className="flex flex-wrap gap-1.5">
            {libraries.map((name) => (
              <Badge key={name} variant="secondary" className="gap-1 pr-1">
                <span>{name}</span>
                <button
                  type="button"
                  aria-label={`移除媒体库 ${name}`}
                  className="rounded-full p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
                  onClick={() => onToggle(name, false)}
                >
                  <XIcon className="size-3" />
                </button>
              </Badge>
            ))}
          </div>
        )}
        <div className="flex items-center gap-2">
          <label htmlFor={manualLibId} className="sr-only">
            手动添加媒体库
          </label>
          <Input
            id={manualLibId}
            value={manualLibrary}
            onChange={(e) => setManualLibrary(e.target.value)}
            onKeyDown={handleKeyDown}
            placeholder="手动输入媒体库名称"
            className="min-w-0 flex-1"
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={manualLibrary.trim() === ''}
            onClick={addManualLibrary}
          >
            <PlusIcon className="size-3.5" />
            添加
          </Button>
        </div>
      </div>
    </>
  )
}

/** 目录源（Jellyfin）在线配置、连接测试与独立保存卡片 */
export function CatalogSourceCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const enableId = useId()
  const urlId = useId()
  const publicUrlId = useId()

  const server = settings.catalogSource
  const [discovered, setDiscovered] = useState<CatalogSourceLibrary[] | null>(null)

  const {
    draft,
    saved: savedDraft,
    setDraft,
    updateDraft,
    errorMessage: saveErrorMessage,
    setValidationError,
    clearErrors,
    save,
  } = useSettingsForm<CatalogSourceSettings | null, CatalogSourceDraft, UpdateCatalogSourceRequest>(
    {
      server,
      toDraft: draftFromSettings,
      mutationFn: updateCatalogSourceSettings,
      selectServer: (next) => next.catalogSource,
      successMessage: (next) => (next.catalogSource ? '目录源已保存' : '已停用目录源'),
      onSaved: () => {
        // 同步失效剧列表与已加载的剧详情，切回目录页立即刷新跳回 Jellyfin 的外链
        void queryClient.invalidateQueries({ queryKey: seriesKeys.list })
      },
    },
  )

  const probe = useMutation({
    mutationFn: (payload: TestCatalogSourceRequest) => testCatalogSource(payload),
    onSuccess: (res) => {
      setDiscovered(res.libraries)
    },
  })

  const savedEnabled = server !== null
  const hasSavedApiKey = Boolean(server?.apiKeyConfigured)

  const dirty =
    draft.enabled !== savedEnabled ||
    (draft.enabled &&
      server !== null &&
      (draft.url !== server.url ||
        draft.publicUrl !== server.publicUrl ||
        isSecretDirty(draft.apiKey) ||
        !sameList(draft.libraries, server.libraries) ||
        draft.listTimeout !== savedDraft.listTimeout ||
        draft.posterTimeout !== savedDraft.posterTimeout))

  function toggleLibrary(name: string, checked: boolean) {
    setDraft((prev) => {
      const exists = prev.libraries.includes(name)
      if (checked && !exists) {
        return { ...prev, libraries: [...prev.libraries, name] }
      }
      if (!checked && exists) {
        return { ...prev, libraries: prev.libraries.filter((item) => item !== name) }
      }
      return prev
    })
  }

  function addLibrary(name: string) {
    if (!draft.libraries.includes(name)) {
      updateDraft({ libraries: [...draft.libraries, name] })
    }
  }

  function handleTestConnection() {
    if (probe.isPending) return
    probe.reset()
    const payload: TestCatalogSourceRequest = {
      kind: 'jellyfin',
      url: draft.url.trim(),
    }
    const apiKey = resolveSecretPayload(draft.apiKey)
    if (apiKey !== undefined) {
      payload.apiKey = apiKey
    }
    const timeoutMs = resolveDurationMs(
      draft.listTimeout,
      server ? savedDraft.listTimeout : null,
      server ? server.listTimeoutMs : null,
      MS_PER_SECOND,
    )
    if (timeoutMs !== null) {
      payload.listTimeoutMs = timeoutMs
    }
    probe.mutate(payload)
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    if (!draft.enabled) {
      save.mutate({ kind: '' })
      return
    }

    const listTimeoutMs = resolveDurationMs(
      draft.listTimeout,
      server ? savedDraft.listTimeout : null,
      server ? server.listTimeoutMs : null,
      MS_PER_SECOND,
    )
    if (listTimeoutMs === null) {
      setValidationError('列表超时必须为大于 0 的数字')
      return
    }
    const posterTimeoutMs = resolveDurationMs(
      draft.posterTimeout,
      server ? savedDraft.posterTimeout : null,
      server ? server.posterTimeoutMs : null,
      MS_PER_SECOND,
    )
    if (posterTimeoutMs === null) {
      setValidationError('海报超时必须为大于 0 的数字')
      return
    }

    const payload: UpdateCatalogSourceRequest = {
      kind: 'jellyfin',
      url: draft.url.trim(),
      publicUrl: draft.publicUrl.trim(),
      libraries: draft.libraries,
      listTimeoutMs,
      posterTimeoutMs,
    }
    const apiKey = resolveSecretPayload(draft.apiKey)
    if (apiKey !== undefined) {
      payload.apiKey = apiKey
    }
    save.mutate(payload)
  }

  return (
    <Card size="sm" role="region" aria-label="目录源">
      <CardHeader>
        <CardTitle>目录源</CardTitle>
        <CardAction>
          <label
            htmlFor={enableId}
            className="inline-flex cursor-pointer items-center gap-2 text-xs text-muted-foreground select-none"
          >
            <span>启用 Jellyfin 目录源</span>
            <Switch
              id={enableId}
              checked={draft.enabled}
              disabled={save.isPending}
              onCheckedChange={(checked) => {
                updateDraft({ enabled: checked })
                if (!checked) {
                  setDiscovered(null)
                  probe.reset()
                }
              }}
            />
          </label>
        </CardAction>
      </CardHeader>

      <CardContent>
        <form className="grid gap-4" noValidate onSubmit={handleSubmit}>
          {!draft.enabled ? (
            <p className="text-sm text-muted-foreground">
              {savedEnabled
                ? '停用目录源并保存后，已同步的目录、绑定与弹幕不受影响，但无法再从 Jellyfin 同步或生成跳回链接。'
                : '未配置目录源，开启上方开关以接入 Jellyfin。'}
            </p>
          ) : (
            <>
              <div className="grid gap-1.5">
                <label htmlFor={urlId} className="text-sm font-medium">
                  接口地址
                </label>
                <Input
                  id={urlId}
                  value={draft.url}
                  onChange={(e) => updateDraft({ url: e.target.value })}
                  placeholder="http://jellyfin:8096"
                  className="font-mono"
                />
                <p className="text-xs text-muted-foreground">
                  服务端同步目录和下载海报使用的地址，可带反代子路径。
                </p>
              </div>

              <div className="grid gap-1.5">
                <label htmlFor={publicUrlId} className="text-sm font-medium">
                  公网地址
                </label>
                <Input
                  id={publicUrlId}
                  value={draft.publicUrl}
                  onChange={(e) => updateDraft({ publicUrl: e.target.value })}
                  placeholder="留空则访问时使用接口地址"
                  className="font-mono"
                />
                <p className="text-xs text-muted-foreground">
                  浏览器从剧详情跳回 Jellyfin 的地址，留空时沿用接口地址；保存后立即生效。
                </p>
              </div>

              <SecretField
                label="API Key"
                configured={hasSavedApiKey}
                value={draft.apiKey}
                disabled={save.isPending}
                clearingPlaceholder="已标记清除，请输入新的 API Key"
                emptyPlaceholder="请输入 Jellyfin API Key"
                headerRight={
                  hasSavedApiKey ? (
                    draft.apiKey === null ? (
                      <Badge variant="outline">已标记清除</Badge>
                    ) : (
                      <Badge variant="secondary">已配置</Badge>
                    )
                  ) : null
                }
                extraActions={
                  <TestConnectionButton
                    pending={probe.isPending}
                    disabled={probe.isPending || draft.url.trim() === ''}
                    onClick={handleTestConnection}
                  />
                }
                helperText={
                  <>
                    <p className="text-xs text-muted-foreground">
                      仅作为请求头发送，不回传明文；测试连接可直接使用未保存的地址与密钥，留空时自动复用已保存密钥。
                    </p>
                    {probe.error && (
                      <ErrorNote onClose={probe.reset}>{probe.error.message}</ErrorNote>
                    )}
                  </>
                }
                onChange={(next) => updateDraft({ apiKey: next })}
              />

              <CatalogLibrariesField
                libraries={draft.libraries}
                discovered={discovered}
                onToggle={toggleLibrary}
                onAdd={addLibrary}
              />

              <div className="grid gap-3 sm:grid-cols-2">
                <UnitField
                  label="列表超时（秒）"
                  unit="秒"
                  type="number"
                  min="0"
                  step="any"
                  value={draft.listTimeout}
                  onValueChange={(value) => updateDraft({ listTimeout: value })}
                  className="font-mono"
                />
                <UnitField
                  label="海报超时（秒）"
                  unit="秒"
                  type="number"
                  min="0"
                  step="any"
                  value={draft.posterTimeout}
                  onValueChange={(value) => updateDraft({ posterTimeout: value })}
                  className="font-mono"
                />
              </div>
            </>
          )}

          {saveErrorMessage && <ErrorNote onClose={clearErrors}>{saveErrorMessage}</ErrorNote>}

          <div className="flex justify-end">
            <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
              {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
              保存
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
