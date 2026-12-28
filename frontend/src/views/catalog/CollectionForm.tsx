import { useId, useState, type ReactNode } from 'react'
import { RefreshCwIcon, SearchIcon } from 'lucide-react'
import { toast } from 'sonner'

import {
  createCollection,
  previewCollectionEdit,
  previewNewCollection,
  saveCollection,
  type CollectionForm,
  type CollectionPreviewForm,
  type CollectionSeasonBinding,
  type EpisodeRuleForm,
} from '@/api/season-bindings'
import { InfoTip } from '@/components/InfoTip'
import { Tip } from '@/components/Tip'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { seasonBindingKeys } from '@/hooks/use-season-bindings'
import {
  bangumiCollectionSources,
  hasSourceCapability,
  usableSearchSources,
  useSettings,
} from '@/hooks/use-settings'
import { followRuleText } from '@/lib/follow'
import { cn } from '@/lib/utils'

import { isIntermediateOffset, MAX_OFFSET } from './catalog'
import type { EpisodeOption } from './PreviewTable'
import { candidateText, defaultRules, savedRules } from './season-binding'
import {
  deriveCollectionSource,
  initialCollectionSourceState,
  reduceCollectionSource,
  selectCandidate,
  type CollectionSourceAction,
  type CollectionTarget,
} from './season-binding-session'
import {
  AddFormFrame,
  PreviewSection,
  RuleFields,
  useRuleDraft,
  useSeasonBindingFormSession,
} from './SeasonBindingFormParts'
import {
  FormFrame,
  SourceLink,
  SourceModeTabs,
  SourceToggleGroup,
  useSourceInputMode,
} from './shared'
import SourceSearchBox from './SourceSearchBox'

/** 合集预览里正在等的提示：后端要识别链接、请求平台列出合集 */
const remoteWaitingText = '正在列出合集，最长约 25 秒…'
const localWaitingText = '正在本地计算预览…'

/**
 * 季面板上"绑定合集"展开的表单：支持贴链接（含共享链接多源消歧）与搜索源无链接绑定；
 * 有多个候选时先选一个，按集号规则、集号对应看保存后的结果，支持设置追更与默认偏移，创建后在后台补建。
 */
export function AddCollectionForm({
  seasonId,
  episodes,
  seriesTitle = '',
  originalTitle,
  initialLink,
  initialAdapter,
  onClose,
}: {
  seasonId: number
  episodes: EpisodeOption[]
  seriesTitle?: string
  originalTitle?: string | null
  initialLink?: string
  initialAdapter?: string
  onClose: () => void
}) {
  return (
    <AddFormFrame label="绑定合集" onClose={onClose}>
      {(patterns) => (
        <CollectionFormBody
          target={{
            kind: 'add',
            seasonId,
            seriesTitle,
            originalTitle,
            initialLink,
            initialAdapter,
          }}
          episodes={episodes}
          initialRules={defaultRules(patterns)}
          onClose={onClose}
        />
      )}
    </AddFormFrame>
  )
}

/**
 * 合集的季绑定卡片里的编辑：带链接季绑定预填保存的链接与原 adapter，无链接季绑定展示已选作品摘要并支持更换作品；
 * 未更换来源且未点刷新时优先使用库内已保存条目在本地实时预览。
 */
export function EditCollectionForm({
  binding,
  episodes,
  seriesTitle = '',
  originalTitle,
  onClose,
}: {
  binding: CollectionSeasonBinding
  episodes: EpisodeOption[]
  seriesTitle?: string
  originalTitle?: string | null
  onClose: () => void
}) {
  return (
    <FormFrame label="编辑季绑定">
      <CollectionFormBody
        target={{ kind: 'edit', binding, seriesTitle, originalTitle }}
        episodes={episodes}
        initialRules={savedRules(binding)}
        onClose={onClose}
      />
    </FormFrame>
  )
}

/**
 * 表单从上到下：来源选择（链接 / 搜索源 / 无链接摘要）、多源消歧与候选、集号规则、集号对应、新建选项、预览、保存。
 */
