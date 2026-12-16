import { useId, useRef, useState } from 'react'
import { useIsMutating, useMutation } from '@tanstack/react-query'
import { CheckIcon, Loader2Icon, LockIcon, PencilIcon, XIcon } from 'lucide-react'
import { Link } from 'react-router'
import { toast } from 'sonner'

import { deleteBinding, updateBinding, updateBindingOffset, type Binding } from '@/api/bindings'
import { bindingExportUrl } from '@/api/export'
import type { Season } from '@/api/series'
import { ConfirmButton } from '@/components/ConfirmButton'
import { ErrorNote } from '@/components/ErrorNote'
import { InfoTip } from '@/components/InfoTip'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { bindingKeys } from '@/hooks/use-bindings'
import { useReloadSeries } from '@/hooks/use-series'
import { formatAgo, formatDateTime, formatDuration } from '@/lib/time'
import { cn } from '@/lib/utils'

import BindingDanmakuDialog from './BindingDanmakuDialog'
import BindingFilesPopover from './BindingFilesPopover'
import { useBindingSourceActions } from './BindingSourceActions'
import { durationMismatch, MAX_OFFSET, parseOffset } from './catalog'
import ExportButton from './ExportButton'
import { seasonBindingTag } from './season-binding'
import { RelativeTime, SourceLink, StatusBadge, useCatalogPath } from './shared'

const derivedHint =
  '季绑定建出的绑定不能单独删除或追加文件：要去掉或换掉这一集，编辑季绑定的集号对应、合集或文件夹'

const deadBindingTip = '上次拉取时弹幕源已不存在；已保存的弹幕仍照常输出'

const invalidOffset = `偏移必须是 -${MAX_OFFSET} 到 ${MAX_OFFSET} 之间的秒数，小数最多三位`

/**
 * 一个绑定的卡片：状态、弹幕源标题（独立文件绑定可改标题）、来源标签、弹幕条数（点开查看与对轴）、
 * 上次拉取/尝试时间、最近失败原因、时长差异方向提示、偏移输入（支持方向键步进与 Esc 撤销）、
 * 导出 XML（0 条时禁用）与操作区（破坏性操作做视觉区隔）。
 */
