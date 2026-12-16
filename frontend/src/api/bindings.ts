import { request, slowRequestTimeout, uploadRequestTimeout } from './request'

export type BindingStatus = 'active' | 'dead'

/** 绑定：一集与一个弹幕源的对应关系，对应后端 service.View；按 kind 区分弹幕源的形态 */
export type Binding = RemoteBinding | FileBinding

/** 远端弹幕源（贴链接或季绑定补建）建的绑定 */
export interface RemoteBinding extends BindingBase {
  kind: 'remote'
  /** 源适配器的 ID */
  adapter: string
  /** 弹幕源在平台上的地址；源无网页链接时为 null */
  sourceUrl: string | null
  /** 弹幕源视频的时长，秒；无时长时为 null */
  duration: number | null
}

/** 上传弹幕文件建的绑定：没有适配器、链接和时长，不会失效 */
export interface FileBinding extends BindingBase {
  kind: 'file'
  adapter: null
  sourceUrl: null
  duration: null
}

interface BindingBase {
  id: number
  /** 例如"B 站投稿 BV1xx411c7XX P2"、"弹幕文件 · 5 份" */
  sourceLabel: string
  /** 弹幕源的标题；用弹幕文件建的取第一份文件的文件名 */
  title: string
  /** 秒，正数表示弹幕延后 */
  offset: number
  /** dead 表示上次拉取时弹幕源已不存在，已保存的弹幕仍照常输出 */
  status: BindingStatus
  danmakuCount: number
  /** 弹幕内容的版本：插入了新弹幕、或替换了全部弹幕时加 1，改偏移不变 */
  contentVersion: number
  /** 最晚一条弹幕的时间，毫秒，未校正；没有弹幕时为 0 */
  maxTimeMs: number
  lastFetchedAt: string | null
  fetchAttemptedAt: string | null
  lastError: string | null
  /** 建出这个绑定的季绑定；在集上手动建的为 null */
  seasonBindingId: number | null
}

/** 贴链接给一集创建绑定，当场拉取全部弹幕；拉取失败时不创建 */
export function createBinding(episodeId: number, url: string) {
  return request<Binding>({
    url: `/episodes/${episodeId}/bindings`,
    method: 'POST',
    data: { url },
    timeout: slowRequestTimeout,
  })
}

export interface RefetchResult {
  binding: Binding
  /** 新增条数；清空后重新拉取时为这次的总条数 */
  added: number
}

/**
 * 重新拉取一个绑定的全部弹幕。clear 为 false 时只插入新弹幕；为 true 时拉取成功后替换现有弹幕。
 * 拉取失败时不改动弹幕；弹幕源不存在（422）时后端把绑定标为失效。
 */
export function refetchBinding(id: number, clear: boolean) {
  return request<RefetchResult>({
    url: `/bindings/${id}/refetch`,
    method: 'POST',
    data: { clear },
    timeout: slowRequestTimeout,
  })
}

/** 修改绑定（任意绑定可改偏移，独立文件绑定可改标题） */
export function updateBinding(id: number, data: { offset?: number; title?: string }) {
  return request<Binding>({ url: `/bindings/${id}`, method: 'PATCH', data })
}

/** 改偏移（秒，正数表示弹幕延后） */
export function updateBindingOffset(id: number, offset: number) {
  return updateBinding(id, { offset })
}

export type SeasonRefetchScope = 'all' | 'dead'

export interface SeasonRefetchResult {
  queued: number
  running: boolean
}

/** 按季在后台批量重新拉取远端绑定；scope 为 dead 时仅重试失效绑定 */
export function refetchSeason(seasonId: number, scope: SeasonRefetchScope = 'all') {
  return request<SeasonRefetchResult>({
    url: `/seasons/${seasonId}/refetch`,
    method: 'POST',
    data: { scope },
  })
}

/** 删除绑定，它的弹幕一起删除 */
export function deleteBinding(id: number) {
  return request<null>({ url: `/bindings/${id}`, method: 'DELETE' })
}

