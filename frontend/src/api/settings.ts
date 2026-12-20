import { request, slowRequestTimeout } from './request'

/** 目录源的配置，不含 API key */
export interface CatalogSourceSettings {
  kind: string
  /** 同步和下载海报的地址 */
  url: string
  /** 浏览器访问的地址，空串表示沿用 url */
  publicUrl: string
  libraries: string[]
}

/** 追更的时间规则，单位秒 */
export interface FollowSettings {
  /** 后台扫描的间隔：目录同步进来新的集后最迟多久补建 */
  scanInterval: number
  /** 检查合集的周期 */
  checkInterval: number
}

/** 定时拉取的时间规则，单位秒 */
export interface ScheduledFetchSettings {
  /** 每个绑定两次定时拉取的最短间隔 */
  interval: number
  /** 绑定建出后多久之内定时拉取，0 表示关闭 */
  window: number
}

/** 远端弹幕源支持的能力 */
export interface SourceCapabilities {
  link: boolean
  collectionLink: boolean
  search: boolean
}

/** 远端弹幕源的凭据健康状态 */
export type SourceAuthHealth = 'valid' | 'invalid'

/** 远端弹幕源的凭据配置状态 */
export interface SourceAuth {
  configured: boolean
  detail?: string
  health?: SourceAuthHealth
  checkedAt?: string | null
  checkable?: boolean
}

/** 已注册的远端弹幕源设置 */
export interface SourceSettings {
  id: string
  name: string
  capabilities: SourceCapabilities
  auth: SourceAuth | null
}

/** 弹幕文件设置 */
export interface DanmakuFileSettings {
  extensions: string[]
}

/** 只读的配置，对应后端 GET /api/settings */
export interface Settings {
  /** 弹弹 API 的 token，null 表示没有设置 */
  dandanplayToken: string | null
  /** null 表示未配置目录源 */
  catalogSource: CatalogSourceSettings | null
  /** 定时同步的间隔，单位秒，0 表示关闭 */
  syncInterval: number
  /** 已注册的远端弹幕源及其能力、凭据配置状态（不含凭据原值） */
  sources: SourceSettings[]
  /** 当前支持的弹幕文件扩展名清单（小写、带前导点） */
  danmakuFile: DanmakuFileSettings
  follow: FollowSettings
  scheduledFetch: ScheduledFetchSettings
}

export function getSettings() {
  return request<Settings>({ url: '/settings' })
}

/** 按需检测指定源适配器的登录凭据是否有效（纯内存更新，不触碰数据库） */
export function checkSourceAuth(sourceId: string) {
  return request<SourceAuth>({
    url: `/sources/${sourceId}/auth-check`,
    method: 'POST',
    timeout: slowRequestTimeout,
  })
}
