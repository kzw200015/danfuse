import { useMemo, useState, type ReactNode } from 'react'
import { useMutation, type QueryKey } from '@tanstack/react-query'
import { Loader2Icon } from 'lucide-react'

import type {
  Candidate,
  EntryOverride,
  EpisodeRuleForm,
  Preview,
  SeasonBindingDetail,
} from '@/api/season-bindings'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ErrorNote } from '@/components/ErrorNote'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useElapsed } from '@/hooks/use-elapsed'
import {
  useDefaultEpisodePatterns,
  useSeasonBindingPreview,
  useWatchSeasonBinding,
} from '@/hooks/use-season-bindings'

import EpisodeRuleInput from './EpisodeRuleInput'
import MappingInputs from './MappingInputs'
import PreviewTable, { type EpisodeOption, type OverrideControls } from './PreviewTable'
import {
  cleanPatterns,
  episodeText,
  filterActiveOverrides,
  findPinConflictEpisodes,
  parseMappingNumber,
  removeOverride,
  summaryTags,
  upsertOverride,
} from './season-binding'
import { FormFrame } from './shared'

/**
 * 添加季绑定的表单的外框：先取默认的集号规则（集号规则的起点），取到后用它渲染 children。
 * 外框一直是同一个，取到之前显示加载中（或失败的提示）和取消
 */
export function AddFormFrame({
  label,
  onClose,
  children,
}: {
  label: string
  onClose: () => void
  children: (defaultPatterns: string[]) => ReactNode
}) {
  const defaults = useDefaultEpisodePatterns()
  return (
    <FormFrame label={label}>
      {defaults.data ? (
        children(defaults.data)
      ) : (
        <>
          {defaults.error ? (
            <ErrorNote>{defaults.error.message}</ErrorNote>
          ) : (
            <p className="text-xs text-muted-foreground">加载中…</p>
          )}
          <Button variant="ghost" className="w-fit" onClick={onClose}>
            取消
          </Button>
        </>
      )}
    </FormFrame>
  )
}

function withOverrides(
  base: Omit<EpisodeRuleForm, 'overrides'>,
  overrides: EntryOverride[],
): EpisodeRuleForm {
  return overrides.length > 0 ? { ...base, overrides } : base
}

/**
 * 表单里的集号规则、集号对应（from、to 是两个输入框）与条目覆盖。form 是要发出的部分（规则去掉空白和空行），
 * 集号对应不合法时为 null，这时不预览
 */
export function useRuleDraft(initial: EpisodeRuleForm) {
  const [patterns, setPatterns] = useState(initial.episodePatterns)
  const [fromText, setFromText] = useState(String(initial.mappingFrom))
  const [toText, setToText] = useState(String(initial.mappingTo))
  const [overrides, setOverrides] = useState<EntryOverride[]>(initial.overrides ?? [])
  const mappingFrom = parseMappingNumber(fromText)
  const mappingTo = parseMappingNumber(toText)
  const form: EpisodeRuleForm | null =
    mappingFrom === null || mappingTo === null
      ? null
      : withOverrides(
          { episodePatterns: cleanPatterns(patterns), mappingFrom, mappingTo },
          overrides,
        )
  return {
    patterns,
    setPatterns,
    from: { text: fromText, valid: mappingFrom !== null, onChange: setFromText },
    to: { text: toText, valid: mappingTo !== null, onChange: setToText },
    overrides,
    setPin: (entryKey: string, episode: number) =>
      setOverrides((prev) => upsertOverride(prev, { entryKey, action: 'pin', episode })),
    setIgnore: (entryKey: string) =>
      setOverrides((prev) => upsertOverride(prev, { entryKey, action: 'ignore' })),
    clearOverride: (entryKey: string) => setOverrides((prev) => removeOverride(prev, entryKey)),
    resetOverrides: (next: EntryOverride[] = []) => setOverrides(next),
    form,
  }
}

export type RuleDraft = ReturnType<typeof useRuleDraft>

/**
 * 季绑定表单的统一会话编排（合集与文件夹共用）：
 * 串联防抖预览缓存、基于当前候选的有效条目覆盖过滤与 pin 冲突判定、保存提交及保存后 watch 刷新，
 * 对 PreviewSection 输出单一 session 视图对象，避免在每个表单里手拼 14 个 props。
 */
