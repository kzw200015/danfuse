import { describe, expect, it } from 'vitest'

import { seasonBinding } from '@/__tests__/utils'
import type { Candidate, Preview } from '@/api/season-bindings'

import {
  deriveCollectionSource,
  folderPreviewIdentity,
  initialCollectionSourceState,
  reduceCollectionSource,
  selectCandidate,
  type CollectionTarget,
} from '../season-binding-session'

function candidate(patch: Partial<Candidate> = {}): Candidate {
  return {
    collectionKind: 'bangumi',
    title: '星海旅人',
    sourceUrl: null,
    sourceLabel: 'B 站番剧',
    finished: false,
    numberedByRule: false,
    current: false,
    defaultSelected: true,
    items: [],
    removed: [],
    overrides: [],
    hasPinConflict: false,
    summary: { create: 1, replace: 0, remove: 0, keep: 0 },
    ...patch,
  }
}

describe('reduceCollectionSource', () => {
  const editLinkless: CollectionTarget = {
    kind: 'edit',
    binding: seasonBinding(1, { link: null, adapter: 'animeko' }),
    seriesTitle: '星海旅人',
  }

  it('凡切换目标来源的动作均清空 choice 并通知清空条目覆盖，保持原作品恢复已保存覆盖', () => {
    const init = initialCollectionSourceState(editLinkless)
    const withChoice = reduceCollectionSource(init, { type: 'selectCandidate', kind: 'ugc' }).state

    // 开始更换无链接作品 → 清空 choice + clear overrides
    const replacing = reduceCollectionSource(withChoice, { type: 'startReplaceLinkless' })
    expect(replacing.overridesEffect).toBe('clear')
    expect(replacing.state.replacingLinkless).toBe(true)
    expect(replacing.state.choice.kind).toBeNull()

    // 仅切 Tab 模式（未选新作品）→ 清空 choice 但不清空条目覆盖，避免切回原链接丢失已保存覆盖
    const switched = reduceCollectionSource(
      { ...replacing.state, choice: { kind: 'multi', follow: false } },
      { type: 'switchMode' },
    )
    expect(switched.overridesEffect).toBeNull()
    expect(switched.state.choice).toEqual({ kind: null, follow: null })

    // 选中搜索作品 / 点「更换作品」清空已选作品 → 均 clear overrides
    const picked = reduceCollectionSource(switched.state, {
      type: 'pickWork',
      work: { adapter: 'animeko', adapterName: 'Animeko', workId: '100', title: '星海旅人' },
    })
    expect(picked.overridesEffect).toBe('clear')
    expect(picked.state.pickedWork?.workId).toBe('100')

    const cleared = reduceCollectionSource(picked.state, { type: 'clearPickedWork' })
    expect(cleared.overridesEffect).toBe('clear')
    expect(cleared.state.pickedWork).toBeNull()

    // 保持原作品 → restore overrides
    const restored = reduceCollectionSource(cleared.state, { type: 'keepOriginalLinkless' })
    expect(restored.overridesEffect).toBe('restore')
    expect(restored.state.replacingLinkless).toBe(false)
  })

  it('提交相同链接不误清条目覆盖，提交新链接或切源适配器时清空覆盖并保留消歧源列表', () => {
    const addTarget: CollectionTarget = {
      kind: 'add',
      seasonId: 11,
      seriesTitle: '星海旅人',
      initialLink: 'https://bgm.tv/subject/100',
      initialAdapter: 'animeko',
    }
    const init = initialCollectionSourceState(addTarget)

    // 原链接重复点「预览」：不清空覆盖
    const same = reduceCollectionSource(init, {
      type: 'submitLink',
      savedLink: 'https://bgm.tv/subject/100',
      savedAdapter: null,
    })
    expect(same.overridesEffect).toBeNull()

    // 切源适配器：记住消歧列表并清空覆盖
    const adapters = [
      { id: 'animeko', name: 'Animeko' },
      { id: 'dandanplay', name: '弹弹play' },
    ]
    const switched = reduceCollectionSource(init, {
      type: 'selectAdapter',
      adapter: 'dandanplay',
      activeAdapters: adapters,
    })
    expect(switched.overridesEffect).toBe('clear')
    expect(switched.state.selectedAdapter).toBe('dandanplay')
    expect(switched.state.savedAdapters).toEqual({
      link: 'https://bgm.tv/subject/100',
      adapters,
    })

    // 换新链接提交：清空覆盖与已存消歧列表
    const edited = reduceCollectionSource(switched.state, {
      type: 'setLink',
      value: ' https://bgm.tv/subject/200 ',
    }).state
    const submitted = reduceCollectionSource(edited, {
      type: 'submitLink',
      savedLink: 'https://bgm.tv/subject/100',
      savedAdapter: null,
    })
    expect(submitted.overridesEffect).toBe('clear')
    expect(submitted.state.submittedLink).toBe('https://bgm.tv/subject/200')
    expect(submitted.state.selectedAdapter).toBeNull()
    expect(submitted.state.savedAdapters).toBeNull()
  })
})

describe('deriveCollectionSource & folderPreviewIdentity', () => {
  it('按 returnedAdapters > savedAdapters > initialBangumiAdapters 顺序派生多源消歧列表，并正确推导默认追更与快速本地预览', () => {
    const bangumiSources = [
      { id: 'animeko', name: 'Animeko' },
      { id: 'dandanplay', name: '弹弹play' },
    ]
    const target: CollectionTarget = {
      kind: 'add',
      seasonId: 11,
      seriesTitle: '星海旅人',
      initialLink: 'https://bgm.tv/subject/100',
      initialAdapter: 'animeko',
    }
    const state = initialCollectionSourceState(target)
    const preview: Preview = {
      fromSavedItems: false,
      candidates: [
        candidate({
          finished: true,
          items: [
            {
              entryKey: 'k1',
              label: '第 1 话',
              number: 1,
              episodeNumber: null,
              status: 'noEpisode',
              matchSource: 'auto',
              reason: null,
              replaces: null,
            },
          ],
        }),
      ],
    }

    const derived = deriveCollectionSource({
      state,
      target,
      activeSourceMode: 'link',
      bangumiSources,
      preview,
      forcing: false,
    })
    expect(derived.activeAdapters).toEqual(bangumiSources)
    expect(derived.hasMissingEpisode).toBe(true)
    // 已完结但目录缺集时默认开启追更
    expect(derived.effectiveFollow).toBe(true)
    expect(derived.isFastPreview).toBe(false)
    expect(derived.linkDirty).toBe(false)
  })

  it('多候选选择优先手选，其次 current 与 defaultSelected', () => {
    const a = candidate({ collectionKind: 'multiPage', defaultSelected: false, current: false })
    const b = candidate({ collectionKind: 'ugcSeason', defaultSelected: true, current: false })
    expect(selectCandidate([a, b], null)).toBe(b)
    expect(selectCandidate([a, b], 'multiPage')).toBe(a)
  })

  it('folderPreviewIdentity 区分未选、不同文件夹名与同名不同哈希内容', () => {
    expect(folderPreviewIdentity(null)).toBe('saved-folder')
    const k1 = folderPreviewIdentity({
      folder: '星海旅人',
      hashes: [{ label: '01.xml', sha256s: ['aaa'] }],
    })
    const k2 = folderPreviewIdentity({
      folder: '星海旅人',
      hashes: [{ label: '01.xml', sha256s: ['bbb'] }],
    })
    expect(k1).not.toBe(k2)
  })
})
