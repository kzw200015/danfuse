import { useMemo, useState, type SetStateAction } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import type { Settings } from '@/api/settings'
import { settingsKeys } from '@/hooks/use-settings'

interface UseSettingsFormOptions<TServer, TDraft, TPayload> {
  server: TServer
  toDraft: (value: TServer) => TDraft
  mutationFn: (payload: TPayload) => Promise<Settings>
  selectServer: (next: Settings) => TServer | undefined
  successMessage: string | ((next: Settings) => string)
  onSaved?: (next: Settings) => void
}

/**
 * 系统设置表单的统一状态与保存 Hook：
 *   - 按 server 引用缓存 saved 草稿与结构签名，按键编辑期间零重复格式化/序列化；
 *   - 外部刷新导致服务端真值变化时自动重置草稿并清空局部校验错误；
 *   - 统一封装 useMutation、写入 settingsKeys.detail 缓存、保存后归位草稿与成功提示。
 */
export function useSettingsForm<TServer, TDraft, TPayload>({
  server,
  toDraft,
  mutationFn,
  selectServer,
  successMessage,
  onSaved,
}: UseSettingsFormOptions<TServer, TDraft, TPayload>) {
  const queryClient = useQueryClient()

  const { saved, signature } = useMemo(
    () => ({
      saved: toDraft(server),
      signature: JSON.stringify(server),
    }),
    [server, toDraft],
  )

  const [prevSig, setPrevSig] = useState(signature)
  const [draft, setDraftState] = useState<TDraft>(saved)
  const [validationError, setValidationError] = useState<string | null>(null)

  if (signature !== prevSig) {
    setPrevSig(signature)
    setDraftState(saved)
    setValidationError(null)
  }

  const save = useMutation({
    // 显式单参转发，避免 TanStack Query v5 将第二个 MutationFunctionContext 参数透传给 API 函数
    mutationFn: (payload: TPayload) => mutationFn(payload),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      onSaved?.(next)
      const nextServer = selectServer(next)
      if (nextServer !== undefined) {
        setPrevSig(JSON.stringify(nextServer))
        setDraftState(toDraft(nextServer))
        setValidationError(null)
      }
      toast.success(typeof successMessage === 'function' ? successMessage(next) : successMessage)
    },
  })

  function clearErrors() {
    if (validationError) setValidationError(null)
    if (save.error) save.reset()
  }

  function setDraft(next: SetStateAction<TDraft>) {
    setDraftState(next)
    clearErrors()
  }

  function updateDraft(patch: Partial<TDraft>) {
    setDraftState((prev) => ({ ...prev, ...patch }))
    clearErrors()
  }

  const errorMessage = validationError ?? save.error?.message ?? null

  return {
    draft,
    saved,
    setDraft,
    updateDraft,
    errorMessage,
    setValidationError,
    clearErrors,
    save,
  }
}
