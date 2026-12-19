import { Fragment, useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CopyIcon, Loader2Icon, MonitorIcon, MoonIcon, RefreshCwIcon, SunIcon } from 'lucide-react'
import { toast } from 'sonner'

import { updateChConvert, type ChConvertMode } from '@/api/ch-convert'
import {
  checkSourceAuth,
  type Settings,
  type SourceAuth,
  type SourceSettings,
} from '@/api/settings'
import BlockedWordsDialog from '@/components/BlockedWordsDialog'
import { ErrorNote } from '@/components/ErrorNote'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Separator } from '@/components/ui/separator'
import { useBlockedWords } from '@/hooks/use-blocked-words'
import { chConvertKeys, useChConvert } from '@/hooks/use-ch-convert'
import { useElapsed } from '@/hooks/use-elapsed'
import { useBelowBreakpoint } from '@/hooks/use-media-query'
import { settingsKeys, useSettings } from '@/hooks/use-settings'
import { copyText } from '@/lib/clipboard'
import { dandanUrl } from '@/lib/dandan-url'
import { scheduledFetchRuleText } from '@/lib/follow'
import { formatAgo, formatDateTime, formatSeconds } from '@/lib/time'
import { useThemeStore } from '@/stores/theme'

/** 目录源种类的显示名 */
const catalogSourceKinds: Record<string, string> = { jellyfin: 'Jellyfin' }

const SETTINGS_DESCRIPTION =
  '外观、屏蔽词与简繁转换立即生效；其余设置来自配置，只读，修改后重启服务生效'

export default function SettingsView() {
  const queryClient = useQueryClient()
  const isMobile = useBelowBreakpoint('md')
  const [managingBlockedWords, setManagingBlockedWords] = useState(false)
  const { data, error } = useSettings()

  useEffect(() => {
    // 进入设置页时刷新一次设置，以获取运行期自动标记的源凭据健康状态
    void queryClient.invalidateQueries({ queryKey: settingsKeys.detail })
  }, [queryClient])

  return (
    <>
      {isMobile && (
        <div className="sticky top-0 z-20 border-b bg-background/95 px-4 pt-[env(safe-area-inset-top)] backdrop-blur supports-[backdrop-filter]:bg-background/80">
          <div className="flex h-12 items-center">
            <h1 className="text-base font-semibold">设置</h1>
          </div>
        </div>
      )}

      <div className="mx-auto grid max-w-3xl gap-4 px-4 py-4 md:gap-5 md:p-5">
        <div className="grid gap-1">
          {!isMobile && <h1 className="text-lg font-semibold">设置</h1>}
          <p className="text-sm text-muted-foreground">{SETTINGS_DESCRIPTION}</p>
        </div>

        <Card size="sm">
          <CardHeader>
            <CardTitle>外观</CardTitle>
          </CardHeader>
          <CardContent>
            <ThemeControl />
          </CardContent>
        </Card>

        {error ? (
          <ErrorNote>{error.message}</ErrorNote>
        ) : !data ? (
          <p className="text-sm text-muted-foreground">加载中…</p>
        ) : (
          <>
            <Card size="sm">
              <CardHeader>
                <CardTitle>弹弹 API</CardTitle>
              </CardHeader>
              <CardContent className="grid gap-4">
                <section className="grid gap-1.5">
                  <h2 className="text-sm font-medium">弹弹 API 地址</h2>
                  <DandanUrl token={data.dandanplayToken} />
                </section>
                <Separator />
                <section className="grid gap-1.5">
                  <h2 className="text-sm font-medium">简繁转换</h2>
                  <ChConvertControl />
                </section>
                <Separator />
                {/* 暂保留原有屏蔽词管理入口，后续阶段迁移至独立「屏蔽词」一级页面后移除 */}
                <section className="grid gap-1.5">
                  <h2 className="text-sm font-medium">屏蔽词</h2>
                  <BlockedWordsSummary onManage={() => setManagingBlockedWords(true)} />
                </section>
              </CardContent>
            </Card>

            <Card size="sm">
              <CardHeader>
                <CardTitle>目录源</CardTitle>
              </CardHeader>
              <CardContent>
                <CatalogSourceInfo settings={data} />
              </CardContent>
            </Card>

            <Card size="sm">
              <CardHeader>
                <CardTitle>弹幕源</CardTitle>
              </CardHeader>
              <CardContent className="grid gap-4">
                <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
                  <dt className="text-muted-foreground">定时拉取</dt>
                  <dd>{scheduledFetchRuleText(data.scheduledFetch)}</dd>
                </dl>
                {data.sources.map((source) => (
                  <Fragment key={source.id}>
                    <Separator />
                    <RemoteSourceSection source={source} />
                  </Fragment>
                ))}
              </CardContent>
            </Card>
          </>
        )}
      </div>

      <BlockedWordsDialog open={managingBlockedWords} onOpenChange={setManagingBlockedWords} />
    </>
  )
}