export function useSeasonBindingFormSession<
  TPreviewInput,
  TSaveInput,
  TDetail extends SeasonBindingDetail,
>({
  rules,
  episodes,
  previewKey,
  previewInput,
  previewFn,
  selectCandidate,
  saveFn,
  onMutateSave,
  onSaved,
}: {
  rules: RuleDraft
  episodes: EpisodeOption[]
  previewKey: QueryKey
  previewInput: TPreviewInput | null
  previewFn: (input: TPreviewInput, options?: { force?: boolean }) => Promise<Preview>
  selectCandidate: (preview: Preview | undefined) => Candidate | undefined
  saveFn: (input: TSaveInput) => Promise<TDetail>
  onMutateSave?: () => void
  onSaved: (detail: TDetail) => void
}) {
  const result = useSeasonBindingPreview(previewKey, previewFn, previewInput)
  const watch = useWatchSeasonBinding()
  const save = useMutation({
    mutationFn: saveFn,
    onMutate: onMutateSave,
    onSuccess: (detail) => {
      onSaved(detail)
      return watch(detail)
    },
  })

  const candidate = selectCandidate(result.preview)
  const activeOverrides = useMemo(
    () => filterActiveOverrides(rules.overrides, candidate),
    [rules.overrides, candidate],
  )
  const pinConflictEpisodes = useMemo(
    () => findPinConflictEpisodes(activeOverrides),
    [activeOverrides],
  )
  const pinConflictReason =
    pinConflictEpisodes.size > 0 || candidate?.hasPinConflict
      ? '存在手动指定的集号重复，请调整后再保存'
      : null

  const filteredForm: EpisodeRuleForm | null = rules.form
    ? withOverrides(
        {
          episodePatterns: rules.form.episodePatterns,
          mappingFrom: rules.form.mappingFrom,
          mappingTo: rules.form.mappingTo,
        },
        activeOverrides,
      )
    : null

  const overrideControls: OverrideControls = {
    episodes,
    overrides: activeOverrides,
    pinConflictEpisodes,
    disabled: save.isPending,
    onPin: rules.setPin,
    onIgnore: rules.setIgnore,
    onClear: rules.clearOverride,
  }

  return {
    preview: result.preview,
    candidate,
    ready: previewInput !== null,
    current: result.current,
    previewError: result.error,
    forcing: result.forcing,
    forceRefresh: result.forceRefresh,
    overrideControls,
    filteredForm,
    pinConflictReason,
    saving: save.isPending,
    saveError: save.error,
    dismissSaveError: save.reset,
    submit: save.mutate,
  }
}

export interface PreviewSessionView {
  candidate: Candidate | undefined
  overrideControls: OverrideControls
  ready: boolean
  current: boolean
  previewError: Error | null
  saving: boolean
  saveError: Error | null
  dismissSaveError: () => void
}

/**
 * 集号规则（showPatterns 时）与集号对应的输入框。改了之后预览自动刷新，没有"重新预览"；
 * prefix 是集号对应里 X 前面的称呼（合集为"合集"，文件夹为空）
 */
export function RuleFields({
  draft,
  showPatterns,
  prefix,
  disabled,
}: {
  draft: RuleDraft
  showPatterns: boolean
  prefix: string
  disabled: boolean
}) {
  return (
    <>
      {showPatterns && (
        <EpisodeRuleInput value={draft.patterns} onChange={draft.setPatterns} disabled={disabled} />
      )}
      <MappingInputs prefix={prefix} from={draft.from} to={draft.to} disabled={disabled} />
    </>
  )
}

/**
 * 表单下半部分：预览的状态（进行中显示 waitingText）、汇总标签、预览表，以及带确认的保存和取消。
 * 保存一直能点，不比较表单改没改；只有新的预览还没出来、预览失败时不能点。
 * 有删除或替换时先弹确认框，逐条列出要删的绑定，并说明替换的集偏移归零；没有时直接保存
 */
