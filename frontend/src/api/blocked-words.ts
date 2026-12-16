import { request } from './request'

/** keyword 关键词：归一化后包含即命中；regex 正则：RE2 语法，对原始正文匹配 */
export type BlockedWordKind = 'keyword' | 'regex'

/** 屏蔽词：正文命中的弹幕不由弹弹 API 输出，对应后端 blockword.BlockedWord */
export interface BlockedWord {
  id: number
  kind: BlockedWordKind
  /** 去掉首尾空白的原文 */
  pattern: string
  createdAt: string
}

/** 全部屏蔽词，新加的在前 */
export function listBlockedWords() {
  return request<BlockedWord[]>({ url: '/blocked-words' })
}

/** 新增一条屏蔽词；内容不合法时 400，已有相同的时 409 */
export function createBlockedWord(kind: BlockedWordKind, pattern: string) {
  return request<BlockedWord>({ url: '/blocked-words', method: 'POST', data: { kind, pattern } })
}

export function deleteBlockedWord(id: number) {
  return request<null>({ url: `/blocked-words/${id}`, method: 'DELETE' })
}

export interface BatchBlockedWordItem {
  kind: BlockedWordKind
  pattern: string
}

export interface BatchBlockedWordsResult {
  created: number
  skipped: number
  items: BlockedWord[]
}

/** 批量导入屏蔽词；自动忽略重复，遇非法规则整批返回 400 并指明行号 */
export function batchCreateBlockedWords(items: BatchBlockedWordItem[]) {
  return request<BatchBlockedWordsResult>({
    url: '/blocked-words/batch',
    method: 'POST',
    data: { items },
  })
}

export interface BlockedWordTestSample {
  timeMs: number
  text: string
}

export interface BlockedWordTestResult {
  total: number
  matched: number
  samples: BlockedWordTestSample[]
}

/** 针对指定集试测一条屏蔽词（不入库） */
export function testBlockedWord(kind: BlockedWordKind, pattern: string, episodeId: number) {
  return request<BlockedWordTestResult>({
    url: '/blocked-words/test',
    method: 'POST',
    data: { kind, pattern, episodeId },
  })
}
