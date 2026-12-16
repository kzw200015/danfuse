import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { FolderOpenIcon, Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import {
  createFolder,
  previewFolderEdit,
  previewNewFolder,
  saveFolder,
  type EntryHashes,
  type EpisodeRuleForm,
  type FolderPreviewForm,
  type FolderSeasonBinding,
  type PickedFolder,
} from '@/api/season-bindings'
import { ErrorNote } from '@/components/ErrorNote'
import { InfoTip } from '@/components/InfoTip'
import { Progress } from '@/components/ui/progress'
import { useElapsed } from '@/hooks/use-elapsed'
import {
  seasonBindingKeys,
  useSeasonBindingPreview,
  useWatchSeasonBinding,
} from '@/hooks/use-season-bindings'
import { danmakuFileExtensions, useSettings } from '@/hooks/use-settings'
import { cn } from '@/lib/utils'

import { defaultRules, savedRules } from './season-binding'
import { groupFolderFiles, hashEntries, type UploadEntry } from './season-upload'
import { AddFormFrame, PreviewSection, RuleFields, useRuleDraft } from './SeasonBindingFormParts'
import { FormFrame, takeFiles } from './shared'

/**
 * 季面板上"上传弹幕文件夹"展开的表单：选文件夹（每个子目录或顶层的每份弹幕文件是一个条目），按集号规则、集号对应
 * 看保存后的结果，上传后当场建出各集的绑定，要么全部成功，要么什么都不保存
 */
export function AddFolderForm({ seasonId, onClose }: { seasonId: number; onClose: () => void }) {
  return (
    <AddFormFrame label="上传弹幕文件夹" onClose={onClose}>
      {(patterns) => (
        <FolderFormBody
          target={{ kind: 'add', seasonId }}
          initialRules={defaultRules(patterns)}
          onClose={onClose}
        />
      )}
    </AddFormFrame>
  )
}

/**
 * 文件夹的季绑定卡片里的编辑：预填保存的集号规则、集号对应，打开就按保存的条目预览。
 * 可以换文件夹（名称和文件都没变的条目沿用原来的绑定），不换就只改集号规则、集号对应；没改也能保存
 */
export function EditFolderForm({
  binding,
  onClose,
}: {
  binding: FolderSeasonBinding
  onClose: () => void
}) {
  return (
    <FormFrame label={`编辑「${binding.title}」`}>
      <FolderFormBody
        target={{ kind: 'edit', binding }}
        initialRules={savedRules(binding)}
        onClose={onClose}
      />
    </FormFrame>
  )
}

type FolderTarget =
  | { kind: 'add'; seasonId: number }
  | { kind: 'edit'; binding: FolderSeasonBinding }

/** 选好的文件夹：分好的条目与各份文件的哈希（预览时代替文件本身） */
interface Picked {
  folder: string
  entries: UploadEntry[]
  ignored: number
  hashes: EntryHashes[]
}

type FolderPreviewInput =
  | { mode: 'add'; seasonId: number; form: EpisodeRuleForm & PickedFolder }
  | { mode: 'edit'; bindingId: number; form: FolderPreviewForm }

type FolderSaveInput =
  | { mode: 'add'; seasonId: number; files: File[]; rules: EpisodeRuleForm }
  | { mode: 'edit'; bindingId: number; files: File[] | null; rules: EpisodeRuleForm }

/** 表单从上到下：选文件夹、集号规则、集号对应、预览、保存。集号规则、集号对应改了之后约 0.6 秒自动重新预览 */
function FolderFormBody({
  target,
  initialRules,
  onClose,
}: {
  target: FolderTarget
  initialRules: EpisodeRuleForm
  onClose: () => void
}) {
  const { data: settings } = useSettings()
  const extensions = danmakuFileExtensions(settings)
  const [picked, setPicked] = useState<Picked | null>(null)
  const [pickError, setPickError] = useState<string | null>(null)
  // 正在计算选好的文件的哈希（本地计算，不是请求）；计算期间不能再选
  const [hashing, setHashing] = useState(false)
  const [hashProgress, setHashProgress] = useState<{ done: number; total: number } | null>(null)
  const rules = useRuleDraft(initialRules)

  let previewInput: FolderPreviewInput | null = null
  if (rules.form) {
    if (target.kind === 'add') {
      if (picked) {
        previewInput = {
          mode: 'add',
          seasonId: target.seasonId,
          form: { ...rules.form, folder: picked.folder, entries: picked.hashes },
        }
      }
    } else {
      previewInput = {
        mode: 'edit',
        bindingId: target.binding.id,
        form: picked
          ? { ...rules.form, folder: picked.folder, entries: picked.hashes }
          : rules.form,
      }
    }
  }

  const previewKey =
    target.kind === 'edit'
      ? seasonBindingKeys.preview('folder', target.binding.id)
      : seasonBindingKeys.preview('new-folder', target.seasonId)
  const result = useSeasonBindingPreview(
    previewKey,
    (input) =>
      input.mode === 'edit'
        ? previewFolderEdit(input.bindingId, input.form)
        : previewNewFolder(input.seasonId, input.form),
    previewInput,
  )

  // 上传的进度（整数百分比，同一个百分比不重复渲染），上传完是"正在保存"
  const [progress, setProgress] = useState(0)
  const watch = useWatchSeasonBinding()
  const save = useMutation({
    mutationFn: (input: FolderSaveInput) => {
      const onProgress = (p: number) => setProgress(Math.floor(p * 100))
      return input.mode === 'edit'
        ? saveFolder(input.bindingId, input.files, input.rules, onProgress)
        : createFolder(input.seasonId, input.files, input.rules, onProgress)
    },
    onMutate: () => setProgress(0),
    onSuccess: (detail) => {
      toast.success(
        target.kind === 'edit'
          ? `已保存「${detail.title}」`
          : `已上传「${detail.title}」，建出 ${detail.bindingCount} 个绑定`,
      )
      onClose()
      // 当场建出了各集的绑定：剧详情随之重新加载
      return watch(detail)
    },
  })
  const uploading = save.isPending && picked !== null

  async function pick(files: File[]) {
    if (files.length === 0) return
    setPicked(null)
    const grouped = groupFolderFiles(files, extensions)
    if (!grouped.ok) {
      setPickError(grouped.error)
      return
    }
    setPickError(null)
    setHashing(true)
    const totalFiles = grouped.entries.reduce((sum, e) => sum + e.files.length, 0)
    setHashProgress({ done: 0, total: totalFiles })
    try {
      const { folder, entries, ignored } = grouped
      const hashes = await hashEntries(entries, (done, total) => setHashProgress({ done, total }))
      setPicked({ folder, entries, ignored, hashes })
    } catch (e) {
      setPickError(e instanceof Error ? e.message : String(e))
    } finally {
      setHashing(false)
      setHashProgress(null)
    }
  }

  function handleSave() {
    if (!rules.form) return
    const files = picked && picked.entries.flatMap((e) => e.files)
    if (target.kind === 'edit') {
      save.mutate({ mode: 'edit', bindingId: target.binding.id, files, rules: rules.form })
    } else if (files) {
      save.mutate({ mode: 'add', seasonId: target.seasonId, files, rules: rules.form })
    }
  }

  const busy = hashing || save.isPending
  return (
    <>
      <div className="grid gap-1">
        <div className="flex flex-wrap items-center gap-2">
          <label
            className={cn(
              'inline-flex cursor-pointer items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-sm hover:bg-muted/50 coarse:min-h-9',
              busy && 'cursor-default opacity-50',
            )}
          >
            {hashing ? (
              <Loader2Icon className="size-4 animate-spin" />
            ) : (
              <FolderOpenIcon className="size-4" />
            )}
            {target.kind === 'edit' ? '换文件夹（不换就只改集号规则、集号对应）' : '选择文件夹'}
            <input
              type="file"
              multiple
              className="sr-only"
              aria-label="选择弹幕文件夹"
              // React 的类型里没有 webkitdirectory：选文件夹，文件带着相对路径（webkitRelativePath）
              {...{ webkitdirectory: '' }}
              disabled={busy}
              onChange={(e) => void pick(takeFiles(e.target))}
            />
          </label>
          <InfoTip
            label="文件夹结构说明"
            content="支持最多两层结构：顶层直接放弹幕文件（每份文件对应一个条目），或每个一级子目录放同一集的多份弹幕文件（子目录名为条目名）；不支持的扩展名自动忽略，不支持三级及以上子目录。"
          />
          {hashing && (
            <span className="text-xs text-muted-foreground tabular-nums">
              {hashProgress
                ? `校验中 ${hashProgress.done}/${hashProgress.total}…`
                : '正在计算文件哈希…'}
            </span>
          )}
          {picked && (
            <span className="text-xs">
              已选：{picked.folder}（{picked.entries.length} 个条目
              {picked.ignored > 0 && `，忽略了 ${picked.ignored} 份不支持的文件`}）
            </span>
          )}
        </div>
        {pickError && <ErrorNote>{pickError}</ErrorNote>}
      </div>

      {(picked || target.kind === 'edit') && (
        <RuleFields draft={rules} showPatterns prefix="" disabled={save.isPending} />
      )}

      <PreviewSection
        candidate={result.preview?.candidates[0]}
        ready={previewInput !== null}
        current={result.current}
        previewError={result.error}
        waitingText="正在预览…"
        verb={target.kind === 'edit' ? '保存' : '上传'}
        saving={save.isPending}
        saveError={save.error}
        onSave={handleSave}
        onDismissSaveError={save.reset}
        progress={uploading && <UploadProgress progress={progress} />}
        onCancel={onClose}
      />
    </>
  )
}

/** 上传进行中：进度条与百分比，传完之后是"正在保存"和已用秒数 */
function UploadProgress({ progress }: { progress: number }) {
  const saving = progress >= 100
  const elapsed = useElapsed(saving)
  return saving ? (
    <span className="text-xs text-muted-foreground">正在保存 {elapsed}s…</span>
  ) : (
    <span className="flex min-w-40 flex-1 items-center gap-2 text-xs text-muted-foreground">
      <Progress className="flex-1" value={progress} aria-label="上传进度" />
      上传中 {progress}%
    </span>
  )
}
