import type { Settings } from '@/api/settings'
import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'

/** 弹幕文件上传上限调优卡片（默认折叠；只读占位，后续由上传上限在线编辑替换） */
export function DanmakuFileCard({ settings }: { settings: Settings }) {
  const df = settings.danmakuFile
  const summary = `单次 ${df.maxFiles} 份 / ${df.maxUploadMb} MB`

  return (
    <CollapsibleSettingsCard title="弹幕文件上传上限" summary={summary}>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
        <dt className="text-muted-foreground">支持扩展名</dt>
        <dd className="font-mono">{df.extensions.join(' ')}</dd>
        <dt className="text-muted-foreground">单次最多文件数</dt>
        <dd>{df.maxFiles} 份</dd>
        <dt className="text-muted-foreground">单份文件上限</dt>
        <dd>{df.maxFileMb} MB</dd>
        <dt className="text-muted-foreground">单次合计上限</dt>
        <dd>{df.maxUploadMb} MB</dd>
        <dt className="text-muted-foreground">按季最多文件数</dt>
        <dd>{df.seasonMaxFiles} 份</dd>
        <dt className="text-muted-foreground">按季合计上限</dt>
        <dd>{df.seasonMaxUploadMb} MB</dd>
      </dl>
    </CollapsibleSettingsCard>
  )
}
