import type { Settings } from '@/api/settings'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { formatSeconds } from '@/lib/time'

const catalogSourceKinds: Record<string, string> = { jellyfin: 'Jellyfin' }

/** 目录源卡片（只读占位，后续由目录源在线编辑替换） */
export function CatalogSourceCard({ settings }: { settings: Settings }) {
  const source = settings.catalogSource

  return (
    <Card size="sm" role="region" aria-label="目录源">
      <CardHeader>
        <CardTitle>目录源</CardTitle>
      </CardHeader>
      <CardContent>
        {!source ? (
          <p className="text-sm text-muted-foreground">未配置目录源</p>
        ) : (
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
            <dt className="text-muted-foreground">API key</dt>
            <dd>{source.apiKeyConfigured ? '已配置' : '未配置'}</dd>
            <dt className="text-muted-foreground">列表超时</dt>
            <dd>{formatSeconds(source.listTimeout)}</dd>
            <dt className="text-muted-foreground">海报超时</dt>
            <dd>{formatSeconds(source.posterTimeout)}</dd>
          </dl>
        )}
      </CardContent>
    </Card>
  )
}
