import { useQuery } from '@tanstack/react-query'

import { getChConvert } from '@/api/ch-convert'

export const chConvertKeys = {
  detail: ['ch-convert'] as const,
}

/** 弹弹 API 默认简繁转换设置 */
export function useChConvert() {
  return useQuery({ queryKey: chConvertKeys.detail, queryFn: getChConvert })
}
