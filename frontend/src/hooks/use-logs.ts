import { useQuery } from '@tanstack/react-query'

import { listLogs } from '@/api/logs'

export const logKeys = {
  list: ['logs'] as const,
}

const pollInterval = 2000

/** 内存日志快照；默认不轮询，开启自动刷新后每 2 秒轮询一次 */
export function useLogs(autoRefresh = false) {
  return useQuery({
    queryKey: logKeys.list,
    queryFn: listLogs,
    refetchInterval: autoRefresh ? pollInterval : false,
  })
}