export default function BindingCard({
  binding,
  episodeDuration,
  season,
  seriesId,
}: {
  binding: Binding
  /** 本集的时长，秒 */
  episodeDuration: number | null
  /** 本集所在的季，按 binding.seasonBindingId 查出季绑定的名称 */
  season: Season
  seriesId: number
}) {
  const [error, setError] = useState<string | null>(null)
  const [editingTitle, setEditingTitle] = useState(false)
  const [titleDraft, setTitleDraft] = useState(binding.title)
  const clearError = () => setError(null)
  const showError = (e: Error) => setError(e.message)
  // 卡片显示最新的绑定
  const reload = useReloadSeries()
  const path = useCatalogPath()

  const saveOffset = useMutation({
    mutationFn: (offset: number) => updateBindingOffset(binding.id, offset),
    onMutate: clearError,
    onSuccess: ({ offset }) => {
      toast.success(`偏移已改为 ${offset} 秒`)
      return reload()
    },
    onError: showError,
  })
  const saveTitle = useMutation({
    mutationFn: (title: string) => updateBinding(binding.id, { title }),
    onMutate: clearError,
    onSuccess: ({ title }) => {
      toast.success(`标题已改为「${title}」`)
      setEditingTitle(false)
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
  const { renderPrimaryActions, renderDestructiveAction, progressBar } = useBindingSourceActions(
    binding,
    {
      onStart: clearError,
      onError: showError,
    },
  )
  // 经全局 MutationCache 追踪进行中的写操作，切集再切回仍保持锁定与拉取提示
  const busy = useIsMutating({ mutationKey: bindingKeys.write(binding.id) }) > 0
  const refetching = useIsMutating({ mutationKey: bindingKeys.refetch(binding.id) }) > 0

  function commitOffset(text: string) {
    if (saveOffset.isPending) return
    const offset = parseOffset(text)
    if (offset === null) {
      setError(invalidOffset)
    } else if (offset !== binding.offset) {
      saveOffset.mutate(offset)
    }
  }

  function commitTitle() {
    const trimmed = titleDraft.trim()
    if (!trimmed) {
      setError('标题不能为空')
      return
    }
    if (trimmed === binding.title) {
      setEditingTitle(false)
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
  const destructiveSourceAction = renderDestructiveAction(busy)

  return (
    <article
      aria-label={binding.title}
      className={cn(
        'grid gap-2 rounded-lg border p-3',
        (dead || binding.lastError) && 'border-destructive/40',
      )}
    >
      <div className="flex flex-wrap items-start gap-2">
        <div className="flex shrink-0 items-center gap-1">
          <StatusBadge dead={dead} deadTitle={deadBindingTip} />
          {dead && <InfoTip label="失效状态说明" content={deadBindingTip} />}
        </div>
        <div className="min-w-0 flex-1">
          {editingTitle ? (
            <form
              className="flex items-center gap-1"
              onSubmit={(e) => {
                e.preventDefault()
                commitTitle()
              }}
            >
              <Input
                aria-label="绑定标题"
                className="h-7 flex-1 text-sm"
                maxLength={200}
                value={titleDraft}
                disabled={saveTitle.isPending}
                onChange={(e) => setTitleDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') {
                    setTitleDraft(binding.title)
                    setEditingTitle(false)
                  }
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
                onClick={() => {
                  setTitleDraft(binding.title)
                  setEditingTitle(false)
                }}
              >
                <XIcon />
              </Button>
            </form>
          ) : (
            <div className="flex items-center gap-1">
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
                  className="shrink-0 text-muted-foreground"
                  aria-label="修改标题"
                  title="修改标题"
                  disabled={busy}
                  onClick={() => {
                    clearError()
                    setTitleDraft(binding.title)
                    setEditingTitle(true)
                  }}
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
            render={<Link to={tag.to} />}
          >
            <LockIcon className="shrink-0" />
            <span className="truncate">{tag.text}</span>
          </Badge>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <BindingDanmakuDialog
          binding={binding}
          savingOffset={saveOffset.isPending}
          onApplyOffset={(nextOffset) => saveOffset.mutateAsync(nextOffset)}
        />
        {binding.lastFetchedAt && (
          <RelativeTime
            prefix="上次拉取"
            at={binding.lastFetchedAt}
            formatAgoFn={formatAgo}
            formatFullFn={formatDateTime}
          />
        )}
        {showAttemptedAt && binding.fetchAttemptedAt && (
          <RelativeTime
            prefix="上次尝试"
            at={binding.fetchAttemptedAt}
            formatAgoFn={formatAgo}
            formatFullFn={formatDateTime}
          />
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
          {renderPrimaryActions(busy)}
          <ExportButton
            href={bindingExportUrl(binding.id)}
            label="导出 XML"
            disabled={binding.danmakuCount === 0}
            title={
              binding.danmakuCount === 0
                ? '这个绑定还没有弹幕'
                : '导出这个绑定保存的弹幕（XML，按偏移校正）'
            }
          />
          {(destructiveSourceAction || !tag) && (
            <div className="ml-1 flex items-center gap-1 border-l pl-1">
              {destructiveSourceAction}
              {!tag && (
                <ConfirmButton
                  trigger={
                    <Button variant="ghost" size="sm" className="text-destructive" disabled={busy}>
                      {remove.isPending && <Loader2Icon className="animate-spin" />}
                      删除
                    </Button>
                  }
                  title="删除这个绑定？"
                  confirmLabel="删除"
                  onConfirm={() => remove.mutate()}
                >
                  <p>
                    「{binding.title}」的 {binding.danmakuCount.toLocaleString()} 条弹幕
                    {binding.kind === 'file' && '和上传的弹幕文件'}会一起删除，无法恢复。
                  </p>
                </ConfirmButton>
              )}
            </div>
          )}
          {tag && (
            <Link
              to={tag.to}
              className={buttonVariants({
                variant: 'ghost',
                size: 'sm',
                className: 'text-muted-foreground',
              })}
              title={derivedHint}
            >
              在季绑定里改 →
            </Link>
          )}
        </div>
      </div>
      {progressBar}
      {refetching && (
        <p className="text-xs text-muted-foreground">正在拉取全部弹幕，最长约 25 秒…</p>
      )}
      {error && <ErrorNote onClose={clearError}>{error}</ErrorNote>}
    </article>
  )
}

/** 正在输入负号或小数点的中间态，不提前标红 */
function isIntermediateOffset(text: string) {
  const s = text.trim()
  return s === '-' || s === '+' || s === '.' || s === '-.' || s === '+.'
}

/** 同时阻止 pointerdown 与 mousedown 转移焦点，避免点 ± 或保存时先触发 input.onBlur 提交旧值 */
function keepFocus(e: { preventDefault: () => void }) {
  e.preventDefault()
}

/** 偏移输入框：支持回车/失焦/保存提交、方向键步进（Shift 0.1s）与 Esc 撤销恢复 */
function OffsetInput({
  offset,
  disabled,
  onCommit,
}: {
  offset: number
  disabled: boolean
  onCommit: (text: string) => void
}) {
  const inputId = useId()
  const [text, setText] = useState(String(offset))
  const [focused, setFocused] = useState(false)
  const cancelingRef = useRef(false)
  const parsed = parseOffset(text)
  const dirty = parsed !== null && parsed !== offset
  const invalid = parsed === null && !isIntermediateOffset(text)

  const flipSign = () => {
    const trimmed = text.trim()
    if (!trimmed) {
      setText('-')
      return
    }
    if (trimmed.startsWith('-')) setText(trimmed.slice(1))
    else if (Number(trimmed) === 0) setText('-')
    else if (trimmed.startsWith('+')) setText(`-${trimmed.slice(1)}`)
    else setText(`-${trimmed}`)
  }

  const stepOffset = (delta: number) => {
    const base = parsed ?? offset
    const next = Math.min(
      MAX_OFFSET,
      Math.max(-MAX_OFFSET, Math.round((base + delta) * 1000) / 1000),
    )
    setText(String(next === 0 ? 0 : next))
  }

  return (
    <div className="grid gap-1 text-xs text-muted-foreground">
      <div className="flex flex-wrap items-center gap-1.5">
        <label htmlFor={inputId} title="正数表示弹幕延后，负数表示提前；可用 ↑↓ 键微调">
          偏移
        </label>
        <Button
          type="button"
          variant="outline"
          size="xs"
          className="hidden coarse:inline-flex"
          aria-label="切换偏移正负号"
          title="切换正负号"
          disabled={disabled}
          onPointerDown={keepFocus}
          onMouseDown={keepFocus}
          onClick={flipSign}
        >
          ±
        </Button>
        <Input
          id={inputId}
          aria-label="偏移（秒）"
          className="h-7 w-20 text-right tabular-nums"
          inputMode="decimal"
          aria-invalid={invalid}
          value={text}
          disabled={disabled}
          onFocus={() => setFocused(true)}
          onChange={(e) => setText(e.target.value)}
          onBlur={() => {
            setFocused(false)
            if (cancelingRef.current) {
              cancelingRef.current = false
              return
            }
            onCommit(text)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.currentTarget.blur()
            } else if (e.key === 'Escape') {
              e.preventDefault()
              cancelingRef.current = true
              setText(String(offset))
              e.currentTarget.blur()
            } else if (e.key === 'ArrowUp') {
              e.preventDefault()
              stepOffset(e.shiftKey ? 0.1 : 1)
            } else if (e.key === 'ArrowDown') {
              e.preventDefault()
              stepOffset(e.shiftKey ? -0.1 : -1)
            }
          }}
        />
        <span>秒</span>
        {dirty && (
          <Button
            type="button"
            size="xs"
            disabled={disabled}
            onPointerDown={keepFocus}
            onMouseDown={keepFocus}
            onClick={() => onCommit(text)}
          >
            保存
          </Button>
        )}
      </div>
      {focused && (
        <p className="text-[11px] text-muted-foreground">
          正数弹幕延后、负数提前；↑↓ 步进 1 秒（Shift 0.1 秒），Esc 撤销
        </p>
      )}
    </div>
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