const themeOptions = [
  { value: 'light', label: '浅色', icon: SunIcon },
  { value: 'dark', label: '深色', icon: MoonIcon },
  { value: 'system', label: '跟随系统', icon: MonitorIcon },
] as const

function ThemeControl() {
  const theme = useThemeStore((s) => s.theme)
  const setTheme = useThemeStore((s) => s.setTheme)
  return (
    <div role="group" aria-label="外观主题" className="flex flex-wrap gap-2">
      {themeOptions.map((opt) => {
        const Icon = opt.icon
        const selected = theme === opt.value
        return (
          <Button
            key={opt.value}
            size="sm"
            variant={selected ? 'secondary' : 'outline'}
            aria-pressed={selected}
            onClick={() => setTheme(opt.value)}
          >
            <Icon className="size-3.5" />
            {opt.label}
          </Button>
        )
      })}
    </div>
  )
}

function formatSourceAuth(auth: SourceAuth): string {
  const status = auth.configured ? '已配置' : '未配置'
  return auth.detail ? `${status}，${auth.detail}` : status
}

function AuthHealthBadge({ auth }: { auth: SourceAuth }) {
  if (!auth.configured || !auth.health) return null
  if (auth.health === 'valid') {
    return (
      <Badge
        variant="outline"
        className="border-emerald-600/30 text-emerald-700 dark:text-emerald-400"
      >
        有效
      </Badge>
    )
  }
  return <Badge variant="destructive">疑似失效</Badge>
}

function RemoteSourceSection({ source }: { source: SourceSettings }) {
  const queryClient = useQueryClient()
  const caps = [
    source.capabilities.link && '单集链接',
    source.capabilities.collectionLink && '合集链接',
  ].filter((c): c is string => Boolean(c))

  const check = useMutation({
    mutationFn: () => checkSourceAuth(source.id),
    onSuccess: (nextAuth) => {
      queryClient.setQueryData<Settings | undefined>(settingsKeys.detail, (prev) => {
        if (!prev) return prev
        return {
          ...prev,
          sources: prev.sources.map((s) => (s.id === source.id ? { ...s, auth: nextAuth } : s)),
        }
      })
      if (nextAuth.health === 'valid') {
        toast.success(`${source.name}凭据有效`)
      } else if (nextAuth.health === 'invalid') {
        toast.error(nextAuth.detail || `${source.name}凭据已失效`)
      } else {
        toast.info(nextAuth.detail || '已完成检测')
      }
    },
  })
  const checkElapsed = useElapsed(check.isPending)

  return (
    <section aria-label={source.name} className="grid gap-2">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{source.name}</h3>
        {source.auth?.configured && source.auth.checkable && (
          <Button
            size="sm"
            variant="outline"
            disabled={check.isPending}
            onClick={() => check.mutate()}
          >
            {check.isPending ? (
              <Loader2Icon className="size-3.5 animate-spin" />
            ) : (
              <RefreshCwIcon className="size-3.5" />
            )}
            {check.isPending && checkElapsed ? `检测中 ${checkElapsed}` : '检测凭据'}
          </Button>
        )}
      </div>
      {(caps.length > 0 || source.auth !== null) && (
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
          {caps.length > 0 && (
            <>
              <dt className="text-muted-foreground">支持</dt>
              <dd>{caps.join('、')}</dd>
            </>
          )}
          {source.auth !== null && (
            <>
              <dt className="text-muted-foreground">凭据</dt>
              <dd className="grid gap-1">
                <span className="flex flex-wrap items-center gap-1.5">
                  <AuthHealthBadge auth={source.auth} />
                  <span>{formatSourceAuth(source.auth)}</span>
                </span>
                {source.auth.checkedAt && (
                  <span
                    className="text-xs text-muted-foreground"
                    title={formatDateTime(source.auth.checkedAt)}
                  >
                    上次检测 {formatAgo(source.auth.checkedAt)}
                  </span>
                )}
              </dd>
            </>
          )}
        </dl>
      )}
      {check.error && <ErrorNote onClose={check.reset}>{check.error.message}</ErrorNote>}
    </section>
  )
}