export function PreviewSection({
  session,
  waitingText,
  verb,
  saveDisabledReason,
  onSave,
  progress,
  onCancel,
}: {
  session: PreviewSessionView
  waitingText: string
  /** 保存按钮上的动词 */
  verb: string
  /** 存在时禁用保存并向用户展示原因（例如链接已修改但尚未重新预览或手动集号冲突） */
  saveDisabledReason?: string | null
  onSave: () => void
  /** saving 时显示的上传进度（上传的文件夹） */
  progress?: ReactNode
  onCancel: () => void
}) {
  const {
    candidate,
    overrideControls,
    ready,
    current,
    previewError,
    saving,
    saveError,
    dismissSaveError,
  } = session
  const waiting = ready && !current && !previewError
  const elapsed = useElapsed(saving && !progress)
  const disabled = !current || !candidate || saving || Boolean(saveDisabledReason)
  const destructive = candidate && candidate.summary.remove + candidate.summary.replace > 0
  const buttonContent = (
    <>
      {saving && <Loader2Icon className="animate-spin" />}
      {saving && !progress ? `${verb}中 ${elapsed}s` : verb}
    </>
  )

  return (
    <div className="grid gap-2">
      {waiting &&
        (candidate ? (
          <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
            <Loader2Icon className="size-3 animate-spin" />
            {waitingText}
          </span>
        ) : (
          <div className="flex min-h-32 items-center justify-center rounded-md border border-dashed bg-background/40 px-4 py-6">
            <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
              <Loader2Icon className="size-3.5 animate-spin" />
              {waitingText}
            </span>
          </div>
        ))}
      {previewError && <ErrorNote>{previewError.message}</ErrorNote>}
      {candidate && (
        <section aria-label="预览" className="grid gap-2">
          <div className="flex flex-wrap gap-1">
            {summaryTags(candidate.summary).map((tag) => (
              <Badge key={tag.text} variant={tag.destructive ? 'destructive' : 'secondary'}>
                {tag.text}
              </Badge>
            ))}
          </div>
          {candidate.items.length === 0 && candidate.removed.length === 0 ? (
            <p className="text-xs text-muted-foreground">没有条目。</p>
          ) : (
            <PreviewTable candidate={candidate} overrideControls={overrideControls} />
          )}
        </section>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {candidate && destructive ? (
          <ConfirmButton
            trigger={<Button disabled={disabled}>{buttonContent}</Button>}
            title={`${verb}季绑定？`}
            confirmLabel={verb}
            onConfirm={onSave}
          >
            <SaveConsequences candidate={candidate} />
          </ConfirmButton>
        ) : (
          <Button disabled={disabled} onClick={onSave}>
            {buttonContent}
          </Button>
        )}
        <Button variant="ghost" disabled={saving} onClick={onCancel}>
          取消
        </Button>
        {saving && progress}
        {saveDisabledReason && (
          <span className="text-xs text-amber-700 dark:text-amber-400">{saveDisabledReason}</span>
        )}
      </div>
      {saveError && <ErrorNote onClose={dismissSaveError}>{saveError.message}</ErrorNote>}
    </div>
  )
}

/** 保存的确认框正文：要删的绑定（没有条目的槽位）与要替换的绑定 */
function SaveConsequences({ candidate }: { candidate: Candidate }) {
  const replaced = candidate.items.flatMap((it) =>
    it.status === 'replace' && it.replaces ? [{ item: it, slot: it.replaces }] : [],
  )
  return (
    <>
      {candidate.removed.length > 0 && (
        <div>
          <p>没有条目对到这些集，它们的绑定会连同弹幕一起删除，无法恢复：</p>
          <ul className="ml-4 list-disc">
            {candidate.removed.map((slot) => (
              <li key={slot.bindingId}>{episodeText(slot.episodeNumber, slot.title)}</li>
            ))}
          </ul>
        </div>
      )}
      {replaced.length > 0 && (
        <div>
          <p>这些绑定会删掉，换成新的弹幕源，偏移按季绑定默认偏移初始化（未设置时归零）：</p>
          <ul className="ml-4 list-disc">
            {replaced.map(({ item, slot }) => (
              <li key={slot.bindingId}>
                {episodeText(slot.episodeNumber, slot.title)} → {item.label}
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  )
}
