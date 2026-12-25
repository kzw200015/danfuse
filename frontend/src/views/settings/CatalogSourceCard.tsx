import { useId, useState, type FormEvent, type KeyboardEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon, PlugZapIcon, PlusIcon, XIcon } from 'lucide-react'
import { toast } from 'sonner'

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
import { settingsKeys } from '@/hooks/use-settings'

const DEFAULT_LIST_TIMEOUT = 120
const DEFAULT_POSTER_TIMEOUT = 30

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
  apiKeyInput: string
  apiKeyCleared: boolean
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
      apiKeyInput: '',
      apiKeyCleared: false,
      libraries: [],
      listTimeout: String(DEFAULT_LIST_TIMEOUT),
      posterTimeout: String(DEFAULT_POSTER_TIMEOUT),
    }
  }
  return {
    enabled: true,
    url: source.url,
    publicUrl: source.publicUrl,
    apiKeyInput: '',
    apiKeyCleared: false,
    libraries: [...source.libraries],
    listTimeout: String(source.listTimeout),
    posterTimeout: String(source.posterTimeout),
  }
}

function sourceSnapshotKey(source: CatalogSourceSettings | null): string {
  return JSON.stringify(source)
}

function sameList(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((item, i) => item === b[i])
}

function parsePositiveSeconds(raw: string): number | null {
  const trimmed = raw.trim()
  if (trimmed === '') return null
  const num = Number(trimmed)
  if (!Number.isFinite(num) || num <= 0) return null
  return num
}

function libraryTypeLabel(lib: CatalogSourceLibrary): string {
  const mapped = collectionTypeLabels[lib.collectionType]
  if (mapped) return mapped
  return lib.collectionType || '混合'
}

