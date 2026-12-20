import type { ReactNode } from 'react'
import { TriangleAlertIcon, XIcon } from 'lucide-react'

import { Tip } from '@/components/Tip'

/** 显示在出错位置的提示，保留到下次操作或手动关闭（传了 onClose 才能关闭） */
export function ErrorNote({ children, onClose }: { children: ReactNode; onClose?: () => void }) {
  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-md bg-destructive/10 px-2.5 py-1.5 text-xs text-destructive"
    >
      <TriangleAlertIcon className="mt-0.5 size-3.5 shrink-0" />
      <span className="flex-1 break-words">{children}</span>
      {onClose && (
        <Tip content="关闭">
          <button
            type="button"
            className="relative -my-0.5 -mr-1 p-1 opacity-60 hover:opacity-100 coarse:after:absolute coarse:after:-inset-2 coarse:after:content-['']"
            aria-label="关闭"
            onClick={onClose}
          >
            <XIcon className="size-3.5" />
          </button>
        </Tip>
      )}
    </div>
  )
}
