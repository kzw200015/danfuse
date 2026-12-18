/**
 * 剧海报的地址，交给 <img> 加载。海报接口是统一响应约定的例外：成功时直接返回原始字节，不经过 request()。
 * 带上当前版本哈希后内容不会变（海报换了会换新哈希），浏览器可以永久缓存。
 */
export function seriesPosterUrl(seriesId: number, posterHash: string) {
  return `/api/series/${seriesId}/poster?v=${posterHash}`
}
