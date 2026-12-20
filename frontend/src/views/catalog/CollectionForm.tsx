import { useId, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { RefreshCwIcon, SearchIcon } from 'lucide-react'
import { toast } from 'sonner'

import {
  createCollection,
  previewCollectionEdit,
  previewNewCollection,
  saveCollection,
  type Candidate,
  type CollectionForm,
  type CollectionPreviewForm,
  type CollectionSeasonBinding,
  type EpisodeRuleForm,
} from '@/api/season-bindings'
import type { Episode } from '@/api/series'
import { InfoTip } from '@/components/InfoTip'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
  seasonBindingKeys,
  useSeasonBindingPreview,
  useWatchSeasonBinding,
} from '@/hooks/use-season-bindings'
import { useSettings } from '@/hooks/use-settings'
import { followRuleText } from '@/lib/follow'
import { cn } from '@/lib/utils'

import { isIntermediateOffset, MAX_OFFSET, parseOffset } from './catalog'
import { candidateText, defaultRules, savedRules } from './season-binding'
import { AddFormFrame, PreviewSection, RuleFields, useRuleDraft } from './SeasonBindingFormParts'
import { FormFrame, SourceLink } from './shared'

/** 合集预览里正在等的提示：后端要识别链接、请求平台列出合集 */
const remoteWaitingText = '正在列出合集，最长约 25 秒…'
const localWaitingText = '正在本地计算预览…'

/**
 * 季面板上"绑定合集"展开的表单：贴链接预览，有多个候选时先选一个，按集号规则、集号对应看保存后的结果；
 * 支持直接设置追更（已完结默认关闭）与默认偏移，创建后季绑定在后台补建。
 */
export function AddCollectionForm({
  seasonId,
  seasonNumber,
  episodes,
  initialLink,
  onClose,
}: {
  seasonId: number
  seasonNumber: number
  episodes: Pick<Episode, 'id' | 'number' | 'title'>[]
  initialLink?: string
  onClose: () => void
}) {
  return (
    <AddFormFrame label="绑定合集" onClose={onClose}>
      {(patterns) => (
        <CollectionFormBody
          target={{ kind: 'add', seasonId, seasonNumber, initialLink }}
          episodes={episodes}
          initialRules={defaultRules(patterns)}
          onClose={onClose}
        />
      )}
    </AddFormFrame>
  )
}

/**
 * 合集的季绑定卡片里的编辑：预填保存的链接（若有）、集号规则、集号对应、条目覆盖。
 * 链接未改时默认使用已保存条目在本地实时预览；需要拉取平台最新分集时点击"刷新合集"。
 */
export function EditCollectionForm({
  binding,
  episodes,
  onClose,
}: {
  binding: CollectionSeasonBinding
  episodes: Pick<Episode, 'id' | 'number' | 'title'>[]
  onClose: () => void
}) {
  return (
    <FormFrame label="编辑季绑定">
      <CollectionFormBody
        target={{ kind: 'edit', binding }}
        episodes={episodes}
        initialRules={savedRules(binding)}
        onClose={onClose}
      />
    </FormFrame>
  )
}

type CollectionTarget =
  | { kind: 'add'; seasonId: number; seasonNumber: number; initialLink?: string }
  | { kind: 'edit'; binding: CollectionSeasonBinding }

/**
 * 表单从上到下：链接与候选、集号规则（按规则编号的合集才有）、集号对应、新建选项（追更与默认偏移）、预览、保存。
 */
