import { useCallback, useState } from 'react'
import { toast } from 'sonner'

import { copyText } from '@/lib/clipboard'

const DEFAULT_FAIL_MESSAGE = '浏览器不允许写剪贴板，请手动选中复制'

/** 剪贴板复制与统一反馈（成功 toast，失败提供原地可关闭错误信息） */
export function useCopyFeedback(defaultFailMessage = DEFAULT_FAIL_MESSAGE) {
  const [error, setError] = useState<string | null>(null)

  const copy = useCallback(
    async (text: string, successMessage: string, failMessage = defaultFailMessage) => {
      setError(null)
      if (await copyText(text)) {
        toast.success(successMessage)
        return true
      }
      setError(failMessage)
      return false
    },
    [defaultFailMessage],
  )

  const clearError = useCallback(() => setError(null), [])

  return { copy, error, clearError }
}
