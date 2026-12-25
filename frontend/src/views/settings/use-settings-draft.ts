import { useState } from 'react'

/**
 * 系统设置表单的通用草稿同步 Hook：
 *   - 外部刷新或服务端真值 signature 变化时自动重置草稿并清理局部校验错误；
 *   - 保存成功后通过 syncFromServer 强制按服务端归一化后的最新值重置（避免归一化后 signature 不变导致 dirty 卡住）。
 */
export function useSettingsDraft<TServer, TDraft>(
  server: TServer,
  toDraft: (value: TServer) => TDraft,
  signature: string,
  onReset?: () => void,
) {
  const [prevSig, setPrevSig] = useState(signature)
  const [draft, setDraft] = useState<TDraft>(() => toDraft(server))

  if (signature !== prevSig) {
    setPrevSig(signature)
    setDraft(toDraft(server))
    onReset?.()
  }

  function patchDraft(patch: Partial<TDraft>) {
    setDraft((prev) => ({ ...prev, ...patch }))
  }

  function syncFromServer(nextServer: TServer, nextSignature: string) {
    setPrevSig(nextSignature)
    setDraft(toDraft(nextServer))
    onReset?.()
  }

  return { draft, setDraft, patchDraft, syncFromServer }
}
