/** 复制文本到剪贴板：优先使用 Clipboard API，非 HTTPS 内网环境下自动降级到隐藏 textarea */
export async function copyText(text: string): Promise<boolean> {
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // 权限受限或拒绝时继续尝试降级复制
    }
  }
  return fallbackCopyText(text)
}

/** 非 HTTPS 局域网环境下用隐藏 textarea 尝试降级复制（兼容 iOS Safari 并恢复原焦点） */
function fallbackCopyText(text: string): boolean {
  if (typeof document === 'undefined' || typeof document.execCommand !== 'function') return false
  const prev = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '0'
  area.style.left = '0'
  area.style.opacity = '0'
  document.body.appendChild(area)
  area.focus({ preventScroll: true })
  area.select()
  area.setSelectionRange(0, text.length)
  try {
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    document.body.removeChild(area)
    prev?.focus({ preventScroll: true })
  }
}
