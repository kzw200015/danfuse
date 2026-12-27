import { useRef, useState } from 'react'
import { useIsMutating, useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'

import { appendBindingFiles, refetchBinding, reparseBinding, type Binding } from '@/api/bindings'
import { isApiStatus } from '@/api/request'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { bindingKeys, useRefreshBindingFiles } from '@/hooks/use-bindings'
import { useElapsed } from '@/hooks/use-elapsed'
import { useReloadSeries } from '@/hooks/use-series'
import { danmakuFileAccept, useSettings } from '@/hooks/use-settings'

import { appendFilesMessage } from './catalog'
import { takeFiles, UploadProgress } from './shared'

/**
 * 绑定卡片上按弹幕源形态不同的写操作状态与命令（远端：重新拉取、清空后重新拉取；文件：追加文件、重新解析）。
 * 所有写操作挂上 bindingKeys.write / bindingKeys.refetch，供 BindingCard 统一负责宽/窄容器的按钮与菜单渲染；
 * 同时挂载位于菜单 Portal 之外的受控确认框、隐藏文件输入与上传进度条。
 */
export function useBindingSourceActions(
  binding: Binding,
  { onStart, onError }: { onStart: () => void; onError: (e: Error) => void },
) {
  const reload = useReloadSeries()
  const refreshFiles = useRefreshBindingFiles(binding.id)
  const { data: settings } = useSettings()
  const accept = danmakuFileAccept(settings)
  const input = useRef<HTMLInputElement>(null)
  const [appendProgress, setAppendProgress] = useState(0)
  const [clearConfirmOpen, setClearConfirmOpen] = useState(false)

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

  // 经全局 MutationCache 追踪进行中的拉取（含切集切回后），统一在组合按钮主按钮展示「拉取中 Ns」
  const refetching = useIsMutating({ mutationKey: bindingKeys.refetch(binding.id) }) > 0
  const refetchElapsed = useElapsed(refetching)
  const derived = binding.seasonBindingId !== null

  const fileInput =
    binding.kind === 'file' && !derived ? (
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
    ) : null

  const clearConfirmDialog =
    binding.kind === 'remote' ? (
      <ConfirmDialog
        open={clearConfirmOpen}
        onOpenChange={setClearConfirmOpen}
        title="清空后重新拉取？"
        confirmLabel="清空并重新拉取"
        onConfirm={() => refetch.mutate(true)}
      >
        <p>先完整拉取一遍，成功后替换现有弹幕。</p>
        <p className="font-medium text-destructive">源上已经删除或不可用的弹幕可能会丢失。</p>
        <p>拉取失败时不做任何改动。</p>
      </ConfirmDialog>
    ) : null

  const progressBar = append.isPending ? (
    <UploadProgress
      progress={appendProgress}
      label="追加上传进度"
      text={appendProgress >= 100 ? '正在解析…' : undefined}
    />
  ) : null

  return {
    refetching,
    refetchElapsed,
    appending: append.isPending,
    appendProgress,
    reparsing: reparse.isPending,
    triggerRefetch: () => refetch.mutate(false),
    openClearRefetchConfirm: () => setClearConfirmOpen(true),
    triggerAppendFiles: () => input.current?.click(),
    triggerReparse: () => reparse.mutate(binding.danmakuCount),
    fileInput,
    clearConfirmDialog,
    progressBar,
  }
}
