import { useCallback, useState, type ReactNode, type Ref } from 'react'
import {
  ArrowLeftIcon,
  ChevronDownIcon,
  ExternalLinkIcon,
  ImageOffIcon,
  InfoIcon,
  LinkIcon,
  Loader2Icon,
  MoreHorizontalIcon,
  PanelLeftIcon,
  RefreshCwIcon,
  SearchIcon,
} from 'lucide-react'
import { Link, useLocation } from 'react-router'

import { seriesPosterUrl } from '@/api/poster'
import { StickyHeader } from '@/components/StickyHeader'
import { Tip } from '@/components/Tip'
import { Badge, badgeVariants } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Progress } from '@/components/ui/progress'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { formatAgo, formatDateTime } from '@/lib/time'
import { cn } from '@/lib/utils'
import { useLayoutStore } from '@/stores/layout'

import { catalogPath } from './catalog'

/**
 * 剧的海报。没有海报时显示占位图；图片加载失败时也显示占位图（例如同步清空海报或剧已被删除）。
 * 旁边总有剧名，图片只作装饰，alt 为空。
 */
export function Poster({
  seriesId,
  posterHash,
  className,
}: {
  seriesId: number
  posterHash: string | null
  className?: string
}) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null)
  const base = 'aspect-[2/3] shrink-0 rounded-md bg-muted'
  const src = posterHash === null ? null : seriesPosterUrl(seriesId, posterHash)
  if (src === null || src === failedSrc) {
    return (
      <div
        role="img"
        aria-label="没有海报"
        className={cn(base, 'flex items-center justify-center text-muted-foreground', className)}
      >
        <ImageOffIcon className="size-1/3" />
      </div>
    )
  }
  return (
    <img
      src={src}
      alt=""
      loading="lazy"
      onError={() => setFailedSrc(src)}
      className={cn(base, 'object-cover', className)}
    />
  )
}

/** 目录页里的地址：带上地址栏现在的查询参数（剧列表的分类），在目录里点来点去分类不变 */
export function useCatalogPath() {
  const { search } = useLocation()
  return useCallback((...segments: number[]) => catalogPath(...segments) + search, [search])
}

/** 移动端页头与平板折叠边条共用的左侧剧列表抽屉开关按钮 */
export function CatalogDrawerButton() {
  const drawerOpen = useLayoutStore((s) => s.drawerOpen)
  const setDrawerOpen = useLayoutStore((s) => s.setDrawerOpen)
  const label = drawerOpen ? '关闭剧列表' : '打开剧列表'
  return (
    <Tip content={label}>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={label}
        aria-expanded={drawerOpen}
        onClick={() => setDrawerOpen(!drawerOpen)}
      >
        <PanelLeftIcon />
      </Button>
    </Tip>
  )
}