/** 一组文件放进 multipart 请求的 files 字段 */
function filesForm(files: File[]) {
  const form = new FormData()
  for (const f of files) form.append('files', f)
  return form
}

function uploadProgressConfig(onProgress?: (progress: number) => void) {
  if (!onProgress) return {}
  return {
    onUploadProgress: (e: { progress?: number; loaded: number; total?: number }) =>
      onProgress(e.progress ?? (e.total ? e.loaded / e.total : 0)),
  }
}

/**
 * 上传弹幕文件给一集创建绑定：一次上传的几份文件合起来是一个弹幕源，后端当场解析、保存。
 * 有一份认不出就不创建（422）。上传的文件可能有几十 MB，不设超时。
 */
export function createFileBinding(
  episodeId: number,
  files: File[],
  onProgress?: (progress: number) => void,
) {
  return request<Binding>({
    url: `/episodes/${episodeId}/file-bindings`,
    method: 'POST',
    data: filesForm(files),
    timeout: uploadRequestTimeout,
    ...uploadProgressConfig(onProgress),
  })
}

export interface AppendFilesResult {
  binding: Binding
  /** 新加入的份数 */
  files: number
  /** 绑定里已有、跳过的份数（按内容判断） */
  skipped: number
  /** 新增的弹幕条数 */
  added: number
}

/** 追加文件：往用弹幕文件建的绑定里再加入弹幕文件，只增不删；有一份认不出就什么都不加（422） */
export function appendBindingFiles(
  id: number,
  files: File[],
  onProgress?: (progress: number) => void,
) {
  return request<AppendFilesResult>({
    url: `/bindings/${id}/files`,
    method: 'POST',
    data: filesForm(files),
    timeout: uploadRequestTimeout,
    ...uploadProgressConfig(onProgress),
  })
}

/** 重新解析：按保存的全部弹幕文件重新解析，替换现有弹幕 */
export function reparseBinding(id: number) {
  return request<Binding>({
    url: `/bindings/${id}/reparse`,
    method: 'POST',
    timeout: slowRequestTimeout,
  })
}

/** 绑定里的一份弹幕文件 */
export interface BindingFile {
  id: number
  name: string
  /** 字节 */
  size: number
  /** 加入绑定的时间；季绑定建出的文件绑定的文件在条目上，没有加入时间，为 null */
  uploadedAt: string | null
}

/** 用弹幕文件建的绑定里的文件，按加入的顺序 */
export function listBindingFiles(id: number) {
  return request<BindingFile[]>({ url: `/bindings/${id}/files` })
}

/** 从独立文件绑定中删除单份文件并自动按剩余文件重新解析；最后一份时后端返回 409 */
export function deleteBindingFile(bindingId: number, fileId: number) {
  return request<Binding>({
    url: `/bindings/${bindingId}/files/${fileId}`,
    method: 'DELETE',
    timeout: slowRequestTimeout,
  })
}

/** 弹幕的类型，沿用 B 站的编号：1 滚动、4 底部、5 顶部、6 逆向 */
export type DanmakuMode = 1 | 4 | 5 | 6

/** 绑定保存的一条弹幕 */
export interface DanmakuItem {
  /** 弹幕源时间：相对弹幕源视频开头的毫秒数，未校正 */
  timeMs: number
  mode: DanmakuMode
  /** RGB888 */
  color: number
  text: string
}

export interface DanmakuPage {
  items: DanmakuItem[]
  /** 下一页的游标，没有下一页时为 null */
  next: string | null
}

/**
 * 绑定保存的弹幕，按弹幕源时间升序分页。fromMs 用于跳转：只取弹幕源时间在它及以后的，翻页时照传；
 * q 为可选正文包含匹配关键词；after 为上一页的游标，不传时从头取。
 */
export function listBindingDanmaku(id: number, fromMs: number | null, after?: string, q?: string) {
  const query = q?.trim()
  return request<DanmakuPage>({
    url: `/bindings/${id}/danmaku`,
    params: { fromMs: fromMs ?? undefined, after, q: query || undefined },
  })
}