function CollectionFormBody({
  target,
  episodes,
  initialRules,
  onClose,
}: {
  target: CollectionTarget
  episodes: EpisodeOption[]
  initialRules: EpisodeRuleForm
  onClose: () => void
}) {
  const defaultOffsetId = useId()
  const { data: settings } = useSettings()
  const canCollectionLink = hasSourceCapability(settings, 'collectionLink')
  const searchSources = usableSearchSources(settings)
  const bangumiSources = bangumiCollectionSources(settings)
  const bangumiOptions = bangumiSources.map((s) => ({ id: s.id, name: s.name }))

  const [sourceState, setSourceState] = useState(() => initialCollectionSourceState(target))
  const [activeSourceMode, setSourceMode] = useSourceInputMode(
    canCollectionLink,
    searchSources.length > 0,
    Boolean(sourceState.submittedLink),
  )
  const rules = useRuleDraft(initialRules)

  const dispatchSource = (action: CollectionSourceAction) => {
    const { state: next, overridesEffect } = reduceCollectionSource(sourceState, action)
    setSourceState(next)
    if (overridesEffect === 'clear') {
      rules.resetOverrides()
    } else if (overridesEffect === 'restore') {
      rules.resetOverrides(initialRules.overrides ?? [])
    }
  }

  // 先基于来源状态算出预览入参（尚未有本轮 preview），再经统一表单会话取 preview 与有效条目覆盖
  const preDerived = deriveCollectionSource({
    state: sourceState,
    target,
    activeSourceMode,
    bangumiSources: bangumiOptions,
    preview: undefined,
    forcing: false,
  })
  const previewInput: CollectionPreviewForm | null =
    preDerived.location && rules.form ? { ...preDerived.location, ...rules.form } : null

  const previewKey = [
    ...(target.kind === 'edit'
      ? seasonBindingKeys.preview('collection', target.binding.id)
      : seasonBindingKeys.preview('new-collection', target.seasonId)),
    preDerived.sourceIdentity,
  ]

  const session = useSeasonBindingFormSession({
    rules,
    episodes,
    previewKey,
    previewInput,
    previewFn: (form, options) =>
      target.kind === 'edit'
        ? previewCollectionEdit(target.binding.id, { ...form, refresh: Boolean(options?.force) })
        : previewNewCollection(target.seasonId, form),
    selectCandidate: (preview) =>
      selectCandidate(preview?.candidates ?? [], sourceState.choice.kind),
    saveFn: (form: CollectionForm) =>
      target.kind === 'edit'
        ? saveCollection(target.binding.id, form)
        : createCollection(target.seasonId, form),
    onSaved: () => {
      toast.success(target.kind === 'edit' ? '已保存，正在后台补建' : '已创建季绑定，正在后台补建')
      onClose()
    },
  })

  const derived = deriveCollectionSource({
    state: sourceState,
    target,
    activeSourceMode,
    bangumiSources: bangumiOptions,
    preview: session.preview,
    forcing: session.forcing,
  })

  const saveDisabledReason = derived.linkDirty
    ? '链接已修改，请先点击「预览」确认新合集后再保存'
    : (session.pinConflictReason ??
      (target.kind === 'add' && derived.parsedDefaultOffset === null
        ? `默认偏移必须是 -${MAX_OFFSET} 到 ${MAX_OFFSET} 之间的秒数`
        : null))

  const showModeTabs = canCollectionLink && searchSources.length > 0
  const hasResultSection = Boolean(derived.activeAdapters) || derived.candidates.length > 0

  const keepOriginalButton = derived.isLinklessSaved ? (
    <Button
      type="button"
      variant="ghost"
      size="xs"
      className="ml-auto shrink-0"
      disabled={session.saving}
      onClick={() => dispatchSource({ type: 'keepOriginalLinkless' })}
    >
      保持原作品
    </Button>
  ) : null

  return (
    <>
      {derived.keepingLinkless ? (
        <SelectedWorkCard
          label="当前无链接合集"
          title={(target.kind === 'edit' && target.binding.title) || '未命名合集'}
          subtitle={target.kind === 'edit' ? target.binding.sourceLabel : ''}
          actions={
            <>
              <RefreshCollectionButton
                size="sm"
                disabled={session.saving}
                onClick={session.forceRefresh}
              />
              {(searchSources.length > 0 || canCollectionLink) && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={session.saving}
                  onClick={() => {
                    dispatchSource({ type: 'startReplaceLinkless' })
                    setSourceMode(searchSources.length > 0 ? 'search' : 'link')
                  }}
                >
                  更换作品
                </Button>
              )}
            </>
          }
        />
      ) : (
        <div className="grid gap-2.5">
          {showModeTabs ? (
            <SourceModeTabs
              mode={activeSourceMode}
              disabled={session.saving}
              trailing={keepOriginalButton}
              onChange={(nextMode) => {
                if (nextMode === activeSourceMode) return
                setSourceMode(nextMode)
                dispatchSource({ type: 'switchMode' })
              }}
            />
          ) : (
            keepOriginalButton && <div className="flex justify-end">{keepOriginalButton}</div>
          )}

          {activeSourceMode === 'link' ? (
            <form
              className="flex flex-col gap-2 sm:flex-row sm:items-center"
              onSubmit={(e) => {
                e.preventDefault()
                dispatchSource({
                  type: 'submitLink',
                  savedLink: derived.savedLink,
                  savedAdapter: target.kind === 'edit' ? target.binding.adapter : null,
                })
              }}
            >
              <Input
                autoFocus={target.kind === 'add'}
                aria-label="合集的链接"
                placeholder="粘贴合集、番剧链接或分享文本"
                value={sourceState.link}
                disabled={session.saving}
                onChange={(e) => dispatchSource({ type: 'setLink', value: e.target.value })}
              />
              <div className="flex shrink-0 items-center gap-1.5">
                <Button
                  type="submit"
                  variant="outline"
                  disabled={session.saving || !sourceState.link.trim()}
                >
                  <SearchIcon />
                  预览
                </Button>
                {target.kind === 'edit' && derived.savedLink && !derived.linkDirty && (
                  <RefreshCollectionButton
                    disabled={session.saving}
                    onClick={session.forceRefresh}
                  />
                )}
              </div>
            </form>
          ) : sourceState.pickedWork ? (
            <SelectedWorkCard
              label="已选搜索作品"
              title={sourceState.pickedWork.title}
              subtitle={sourceState.pickedWork.adapterName}
              actions={
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={session.saving}
                  onClick={() => dispatchSource({ type: 'clearPickedWork' })}
                >
                  更换作品
                </Button>
              }
            />
          ) : (
            <SourceSearchBox
              sources={searchSources}
              seriesTitle={target.seriesTitle}
              originalTitle={target.originalTitle}
              disabled={session.saving}
              onSelectWork={(source, work) =>
                dispatchSource({
                  type: 'pickWork',
                  work: {
                    adapter: source.id,
                    adapterName: source.name,
                    workId: work.workId,
                    title: work.title,
                  },
                })
              }
            />
          )}
        </div>
      )}

      {hasResultSection && (
        <div className="grid gap-3 border-t pt-3">
          {derived.activeAdapters && (
            <SourceToggleGroup
              label="选择弹幕源"
              prompt={sourceState.selectedAdapter ? '弹幕源' : '该链接支持多个弹幕源，请选择来源：'}
              options={derived.activeAdapters}
              value={sourceState.selectedAdapter}
              disabled={session.saving}
              onChange={(nextAdapter) =>
                dispatchSource({
                  type: 'selectAdapter',
                  adapter: nextAdapter,
                  activeAdapters: derived.activeAdapters!,
                })
              }
            />
          )}

          {derived.candidates.length > 1 && (
            <div role="radiogroup" aria-label="选择要绑定的合集" className="grid gap-1.5">
              <p className="text-xs text-muted-foreground">这个作品对应多个合集，选一个：</p>
              {derived.candidates.map((c) => (
                <button
                  key={c.collectionKind}
                  type="button"
                  role="radio"
                  aria-checked={c === derived.selected}
                  disabled={session.saving}
                  className={cn(
                    'rounded-md border px-3 py-2 text-left text-sm hover:bg-muted',
                    c === derived.selected && 'border-primary bg-muted',
                  )}
                  onClick={() =>
                    dispatchSource({ type: 'selectCandidate', kind: c.collectionKind })
                  }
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

          {derived.selected && (
            <div>
              {derived.selected.sourceUrl ? (
                <SourceLink href={derived.selected.sourceUrl}>{derived.selected.title}</SourceLink>
              ) : (
                <span className="font-medium break-all">{derived.selected.title}</span>
              )}
              <div className="text-xs text-muted-foreground">
                {derived.selected.sourceLabel} · 共 {derived.selected.items.length} 条
                {derived.selected.finished && ' · 已完结'}
                {derived.isFromSavedItems && ' · 基于已保存条目本地预览'}
              </div>
              {target.kind === 'edit' && derived.selected.finished && target.binding.follow && (
                <p className="mt-1 text-xs text-amber-700 dark:text-amber-400">
                  已完结，全集补齐后会自动关闭追更，也可手动关闭。
                </p>
              )}
            </div>
          )}

          {derived.candidates.length > 0 && (
            <RuleFields
              draft={rules}
              // 番剧的集号由平台给出，只有按规则编号的合集要集号规则
              showPatterns={derived.selected?.numberedByRule ?? false}
              prefix="合集"
              disabled={session.saving}
            />
          )}

          {target.kind === 'add' && derived.selected && (
            <div className="flex flex-wrap items-center gap-x-5 gap-y-2 rounded-md border bg-background/60 px-3 py-2 text-xs">
              <div className="flex items-center gap-1.5">
                <label className="flex cursor-pointer items-center gap-1.5">
                  <Switch
                    size="sm"
                    checked={derived.effectiveFollow}
                    disabled={session.saving}
                    onCheckedChange={(on) => dispatchSource({ type: 'setFollow', follow: on })}
                  />
                  开启追更
                </label>
                {settings && (
                  <InfoTip
                    label="追更说明"
                    content={`开着时${followRuleText(settings.follow)}。已完结且目录无缺集时默认关闭，也可以按需开启；全集补齐后会自动关闭。`}
                  />
                )}
                {derived.selected.finished &&
                  !derived.hasMissingEpisode &&
                  !derived.effectiveFollow && (
                    <span className="text-muted-foreground">（已完结，默认关闭）</span>
                  )}
                {derived.selected.finished &&
                  derived.hasMissingEpisode &&
                  derived.effectiveFollow && (
                    <span className="text-muted-foreground">（已完结但目录缺集，默认开启）</span>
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
                  aria-invalid={
                    derived.parsedDefaultOffset === null &&
                    !isIntermediateOffset(sourceState.offsetText)
                  }
                  value={sourceState.offsetText}
                  disabled={session.saving}
                  onChange={(e) => dispatchSource({ type: 'setOffsetText', value: e.target.value })}
                />
                <span className="text-muted-foreground">秒</span>
              </div>
            </div>
          )}
        </div>
      )}

      <PreviewSection
        session={session}
        waitingText={derived.isFastPreview ? localWaitingText : remoteWaitingText}
        verb={target.kind === 'edit' ? '保存' : '创建'}
        saveDisabledReason={saveDisabledReason}
        onSave={() => {
          if (
            !derived.location ||
            !session.filteredForm ||
            !derived.selected ||
            derived.linkDirty
          ) {
            return
          }
          session.submit({
            ...derived.location,
            ...session.filteredForm,
            collectionKind: derived.selected.collectionKind ?? undefined,
            ...(target.kind === 'add'
              ? {
                  follow: derived.effectiveFollow,
                  defaultOffset: derived.parsedDefaultOffset ?? 0,
                }
              : {}),
          })
        }}
        onCancel={onClose}
      />
    </>
  )
}

function SelectedWorkCard({
  label,
  title,
  subtitle,
  actions,
}: {
  label: string
  title: string
  subtitle: ReactNode
  actions: ReactNode
}) {
  return (
    <div
      aria-label={label}
      className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-background/70 px-3 py-2"
    >
      <div className="min-w-0 flex-1">
        <div className="font-medium break-all">{title}</div>
        <div className="text-xs text-muted-foreground">{subtitle}</div>
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-1.5">{actions}</div>
    </div>
  )
}

function RefreshCollectionButton({
  size,
  disabled,
  onClick,
}: {
  size?: 'sm'
  disabled: boolean
  onClick: () => void
}) {
  return (
    <Tip content="重新请求远端平台获取最新分集列表">
      <Button type="button" variant="outline" size={size} disabled={disabled} onClick={onClick}>
        <RefreshCwIcon />
        刷新合集
      </Button>
    </Tip>
  )
}
