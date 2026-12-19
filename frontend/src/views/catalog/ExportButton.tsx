import { ChevronDownIcon, DownloadIcon } from 'lucide-react'

import { Button, buttonVariants } from '@/components/ui/button'
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
} from '@/components/ui/dropdown-menu'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

export interface ExportOption {
  href: string
  label: string
  description: string
}

/**
 * 导出按钮：单绑定直接下载 XML（label="导出 XML"）；集与季支持弹出菜单选择原始导出 (ZIP) 或合并导出 (XML/ZIP)。
 * 没有可导出内容时禁用按钮并给出提示。
 */
export default function ExportButton({
  href,
  label = '导出 XML',
  title,
  disabled = false,
  options,
}: {
  href?: string
  label?: string
  title: string
  disabled?: boolean
  /** 传入多项时展示选择菜单（原始导出 / 合并导出） */
  options?: ExportOption[]
}) {
  if (disabled) {
    return (
      <Button variant="outline" size="sm" title={title} disabled>
        <DownloadIcon />
        {label}
      </Button>
    )
  }
  if (options && options.length > 0) {
    return (
      <Popover>
        <PopoverTrigger render={<Button variant="outline" size="sm" title={title} />}>
          <DownloadIcon />
          {label}
          <ChevronDownIcon className="size-3.5 opacity-60" />
        </PopoverTrigger>
        <PopoverContent align="end" className="grid w-64 gap-1 p-1.5">
          {options.map((opt) => (
            <a
              key={opt.href}
              href={opt.href}
              download
              className="grid gap-0.5 rounded-md px-2.5 py-1.5 text-left transition-colors hover:bg-muted"
            >
              <span className="text-xs font-medium">{opt.label}</span>
              <span className="text-[11px] text-muted-foreground">{opt.description}</span>
            </a>
          ))}
        </PopoverContent>
      </Popover>
    )
  }
  return (
    <a
      href={href}
      download
      className={buttonVariants({ variant: 'outline', size: 'sm' })}
      title={title}
    >
      <DownloadIcon />
      {label}
    </a>
  )
}

/** 窄容器「更多操作」下拉菜单中的导出分组项（集面板、季面板共用） */
export function ExportMenuItems({
  label,
  options,
  disabled = false,
}: {
  label: string
  options: ExportOption[]
  disabled?: boolean
}) {
  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>{label}</DropdownMenuLabel>
      {options.map((opt) => {
        const content = (
          <>
            <span className="inline-flex items-center gap-1.5 text-xs font-medium">
              <DownloadIcon className="size-3.5" />
              {opt.label}
            </span>
            <span className="text-[11px] text-muted-foreground">{opt.description}</span>
          </>
        )
        return disabled ? (
          <DropdownMenuItem key={opt.href} disabled className="flex-col items-start gap-0.5 py-1.5">
            {content}
          </DropdownMenuItem>
        ) : (
          <DropdownMenuItem
            key={opt.href}
            render={<a href={opt.href} download />}
            className="flex-col items-start gap-0.5 py-1.5"
          >
            {content}
          </DropdownMenuItem>
        )
      })}
    </DropdownMenuGroup>
  )
}