function CollectionFormBody({
  target,
  episodes,
  initialRules,
  onClose,
}: {
  target: CollectionTarget
  episodes: Pick<Episode, 'id' | 'number' | 'title'>[]
  initialRules: EpisodeRuleForm
  onClose: () => void
}) {
  const defaultOffsetId = useId()
  const { data: settings } = useSettings()
  const savedLink =
    target.kind === 'edit' ? (target.binding.link ?? '').trim() : (target.initialLink ?? '').trim()
  const [link, setLink] = useState(savedLink)
  // 提交预览的链接
  const [submitted, setSubmitted] = useState(savedLink)
  // 选中的候选；没选时用保存的候选（编辑），只有一个候选时就是它
  const [kind, setKind] = useState<string | null>(null)
  // 新建态追更开关（null 表示未手动改过，随所选候选的 finished 自动取默认）
  const [followChoice, setFollowChoice] = useState<boolean | null>(null)
  // 新建态默认偏移输入
  const [offsetText, setOffsetText] = useState('0')
  const parsedDefaultOffset = parseOffset(offsetText)

  const rules = useRuleDraft(initialRules)
  const linkDirty = link.trim() !== submitted

  const input: CollectionPreviewForm | null =
    submitted && rules.form ? { link: submitted, ...rules.form } : null

  const previewKey =
    target.kind === 'edit'
      ? seasonBindingKeys.preview('collection', target.binding.id)
      : seasonBindingKeys.preview('new-collection', target.seasonId)
  const result = useSeasonBindingPreview(
    previewKey,
    (form, options) =>
      target.kind === 'edit'
        ? previewCollectionEdit(target.binding.id, { ...form, refresh: Boolean(options?.force) })
        : previewNewCollection(target.seasonId, form),
    input,
  )
  const isFromSavedItems = Boolean(result.preview?.fromSavedItems)
  const isFastPreview = target.kind === 'edit' && submitted === savedLink && !result.forcing
  const candidates = result.preview?.candidates ?? []
  const selected = selectCandidate(candidates, kind, {
    seasonNumber: target.kind === 'add' ? target.seasonNumber : undefined,
    link: submitted,
  })
  const effectiveFollow =
    target.kind === 'add' ? (followChoice ?? !(selected?.finished ?? false)) : target.binding.follow

  const watch = useWatchSeasonBinding()
  const save = useMutation({
    mutationFn: (form: CollectionForm) =>
      target.kind === 'edit'
        ? saveCollection(target.binding.id, form)
        : createCollection(target.seasonId, form),
    onSuccess: (detail) => {
      toast.success(target.kind === 'edit' ? '已保存，正在后台补建' : '已创建季绑定，正在后台补建')
      onClose()
      // 季面板显示新的（或改过的）季绑定卡片；保存时删掉了没有条目的槽位，各集的绑定也随剧详情刷新
      return watch(detail)
    },
  })

  const hasOverrideConflict =
    rules.hasPinConflict ||
    Boolean(
      selected?.items.some((it) => it.matchSource === 'override' && it.status === 'unmatched'),
    )

  const saveDisabledReason = linkDirty
    ? '链接已修改，请先点击「预览」确认新合集后再保存'
    : hasOverrideConflict
      ? '存在手动指定的集号重复，请调整后再保存'
      : target.kind === 'add' && parsedDefaultOffset === null
        ? `默认偏移必须是 -${MAX_OFFSET} 到 ${MAX_OFFSET} 之间的秒数`
        : null

  return (
    <>
      <form
        className="flex flex-col gap-2 sm:flex-row sm:items-center"
        onSubmit={(e) => {
          e.preventDefault()
          const nextLink = link.trim()
          if (!nextLink) return
          if (nextLink !== submitted) rules.resetOverrides()
          setKind(null)
          setFollowChoice(null)
          setSubmitted(nextLink)
        }}
      >
        <Input
          autoFocus={target.kind === 'add'}
          aria-label="合集的链接"
          placeholder="粘贴合集、番剧链接或分享文本"
          value={link}
          disabled={save.isPending}
          onChange={(e) => setLink(e.target.value)}
        />
        <div className="flex shrink-0 items-center gap-1.5">
          <Button type="submit" variant="outline" disabled={save.isPending || !link.trim()}>
            <SearchIcon />
            预览
          </Button>
          {target.kind === 'edit' && savedLink && !linkDirty && (
            <Button
              type="button"
              variant="outline"
              disabled={save.isPending}
              title="重新请求远端平台获取最新分集列表"
              onClick={() => result.forceRefresh()}
            >
              <RefreshCwIcon />
              刷新合集
            </Button>
          )}
        </div>
      </form>

      {candidates.length > 1 && (
        <div role="radiogroup" aria-label="选择要绑定的合集" className="grid gap-1.5">
          <p className="text-xs text-muted-foreground">这个链接对应多个合集，选一个：</p>
          {candidates.map((c) => (
            <button
              key={c.collectionKind}
              type="button"
              role="radio"
              aria-checked={c === selected}
              disabled={save.isPending}
              className={cn(
                'rounded-md border px-3 py-2 text-left text-sm hover:bg-muted',
                c === selected && 'border-primary bg-muted',
              )}
              onClick={() => {
                setKind(c.collectionKind)
                setFollowChoice(null)
              }}
            >
              {candidateText(c)}
              <span className="block text-xs text-muted-foreground">
                {c.sourceLabel}
                {c.finished && ' · 已完结'}
                {c.current && ' · 现在保存的'}
              </span>
            </button>
          ))}
        </div>
      )}

      {selected && (
        <div>
          {selected.sourceUrl ? (
            <SourceLink href={selected.sourceUrl}>{selected.title}</SourceLink>
          ) : (
            <span className="font-medium break-all">{selected.title}</span>
          )}
          <div className="text-xs text-muted-foreground">
            {selected.sourceLabel} · 共 {selected.items.length} 条{selected.finished && ' · 已完结'}
            {isFromSavedItems && ' · 基于已保存条目本地预览'}
          </div>
          {target.kind === 'edit' && selected.finished && target.binding.follow && (
            <p className="mt-1 text-xs text-amber-700 dark:text-amber-400">
              已完结，全集补齐后会自动关闭追更，也可手动关闭。
            </p>
          )}
        </div>
      )}

      {result.preview && (
        <RuleFields
          draft={rules}
          // 番剧的集号由平台给出，只有按规则编号的合集要集号规则
          showPatterns={selected?.numberedByRule ?? false}
          prefix="合集"
          disabled={save.isPending}
        />
      )}

      {target.kind === 'add' && selected && (
        <div className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-md border bg-background/60 px-3 py-2 text-xs">
          <div className="flex items-center gap-1.5">
            <label className="flex cursor-pointer items-center gap-1.5">
              <Switch
                size="sm"
                checked={effectiveFollow}
                disabled={save.isPending}
                onCheckedChange={(on) => setFollowChoice(on)}
              />
              开启追更
            </label>
            {settings && (
              <InfoTip
                label="追更说明"
                content={`开着时${followRuleText(settings.follow)}。已完结番剧默认关闭，也可以按需开启；全集补齐后会自动关闭。`}
              />
            )}
            {selected.finished && !effectiveFollow && (
              <span className="text-muted-foreground">（已完结，默认关闭）</span>
            )}
          </div>
          <div className="flex items-center gap-1.5">
            <label htmlFor={defaultOffsetId} className="text-muted-foreground">
              默认偏移
            </label>
            <Input
              id={defaultOffsetId}
              aria-label="默认偏移（秒）"
              className="h-8 w-20 text-right tabular-nums md:h-7"
              inputMode="decimal"
              aria-invalid={parsedDefaultOffset === null && !isIntermediateOffset(offsetText)}
              value={offsetText}
              disabled={save.isPending}
              onChange={(e) => setOffsetText(e.target.value)}
            />
            <span className="text-muted-foreground">秒</span>
          </div>
        </div>
      )}

      <PreviewSection
        candidate={selected}
        overrideControls={{
          episodes,
          overrides: rules.overrides,
          pinConflictEpisodes: rules.pinConflictEpisodes,
          disabled: save.isPending,
          onPin: rules.setPin,
          onIgnore: rules.setIgnore,
          onClear: rules.clearOverride,
        }}
        ready={input !== null}
        current={result.current}
        previewError={result.error}
        waitingText={isFastPreview ? localWaitingText : remoteWaitingText}
        verb={target.kind === 'edit' ? '保存' : '创建'}
        saving={save.isPending}
        saveError={save.error}
        saveDisabledReason={saveDisabledReason}
        onSave={() => {
          if (!input || !selected || linkDirty) return
          save.mutate({
            ...input,
            collectionKind: selected.collectionKind ?? undefined,
            ...(target.kind === 'add'
              ? {
                  follow: effectiveFollow,
                  defaultOffset: parsedDefaultOffset ?? 0,
                }
              : {}),
          })
        }}
        onDismissSaveError={save.reset}
        onCancel={onClose}
      />
    </>
  )
}

