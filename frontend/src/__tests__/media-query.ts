/** 语义化视口档位对应的测试宽度（px，1rem = 16px） */
export const VIEWPORT_WIDTHS = {
  mobile: 375,
  tablet: 768,
  laptop: 1024,
  desktop: 1440,
} as const

export type ViewportTier = keyof typeof VIEWPORT_WIDTHS

/** 按视口像素宽度求值宽度媒体查询（1rem = 16px），非宽度查询返回 false */
export function matchWidthQuery(query: string, widthPx: number): boolean {
  const q = query.trim()
  const range = /^\(\s*width\s*(<=|>=|<|>)\s*(\d+(?:\.\d+)?)(rem|px)\s*\)$/.exec(q)
  if (range) {
    const [, op, raw, unit] = range
    const threshold = Number(raw) * (unit === 'rem' ? 16 : 1)
    if (op === '<') return widthPx < threshold
    if (op === '<=') return widthPx <= threshold
    if (op === '>') return widthPx > threshold
    return widthPx >= threshold
  }
  const bound = /^\(\s*(min|max)-width\s*:\s*(\d+(?:\.\d+)?)(rem|px)\s*\)$/.exec(q)
  if (bound) {
    const [, kind, raw, unit] = bound
    const threshold = Number(raw) * (unit === 'rem' ? 16 : 1)
    return kind === 'min' ? widthPx >= threshold : widthPx <= threshold
  }
  return false
}
