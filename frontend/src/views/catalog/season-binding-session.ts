import type {
  AdapterOption,
  Candidate,
  CollectionForm,
  CollectionSeasonBinding,
  EntryHashes,
  Preview,
} from '@/api/season-bindings'

import { parseOffset } from './catalog'

export type CollectionTarget =
  | {
      kind: 'add'
      seasonId: number
      seriesTitle: string
      originalTitle?: string | null
      initialLink?: string
      initialAdapter?: string
    }
  | {
      kind: 'edit'
      binding: CollectionSeasonBinding
      seriesTitle: string
      originalTitle?: string | null
    }

export interface PickedWork {
  adapter: string
  adapterName: string
  workId: string
  title: string
}

export type SourceInputMode = 'link' | 'search'

/** 合集季绑定表单的来源定位、消歧与新建选项状态（纯内存状态机，零 React 依赖） */
export interface CollectionSourceState {
  replacingLinkless: boolean
  link: string
  submittedLink: string
  selectedAdapter: string | null
  /** 用户在多源消歧后选中某一源时记住该链接对应的候选源，防止带 adapter 重发预览后切换条消失 */
  savedAdapters: { link: string; adapters: AdapterOption[] } | null
  pickedWork: PickedWork | null
  /** 手选的候选与新建态追更开关（null 表示自动取默认） */
  choice: { kind: string | null; follow: boolean | null }
  offsetText: string
}

export type OverridesEffect = 'clear' | 'restore' | null

export type CollectionSourceAction =
  | { type: 'setLink'; value: string }
  | { type: 'submitLink'; savedLink: string; savedAdapter: string | null }
  | { type: 'selectAdapter'; adapter: string; activeAdapters: AdapterOption[] }
  | { type: 'startReplaceLinkless' }
  | { type: 'keepOriginalLinkless' }
  | { type: 'switchMode' }
  | { type: 'pickWork'; work: PickedWork }
  | { type: 'clearPickedWork' }
  | { type: 'selectCandidate'; kind: string | null }
  | { type: 'setFollow'; follow: boolean }
  | { type: 'setOffsetText'; value: string }

const emptyChoice = { kind: null, follow: null } as const

export function initialCollectionSourceState(target: CollectionTarget): CollectionSourceState {
  const savedLink =
    target.kind === 'edit' ? (target.binding.link ?? '').trim() : (target.initialLink ?? '').trim()
  const initialAdapter =
    target.kind === 'edit'
      ? target.binding.link
        ? target.binding.adapter
        : null
      : (target.initialAdapter ?? null)
  return {
    replacingLinkless: false,
    link: savedLink,
    submittedLink: savedLink,
    selectedAdapter: initialAdapter,
    savedAdapters: null,
    pickedWork: null,
    choice: { ...emptyChoice },
    offsetText: '0',
  }
}

/**
 * 纯状态转移：凡是会改变目标合集来源的动作（切源、换链接、切模式、选作品、清空已选作品、开始更换无链接作品）
 * 都统一返回 overridesEffect: 'clear' 并清空 choice；点「保持原作品」返回 'restore'，
 * 从结构上杜绝事件回调里遗漏重置条目覆盖或候选选择。
 */
export function reduceCollectionSource(
  state: CollectionSourceState,
  action: CollectionSourceAction,
): { state: CollectionSourceState; overridesEffect: OverridesEffect } {
  switch (action.type) {
    case 'setLink':
      return { state: { ...state, link: action.value }, overridesEffect: null }

    case 'submitLink': {
      const nextLink = state.link.trim()
      if (!nextLink) return { state, overridesEffect: null }
      const changed = nextLink !== state.submittedLink
      return {
        state: {
          ...state,
          submittedLink: nextLink,
          selectedAdapter: changed
            ? nextLink === action.savedLink
              ? action.savedAdapter
              : null
            : state.selectedAdapter,
          savedAdapters: changed ? null : state.savedAdapters,
          choice: { ...emptyChoice },
        },
        overridesEffect: changed ? 'clear' : null,
      }
    }

    case 'selectAdapter':
      return {
        state: {
          ...state,
          savedAdapters: { link: state.submittedLink, adapters: action.activeAdapters },
          selectedAdapter: action.adapter,
          choice: { ...emptyChoice },
        },
        overridesEffect: 'clear',
      }

    case 'startReplaceLinkless':
      return {
        state: {
          ...state,
          replacingLinkless: true,
          pickedWork: null,
          choice: { ...emptyChoice },
        },
        overridesEffect: 'clear',
      }

    case 'keepOriginalLinkless':
      return {
        state: {
          ...state,
          replacingLinkless: false,
          pickedWork: null,
          link: '',
          submittedLink: '',
          selectedAdapter: null,
          savedAdapters: null,
          choice: { ...emptyChoice },
        },
        overridesEffect: 'restore',
      }

    case 'switchMode':
      // 仅切换输入 Tab（未选新作品/未提交新链接）时不清空条目覆盖，避免查看搜索源后切回原链接丢失已保存覆盖
      return {
        state: { ...state, choice: { ...emptyChoice } },
        overridesEffect: null,
      }

    case 'pickWork':
      return {
        state: { ...state, pickedWork: action.work, choice: { ...emptyChoice } },
        overridesEffect: 'clear',
      }

    case 'clearPickedWork':
      return {
        state: { ...state, pickedWork: null, choice: { ...emptyChoice } },
        overridesEffect: 'clear',
      }

    case 'selectCandidate':
      return {
        state: { ...state, choice: { kind: action.kind, follow: null } },
        overridesEffect: null,
      }

    case 'setFollow':
      return {
        state: { ...state, choice: { ...state.choice, follow: action.follow } },
        overridesEffect: null,
      }

    case 'setOffsetText':
      return { state: { ...state, offsetText: action.value }, overridesEffect: null }
  }
}