/** 屏蔽词的条数和"管理"按钮 */
function BlockedWordsSummary({ onManage }: { onManage: () => void }) {
  const { data, error } = useBlockedWords()
  return (
    <div className="grid gap-1.5">
      <div className="flex items-center gap-2 text-sm">
        <span className="flex-1 text-muted-foreground">
          {data ? `${data.length} 条，` : ''}弹弹 API 输出弹幕时去掉正文命中的
        </span>
        <Button size="sm" variant="outline" onClick={onManage}>
          管理
        </Button>
      </div>
      {error && <ErrorNote>{error.message}</ErrorNote>}
    </div>
  )
}

const chConvertOptions: { value: ChConvertMode; label: string }[] = [
  { value: 'follow', label: '遵循客户端' },
  { value: 'none', label: '不转换' },
  { value: 'simplified', label: '转简体' },
  { value: 'traditional', label: '转繁体' },
]

/** 弹弹 API 简繁转换策略设置，改完立即生效 */
function ChConvertControl() {
  const queryClient = useQueryClient()
  const { data, error } = useChConvert()
  const update = useMutation({
    mutationFn: (mode: ChConvertMode) => updateChConvert(mode),
    onSuccess: (next) => {
      const label = chConvertOptions.find((o) => o.value === next.mode)?.label ?? ''
      toast.success(`简繁转换已改为${label}`)
      return queryClient.invalidateQueries({ queryKey: chConvertKeys.detail })
    },
  })

  return (
    <div className="grid gap-2">
      <div role="group" aria-label="简繁转换" className="flex flex-wrap gap-2">
        {chConvertOptions.map((opt) => {
          const selected = data?.mode === opt.value
          return (
            <Button
              key={opt.value}
              size="sm"
              variant={selected ? 'secondary' : 'outline'}
              aria-pressed={selected}
              disabled={!data || update.isPending}
              onClick={() => {
                if (!selected) update.mutate(opt.value)
              }}
            >
              {opt.label}
            </Button>
          )
        })}
      </div>
      <p className="text-xs text-muted-foreground">
        遵循客户端时按请求参数 chConvert
        决定；选其他项时强制覆盖客户端参数并作用于合并导出，仅转换字形，不影响已保存的弹幕与原始导出
      </p>
      {error && <ErrorNote>{error.message}</ErrorNote>}
      {update.error && <ErrorNote onClose={update.reset}>{update.error.message}</ErrorNote>}
    </div>
  )
}

/** 填进播放器的弹弹 API 地址，按当前打开管理界面的地址拼出 */
function DandanUrl({ token }: { token: string | null }) {
  const url = dandanUrl(location.origin, token)
  const [copyFailed, setCopyFailed] = useState(false)

  async function copy() {
    setCopyFailed(false)
    if (await copyText(url)) {
      toast.success('已复制弹弹 API 地址')
      return
    }
    setCopyFailed(true)
  }

  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
        <code className="min-w-0 flex-1 rounded bg-muted px-2.5 py-1.5 font-mono text-xs break-all whitespace-normal select-all sm:truncate">
          {url}
        </code>
        <Button size="sm" variant="outline" onClick={copy}>
          <CopyIcon />
          复制
        </Button>
      </div>
      {copyFailed && (
        <ErrorNote onClose={() => setCopyFailed(false)}>
          浏览器不允许这个页面写剪贴板，请点一下地址选中后手动复制
        </ErrorNote>
      )}
      <p className="text-xs text-muted-foreground">
        填进 jellyfin-danmaku 插件或播放器的自定义弹幕 API，它们会在后面拼
        /api/v2。通过反向代理访问时，把前半段换成反代的地址。
      </p>
    </div>
  )
}

function CatalogSourceInfo({ settings }: { settings: Settings }) {
  const source = settings.catalogSource
  if (!source) return <p className="text-sm text-muted-foreground">未配置目录源</p>
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
      <dt className="text-muted-foreground">种类</dt>
      <dd>{catalogSourceKinds[source.kind] ?? source.kind}</dd>
      <dt className="text-muted-foreground">接口地址</dt>
      <dd className="font-mono break-all">{source.url}</dd>
      <dt className="text-muted-foreground">公网地址</dt>
      <dd className={source.publicUrl ? 'font-mono break-all' : undefined}>
        {source.publicUrl || '未配置，访问时使用接口地址'}
      </dd>
      <dt className="text-muted-foreground">媒体库</dt>
      <dd className="flex flex-wrap gap-1">
        {source.libraries.map((name) => (
          <Badge key={name} variant="secondary">
            {name}
          </Badge>
        ))}
      </dd>
      <dt className="text-muted-foreground">定时同步</dt>
      <dd>{settings.syncInterval > 0 ? `每 ${formatSeconds(settings.syncInterval)}` : '关闭'}</dd>
      <dt className="text-muted-foreground">API key</dt>
      <dd>已配置</dd>
    </dl>
  )
}