/** 目录源（Jellyfin）在线配置、连接测试与独立保存卡片 */
export function CatalogSourceCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const enableId = useId()
  const urlId = useId()
  const publicUrlId = useId()
  const apiKeyId = useId()
  const manualLibId = useId()
  const listTimeoutId = useId()
  const posterTimeoutId = useId()

  const saved = settings.catalogSource
  const snapshotKey = sourceSnapshotKey(saved)

  const [prevKey, setPrevKey] = useState(snapshotKey)
  const [draft, setDraft] = useState<CatalogSourceDraft>(() => draftFromSettings(saved))
  const [manualLibrary, setManualLibrary] = useState('')
  const [discovered, setDiscovered] = useState<CatalogSourceLibrary[] | null>(null)
  const [validationError, setValidationError] = useState<string | null>(null)

  if (snapshotKey !== prevKey) {
    setPrevKey(snapshotKey)
    setDraft(draftFromSettings(saved))
    setValidationError(null)
  }

  const save = useMutation({
    mutationFn: (payload: UpdateCatalogSourceRequest) => updateCatalogSourceSettings(payload),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      // 同步失效剧列表与已加载的剧详情，切回目录页立即刷新跳回 Jellyfin 的外链
      void queryClient.invalidateQueries({ queryKey: seriesKeys.list })
      setPrevKey(sourceSnapshotKey(next.catalogSource))
      setDraft(draftFromSettings(next.catalogSource))
      setValidationError(null)
      toast.success(next.catalogSource ? '目录源已保存' : '已停用目录源')
    },
  })

  const probe = useMutation({
    mutationFn: (payload: TestCatalogSourceRequest) => testCatalogSource(payload),
    onSuccess: (res) => {
      setDiscovered(res.libraries)
    },
  })

  const probeElapsed = useElapsed(probe.isPending)

  const savedEnabled = saved !== null
  const hasSavedApiKey = Boolean(saved?.apiKeyConfigured)

  const dirty =
    draft.enabled !== savedEnabled ||
    (draft.enabled &&
      (!saved ||
        draft.url !== saved.url ||
        draft.publicUrl !== saved.publicUrl ||
        draft.apiKeyInput.trim() !== '' ||
        draft.apiKeyCleared ||
        !sameList(draft.libraries, saved.libraries) ||
        draft.listTimeout !== String(saved.listTimeout) ||
        draft.posterTimeout !== String(saved.posterTimeout)))

  function clearSaveErrors() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function updateDraft(patch: Partial<CatalogSourceDraft>) {
    setDraft((prev) => ({ ...prev, ...patch }))
    clearSaveErrors()
  }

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
    clearSaveErrors()
  }

  function addManualLibrary() {
    const name = manualLibrary.trim()
    if (!name) return
    setManualLibrary('')
    if (!draft.libraries.includes(name)) {
      updateDraft({ libraries: [...draft.libraries, name] })
    }
  }

  function handleManualLibraryKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Enter') {
      e.preventDefault()
      addManualLibrary()
    }
  }

  function handleTestConnection() {
    if (probe.isPending) return
    probe.reset()
    const payload: TestCatalogSourceRequest = {
      kind: 'jellyfin',
      url: draft.url.trim(),
    }
    const trimmedKey = draft.apiKeyInput.trim()
    if (trimmedKey !== '') {
      payload.apiKey = trimmedKey
    } else if (draft.apiKeyCleared) {
      payload.apiKey = ''
    }
    const timeoutSec = parsePositiveSeconds(draft.listTimeout)
    if (timeoutSec !== null) {
      payload.listTimeout = timeoutSec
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

    const listTimeout = parsePositiveSeconds(draft.listTimeout)
    if (listTimeout === null) {
      setValidationError('列表超时必须为大于 0 的数字')
      return
    }
    const posterTimeout = parsePositiveSeconds(draft.posterTimeout)
    if (posterTimeout === null) {
      setValidationError('海报超时必须为大于 0 的数字')
      return
    }

    const payload: UpdateCatalogSourceRequest = {
      kind: 'jellyfin',
      url: draft.url.trim(),
      publicUrl: draft.publicUrl.trim(),
      libraries: draft.libraries,
      listTimeout,
      posterTimeout,
    }
    const trimmedKey = draft.apiKeyInput.trim()
    if (trimmedKey !== '') {
      payload.apiKey = trimmedKey
    } else if (draft.apiKeyCleared) {
      payload.apiKey = ''
    }
    save.mutate(payload)
  }

  const saveErrorMessage = validationError ?? save.error?.message ?? null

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

              <div className="grid gap-1.5">
                <div className="flex items-center justify-between gap-2">
                  <label htmlFor={apiKeyId} className="text-sm font-medium">
                    API Key
                  </label>
                  {hasSavedApiKey && !draft.apiKeyCleared && (
                    <Badge variant="secondary">已配置</Badge>
                  )}
                  {hasSavedApiKey && draft.apiKeyCleared && (
                    <Badge variant="outline">已标记清除</Badge>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    id={apiKeyId}
                    type="password"
                    autoComplete="off"
                    value={draft.apiKeyInput}
                    onChange={(e) =>
                      updateDraft({
                        apiKeyInput: e.target.value,
                        apiKeyCleared: e.target.value.trim() !== '' ? false : draft.apiKeyCleared,
                      })
                    }
                    placeholder={
                      hasSavedApiKey
                        ? draft.apiKeyCleared
                          ? '已标记清除，请输入新的 API Key'
                          : '已配置，留空保持不变'
                        : '请输入 Jellyfin API Key'
                    }
                    className="min-w-0 flex-1 font-mono"
                  />
                  {hasSavedApiKey && !draft.apiKeyCleared && draft.apiKeyInput === '' && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={save.isPending}
                      onClick={() => updateDraft({ apiKeyCleared: true, apiKeyInput: '' })}
                    >
                      清除
                    </Button>
                  )}
                  {hasSavedApiKey && draft.apiKeyCleared && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={save.isPending}
                      onClick={() => updateDraft({ apiKeyCleared: false })}
                    >
                      撤销
                    </Button>
                  )}
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={probe.isPending || draft.url.trim() === ''}
                    onClick={handleTestConnection}
                  >
                    {probe.isPending ? (
                      <Loader2Icon className="size-3.5 animate-spin" />
                    ) : (
                      <PlugZapIcon className="size-3.5" />
                    )}
                    {probe.isPending
                      ? probeElapsed > 0
                        ? `测试中 ${probeElapsed}s`
                        : '测试中…'
                      : '测试连接'}
                  </Button>
                </div>
                <p className="text-xs text-muted-foreground">
                  仅作为请求头发送，不回传明文；测试连接可直接使用未保存的地址与密钥，留空时自动复用已保存密钥。
                </p>
                {probe.error && <ErrorNote onClose={probe.reset}>{probe.error.message}</ErrorNote>}
              </div>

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
                        const checked = draft.libraries.includes(lib.name)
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
                              onCheckedChange={(next) => toggleLibrary(lib.name, next === true)}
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
                {draft.libraries.length === 0 ? (
                  <p className="text-xs text-muted-foreground">
                    尚未选择媒体库，可点击「测试连接」勾选或在下方手动添加。
                  </p>
                ) : (
                  <div className="flex flex-wrap gap-1.5">
                    {draft.libraries.map((name) => (
                      <Badge key={name} variant="secondary" className="gap-1 pr-1">
                        <span>{name}</span>
                        <button
                          type="button"
                          aria-label={`移除媒体库 ${name}`}
                          className="rounded-full p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
                          onClick={() => toggleLibrary(name, false)}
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
                    onKeyDown={handleManualLibraryKeyDown}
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

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <label htmlFor={listTimeoutId} className="text-sm font-medium">
                    列表超时（秒）
                  </label>
                  <div className="flex items-center gap-2">
                    <Input
                      id={listTimeoutId}
                      type="number"
                      min="0"
                      step="any"
                      value={draft.listTimeout}
                      onChange={(e) => updateDraft({ listTimeout: e.target.value })}
                      className="min-w-0 flex-1 font-mono"
                    />
                    <span className="text-xs text-muted-foreground">秒</span>
                  </div>
                </div>
                <div className="grid gap-1.5">
                  <label htmlFor={posterTimeoutId} className="text-sm font-medium">
                    海报超时（秒）
                  </label>
                  <div className="flex items-center gap-2">
                    <Input
                      id={posterTimeoutId}
                      type="number"
                      min="0"
                      step="any"
                      value={draft.posterTimeout}
                      onChange={(e) => updateDraft({ posterTimeout: e.target.value })}
                      className="min-w-0 flex-1 font-mono"
                    />
                    <span className="text-xs text-muted-foreground">秒</span>
                  </div>
                </div>
              </div>
            </>
          )}

          {saveErrorMessage && (
            <ErrorNote
              onClose={() => {
                setValidationError(null)
                save.reset()
              }}
            >
              {saveErrorMessage}
            </ErrorNote>
          )}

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