/** 单集链接特征：粘贴单集链接时由后端把该单集所属分组排在候选首位，前端直接遵循首位默认选中 */
const EPISODE_LINK_RE =
  /(?:^|\/\/)(?:www\.)?(?:(?:bgm\.tv|bangumi\.tv|chii\.in)\/ep\/\d+|ani\.gamer\.com\.tw\/animevideo\.php\b)/i

function isSpecialCandidate(c: Candidate) {
  return c.collectionKind === 'SPECIAL' || (c.sourceLabel?.includes('特别篇') ?? false)
}

function isGroupedPlatformCandidates(candidates: Candidate[]) {
  return candidates.some((c) => c.collectionKind === 'MAIN' || isSpecialCandidate(c))
}

/**
 * 选中的候选：
 * - 单候选或用户已手选或编辑态保存的候选优先；
 * - 新建态分组多候选（如 Animeko 本篇/特别篇、动画疯多分组）：贴单集链接遵循后端排好的首位，
 *   否则第 0 季默认选中特别篇、正片季默认选中本篇（首位）；
 * - 其余多候选（如 B 站稿件的多 P / 投稿合集）保持未选中，等待用户明确选择。
 */
function selectCandidate(
  candidates: Candidate[],
  kind: string | null,
  options: { seasonNumber?: number; link?: string },
) {
  if (candidates.length === 1) return candidates[0]
  if (kind !== null) return candidates.find((c) => c.collectionKind === kind)
  const current = candidates.find((c) => c.current)
  if (current) return current
  if (!isGroupedPlatformCandidates(candidates)) return undefined
  if (options.link && EPISODE_LINK_RE.test(options.link)) return candidates[0]
  if (options.seasonNumber === 0) {
    return candidates.find(isSpecialCandidate) ?? candidates[0]
  }
  return candidates.find((c) => c.collectionKind === 'MAIN') ?? candidates[0]
}
