import type { EntryHashes } from '@/api/season-bindings'
import { sha256 as sha256Bytes } from '@noble/hashes/sha2.js'
import { bytesToHex } from '@noble/hashes/utils.js'

import { naturalOrder } from './catalog'

/** 文件夹里的一个条目：一个子目录，或顶层平铺的一份文件 */
export interface UploadEntry {
  /** 条目名称，不带文件夹名：子目录名，或去掉扩展名的文件名 */
  label: string
  /** 条目里的文件，各自带着以所选文件夹名开头的相对路径（webkitRelativePath） */
  files: File[]
}

/**
 * 分组的结果：所选的文件夹名、条目与忽略的（不支持扩展名的）份数，或给用户看的错误（超过两层、没有支持的弹幕文件、条目名称重复），
 * 出错时不进入预览。后端按同一套规则校验
 */
export type FolderGrouping =
  | { ok: true; folder: string; entries: UploadEntry[]; ignored: number }
  | { ok: false; error: string }

function stripExtension(name: string) {
  const dot = name.lastIndexOf('.')
  return dot > 0 ? name.slice(0, dot) : name
}

function hasSupportedExtension(path: string, extensions: readonly string[]): boolean {
  const base = path.slice(path.lastIndexOf('/') + 1).toLowerCase()
  return extensions.some((ext) => base.length > ext.length && base.endsWith(ext))
}

/** 把目录选择选出的文件按相对路径（webkitRelativePath）分成条目；extensions 须为小写带前导点（如 ['.xml']） */
export function groupFolderFiles(
  files: readonly File[],
  extensions: readonly string[] = ['.xml'],
): FolderGrouping {
  if (files.length > 0 && files.every((f) => !f.webkitRelativePath)) {
    return {
      ok: false,
      error: '当前浏览器不支持选择文件夹，请改用桌面浏览器按季上传，或进入单集上传弹幕文件',
    }
  }
  // 浏览器给出的顺序不确定，先按路径的自然顺序排好（2 在 10 前面），条目里的文件与"第一份越界文件"都按这个顺序
  const sorted = files.toSorted((a, b) =>
    naturalOrder.compare(a.webkitRelativePath, b.webkitRelativePath),
  )
  const entries = new Map<string, UploadEntry>()
  let folderName = ''
  let ignored = 0
  for (const file of sorted) {
    const path = file.webkitRelativePath
    if (!hasSupportedExtension(path, extensions)) {
      ignored++
      continue
    }
    // 目录选择给出的路径以所选文件夹名开头：文件夹/x.<ext> 或 文件夹/子目录/x.<ext>
    const [folder = '', child = '', ...rest] = path.split('/')
    if (rest.length > 1) {
      return {
        ok: false,
        error: `目录最多两层（文件夹 / 子目录 / 文件），这份文件超出了：${path}`,
      }
    }
    // 子目录里的文件按子目录合成一个条目，顶层平铺的文件各自一个条目
    const flat = rest.length === 0
    const key = flat ? path : `${folder}/${child}/`
    let entry = entries.get(key)
    if (!entry) {
      const name = flat ? stripExtension(child) : child
      entry = { label: name, files: [] }
      entries.set(key, entry)
    }
    entry.files.push(file)
    folderName = folder
  }
  if (entries.size === 0) {
    return { ok: false, error: '所选文件夹里没有支持的弹幕文件' }
  }
  const labels = new Set<string>()
  for (const { label } of entries.values()) {
    if (labels.has(label)) {
      return { ok: false, error: `条目名称重复：${label}` }
    }
    labels.add(label)
  }
  return {
    ok: true,
    folder: folderName,
    entries: [...entries.values()].toSorted((a, b) => naturalOrder.compare(a.label, b.label)),
    ignored,
  }
}

/**
 * 一份文件内容的 SHA-256，小写十六进制。优先用 WebCrypto；它只在安全上下文（HTTPS、localhost）里有，
 * 自托管用 http://局域网 IP 打开时没有，改用纯 JS 的实现
 */
async function sha256(file: File) {
  const content = await file.arrayBuffer()
  const digest = globalThis.crypto?.subtle
    ? new Uint8Array(await crypto.subtle.digest('SHA-256', content))
    : sha256Bytes(new Uint8Array(content))
  return bytesToHex(digest)
}

/**
 * 算出各条目每份文件的 SHA-256（顺序与文件相同），预览时代替文件本身发给后端：
 * 编辑时后端按"名称 + 文件哈希的集合"与保存的条目对上。
 * 顺序处理并在文件间让出主线程，避免 HTTP 内网环境下纯 JS 哈希阻塞界面，同时通过 onProgress 汇报进度。
 */
export async function hashEntries(
  entries: readonly UploadEntry[],
  onProgress?: (done: number, total: number) => void,
): Promise<EntryHashes[]> {
  const total = entries.reduce((sum, e) => sum + e.files.length, 0)
  let done = 0
  const result: EntryHashes[] = []
  for (const entry of entries) {
    const sha256s: string[] = []
    for (const file of entry.files) {
      sha256s.push(await sha256(file))
      done++
      onProgress?.(done, total)
      // 无 Web Crypto（退回纯 JS SHA-256）且非最后一份时让出主线程，避免界面卡顿
      if (done < total && !globalThis.crypto?.subtle) {
        await new Promise((r) => setTimeout(r, 0))
      }
    }
    result.push({ label: entry.label, sha256s })
  }
  return result
}
