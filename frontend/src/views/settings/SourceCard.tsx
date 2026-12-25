import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon, RefreshCwIcon } from 'lucide-react'
import { toast } from 'sonner'

import {
  checkSourceAuth,
  type Settings,
  type SourceAuth,
  type SourceSettings,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Tip } from '@/components/Tip'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Separator } from '@/components/ui/separator'
import { useElapsed } from '@/hooks/use-elapsed'
import { settingsKeys } from '@/hooks/use-settings'
import { formatAgo, formatDateTime } from '@/lib/time'
import { AnimekoSourceForm } from '@/views/settings/AnimekoSourceForm'
import { BahamutSourceForm } from '@/views/settings/BahamutSourceForm'
import { BilibiliSourceForm } from '@/views/settings/BilibiliSourceForm'
import { DandanplaySourceForm } from '@/views/settings/DandanplaySourceForm'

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

function renderSourceForm(source: SourceSettings) {
  switch (source.id) {
    case 'bilibili':
      return source.bilibili ? <BilibiliSourceForm config={source.bilibili} /> : null
    case 'bahamut':
      return source.bahamut ? <BahamutSourceForm config={source.bahamut} /> : null
    case 'animeko':
      return source.animeko ? <AnimekoSourceForm config={source.animeko} /> : null
    case 'dandanplay':
      return source.dandanplay ? <DandanplaySourceForm config={source.dandanplay} /> : null
    default:
      return null
  }
}

/** 单个远端弹幕源独立卡片：统一展示能力、凭据健康态与凭据检测，并按源分派渲染在线编辑表单 */
export function SourceCard({ source }: { source: SourceSettings }) {
  const queryClient = useQueryClient()
  const caps = [
    source.capabilities.link && '单集链接',
    source.capabilities.collectionLink && '合集链接',
    source.capabilities.search && '搜索',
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
    <Card size="sm" role="region" aria-label={source.name}>
      <CardHeader className="flex-row items-center justify-between gap-2 space-y-0">
        <CardTitle>{source.name}</CardTitle>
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
      </CardHeader>
      <CardContent className="grid gap-3">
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
                    <Tip content={formatDateTime(source.auth.checkedAt)}>
                      <span className="w-fit text-xs text-muted-foreground">
                        上次检测 {formatAgo(source.auth.checkedAt)}
                      </span>
                    </Tip>
                  )}
                </dd>
              </>
            )}
          </dl>
        )}
        {check.error && <ErrorNote onClose={check.reset}>{check.error.message}</ErrorNote>}
        {(() => {
          const form = renderSourceForm(source)
          if (!form) return null
          return (
            <>
              {(caps.length > 0 || source.auth !== null) && <Separator />}
              {form}
            </>
          )
        })()}
      </CardContent>
    </Card>
  )
}
