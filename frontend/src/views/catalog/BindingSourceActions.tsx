import { useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { FilePlusIcon, Loader2Icon, RefreshCwIcon } from 'lucide-react'
import { toast } from 'sonner'

import { appendBindingFiles, refetchBinding, reparseBinding, type Binding } from '@/api/bindings'
import { isApiStatus } from '@/api/request'
import { ConfirmButton } from '@/components/ConfirmButton'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { bindingKeys } from '@/hooks/use-bindings'
import { useElapsed } from '@/hooks/use-elapsed'
import { useReloadSeries } from '@/hooks/use-series'
import { danmakuFileAccept, useSettings } from '@/hooks/use-settings'

import { appendFilesMessage } from './catalog'
import { takeFiles } from './shared'

/**
 * 绑定卡片上按弹幕源形态不同的写操作（远端：重新拉取、清空后重新拉取；文件：追加文件、重新解析）。
 * 所有写操作挂上 bindingKeys.write / bindingKeys.refetch，卡片经 useIsMutating 联动禁用与展示提示。
 * 将常规操作与破坏性操作（清空后重新拉取）拆开返回，便于卡片在视觉上区隔防误触。
 */
export function useBindingSourceActions(
  binding: Binding,
  { onStart, onError }: { onStart: () => void; onError: (e: Error) => void },
) {
  const reload = useReloadSeries()
  const queryClient = useQueryClient()
  const { data: settings } = useSettings()
  const accept = danmakuFileAccept(settings)
  const input = useRef<HTMLInputElement>(null)
  const [appendProgress, setAppendProgress] = useState(0)

  const refreshFiles = () =>
    Promise.all([
      reload(),
      queryClient.invalidateQueries({ queryKey: bindingKeys.files(binding.id) }),
    ])

  const refetch = useMutation({
    mutationKey: bindingKeys.refetch(binding.id),
    mutationFn: (clear: boolean) => refetchBinding(binding.id, clear),
    onMutate: onStart,
    onSuccess: ({ added }, clear) => {
      const n = added.toLocaleString()
      toast.success(
        clear ? `已清空并重新拉取，共 ${n} 条弹幕` : added > 0 ? `新增 ${n} 条弹幕` : '没有新弹幕',
      )
      return reload()
    },
    onError: (e) => {
      onError(e)
      // 弹幕源不存在时后端已把绑定标为失效，重新加载这部剧，让失效状态显示出来
      if (isApiStatus(e, 422)) return reload()
    },
  })

  const append = useMutation({
    mutationKey: bindingKeys.write(binding.id),
    mutationFn: (files: File[]) =>
      appendBindingFiles(binding.id, files, (p) => setAppendProgress(Math.floor(p * 100))),
    onMutate: () => {
      setAppendProgress(0)
      onStart()
    },
    onSuccess: (result) => {
      toast.success(appendFilesMessage(result))
      return refreshFiles()
    },
    onError,
  })

  // 变量是重新解析之前的条数，提示里对比
  const reparse = useMutation({
    mutationKey: bindingKeys.write(binding.id),
    mutationFn: (_before: number) => reparseBinding(binding.id),
    onMutate: onStart,
    onSuccess: ({ danmakuCount }, before) => {
      toast.success(
        `重新解析完成，共 ${danmakuCount.toLocaleString()} 条弹幕（之前 ${before.toLocaleString()} 条）`,
      )
      return refreshFiles()
    },
    onError,
  })

  const elapsed = useElapsed(refetch.isPending)

  function renderPrimaryActions(disabled: boolean) {
    if (binding.kind === 'file') {
      const derived = binding.seasonBindingId !== null
      return (
        <>
          {!derived && (
            <>
              <input
                ref={input}
                type="file"
                multiple
                accept={accept}
                className="hidden"
                aria-label="追加文件"
                onChange={(e) => {
                  const files = takeFiles(e.target)
                  if (files.length > 0) append.mutate(files)
                }}
              />
              <Button
                variant="outline"
                size="sm"
                disabled={disabled}
                title="加入更多弹幕文件；绑定里已有的文件跳过"
                onClick={() => input.current?.click()}
              >
                {append.isPending ? <Loader2Icon className="animate-spin" /> : <FilePlusIcon />}
                {append.isPending ? `上传中 ${appendProgress}%` : '追加文件'}
              </Button>
            </>
          )}
          <Button
            variant="ghost"
            size="sm"
            disabled={disabled}
            title="按保存的弹幕文件重新解析，替换现有弹幕"
            onClick={() => reparse.mutate(binding.danmakuCount)}
          >
            {reparse.isPending && <Loader2Icon className="animate-spin" />}
            重新解析
          </Button>
        </>
      )
    }

    const refetching = refetch.isPending && !refetch.variables
    return (
      <Button
        variant="outline"
        size="sm"
        disabled={disabled}
        title="只插入新弹幕，不删除已有的弹幕"
        onClick={() => refetch.mutate(false)}
      >
        {refetching ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
        {refetching ? `拉取中 ${elapsed}s` : '重新拉取'}
      </Button>
    )
  }

  function renderDestructiveAction(disabled: boolean) {
    if (binding.kind !== 'remote') return null
    const clearing = refetch.isPending && refetch.variables
    return (
      <ConfirmButton
        trigger={
          <Button variant="ghost" size="sm" disabled={disabled}>
            {clearing && <Loader2Icon className="animate-spin" />}
            {clearing ? `拉取中 ${elapsed}s` : '清空后重新拉取'}
          </Button>
        }
        title="清空后重新拉取？"
        confirmLabel="清空并重新拉取"
        onConfirm={() => refetch.mutate(true)}
      >
        <p>先完整拉取一遍，成功后替换现有弹幕。</p>
        <p className="font-medium text-destructive">源上已经删除或不可用的弹幕可能会丢失。</p>
        <p>拉取失败时不做任何改动。</p>
      </ConfirmButton>
    )
  }

  const progressBar = append.isPending ? (
    <div className="flex items-center gap-2 text-xs text-muted-foreground">
      <Progress className="flex-1" value={appendProgress} aria-label="追加上传进度" />
      <span className="tabular-nums">
        {appendProgress >= 100 ? '正在解析…' : `上传中 ${appendProgress}%`}
      </span>
    </div>
  ) : null

  return { renderPrimaryActions, renderDestructiveAction, progressBar }
}
