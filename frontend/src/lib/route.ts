/**
 * 地址栏里的 ID（目录页的剧、同步页的 ?run=）：规范写法的正整数，否则为 undefined。
 * "01""1e1"都不算，与季、集 ID 按字符串比较的结果一致。
 */
export function parseId(param: string) {
  return /^[1-9]\d*$/.test(param) ? Number(param) : undefined
}

export const BLOCKED_WORDS_SECTION_ID = 'blocked-words'
export const EPISODE_QUERY_PARAM = 'episode'

/** 从弹幕查看器携当前集 ID 直达设置页试测屏蔽词的地址 */
export function blockedWordsTestPath(episodeId: number) {
  return `/settings?${EPISODE_QUERY_PARAM}=${episodeId}#${BLOCKED_WORDS_SECTION_ID}`
}
