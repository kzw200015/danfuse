import { Fragment, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CopyIcon, SettingsIcon } from 'lucide-react'
import { toast } from 'sonner'

import { updateChConvert, type ChConvertMode } from '@/api/ch-convert'
import type { Settings, SourceAuth, SourceSettings } from '@/api/settings'
import BlockedWordsDialog from '@/components/BlockedWordsDialog'
import { ErrorNote } from '@/components/ErrorNote'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { useBlockedWords } from '@/hooks/use-blocked-words'
import { chConvertKeys, useChConvert } from '@/hooks/use-ch-convert'
import { useSettings } from '@/hooks/use-settings'
import { dandanUrl } from '@/lib/dandan-url'
import { formatSeconds } from '@/lib/time'

/** 目录源种类的显示名 */
const catalogSourceKinds: Record<string, string> = { jellyfin: 'Jellyfin' }

/**
 * 设置：内容少、很少看，放在顶栏右上角的弹出层里。屏蔽词以外都来自配置、只读；
 * 屏蔽词在弹出层里只显示条数，点"管理"关掉弹出层、打开管理的对话框。
 */
export default function SettingsPopover() {
  const [open, setOpen] = useState(false)
  const [managingBlockedWords, setManagingBlockedWords] = useState(false)
  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          render={<Button variant="ghost" size="icon-sm" aria-label="设置" title="设置" />}
        >
          <SettingsIcon />
        </PopoverTrigger>
        <PopoverContent
          align="end"
          className="max-h-[82dvh] w-[min(28rem,calc(100vw-1rem))] gap-3 overflow-y-auto"
        >
          <PopoverHeader>
            <PopoverTitle>设置</PopoverTitle>
            <PopoverDescription>
              屏蔽词与简繁转换立即生效；其余设置来自配置，只读，修改后重启服务生效
            </PopoverDescription>
          </PopoverHeader>
          <SettingsContent
            onManageBlockedWords={() => {
              setOpen(false)
              setManagingBlockedWords(true)
            }}
          />
        </PopoverContent>
      </Popover>
      <BlockedWordsDialog open={managingBlockedWords} onOpenChange={setManagingBlockedWords} />
    </>
  )
}

function SettingsContent({ onManageBlockedWords }: { onManageBlockedWords: () => void }) {
  const { data, error } = useSettings()
  if (error) return <ErrorNote>{error.message}</ErrorNote>
  if (!data) return <p className="text-xs text-muted-foreground">加载中…</p>
  return (
    <div className="grid gap-3">
      <section className="grid gap-1.5">
        <h3 className="text-sm font-medium">弹弹 API 地址</h3>
        <DandanUrl token={data.dandanplayToken} />
      </section>
      <Separator />
      <section className="grid gap-1.5">
        <h3 className="text-sm font-medium">目录源</h3>
        <CatalogSourceInfo settings={data} />
      </section>
      <Separator />
      <section className="grid gap-1.5">
        <h3 className="text-sm font-medium">弹幕源</h3>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
          <dt className="text-muted-foreground">定时拉取</dt>
          <dd>
            {data.scheduledFetch.window > 0
              ? `绑定建出后 ${formatSeconds(data.scheduledFetch.window)}内，每 ${formatSeconds(data.scheduledFetch.interval)}重新拉取一次`
              : '关闭'}
          </dd>
        </dl>
      </section>
      <Separator />
      <section className="grid gap-1.5">
        <h3 className="text-sm font-medium">屏蔽词</h3>
        <BlockedWordsSummary onManage={onManageBlockedWords} />
      </section>
      <Separator />
      <section className="grid gap-1.5">
        <h3 className="text-sm font-medium">简繁转换</h3>
        <ChConvertControl />
      </section>
      {data.sources.map((s) => (
        <Fragment key={s.id}>
          <Separator />
          <RemoteSourceSection source={s} />
        </Fragment>
      ))}
    </div>
  )
}

function formatSourceAuth(auth: SourceAuth): string {
  const status = auth.configured ? '已配置' : '未配置'
  return auth.detail ? `${status}，${auth.detail}` : status
}