/** 窄容器（< @md）操作栏收敛用的「更多操作」下拉菜单 */
export function OverflowMenu({
  label = '更多操作',
  triggerRef,
  loading = false,
  contentClassName = 'w-auto min-w-44',
  children,
}: {
  label?: string
  triggerRef?: Ref<HTMLButtonElement>
  loading?: boolean
  contentClassName?: string
  children: ReactNode
}) {
  return (
    <div className="@md:hidden">
      <DropdownMenu>
        <Tip content="更多操作">
          <DropdownMenuTrigger
            render={<Button ref={triggerRef} variant="outline" size="icon-sm" aria-label={label} />}
          >
            {loading ? <Loader2Icon className="animate-spin" /> : <MoreHorizontalIcon />}
          </DropdownMenuTrigger>
        </Tip>
        <DropdownMenuContent align="end" className={contentClassName}>
          {children}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

/**
 * 统一的「重新拉取 ▾」组合按钮（Split Button），供单集远端绑定卡片与合集的季绑定卡片共用：
 * 左半主按钮一键触发增量重新拉取，右半下拉按钮展开次要及危险选项，共享禁用态并贴合圆角。
 */
export function RefetchSplitButton({
  label = '重新拉取',
  tip,
  menuLabel = '更多重新拉取操作',
  loading = false,
  disabled = false,
  onRefetch,
  children,
}: {
  label?: string
  tip?: ReactNode
  menuLabel?: string
  loading?: boolean
  disabled?: boolean
  onRefetch: () => void
  children: ReactNode
}) {
  const mainButton = (
    <Button
      type="button"
      variant="outline"
      size="sm"
      className="rounded-r-none focus-visible:z-10"
      disabled={disabled}
      onClick={onRefetch}
    >
      {loading ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
      {label}
    </Button>
  )
  return (
    <div className="inline-flex items-center">
      {tip ? <Tip content={tip}>{mainButton}</Tip> : mainButton}
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              type="button"
              variant="outline"
              size="icon-sm"
              className="-ml-px w-6 rounded-l-none focus-visible:z-10 coarse:w-8"
              aria-label={menuLabel}
              disabled={disabled}
            />
          }
        >
          <ChevronDownIcon className="size-3.5" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto min-w-44">
          {children}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

/** 移动端单层粘性页头：支持返回上一级或左侧抽屉入口、标题与右侧快捷操作 */
export function DrillHeader({
  leading,
  backTo,
  backLabel,
  title,
  actions,
  className,
}: {
  leading?: ReactNode
  backTo?: string
  backLabel?: string
  title?: string
  actions?: ReactNode
  className?: string
}) {
  return (
    <StickyHeader className={className} contentClassName="gap-1.5 px-2">
      {leading}
      {backTo && backLabel && (
        <Link
          to={backTo}
          className={buttonVariants({
            variant: 'ghost',
            size: 'sm',
            className: 'max-w-[55%] shrink-0 px-2',
          })}
        >
          <ArrowLeftIcon className="shrink-0" />
          <span className="truncate">{backLabel}</span>
        </Link>
      )}
      {title && (
        <span
          className={cn(
            'min-w-0 flex-1 truncate',
            backTo ? 'text-xs text-muted-foreground' : 'text-sm font-semibold text-foreground',
          )}
        >
          {title}
        </span>
      )}
      {actions && <div className="ml-auto flex shrink-0 items-center gap-0.5">{actions}</div>}
    </StickyHeader>
  )
}

/** 选中行或季标签的 ref：挂载时滚进可见区域，刷新页面后也能看到选中项 */
export function scrollIntoView(el: HTMLElement | null) {
  el?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}

/** 栏里的提示文字：未选中、加载中、出错 */
export function Hint({ children, error = false }: { children: ReactNode; error?: boolean }) {
  return (
    <p className={cn('p-6 text-sm', error ? 'text-destructive' : 'text-muted-foreground')}>
      {children}
    </p>
  )
}

/** 地址栏里的 ID 已经不存在：提示"找不到"，并给出返回上一级的链接 */
export function NotFound({
  what,
  backTo,
  backLabel,
}: {
  what: string
  backTo: string
  backLabel: string
}) {
  return (
    <div className="grid justify-items-start gap-2 p-6 text-sm">
      <p>找不到{what}，可能已被删除。</p>
      <Link to={backTo} className={buttonVariants({ variant: 'outline', size: 'sm' })}>
        <ArrowLeftIcon />
        返回{backLabel}
      </Link>
    </div>
  )
}

/** 绑定、季绑定卡片上的状态：正常保留绿色，失效为中性灰，点击可查看失效说明 */
export function StatusBadge({ dead, deadTitle }: { dead: boolean; deadTitle: string }) {
  if (!dead) {
    return (
      <Badge
        variant="outline"
        className="border-emerald-600/30 text-emerald-700 dark:text-emerald-400"
      >
        正常
      </Badge>
    )
  }
  return (
    <Popover>
      <PopoverTrigger
        render={
          <button
            type="button"
            className={cn(
              badgeVariants({ variant: 'secondary' }),
              'cursor-pointer text-muted-foreground hover:bg-muted',
            )}
          />
        }
      >
        失效
        <InfoIcon data-icon="inline-end" aria-hidden="true" />
      </PopoverTrigger>
      <PopoverContent className="w-64 p-2.5 text-xs leading-relaxed">{deadTitle}</PopoverContent>
    </Popover>
  )
}

/** 相对时间：PC 悬停看精确时间，触屏点击可切换精确时间 */
export function RelativeTime({ prefix, at }: { prefix: string; at: string }) {
  const [exact, setExact] = useState(false)
  const full = formatDateTime(at)
  return (
    <Tip content={full}>
      <button
        type="button"
        className="cursor-pointer hover:text-foreground"
        onClick={() => setExact((v) => !v)}
      >
        {prefix} {exact ? full : formatAgo(at)}
      </button>
    </Tip>
  )
}

/** 集面板、季面板里展开的添加、编辑表单的外框与标题（标题也是它的无障碍名称） */
export function FormFrame({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section aria-label={label} className="grid min-w-0 gap-3 rounded-lg border bg-muted/30 p-3">
      <div className="text-sm font-medium">{label}</div>
      {children}
    </section>
  )
}

export type SourceInputMode = 'link' | 'search'

/** 季面板与集面板共用的「粘贴链接 / 搜索源」模式状态：仅保留当前可用能力对应的模式 */
export function useSourceInputMode(canLink: boolean, hasSearch: boolean, preferLink: boolean) {
  const [mode, setMode] = useState<SourceInputMode>(preferLink || canLink ? 'link' : 'search')
  const activeMode: SourceInputMode = !hasSearch ? 'link' : !canLink ? 'search' : mode
  return [activeMode, setMode] as const
}

/** 季面板与集面板共用的来源单选切换组（搜索源切换、共享链接多源消歧） */
export function SourceToggleGroup({
  label,
  prompt,
  options,
  value,
  disabled = false,
  onChange,
}: {
  label: string
  prompt: string
  options: readonly { id: string; name: string }[]
  value: string | null
  disabled?: boolean
  onChange: (id: string) => void
}) {
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs">
      <span className="text-muted-foreground">{prompt}</span>
      <ToggleGroup
        aria-label={label}
        variant="outline"
        size="sm"
        spacing={0}
        disabled={disabled}
        value={value ? [value] : []}
        onValueChange={(next) => {
          const picked = next[0]
          if (picked && picked !== value) onChange(picked)
        }}
      >
        {options.map((opt) => (
          <ToggleGroupItem
            key={opt.id}
            value={opt.id}
            className="h-6 px-2.5 text-xs text-muted-foreground aria-pressed:text-foreground coarse:h-8"
          >
            {opt.name}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
    </div>
  )
}

/** 季面板与集面板共用的「粘贴链接 / 搜索源」切换栏：底线 Tab，与下方输入区形成明确上下层级 */
export function SourceModeTabs({
  mode,
  disabled = false,
  onChange,
  trailing,
}: {
  mode: SourceInputMode
  disabled?: boolean
  onChange: (next: SourceInputMode) => void
  /** 可选：贴在底线 Tab 右侧的次要操作（如编辑无链接季绑定时的「保持原作品」） */
  trailing?: ReactNode
}) {
  return (
    <Tabs
      value={mode}
      onValueChange={(v) => {
        if (v === 'link' || v === 'search') onChange(v)
      }}
      className="gap-0"
    >
      <div className="flex items-center justify-between gap-2 border-b">
        <TabsList
          variant="line"
          aria-label="绑定方式"
          className="gap-4 rounded-none p-0 group-data-horizontal/tabs:h-auto"
        >
          <TabsTrigger
            value="link"
            disabled={disabled}
            className="flex-none gap-1.5 rounded-none px-0.5 py-1.5 text-xs after:bottom-[-1px]"
          >
            <LinkIcon className="size-3.5" />
            粘贴链接
          </TabsTrigger>
          <TabsTrigger
            value="search"
            disabled={disabled}
            className="flex-none gap-1.5 rounded-none px-0.5 py-1.5 text-xs after:bottom-[-1px]"
          >
            <SearchIcon className="size-3.5" />
            搜索源
          </TabsTrigger>
        </TabsList>
        {trailing}
      </div>
    </Tabs>
  )
}

/** 取出文件选择框里选中的文件，并清空选择框：同样的文件可以再选一次（否则不触发 change） */
export function takeFiles(input: HTMLInputElement) {
  const files = Array.from(input.files ?? [])
  input.value = ''
  return files
}

/** 上传进度条：固定渲染进度条与右侧状态文字（默认"上传中 N%"） */
export function UploadProgress({
  progress,
  label = '上传进度',
  text,
  className,
}: {
  progress: number
  label?: string
  text?: string
  className?: string
}) {
  return (
    <div className={cn('flex items-center gap-2 text-xs text-muted-foreground', className)}>
      <Progress className="flex-1" value={progress} aria-label={label} />
      <span className="tabular-nums">{text ?? `上传中 ${progress}%`}</span>
    </div>
  )
}

/** 在新标签页打开的外链，带外链图标；默认是弹幕源、合集标题的加粗样式，其他地方用 className 调整 */
export function SourceLink({
  href,
  className,
  children,
}: {
  href: string
  className?: string
  children: ReactNode
}) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      className={cn(
        'inline-flex items-center gap-1 font-medium break-all hover:underline',
        className,
      )}
    >
      {children}
      <ExternalLinkIcon className="size-3 shrink-0 opacity-50" />
    </a>
  )
}

/** 季面板与集面板共用的 Bangumi 外链与「从 Bangumi 绑定」快捷入口；多源可用时弹出菜单二选一 */
export function BangumiQuickLink({
  id,
  urlOf,
  bindIcon,
  sources,
  onBind,
}: {
  id: number | null
  urlOf: (id: number) => string
  bindIcon: ReactNode
  /** 传入多于 1 个源时点击弹出菜单供用户选择目标源，否则保持单步一键绑定 */
  sources?: { id: string; name: string }[]
  onBind?: (href: string, adapterId?: string) => void
}) {
  if (id === null) return null
  const href = urlOf(id)
  const multiSources = sources && sources.length > 1 ? sources : null
  return (
    <div className="mt-1.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <SourceLink href={href} className="font-normal whitespace-nowrap coarse:py-1">
        Bangumi #{id}
      </SourceLink>
      {onBind &&
        (multiSources ? (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button type="button" variant="outline" size="xs">
                  {bindIcon}
                  从 Bangumi 绑定
                  <ChevronDownIcon className="size-3" />
                </Button>
              }
            />
            <DropdownMenuContent align="start" className="w-auto min-w-36">
              {multiSources.map((src) => (
                <DropdownMenuItem key={src.id} onClick={() => onBind(href, src.id)}>
                  {src.name}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        ) : (
          <Button type="button" variant="outline" size="xs" onClick={() => onBind(href)}>
            {bindIcon}
            从 Bangumi 绑定
          </Button>
        ))}
    </div>
  )
}
