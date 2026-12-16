import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2Icon, Trash2Icon } from 'lucide-react'
import { toast } from 'sonner'

import { deleteBindingFile, type FileBinding } from '@/api/bindings'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { bindingKeys, useBindingFiles } from '@/hooks/use-bindings'
import { useReloadSeries } from '@/hooks/use-series'
import { formatDateTime } from '@/lib/time'

import { formatFileSize } from './catalog'

/**
 * 用弹幕文件建的绑定的标签（"弹幕文件 · 5 份"），点开是文件列表：文件名、大小、加入时间（季绑定建出的没有）。
 * 独立文件绑定在文件份数大于 1 时支持删除单份文件并自动按剩余文件重新解析。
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
        <FileList binding={binding} />
      </PopoverContent>
    </Popover>
  )
}

function FileList({ binding }: { binding: FileBinding }) {
  const { data, error } = useBindingFiles(binding.id)
  const reloadSeries = useReloadSeries()
  const queryClient = useQueryClient()
  const standalone = binding.seasonBindingId === null

  const removeFile = useMutation({
    mutationKey: bindingKeys.write(binding.id),
    mutationFn: (fileId: number) => deleteBindingFile(binding.id, fileId),
    onSuccess: (updated) => {
      toast.success(`已删除文件并重新解析，共 ${updated.danmakuCount.toLocaleString()} 条弹幕`)
      return Promise.all([
        reloadSeries(),
        queryClient.invalidateQueries({ queryKey: bindingKeys.files(binding.id) }),
      ])
    },
  })

  if (error) return <ErrorNote>{error.message}</ErrorNote>
  if (!data) return <p className="text-xs text-muted-foreground">加载中…</p>
  const canDeleteFile = standalone && data.length > 1
  return (
    <div className="grid gap-1.5">
      {removeFile.error && (
        <ErrorNote onClose={removeFile.reset}>{removeFile.error.message}</ErrorNote>
      )}
      <ul aria-label="弹幕文件" className="grid max-h-80 gap-1.5 overflow-y-auto text-xs">
        {data.map((f) => {
          const deleting = removeFile.isPending && removeFile.variables === f.id
          return (
            <li key={f.id} className="flex items-start gap-2">
              <div className="grid min-w-0 flex-1 gap-0.5">
                <span className="break-all">{f.name}</span>
                <span className="text-muted-foreground tabular-nums">
                  {formatFileSize(f.size)}
                  {f.uploadedAt && ` · 加入于 ${formatDateTime(f.uploadedAt)}`}
                </span>
              </div>
              {standalone &&
                (canDeleteFile ? (
                  <ConfirmButton
                    trigger={
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        className="shrink-0 text-muted-foreground hover:text-destructive"
                        aria-label={`删除文件 ${f.name}`}
                        title="删除这份文件并按剩余文件重新解析"
                        disabled={removeFile.isPending}
                      >
                        {deleting ? <Loader2Icon className="animate-spin" /> : <Trash2Icon />}
                      </Button>
                    }
                    title="删除这份弹幕文件？"
                    confirmLabel="删除并重新解析"
                    onConfirm={() => removeFile.mutate(f.id)}
                  >
                    <p>将从绑定中移除「{f.name}」，并按剩余文件重新解析弹幕，无法恢复。</p>
                  </ConfirmButton>
                ) : (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    className="shrink-0 text-muted-foreground"
                    aria-label={`删除文件 ${f.name}`}
                    title="仅剩最后一份文件，如需移除请删除整个绑定"
                    disabled
                  >
                    <Trash2Icon />
                  </Button>
                ))}
            </li>
          )
        })}
      </ul>
    </div>
  )
}
