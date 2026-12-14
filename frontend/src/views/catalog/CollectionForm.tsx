import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { SearchIcon } from 'lucide-react'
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
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  seasonBindingKeys,
  useSeasonBindingPreview,
  useWatchSeasonBinding,
} from '@/hooks/use-season-bindings'
import { useSettings } from '@/hooks/use-settings'
import { followCostText } from '@/lib/follow'
import { cn } from '@/lib/utils'

import { candidateText, defaultRules, savedRules } from './season-binding'
import { AddFormFrame, PreviewSection, RuleFields, useRuleDraft } from './SeasonBindingFormParts'
import { FormFrame, SourceLink } from './shared'

/** 合集预览里正在等的提示：后端要识别链接、请求平台列出合集 */
const waitingText = '正在列出合集，最长约 25 秒…'

/**
 * 季面板上"绑定合集"展开的表单：贴链接预览（每次都请求平台），有多个候选时先选一个，按集号规则（按规则编号的合集）、
 * 集号对应看保存后的结果，创建后季绑定在后台补建。集号规则、集号对应预填默认规则和 1 = 1，不按合集内容猜
 */
export function AddCollectionForm({
  seasonId,
  onClose,
}: {
  seasonId: number
  onClose: () => void
}) {
  return (
    <AddFormFrame label="绑定合集" onClose={onClose}>
      {(patterns) => (
        <CollectionFormBody
          target={{ kind: 'add', seasonId }}
          initialRules={defaultRules(patterns)}
          onClose={onClose}
        />
      )}
    </AddFormFrame>
  )
}

/**
 * 合集的季绑定卡片里的编辑：预填保存的链接（若有）、集号规则、集号对应，有链接时打开即预览并选中保存的候选。
 * 没改表单也能保存（保存时删掉没有条目的槽位）
 */
export function EditCollectionForm({
  binding,
  onClose,
}: {
  binding: CollectionSeasonBinding
  onClose: () => void
}) {
  return (
    <FormFrame label="编辑季绑定">
      <CollectionFormBody
        target={{ kind: 'edit', binding }}
        initialRules={savedRules(binding)}
        onClose={onClose}
      />
    </FormFrame>
  )
}

type CollectionTarget =
  | { kind: 'add'; seasonId: number }
  | { kind: 'edit'; binding: CollectionSeasonBinding }

/**
 * 表单从上到下：链接与候选、集号规则（按规则编号的合集才有）、集号对应、预览、保存。
 * 链接点"预览"才提交；集号规则、集号对应改了之后约 0.6 秒自动重新预览
 */
function CollectionFormBody({
  target,
  initialRules,
  onClose,
}: {
  target: CollectionTarget
  initialRules: EpisodeRuleForm
  onClose: () => void
}) {
  const { data: settings } = useSettings()
  const initialLink = target.kind === 'edit' ? (target.binding.link ?? '') : ''
  const [link, setLink] = useState(initialLink)
  // 提交预览的链接
  const [submitted, setSubmitted] = useState(initialLink.trim())
  // 选中的候选；没选时用保存的候选（编辑），只有一个候选时就是它
  const [kind, setKind] = useState<string | null>(null)
  const rules = useRuleDraft(initialRules)
  const input: CollectionPreviewForm | null =
    submitted && rules.form ? { link: submitted, ...rules.form } : null

  const previewKey =
    target.kind === 'edit'
      ? seasonBindingKeys.preview('collection', target.binding.id)
      : seasonBindingKeys.preview('new-collection', target.seasonId)
  const result = useSeasonBindingPreview(
    previewKey,
    (form) =>
      target.kind === 'edit'
        ? previewCollectionEdit(target.binding.id, form)
        : previewNewCollection(target.seasonId, form),
    input,
  )
  const candidates = result.preview?.candidates ?? []
  const selected = selectCandidate(candidates, kind)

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

  const finishedNote =
    target.kind === 'add'
      ? `已完结，可以关掉追更${settings ? `：新建的季绑定开着追更，${followCostText(settings.follow)}` : ''}。`
      : target.binding.follow
        ? '已完结，可以关掉追更。'
        : undefined

  return (
    <>
      <form
        className="flex flex-col gap-2 sm:flex-row sm:items-center"
        onSubmit={(e) => {
          e.preventDefault()
          setKind(null)
          setSubmitted(link.trim())
        }}
      >
        <Input
          aria-label="合集的链接"
          placeholder="粘贴合集或番剧链接"
          value={link}
          disabled={save.isPending}
          onChange={(e) => setLink(e.target.value)}
        />
        <Button type="submit" variant="outline" disabled={save.isPending || !link.trim()}>
          <SearchIcon />
          预览
        </Button>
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
              onClick={() => setKind(c.collectionKind)}
            >
              {candidateText(c)}
              <span className="block text-xs text-muted-foreground">
                {c.sourceLabel}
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
            {selected.sourceLabel} · 共 {selected.items.length} 条
          </div>
          {selected.finished && finishedNote && (
            <p className="mt-1 text-xs text-amber-700">{finishedNote}</p>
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

      <PreviewSection
        candidate={selected}
        ready={input !== null}
        current={result.current}
        previewError={result.error}
        waitingText={waitingText}
        verb={target.kind === 'edit' ? '保存' : '创建'}
        saving={save.isPending}
        saveError={save.error}
        onSave={() =>
          input &&
          selected &&
          save.mutate({ ...input, collectionKind: selected.collectionKind ?? undefined })
        }
        onDismissSaveError={save.reset}
        onCancel={onClose}
      />
    </>
  )
}

/** 选中的候选：只有一个时就是它；否则是用户选的，没选时是保存的候选（编辑），都没有时为 undefined */
function selectCandidate(candidates: Candidate[], kind: string | null) {
  if (candidates.length === 1) return candidates[0]
  return candidates.find((c) => c.collectionKind === kind) ?? candidates.find((c) => c.current)
}
