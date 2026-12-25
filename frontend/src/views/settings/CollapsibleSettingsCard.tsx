import { useState, type ReactNode } from 'react'
import { ChevronDownIcon } from 'lucide-react'

import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { cn } from '@/lib/utils'

interface CollapsibleSettingsCardProps {
  title: string
  summary?: string
  defaultOpen?: boolean
  children: ReactNode
}

/** 默认折叠的底层调优卡片容器，点击标题栏按需展开 */
export function CollapsibleSettingsCard({
  title,
  summary,
  defaultOpen = false,
  children,
}: CollapsibleSettingsCardProps) {
  const [open, setOpen] = useState(defaultOpen)

  return (
    <Card size="sm" role="region" aria-label={title}>
      <CardHeader className="py-0">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((prev) => !prev)}
          className="flex w-full items-center justify-between gap-3 py-3 text-left"
        >
          <CardTitle>{title}</CardTitle>
          <span className="flex min-w-0 items-center gap-2">
            {!open && summary && (
              <span className="truncate text-xs text-muted-foreground">{summary}</span>
            )}
            <ChevronDownIcon
              className={cn(
                'size-4 shrink-0 text-muted-foreground transition-transform',
                open && 'rotate-180',
              )}
            />
          </span>
        </button>
      </CardHeader>
      {open && <CardContent>{children}</CardContent>}
    </Card>
  )
}
