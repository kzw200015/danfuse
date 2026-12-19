import { useQuery } from '@tanstack/react-query'

import { getSettings, type Settings, type SourceCapabilities } from '@/api/settings'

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

/** 是否有已启用的远端源具备指定能力；设置尚未加载时默认返回 true，避免入口先隐藏再闪现 */
export function hasSourceCapability(
  settings: Settings | undefined,
  capability: keyof SourceCapabilities,
): boolean {
  return settings ? settings.sources.some((s) => s.capabilities[capability]) : true
}

/** 当前支持的弹幕文件扩展名清单（小写、带前导点） */
export function danmakuFileExtensions(settings: Settings | undefined): readonly string[] {
  return settings?.danmakuFile.extensions ?? DEFAULT_DANMAKU_EXTENSIONS
}

/** 传给 <input type="file" accept=...> 的扩展名串 */
export function danmakuFileAccept(settings: Settings | undefined): string {
  return danmakuFileExtensions(settings).join(',')
}
