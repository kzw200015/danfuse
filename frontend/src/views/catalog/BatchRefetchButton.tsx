import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Loader2Icon, RefreshCwIcon } from 'lucide-react'
import { toast } from 'sonner'

import { refetchSeason, type SeasonRefetchScope } from '@/api/bindings'
import { Button } from '@/components/ui/button'
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { useReloadSeries } from '@/hooks/use-series'

export interface BatchRefetchOption {
  scope: SeasonRefetchScope
  label: string
  description: string
}

/** 季面板与电影正片集面板共用的按季批量重新拉取状态与选项 */
export function useBatchRefetch({
  seasonId,
  remoteCount,
  deadCount,
  subjectLabel = '这一季',
}: {
  seasonId: number
  remoteCount: number
  deadCount: number
  subjectLabel?: string
}) {
  const reloadSeries = useReloadSeries()
  const [menuOpen, setMenuOpen] = useState(false)
  const mutation = useMutation({
    mutationFn: (scope: SeasonRefetchScope) => refetchSeason(seasonId, scope),
    onSuccess: (res, scope) => {
      setMenuOpen(false)
      if (res.queued === 0) {
        toast.info(
          scope === 'dead'
            ? `${subjectLabel}没有失效的远端绑定`
            : `${subjectLabel}没有可重新拉取的远端绑定`,
        )
        return
      }
      toast.success(`已在后台开始批量重新拉取 ${res.queued} 个远端绑定`)
      return reloadSeries()
    },
  })

  const options: BatchRefetchOption[] =
    remoteCount > 0
      ? [
          {
            scope: 'all',
            label: `全部远端绑定（${remoteCount}）`,
            description: '逐个增量拉取新弹幕，不删除已有弹幕',
          },
          ...(deadCount > 0
            ? [
                {
                  scope: 'dead' as const,
                  label: `仅重试失效绑定（${deadCount}）`,
                  description: '重新检测失效源，恢复后自动变回正常',
                },
              ]
            : []),
        ]
      : []

  return {
    options,
    menuOpen,
    setMenuOpen,
    isPending: mutation.isPending,
    error: mutation.error,
    resetError: mutation.reset,
    trigger: (scope: SeasonRefetchScope) => mutation.mutate(scope),
  }
}

/** 桌面端操作栏的「批量重新拉取」弹出菜单按钮（季面板、电影集面板共用） */
export function BatchRefetchButton({
  options,
  open,
  onOpenChange,
  isPending,
  onSelect,
}: {
  options: BatchRefetchOption[]
  open: boolean
  onOpenChange: (open: boolean) => void
  isPending: boolean
  onSelect: (scope: SeasonRefetchScope) => void
}) {
  if (options.length === 0) return null
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger render={<Button variant="outline" size="sm" disabled={isPending} />}>
        {isPending ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
        批量重新拉取
      </PopoverTrigger>
      <PopoverContent align="end" className="grid w-56 gap-1 p-1.5">
        {options.map((opt) => (
          <button
            key={opt.scope}
            type="button"
            className="grid gap-0.5 rounded-md px-2.5 py-1.5 text-left transition-colors hover:bg-muted"
            onClick={() => onSelect(opt.scope)}
          >
            <span className="text-xs font-medium">{opt.label}</span>
            <span className="text-[11px] text-muted-foreground">{opt.description}</span>
          </button>
        ))}
      </PopoverContent>
    </Popover>
  )
}

/** 窄容器「更多操作」下拉菜单中的批量重新拉取分组项（季面板、电影集面板共用） */
export function BatchRefetchMenuItems({
  options,
  isPending,
  onSelect,
}: {
  options: BatchRefetchOption[]
  isPending: boolean
  onSelect: (scope: SeasonRefetchScope) => void
}) {
  if (options.length === 0) return null
  return (
    <>
      <DropdownMenuGroup>
        <DropdownMenuLabel>批量重新拉取</DropdownMenuLabel>
        {options.map((opt) => (
          <DropdownMenuItem
            key={opt.scope}
            disabled={isPending}
            className="flex-col items-start gap-0.5 py-1.5"
            onClick={() => onSelect(opt.scope)}
          >
            <span className="inline-flex items-center gap-1.5 text-xs font-medium">
              <RefreshCwIcon className="size-3.5" />
              {opt.label}
            </span>
            <span className="text-[11px] text-muted-foreground">{opt.description}</span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuGroup>
      <DropdownMenuSeparator />
    </>
  )
}