/**
 * 选中的候选：单候选或用户已手选优先；否则遵循后端预览标出的 current / defaultSelected，
 * 无默认选中（如 B 站稿件的多 P 与投稿合集）时保持未选中，等待用户明确选择。
 */
export function selectCandidate(candidates: Candidate[], kind: string | null) {
  if (candidates.length === 1) return candidates[0]
  if (kind !== null) return candidates.find((c) => c.collectionKind === kind)
  return candidates.find((c) => c.current) ?? candidates.find((c) => c.defaultSelected)
}

/**
 * 基于当前合集表单状态与预览结果派生定位负载、缓存键、多源消歧列表、候选、默认追更与快速本地预览标记。
 */
export function deriveCollectionSource({
  state,
  target,
  activeSourceMode,
  bangumiSources,
  preview,
  forcing,
}: {
  state: CollectionSourceState
  target: CollectionTarget
  activeSourceMode: SourceInputMode
  bangumiSources: AdapterOption[]
  preview: Preview | undefined
  forcing: boolean
}) {
  const isLinklessSaved = target.kind === 'edit' && !target.binding.link
  const savedLink =
    target.kind === 'edit' ? (target.binding.link ?? '').trim() : (target.initialLink ?? '').trim()
  const keepingLinkless = isLinklessSaved && !state.replacingLinkless
  const linkDirty =
    !keepingLinkless && activeSourceMode === 'link' && state.link.trim() !== state.submittedLink

  const location: Pick<CollectionForm, 'link' | 'adapter' | 'workId'> | null = keepingLinkless
    ? {}
    : activeSourceMode === 'search'
      ? state.pickedWork
        ? { adapter: state.pickedWork.adapter, workId: state.pickedWork.workId }
        : null
      : state.submittedLink
        ? {
            link: state.submittedLink,
            ...(state.selectedAdapter ? { adapter: state.selectedAdapter } : {}),
          }
        : null

  // 把来源定位纳入 previewKey，切源、换作品、切模式时立刻清空上一次成功的预览缓存，避免残留旧源候选
  const sourceIdentity = keepingLinkless
    ? 'saved-ref'
    : activeSourceMode === 'search'
      ? state.pickedWork
        ? `work:${state.pickedWork.adapter}:${state.pickedWork.workId}`
        : 'search-empty'
      : `link:${state.selectedAdapter ?? ''}:${state.submittedLink}`

  const returnedAdapters = preview?.adapters
  const initialBangumiAdapters =
    target.kind === 'add' &&
    target.initialAdapter &&
    state.submittedLink === savedLink &&
    bangumiSources.length > 1
      ? bangumiSources
      : null
  const activeAdapters =
    !keepingLinkless && activeSourceMode === 'link' && state.submittedLink
      ? ((returnedAdapters && returnedAdapters.length > 1 ? returnedAdapters : null) ??
        (state.savedAdapters?.link === state.submittedLink ? state.savedAdapters.adapters : null) ??
        initialBangumiAdapters)
      : null

  const isFastPreview =
    target.kind === 'edit' &&
    !forcing &&
    (keepingLinkless ||
      (activeSourceMode === 'link' &&
        state.submittedLink === savedLink &&
        (!state.selectedAdapter || state.selectedAdapter === target.binding.adapter)))

  const candidates = preview?.candidates ?? []
  const selected = selectCandidate(candidates, state.choice.kind)
  const hasMissingEpisode = selected?.items.some((item) => item.status === 'noEpisode') ?? false
  const defaultFollow = !(selected?.finished ?? false) || hasMissingEpisode
  const effectiveFollow =
    target.kind === 'add' ? (state.choice.follow ?? defaultFollow) : target.binding.follow
  const parsedDefaultOffset = parseOffset(state.offsetText)

  return {
    isLinklessSaved,
    savedLink,
    keepingLinkless,
    linkDirty,
    location,
    sourceIdentity,
    activeAdapters,
    isFromSavedItems: Boolean(preview?.fromSavedItems),
    isFastPreview,
    candidates,
    selected,
    hasMissingEpisode,
    effectiveFollow,
    parsedDefaultOffset,
  }
}

/** 文件夹预览缓存身份键：换文件夹或同名内容变化时立即隔离预览缓存，防止残留旧文件夹预览 */
export function folderPreviewIdentity(
  picked: { folder: string; hashes: EntryHashes[] } | null,
): string {
  if (!picked) return 'saved-folder'
  const entriesKey = picked.hashes.map((h) => `${h.label}:${h.sha256s.join(',')}`).join('|')
  return `picked:${picked.folder}:${entriesKey}`
}
