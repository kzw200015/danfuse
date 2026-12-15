import type { FileBinding } from '@/api/bindings'
import { ErrorNote } from '@/components/ErrorNote'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { useBindingFiles } from '@/hooks/use-bindings'
import { formatDateTime } from '@/lib/time'

import { formatFileSize } from './catalog'

/**
 * 用弹幕文件建的绑定的标签（"弹幕文件 · 5 份"），点开是文件列表：文件名、大小、加入时间（季绑定建出的没有）。
 * Base UI Popover Portal 默认关闭时卸载内容，因此打开时才挂载并请求文件列表。
 */
export default function BindingFilesPopover({ binding }: { binding: FileBinding }) {
  return (
    <Popover>
      <PopoverTrigger
        render={
          <button
            type="button"
            className="inline-flex items-center hover:underline coarse:min-h-8"
            title="查看弹幕文件"
          />
        }
      >
        {binding.sourceLabel}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-[min(24rem,calc(100vw-2rem))] gap-2">
        <PopoverHeader>
          <PopoverTitle>弹幕文件</PopoverTitle>
        </PopoverHeader>
        <FileList id={binding.id} />
      </PopoverContent>
    </Popover>
  )
}

function FileList({ id }: { id: number }) {
  const { data, error } = useBindingFiles(id)
  if (error) return <ErrorNote>{error.message}</ErrorNote>
  if (!data) return <p className="text-xs text-muted-foreground">加载中…</p>
  return (
    <ul aria-label="弹幕文件" className="grid max-h-80 gap-1.5 overflow-y-auto text-xs">
      {data.map((f, i) => (
        <li key={i} className="grid gap-0.5">
          <span className="break-all">{f.name}</span>
          <span className="text-muted-foreground tabular-nums">
            {formatFileSize(f.size)}
            {f.uploadedAt && ` · 加入于 ${formatDateTime(f.uploadedAt)}`}
          </span>
        </li>
      ))}
    </ul>
  )
}
