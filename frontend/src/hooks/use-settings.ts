import { useQuery } from '@tanstack/react-query'

import {
  getSettings,
  type Settings,
  type SourceCapabilities,
  type SourceSettings,
} from '@/api/settings'

const DEFAULT_DANMAKU_EXTENSIONS = ['.xml', '.json'] as const

export const settingsKeys = {
  detail: ['settings'] as const,
}

/** 只读的配置。改配置要重启服务，页面打开期间不会变，取一次就够了（凭据检测后由前端局部刷新） */
export function useSettings(options?: { refetchOnMount?: boolean | 'always' }) {
  return useQuery({
    queryKey: settingsKeys.detail,
    queryFn: getSettings,
    staleTime: Infinity,
    refetchOnMount: options?.refetchOnMount,
  })
}

/** 远端源当前是否可用（无需凭据，或已配置凭据） */
export function isSourceAvailable(source: SourceSettings): boolean {
  return source.auth === null || source.auth.configured
}

/** 是否有已启用的远端源具备指定能力；设置尚未加载时默认返回 true，避免入口先隐藏再闪现 */
export function hasSourceCapability(
  settings: Settings | undefined,
  capability: keyof SourceCapabilities,
): boolean {
  return settings ? settings.sources.some((s) => s.capabilities[capability]) : true
}

/** 当前可用的可搜源列表；设置尚未加载时返回空数组，避免未配置时先闪现「搜索源」入口 */
export function usableSearchSources(settings: Settings | undefined): SourceSettings[] {
  return settings
    ? settings.sources.filter((s) => s.capabilities.search && isSourceAvailable(s))
    : []
}

/** 当前可用于 Bangumi 合集快捷绑定的源列表（Animeko 与已配置凭据的弹弹play） */
export function bangumiCollectionSources(settings: Settings | undefined): SourceSettings[] {
  if (!settings) return []
  return settings.sources.filter(
    (s) =>
      (s.id === 'animeko' || s.id === 'dandanplay') &&
      s.capabilities.collectionLink &&
      isSourceAvailable(s),
  )
}

/** 当前支持的弹幕文件扩展名清单（小写、带前导点） */
export function danmakuFileExtensions(settings: Settings | undefined): readonly string[] {
  return settings?.danmakuFile.extensions ?? DEFAULT_DANMAKU_EXTENSIONS
}

/** 传给 <input type="file" accept=...> 的扩展名串 */
export function danmakuFileAccept(settings: Settings | undefined): string {
  return danmakuFileExtensions(settings).join(',')
}
