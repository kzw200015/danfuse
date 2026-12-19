import '@testing-library/jest-dom/vitest'

import { cleanup, configure } from '@testing-library/react'
import { toast } from 'sonner'
import { afterEach, vi } from 'vitest'

import { initLayout } from '@/stores/layout'

// 每个文件的第一个用例要现加载懒加载的页面，并行跑满时 findBy 默认的 1 秒偶尔不够
configure({ asyncUtilTimeout: 3000 })

// 未开启 vitest globals 时 Testing Library 不会自动卸载组件，需手动清理；
// 每个用例结束后换回真实时间（轮询的用例用了假时间），清掉 mock 的实现与调用记录；
// 关掉还在显示的 toast：sonner 的 toast 是模块级的状态，下一个用例的 Toaster 挂载时会重放还没关掉的 toast
afterEach(() => {
  cleanup()
  toast.dismiss()
  localStorage.clear()
  initLayout()
  vi.useRealTimers()
  vi.resetAllMocks()
})

// jsdom 没有实现 matchMedia，按宽屏桌面（1440px）默认求值宽度媒体查询，避免未显式模拟视口的桌面端用例退化为窄屏
window.matchMedia = (query: string) => {
  const q = query.trim()
  let matches = false
  const range = /^\(\s*width\s*(<=|>=|<|>)\s*(\d+(?:\.\d+)?)(rem|px)\s*\)$/.exec(q)
  if (range) {
    const [, op, raw, unit] = range
    const threshold = Number(raw) * (unit === 'rem' ? 16 : 1)
    matches =
      op === '<'
        ? 1440 < threshold
        : op === '<='
          ? 1440 <= threshold
          : op === '>'
            ? 1440 > threshold
            : 1440 >= threshold
  } else {
    const bound = /^\(\s*(min|max)-width\s*:\s*(\d+(?:\.\d+)?)(rem|px)\s*\)$/.exec(q)
    if (bound) {
      const [, kind, raw, unit] = bound
      const threshold = Number(raw) * (unit === 'rem' ? 16 : 1)
      matches = kind === 'min' ? 1440 >= threshold : 1440 <= threshold
    }
  }
  return {
    matches,
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  }
}

// jsdom 没有实现 scrollIntoView，目录页的列表会把选中行滚进可见区域；测试里不需要滚动
Element.prototype.scrollIntoView = () => {}
