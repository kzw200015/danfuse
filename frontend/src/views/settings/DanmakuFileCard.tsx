import type { FormEvent } from 'react'
import { Loader2Icon } from 'lucide-react'

import {
  updateDanmakuFileSettings,
  type DanmakuFileSettings,
  type Settings,
  type UpdateDanmakuFileInput,
} from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Separator } from '@/components/ui/separator'

import { CollapsibleSettingsCard } from './CollapsibleSettingsCard'
import { parsePositiveInt } from './form-utils'
import { UnitField } from './UnitField'
import { useSettingsForm } from './use-settings-form'

interface DraftLimits {
  maxFiles: string
  maxFileMb: string
  maxUploadMb: string
  seasonMaxFiles: string
  seasonMaxUploadMb: string
}

function toDraft(df: DanmakuFileSettings): DraftLimits {
  return {
    maxFiles: String(df.maxFiles),
    maxFileMb: String(df.maxFileMb),
    maxUploadMb: String(df.maxUploadMb),
    seasonMaxFiles: String(df.seasonMaxFiles),
    seasonMaxUploadMb: String(df.seasonMaxUploadMb),
  }
}

interface LimitFieldSpec {
  key: keyof DraftLimits
  label: string
  unit: string
}

const SINGLE_FIELDS: LimitFieldSpec[] = [
  { key: 'maxFiles', label: '单次最多文件数', unit: '份' },
  { key: 'maxFileMb', label: '单份文件上限', unit: 'MB' },
  { key: 'maxUploadMb', label: '单次合计上限', unit: 'MB' },
]

const SEASON_FIELDS: LimitFieldSpec[] = [
  { key: 'seasonMaxFiles', label: '按季最多文件数', unit: '份' },
  { key: 'seasonMaxUploadMb', label: '按季合计上限', unit: 'MB' },
]

const ALL_FIELDS: LimitFieldSpec[] = [...SINGLE_FIELDS, ...SEASON_FIELDS]

/** 弹幕文件上传上限调优卡片（默认折叠，支持五项上限在线编辑与独立保存） */
export function DanmakuFileCard({ settings }: { settings: Settings }) {
  const df = settings.danmakuFile
  const { draft, saved, updateDraft, errorMessage, setValidationError, clearErrors, save } =
    useSettingsForm<DanmakuFileSettings, DraftLimits, UpdateDanmakuFileInput>({
      server: df,
      toDraft,
      mutationFn: updateDanmakuFileSettings,
      selectServer: (next) => next.danmakuFile,
      successMessage: '弹幕文件上传上限已保存',
    })

  const dirty = ALL_FIELDS.some(({ key }) => draft[key] !== saved[key])
  const summary = `单次 ${df.maxFiles} 份 / ${df.maxUploadMb} MB`

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return

    const maxFiles = parsePositiveInt(draft.maxFiles)
    const maxFileMb = parsePositiveInt(draft.maxFileMb)
    const maxUploadMb = parsePositiveInt(draft.maxUploadMb)
    const seasonMaxFiles = parsePositiveInt(draft.seasonMaxFiles)
    const seasonMaxUploadMb = parsePositiveInt(draft.seasonMaxUploadMb)

    if (
      maxFiles === null ||
      maxFileMb === null ||
      maxUploadMb === null ||
      seasonMaxFiles === null ||
      seasonMaxUploadMb === null
    ) {
      setValidationError('各项上传上限必须为大于等于 1 的整数')
      return
    }

    setValidationError(null)
    save.mutate({
      maxFiles,
      maxFileMb,
      maxUploadMb,
      seasonMaxFiles,
      seasonMaxUploadMb,
    })
  }

  function renderFields(fields: LimitFieldSpec[]) {
    return (
      <div className="grid gap-3 sm:grid-cols-3">
        {fields.map(({ key, label, unit }) => (
          <UnitField
            key={key}
            label={label}
            unit={unit}
            type="text"
            inputMode="numeric"
            value={draft[key]}
            onValueChange={(value) => updateDraft({ [key]: value })}
            className="font-mono"
            labelClassName="text-xs text-muted-foreground"
            inputRowClassName="gap-1.5"
          />
        ))}
      </div>
    )
  }

  return (
    <CollapsibleSettingsCard title="弹幕文件上传上限" summary={summary}>
      <form className="grid gap-4" noValidate onSubmit={handleSubmit}>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
          <dt className="text-muted-foreground">支持扩展名</dt>
          <dd className="font-mono">{df.extensions.join(' ')}</dd>
        </dl>

        <Separator />

        <div className="grid gap-2">
          <h3 className="text-sm font-medium">单集上传</h3>
          {renderFields(SINGLE_FIELDS)}
        </div>

        <div className="grid gap-2">
          <h3 className="text-sm font-medium">按季上传（文件夹）</h3>
          {renderFields(SEASON_FIELDS)}
          <p className="text-xs text-muted-foreground">
            按季上传的单份文件上限沿用「单份文件上限」；保存后单集上传、追加文件与文件夹季绑定立即按新上限校验。
          </p>
        </div>

        {errorMessage && <ErrorNote onClose={clearErrors}>{errorMessage}</ErrorNote>}

        <div className="flex justify-end">
          <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
            {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
            保存
          </Button>
        </div>
      </form>
    </CollapsibleSettingsCard>
  )
}