function RemoteSourceSection({ source }: { source: SourceSettings }) {
  const caps = [
    source.capabilities.link && '单集链接',
    source.capabilities.collectionLink && '合集链接',
  ].filter((c): c is string => Boolean(c))

  return (
    <section aria-label={source.name} className="grid gap-1.5">
      <h3 className="text-sm font-medium">{source.name}</h3>
      {(caps.length > 0 || source.auth !== null) && (
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
          {caps.length > 0 && (
            <>
              <dt className="text-muted-foreground">支持</dt>
              <dd>{caps.join('、')}</dd>
            </>
          )}
          {source.auth !== null && (
            <>
              <dt className="text-muted-foreground">凭据</dt>
              <dd>{formatSourceAuth(source.auth)}</dd>
            </>
          )}
        </dl>
      )}
    </section>
  )
}

/** 屏蔽词的条数和"管理"按钮 */
function BlockedWordsSummary({ onManage }: { onManage: () => void }) {
  const { data, error } = useBlockedWords()
  return (
    <div className="grid gap-1.5">
      <div className="flex items-center gap-2 text-xs">
        <span className="flex-1">
          {data ? `${data.length} 条，` : ''}弹弹 API 输出弹幕时去掉正文命中的
        </span>
        <Button size="xs" variant="outline" onClick={onManage}>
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
  const [saveError, setSaveError] = useState<string | null>(null)
  const update = useMutation({
    mutationFn: (mode: ChConvertMode) => updateChConvert(mode),
    onMutate: () => setSaveError(null),
    onSuccess: (next) => {
      const label = chConvertOptions.find((o) => o.value === next.mode)?.label ?? ''
      toast.success(`简繁转换已改为${label}`)
      return queryClient.invalidateQueries({ queryKey: chConvertKeys.detail })
    },
    onError: (e: Error) => setSaveError(e.message),
  })

  return (
    <div className="grid gap-1.5">
      <div role="group" aria-label="简繁转换" className="flex flex-wrap gap-1.5">
        {chConvertOptions.map((opt) => {
          const selected = data?.mode === opt.value
          return (
            <Button
              key={opt.value}
              size="xs"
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
        决定；选其他项时强制覆盖客户端参数，仅转换字形，不影响已保存的弹幕和导出
      </p>
      {error && <ErrorNote>{error.message}</ErrorNote>}
      {saveError && <ErrorNote onClose={() => setSaveError(null)}>{saveError}</ErrorNote>}
    </div>
  )
}

/** 填进播放器的弹弹 API 地址，按当前打开管理界面的地址拼出 */
function DandanUrl({ token }: { token: string | null }) {
  const url = dandanUrl(location.origin, token)
  const [copyFailed, setCopyFailed] = useState(false)

  async function copy() {
    setCopyFailed(false)
    // 剪贴板只在 https 或 localhost 页面可用，通过 http 访问内网地址时 navigator.clipboard 不存在
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(url)
        toast.success('已复制弹弹 API 地址')
        return
      } catch {
        // 权限受限或拒绝时继续尝试降级复制
      }
    }
    if (fallbackCopyText(url)) {
      toast.success('已复制弹弹 API 地址')
      return
    }
    setCopyFailed(true)
  }

  return (
    <div className="grid gap-1.5">
      <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
        <code className="min-w-0 flex-1 rounded bg-muted px-2 py-1 font-mono text-xs break-all whitespace-normal select-all sm:truncate">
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

/** 非 HTTPS 局域网环境下用隐藏 textarea 尝试降级复制（兼容 iOS Safari 并恢复原焦点） */
function fallbackCopyText(text: string): boolean {
  if (typeof document === 'undefined' || typeof document.execCommand !== 'function') return false
  const prev = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '0'
  area.style.left = '0'
  area.style.opacity = '0'
  document.body.appendChild(area)
  area.focus({ preventScroll: true })
  area.select()
  area.setSelectionRange(0, text.length)
  try {
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    document.body.removeChild(area)
    prev?.focus({ preventScroll: true })
  }
}

function CatalogSourceInfo({ settings }: { settings: Settings }) {
  const source = settings.catalogSource
  if (!source) return <p className="text-xs text-muted-foreground">未配置目录源</p>
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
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
