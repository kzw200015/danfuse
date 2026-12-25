import { request, slowRequestTimeout } from './request'

/** 简繁转换策略：follow 遵循客户端 chConvert，其余三项强制覆盖客户端参数 */
export type ChConvertMode = 'follow' | 'none' | 'simplified' | 'traditional'

/** 目录源的配置，不含 API key 明文 */
export interface CatalogSourceSettings {
  kind: string
  /** 同步和下载海报的地址 */
  url: string
  /** 浏览器访问的地址，空串表示沿用 url */
  publicUrl: string
  libraries: string[]
  /** 列表请求超时，单位毫秒 */
  listTimeoutMs: number
  /** 海报请求超时，单位毫秒 */
  posterTimeoutMs: number
  /** 是否已配置 API key */
  apiKeyConfigured: boolean
}

/** 定时同步设置，intervalMs 单位毫秒（0 表示关闭） */
export interface SyncSettings {
  intervalMs: number
  keepRuns: number
}

/** 追更的时间规则，单位毫秒 */
export interface FollowSettings {
  /** 后台扫描的间隔：目录同步进来新的集后最迟多久补建 */
  scanIntervalMs: number
  /** 检查合集的周期 */
  checkIntervalMs: number
}

/** 定时拉取的时间规则，单位毫秒 */
export interface ScheduledFetchSettings {
  /** 每个绑定两次定时拉取的最短间隔 */
  intervalMs: number
  /** 绑定建出后多久之内定时拉取，0 表示关闭 */
  windowMs: number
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

/** B 站源非敏感配置 */
export interface BilibiliSourceConfig {
  sessdataConfigured: boolean
  requestsPerSecond: number
  burst: number
  fetchConcurrency: number
  /** 单次请求超时，单位毫秒 */
  requestTimeoutMs: number
}

/** 动画疯源非敏感配置 */
export interface BahamutSourceConfig {
  requestsPerSecond: number
  burst: number
  /** 单次请求超时，单位毫秒 */
  requestTimeoutMs: number
  /** 脱敏后的代理地址（含账密时 userinfo 显示为 ***） */
  proxy: string
  proxyHasCredentials: boolean
}

/** Animeko 源非敏感配置 */
export interface AnimekoSourceConfig {
  baseUrl: string
  /** 全局最小请求间隔，单位毫秒 */
  rateLimitMs: number
  /** 脱敏后的代理地址（含账密时 userinfo 显示为 ***） */
  proxy: string
  proxyHasCredentials: boolean
}

/** 弹弹play 源非敏感配置 */
export interface DandanplaySourceConfig {
  appIdConfigured: boolean
  appSecretConfigured: boolean
  withRelated: boolean
  baseUrl: string
  /** 全局最小请求间隔，单位毫秒 */
  rateLimitMs: number
  /** 脱敏后的代理地址（含账密时 userinfo 显示为 ***） */
  proxy: string
  proxyHasCredentials: boolean
}

/** 已注册的远端弹幕源设置 */
export interface SourceSettings {
  id: string
  name: string
  capabilities: SourceCapabilities
  auth: SourceAuth | null
  bilibili?: BilibiliSourceConfig
  bahamut?: BahamutSourceConfig
  animeko?: AnimekoSourceConfig
  dandanplay?: DandanplaySourceConfig
}

/** 弹幕文件设置（扩展名与上传上限） */
export interface DanmakuFileSettings {
  extensions: string[]
  maxFiles: number
  maxFileMb: number
  maxUploadMb: number
  seasonMaxFiles: number
  seasonMaxUploadMb: number
}

/** 系统设置，对应后端 GET /api/settings */
export interface Settings {
  /** 弹弹 API 的 token，null 表示没有设置 */
  dandanplayToken: string | null
  /** 弹弹 API 默认简繁转换策略 */
  chConvert: ChConvertMode
  /** null 表示未配置目录源 */
  catalogSource: CatalogSourceSettings | null
  /** 定时同步配置 */
  sync: SyncSettings
  /** 追更的时间规则 */
  follow: FollowSettings
  /** 定时拉取的时间规则 */
  scheduledFetch: ScheduledFetchSettings
  /** 弹幕文件扩展名清单及上传上限 */
  danmakuFile: DanmakuFileSettings
  /** 已注册的远端弹幕源及其能力、凭据健康状态与非敏感配置（不含凭据明文与代理账密） */
  sources: SourceSettings[]
}

export function getSettings() {
  return request<Settings>({ url: '/settings' })
}

export function updateDandanplaySettings(token: string) {
  return request<Settings>({
    url: '/settings/dandanplay',
    method: 'PUT',
    data: { token },
  })
}

export function updateChConvertSettings(mode: ChConvertMode) {
  return request<Settings>({
    url: '/settings/ch-convert',
    method: 'PUT',
    data: { mode },
  })
}

export function updateScheduledFetchSettings(data: ScheduledFetchSettings) {
  return request<Settings>({
    url: '/settings/scheduled-fetch',
    method: 'PUT',
    data,
  })
}

export function updateFollowSettings(data: FollowSettings) {
  return request<Settings>({
    url: '/settings/follow',
    method: 'PUT',
    data,
  })
}

export interface UpdateCatalogSourceRequest {
  kind: '' | 'jellyfin'
  url?: string
  publicUrl?: string
  /** 三态：省略或 null 保持原值；空串显式清空（启用时校验返回 400）；非空覆盖 */
  apiKey?: string | null
  libraries?: string[]
  /** 列表请求超时，单位毫秒 */
  listTimeoutMs?: number
  /** 海报请求超时，单位毫秒 */
  posterTimeoutMs?: number
}

export interface TestCatalogSourceRequest {
  kind?: 'jellyfin'
  url: string
  /** 省略或 null 时复用数据库已保存的 API Key */
  apiKey?: string | null
  /** 列表请求超时，单位毫秒 */
  listTimeoutMs?: number
}

export interface CatalogSourceLibrary {
  name: string
  collectionType: string
  supported: boolean
}

export interface TestCatalogSourceResponse {
  libraries: CatalogSourceLibrary[]
}

export function updateCatalogSourceSettings(data: UpdateCatalogSourceRequest) {
  return request<Settings>({
    url: '/settings/catalog-source',
    method: 'PUT',
    data,
  })
}

export function testCatalogSource(data: TestCatalogSourceRequest) {
  return request<TestCatalogSourceResponse>({
    url: '/settings/catalog-source/test',
    method: 'POST',
    data,
    timeout: slowRequestTimeout,
  })
}

export interface UpdateSyncSettingsRequest {
  /** 定时同步间隔，单位毫秒（0 表示关闭） */
  intervalMs: number
  /** 同步记录保留次数，至少 1 */
  keepRuns: number
}

export function updateSyncSettings(data: UpdateSyncSettingsRequest) {
  return request<Settings>({
    url: '/settings/sync',
    method: 'PUT',
    data,
  })
}

/** 更新弹幕文件上传上限请求参数（五项均须 >= 1） */
export type UpdateDanmakuFileInput = Omit<DanmakuFileSettings, 'extensions'>

export function updateDanmakuFileSettings(input: UpdateDanmakuFileInput) {
  return request<Settings>({
    url: '/settings/danmaku-file',
    method: 'PUT',
    data: input,
  })
}

/** 更新 B 站远端弹幕源参数；sessdata 省略或为 null 保持原值，空串显式清空，非空覆盖 */
export interface UpdateBilibiliSourceParams {
  sessdata?: string | null
  requestsPerSecond: number
  burst: number
  fetchConcurrency: number
  /** 单次请求超时，单位毫秒 */
  requestTimeoutMs: number
}

export function updateBilibiliSourceSettings(params: UpdateBilibiliSourceParams) {
  return request<Settings>({
    url: '/settings/sources/bilibili',
    method: 'PUT',
    data: params,
  })
}

/** 更新动画疯远端弹幕源参数；proxy 省略或为 null 保持原值，空串显式清空，非空覆盖 */
export interface UpdateBahamutSourceParams {
  requestsPerSecond: number
  burst: number
  /** 单次请求超时，单位毫秒 */
  requestTimeoutMs: number
  proxy?: string | null
}

export function updateBahamutSourceSettings(params: UpdateBahamutSourceParams) {
  return request<Settings>({
    url: '/settings/sources/bahamut',
    method: 'PUT',
    data: params,
  })
}

/** 更新 Animeko 远端弹幕源参数；proxy 省略或为 null 保持原值，空串显式清空，非空覆盖 */
export interface UpdateAnimekoSourceParams {
  baseUrl: string
  /** 全局最小请求间隔，单位毫秒 */
  rateLimitMs: number
  proxy?: string | null
}

export function updateAnimekoSourceSettings(params: UpdateAnimekoSourceParams) {
  return request<Settings>({
    url: '/settings/sources/animeko',
    method: 'PUT',
    data: params,
  })
}

/** 更新弹弹play 远端弹幕源参数；appId/appSecret/proxy 省略或为 null 保持原值，空串显式清空，非空覆盖 */
export interface UpdateDandanplaySourceParams {
  appId?: string | null
  appSecret?: string | null
  withRelated: boolean
  baseUrl: string
  /** 全局最小请求间隔，单位毫秒 */
  rateLimitMs: number
  proxy?: string | null
}

export function updateDandanplaySourceSettings(params: UpdateDandanplaySourceParams) {
  return request<Settings>({
    url: '/settings/sources/dandanplay',
    method: 'PUT',
    data: params,
  })
}

/** 按需检测指定源适配器的登录凭据是否有效（纯内存更新，不触碰数据库） */
export function checkSourceAuth(sourceId: string) {
  return request<SourceAuth>({
    url: `/sources/${sourceId}/auth-check`,
    method: 'POST',
    timeout: slowRequestTimeout,
  })
}
