import { useState } from 'react'
import { useIsMutating, useMutation } from '@tanstack/react-query'
import {
  CheckIcon,
  DownloadIcon,
  FilePlusIcon,
  Loader2Icon,
  LockIcon,
  MoreHorizontalIcon,
  PencilIcon,
  RefreshCwIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { Link } from 'react-router'
import { toast } from 'sonner'

import { deleteBinding, updateBinding, type Binding } from '@/api/bindings'
import { bindingExportUrl } from '@/api/export'
import type { Season } from '@/api/series'
import { ConfirmDialog } from '@/components/ConfirmButton'
import { ErrorNote } from '@/components/ErrorNote'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { bindingKeys } from '@/hooks/use-bindings'
import { useReloadSeries } from '@/hooks/use-series'
import { formatDuration } from '@/lib/time'
import { cn } from '@/lib/utils'

import BindingDanmakuDialog from './BindingDanmakuDialog'
import BindingFilesPopover from './BindingFilesPopover'
import { useBindingSourceActions } from './BindingSourceActions'
import { durationMismatch, MAX_OFFSET, parseOffset } from './catalog'
import ExportButton from './ExportButton'
import OffsetInput from './OffsetInput'
import { seasonBindingTag } from './season-binding'
import { RelativeTime, SourceLink, StatusBadge, useCatalogPath } from './shared'

const deadBindingTip = '上次拉取时弹幕源已不存在；已保存的弹幕仍照常输出'

const invalidOffset = `偏移必须是 -${MAX_OFFSET} 到 ${MAX_OFFSET} 之间的秒数，小数最多三位`

/**
 * 一个绑定的卡片：状态、弹幕源标题（独立文件绑定可改标题）、来源标签、弹幕条数（点开查看与对轴）、
 * 上次拉取/尝试时间、最近失败原因、时长差异方向提示、偏移输入（支持方向键步进与 Esc 撤销）、
 * 导出 XML（0 条时禁用）与操作区（宽容器平铺、窄容器经容器查询收敛次要与破坏性操作至「更多操作」菜单）。
 */
export default function BindingCard({
  binding,
  episodeId,
  episodeDuration,
  season,
  seriesId,
}: {
  binding: Binding
  episodeId: number
  /** 本集的时长，秒 */
  episodeDuration: number | null
  /** 本集所在的季，按 binding.seasonBindingId 查出季绑定的名称 */
  season: Season
  seriesId: number
}) {
  const [error, setError] = useState<string | null>(null)
  const [titleDraft, setTitleDraft] = useState<string | null>(null)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const clearError = () => setError(null)
  const showError = (e: Error) => setError(e.message)
  // 卡片显示最新的绑定
  const reload = useReloadSeries()
  const path = useCatalogPath()

  // 弹窗调用 mutateAsync 时错误由弹窗自行展示，避免背后卡片同时重复报错
  const saveOffset = useMutation({
    mutationFn: (offset: number) => updateBinding(binding.id, { offset }),
    onMutate: clearError,
    onSuccess: ({ offset }) => {
      toast.success(`偏移已改为 ${offset} 秒`)
      return reload()
    },
  })
  const saveTitle = useMutation({
    mutationFn: (title: string) => updateBinding(binding.id, { title }),
    onMutate: clearError,
    onSuccess: ({ title }) => {
      toast.success(`标题已改为「${title}」`)
      setTitleDraft(null)
      return reload()
    },
    onError: showError,
  })
  const remove = useMutation({
    mutationKey: bindingKeys.write(binding.id),
    mutationFn: () => deleteBinding(binding.id),
    onMutate: clearError,
    onSuccess: () => {
      toast.success('已删除绑定')
      return reload()
    },
    onError: showError,
  })
  const sourceActions = useBindingSourceActions(binding, {
    onStart: clearError,
    onError: showError,
  })
  // 经全局 MutationCache 追踪进行中的写操作，切集再切回仍保持锁定与拉取提示
  const busy = useIsMutating({ mutationKey: bindingKeys.write(binding.id) }) > 0
  const refetching = useIsMutating({ mutationKey: bindingKeys.refetch(binding.id) }) > 0

  function commitOffset(text: string) {
    if (saveOffset.isPending) return
    const offset = parseOffset(text)
    if (offset === null) {
      setError(invalidOffset)
    } else if (offset !== binding.offset) {
      saveOffset.mutate(offset, { onError: showError })
    }
  }

  function commitTitle() {
    if (titleDraft === null) return
    const trimmed = titleDraft.trim()
    if (!trimmed) {
      setError('标题不能为空')
      return
    }
    if (trimmed === binding.title) {
      setTitleDraft(null)
      return
    }
    saveTitle.mutate(trimmed)
  }

  const dead = binding.status === 'dead'
  const tag = seasonBindingTag(binding.seasonBindingId, season, seriesId, path)
  const canRename = binding.kind === 'file' && binding.seasonBindingId === null
  const showAttemptedAt =
    binding.kind === 'remote' &&
    binding.fetchAttemptedAt !== null &&
    binding.fetchAttemptedAt !== binding.lastFetchedAt
  const exportUrl = bindingExportUrl(binding.id)
  const exportDisabled = binding.danmakuCount === 0
  const startRename = () => {
    clearError()
    setTitleDraft(binding.title)
  }

  return (
    <article
      aria-label={binding.title}
      className={cn(
        '@container grid min-w-0 gap-2 rounded-lg border p-3',
        (dead || binding.lastError) && 'border-destructive/40',
      )}
    >
      {sourceActions.fileInput}
      <div className="flex flex-wrap items-start gap-2">
        <div className="min-w-0 flex-1 space-y-0.5">
          {titleDraft !== null ? (
            <form
              className="flex items-center gap-1.5"
              onSubmit={(e) => {
                e.preventDefault()
                commitTitle()
              }}
            >
              <StatusBadge dead={dead} deadTitle={deadBindingTip} />
              <Input
                aria-label="绑定标题"
                className="h-8 flex-1 md:h-7"
                maxLength={200}
                value={titleDraft}
                disabled={saveTitle.isPending}
                onChange={(e) => setTitleDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') setTitleDraft(null)
                }}
                autoFocus
              />
              <Button
                type="submit"
                size="icon-xs"
                variant="outline"
                aria-label="保存标题"
                disabled={saveTitle.isPending || !titleDraft.trim()}
              >
                {saveTitle.isPending ? <Loader2Icon className="animate-spin" /> : <CheckIcon />}
              </Button>
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label="取消改标题"
                disabled={saveTitle.isPending}
                onClick={() => setTitleDraft(null)}
              >
                <XIcon />
              </Button>
            </form>
          ) : (
            <div className="flex flex-wrap items-center gap-1.5">
              <StatusBadge dead={dead} deadTitle={deadBindingTip} />
              {binding.sourceUrl ? (
                <SourceLink href={binding.sourceUrl}>{binding.title}</SourceLink>
              ) : (
                <span className="font-medium break-all">{binding.title}</span>
              )}
              {canRename && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  className="hidden shrink-0 text-muted-foreground @md:inline-flex"
                  aria-label="修改标题"
                  title="修改标题"
                  disabled={busy}
                  onClick={startRename}
                >
                  <PencilIcon className="size-3" />
                </Button>
              )}
            </div>
          )}
          <div className="text-xs text-muted-foreground">
            {binding.kind === 'file' ? (
              <BindingFilesPopover binding={binding} />
            ) : (
              binding.sourceLabel
            )}
          </div>
        </div>
        {tag && (
          <Badge
            variant="secondary"
            className="max-w-full sm:max-w-48"
            title={tag.title}
            render={<Link to={tag.to} state={{ seasonTab: 'bindings' }} />}
          >
            <LockIcon className="shrink-0" />
            <span className="truncate">{tag.text}</span>
          </Badge>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <BindingDanmakuDialog
          binding={binding}
          episodeId={episodeId}
          savingOffset={saveOffset.isPending}
          onApplyOffset={(nextOffset) => saveOffset.mutateAsync(nextOffset)}
        />
        {binding.lastFetchedAt && <RelativeTime prefix="上次拉取" at={binding.lastFetchedAt} />}
        {showAttemptedAt && binding.fetchAttemptedAt && (
          <RelativeTime prefix="上次尝试" at={binding.fetchAttemptedAt} />
        )}
        {binding.duration !== null && (
          <DurationCompare source={binding.duration} episode={episodeDuration} />
        )}
      </div>
      {binding.lastError && (
        <p className="text-xs text-destructive">上次拉取失败：{binding.lastError}</p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {/* 保存成功、重新加载后偏移变了，用新的值重新初始化输入框 */}
        <OffsetInput
          key={binding.offset}
          offset={binding.offset}
          disabled={busy || saveOffset.isPending}
          onCommit={commitOffset}
        />
        <div className="ml-auto flex flex-wrap items-center justify-end gap-1">
          {binding.kind === 'remote' && (
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              title="只插入新弹幕，不删除已有的弹幕"
              onClick={sourceActions.triggerRefetch}
            >
              {sourceActions.refetchingIncremental ? (
                <Loader2Icon className="animate-spin" />
              ) : (
                <RefreshCwIcon />
              )}
              {sourceActions.refetchingIncremental
                ? `拉取中 ${sourceActions.refetchElapsed}s`
                : '重新拉取'}
            </Button>
          )}
          <div className="hidden flex-wrap items-center justify-end gap-1 @md:flex">
            {binding.kind === 'file' && (
              <>
                {!tag && (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={busy}
                    title="加入更多弹幕文件；绑定里已有的文件跳过"
                    onClick={sourceActions.triggerAppendFiles}
                  >
                    {sourceActions.appending ? (
                      <Loader2Icon className="animate-spin" />
                    ) : (
                      <FilePlusIcon />
                    )}
                    {sourceActions.appending
                      ? `上传中 ${sourceActions.appendProgress}%`
                      : '追加文件'}
                  </Button>
                )}
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={busy}
                  title="按保存的弹幕文件重新解析，替换现有弹幕"
                  onClick={sourceActions.triggerReparse}
                >
                  {sourceActions.reparsing && <Loader2Icon className="animate-spin" />}
                  重新解析
                </Button>
              </>
            )}
            <ExportButton
              href={exportUrl}
              label="导出 XML"
              disabled={exportDisabled}
              title={
                exportDisabled ? '这个绑定还没有弹幕' : '导出这个绑定保存的弹幕（XML，按偏移校正）'
              }
            />
            {(binding.kind === 'remote' || !tag) && (
              <div className="ml-1 flex items-center gap-1 border-l pl-1">
                {binding.kind === 'remote' && (
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={busy}
                    onClick={sourceActions.openClearRefetchConfirm}
                  >
                    {sourceActions.refetchingClear && <Loader2Icon className="animate-spin" />}
                    {sourceActions.refetchingClear
                      ? `拉取中 ${sourceActions.refetchElapsed}s`
                      : '清空后重新拉取'}
                  </Button>
                )}
                {!tag && (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="text-destructive"
                    disabled={busy}
                    onClick={() => setDeleteConfirmOpen(true)}
                  >
                    {remove.isPending && <Loader2Icon className="animate-spin" />}
                    删除
                  </Button>
                )}
              </div>
            )}
          </div>
          <div className="@md:hidden">
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button variant="outline" size="icon-sm" aria-label="更多操作" title="更多操作" />
                }
              >
                <MoreHorizontalIcon />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="w-auto min-w-44">
                {binding.kind === 'file' && !tag && (
                  <DropdownMenuItem disabled={busy} onClick={sourceActions.triggerAppendFiles}>
                    <FilePlusIcon />
                    追加文件
                  </DropdownMenuItem>
                )}
                {binding.kind === 'file' && (
                  <DropdownMenuItem disabled={busy} onClick={sourceActions.triggerReparse}>
                    <RefreshCwIcon />
                    重新解析
                  </DropdownMenuItem>
                )}
                {exportDisabled ? (
                  <DropdownMenuItem disabled>
                    <DownloadIcon />
                    导出 XML
                  </DropdownMenuItem>
                ) : (
                  <DropdownMenuItem render={<a href={exportUrl} download />}>
                    <DownloadIcon />
                    导出 XML
                  </DropdownMenuItem>
                )}
                {canRename && (
                  <DropdownMenuItem disabled={busy || titleDraft !== null} onClick={startRename}>
                    <PencilIcon />
                    修改标题
                  </DropdownMenuItem>
                )}
                {(binding.kind === 'remote' || !tag) && <DropdownMenuSeparator />}
                {binding.kind === 'remote' && (
                  <DropdownMenuItem
                    variant="destructive"
                    disabled={busy}
                    onClick={sourceActions.openClearRefetchConfirm}
                  >
                    <RefreshCwIcon />
                    清空后重新拉取
                  </DropdownMenuItem>
                )}
                {!tag && (
                  <DropdownMenuItem
                    variant="destructive"
                    disabled={busy}
                    onClick={() => setDeleteConfirmOpen(true)}
                  >
                    <Trash2Icon />
                    删除
                  </DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
      </div>
      {sourceActions.clearConfirmDialog}
      {!tag && (
        <ConfirmDialog
          open={deleteConfirmOpen}
          onOpenChange={setDeleteConfirmOpen}
          title="删除这个绑定？"
          confirmLabel="删除"
          onConfirm={() => remove.mutate()}
        >
          <p>
            「{binding.title}」的 {binding.danmakuCount.toLocaleString()} 条弹幕
            {binding.kind === 'file' && '和上传的弹幕文件'}会一起删除，无法恢复。
          </p>
        </ConfirmDialog>
      )}
      {sourceActions.progressBar}
      {refetching && (
        <p className="text-xs text-muted-foreground">正在拉取全部弹幕，最长约 25 秒…</p>
      )}
      {sourceActions.reparsing && (
        <p className="inline-flex items-center gap-1 text-xs text-muted-foreground">
          <Loader2Icon className="size-3 animate-spin" />
          正在重新解析弹幕…
        </p>
      )}
      {remove.isPending && (
        <p className="inline-flex items-center gap-1 text-xs text-muted-foreground">
          <Loader2Icon className="size-3 animate-spin" />
          正在删除绑定…
        </p>
      )}
      {error && <ErrorNote onClose={clearError}>{error}</ErrorNote>}
    </article>
  )
}

/** 弹幕源时长与本集时长的对比，相差 3 秒以上时标出并给出正负方向提示 */
function DurationCompare({ source, episode }: { source: number; episode: number | null }) {
  const diff = durationMismatch(source, episode)
  const abs = diff === null ? 0 : Math.abs(diff)
  return (
    <span className="tabular-nums">
      弹幕源 {formatDuration(source)} / 本集 {formatDuration(episode)}
      {diff !== null && (
        <span
          className="text-amber-600 dark:text-amber-400"
          title={
            diff > 0
              ? `若弹幕源片头多出 ${abs} 秒，偏移填 -${abs}`
              : `若本地片源片头多出 ${abs} 秒，偏移填 +${abs}`
          }
        >
          （弹幕源{diff > 0 ? '长' : '短'} {abs} 秒，片头差时偏移通常填
          {diff > 0 ? ` -${abs}` : ` +${abs}`}）
        </span>
      )}
    </span>
  )
}
