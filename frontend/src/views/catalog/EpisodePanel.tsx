import { useEffect, useState } from 'react'
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  DownloadIcon,
  LinkIcon,
  MoreHorizontalIcon,
  UploadIcon,
} from 'lucide-react'
import { Link, useNavigate } from 'react-router'

import type { Binding } from '@/api/bindings'
import { episodeExportUrl } from '@/api/export'
import { deleteEpisode, type Episode, type Season, type SeriesDetail } from '@/api/series'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { hasSourceCapability, useSettings } from '@/hooks/use-settings'
import { formatDuration } from '@/lib/time'

import AddFileBindingForm from './AddFileBindingForm'
import AddLinkBindingForm from './AddLinkBindingForm'
import BindingCard from './BindingCard'
import { hasDanmaku, isEditableTarget, seasonLabel, seasonName } from './catalog'
import DeleteButton from './DeleteButton'
import ExportButton from './ExportButton'
import { PlatformSearchLinks, SeriesHeader } from './SeriesColumn'
import { CatalogDrawerButton, DrillHeader, useCatalogPath } from './shared'

/**
 * 右栏：选中一集时的集面板。电影的唯一一集标题为"正片"，路径里不写季；电影只能整部删除，没有"删除这一集"。
 * 支持上一集 / 下一集快捷切换（含 Alt+↑ / Alt+↓）、原始 ZIP 与合并 XML 导出，以及直接切换添加表单。
 */
export default function EpisodePanel({
  series,
  season,
  episode,
  compact,
}: {
  series: SeriesDetail
  season: Season
  episode: Episode
  /** < md 时启用移动端单层粘性页头与紧凑外链 */
  compact: boolean
}) {
  const path = useCatalogPath()
  const navigate = useNavigate()
  const movie = series.type === 'movie'
  const { data: settings } = useSettings()
  const canLink = hasSourceCapability(settings, 'link')
  // 展开的添加表单；父级以 episode.id 为 key，切集时组件自然重置
  const [adding, setAdding] = useState<Binding['kind'] | null>(null)
  const open = adding !== null && (adding !== 'remote' || canLink) ? adding : null
  const close = () => setAdding(null)

  const currentIdx = season.episodes.findIndex((e) => e.id === episode.id)
  const prevEpisode = !movie && currentIdx > 0 ? season.episodes[currentIdx - 1] : undefined
  const nextEpisode =
    !movie && currentIdx >= 0 && currentIdx < season.episodes.length - 1
      ? season.episodes[currentIdx + 1]
      : undefined

  useEffect(() => {
    if (movie) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
      if (isEditableTarget(e.target)) return
      if (e.key === 'ArrowUp' && prevEpisode) {
        e.preventDefault()
        void navigate(path(series.id, season.id, prevEpisode.id))
      } else if (e.key === 'ArrowDown' && nextEpisode) {
        e.preventDefault()
        void navigate(path(series.id, season.id, nextEpisode.id))
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [movie, navigate, nextEpisode, path, prevEpisode, season.id, series.id])

  const toEpisode = (episodeId: number) => path(series.id, season.id, episodeId)
  const hasEpisodeNav = !movie && Boolean(prevEpisode || nextEpisode)
  const canExport = hasDanmaku(episode)
  const exportOptions = [
    {
      href: episodeExportUrl(episode.id),
      label: '原始导出（ZIP）',
      description: '每个绑定一份 XML，仅按偏移校正，保留原文',
    },
    {
      href: episodeExportUrl(episode.id, { merged: true }),
      label: '合并导出（XML）',
      description: '偏移校正、屏蔽词过滤、跨源去重并按设置转简繁，适合直接外挂',
    },
  ]

  return (
    <div>
      {compact &&
        (movie ? (
          <DrillHeader leading={<CatalogDrawerButton />} title={series.title} />
        ) : (
          <DrillHeader
            backTo={path(series.id, season.id)}
            backLabel={`${series.title} · ${seasonLabel(season)}`}
            title={`第 ${episode.number} 集`}
            actions={
              <>
                {hasEpisodeNav && (
                  <EpisodeNavButtons
                    prev={prevEpisode}
                    next={nextEpisode}
                    toEpisode={toEpisode}
                    iconOnly
                    className="flex items-center gap-0.5"
                  />
                )}
                <CatalogDrawerButton />
              </>
            }
          />
        ))}
      <div className="@container mx-auto grid max-w-3xl gap-4 p-5">
        {movie && <SeriesHeader series={series} asHeading={false} className="border-b pb-4" />}
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            <div className="text-xs text-muted-foreground">
              {series.title}
              {!movie && ` › ${seasonName(season)}`}
            </div>
            <h2 className="text-lg font-semibold">
              {movie ? '正片' : `第 ${episode.number} 集`}
              {episode.title && <span className="ml-2 font-normal">{episode.title}</span>}
            </h2>
            <div className="text-xs text-muted-foreground">
              时长 {formatDuration(episode.duration)} · 集 ID {episode.id}
            </div>
            {!movie && compact && (
              <div className="mt-1 flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
                <span>搜索弹幕源：</span>
                <PlatformSearchLinks title={series.title} originalTitle={series.originalTitle} />
              </div>
            )}
          </div>
          {!compact && hasEpisodeNav && (
            <EpisodeNavButtons
              prev={prevEpisode}
              next={nextEpisode}
              toEpisode={toEpisode}
              className="flex items-center gap-1"
            />
          )}
        </div>

        <section aria-label="绑定" className="grid gap-3 border-t pt-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-medium">绑定（{episode.bindings.length}）</h3>
            <div className="flex flex-wrap items-center gap-1">
              <div className="hidden @md:block">
                <ExportButton
                  label="导出弹幕"
                  title="导出这一集的弹幕（可选原始 ZIP 或合并单 XML）"
                  disabled={!canExport}
                  options={exportOptions}
                />
              </div>
              {canLink && (
                <Button
                  variant={open === 'remote' ? 'secondary' : 'outline'}
                  size="sm"
                  aria-pressed={open === 'remote'}
                  onClick={() => setAdding(open === 'remote' ? null : 'remote')}
                >
                  <LinkIcon />
                  绑定链接
                </Button>
              )}
              <Button
                variant={open === 'file' ? 'secondary' : 'outline'}
                size="sm"
                aria-pressed={open === 'file'}
                onClick={() => setAdding(open === 'file' ? null : 'file')}
              >
                <UploadIcon />
                上传弹幕文件
              </Button>
              <div className="@md:hidden">
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        variant="outline"
                        size="icon-sm"
                        aria-label="本集更多操作"
                        title="更多操作"
                      />
                    }
                  >
                    <MoreHorizontalIcon />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" className="w-auto min-w-56">
                    <DropdownMenuGroup>
                      <DropdownMenuLabel>导出弹幕</DropdownMenuLabel>
                      {exportOptions.map((opt) =>
                        canExport ? (
                          <DropdownMenuItem
                            key={opt.href}
                            render={<a href={opt.href} download />}
                            className="flex-col items-start gap-0.5 py-1.5"
                          >
                            <span className="inline-flex items-center gap-1.5 text-xs font-medium">
                              <DownloadIcon className="size-3.5" />
                              {opt.label}
                            </span>
                            <span className="text-[11px] text-muted-foreground">
                              {opt.description}
                            </span>
                          </DropdownMenuItem>
                        ) : (
                          <DropdownMenuItem
                            key={opt.href}
                            disabled
                            className="flex-col items-start gap-0.5 py-1.5"
                          >
                            <span className="inline-flex items-center gap-1.5 text-xs font-medium">
                              <DownloadIcon className="size-3.5" />
                              {opt.label}
                            </span>
                            <span className="text-[11px] text-muted-foreground">
                              {opt.description}
                            </span>
                          </DropdownMenuItem>
                        ),
                      )}
                    </DropdownMenuGroup>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            </div>
          </div>
          {open === 'remote' && <AddLinkBindingForm episodeId={episode.id} onClose={close} />}
          {open === 'file' && <AddFileBindingForm episodeId={episode.id} onClose={close} />}
          {episode.bindings.map((b) => (
            <BindingCard
              key={b.id}
              binding={b}
              episodeId={episode.id}
              episodeDuration={episode.duration}
              season={season}
              seriesId={series.id}
            />
          ))}
          {episode.bindings.length === 0 && (
            <p className="text-sm text-muted-foreground">
              {canLink
                ? '还没有绑定。点右上角"绑定链接"贴一条弹幕源链接，或"上传弹幕文件"，弹幕会立即保存。'
                : '还没有绑定。点右上角"上传弹幕文件"，弹幕会立即保存。'}
            </p>
          )}
        </section>

        {!movie && (
          <div className="border-t pt-4">
            <DeleteButton
              label="删除这一集"
              name={`第 ${episode.number} 集`}
              target={episode}
              remove={() => deleteEpisode(episode.id)}
              backTo={path(series.id, season.id)}
            />
          </div>
        )}
      </div>
    </div>
  )
}

/** 上一集 / 下一集切换按钮（移动端仅图标，桌面端带文字） */
function EpisodeNavButtons({
  prev,
  next,
  toEpisode,
  iconOnly = false,
  className,
}: {
  prev?: Episode
  next?: Episode
  toEpisode: (episodeId: number) => string
  iconOnly?: boolean
  className?: string
}) {
  const size = iconOnly ? 'icon-xs' : 'xs'
  const items = [
    {
      ep: prev,
      label: '上一集',
      shortcut: 'Alt+↑',
      content: (
        <>
          <ChevronLeftIcon className="size-3.5" />
          {!iconOnly && '上一集'}
        </>
      ),
    },
    {
      ep: next,
      label: '下一集',
      shortcut: 'Alt+↓',
      content: (
        <>
          {!iconOnly && '下一集'}
          <ChevronRightIcon className="size-3.5" />
        </>
      ),
    },
  ]
  return (
    <div className={className}>
      {items.map(({ ep, label, shortcut, content }) =>
        ep ? (
          <Link
            key={label}
            to={toEpisode(ep.id)}
            aria-label={iconOnly ? label : undefined}
            title={`${label}：第 ${ep.number} 集（${shortcut}）`}
            className={buttonVariants({ variant: 'outline', size })}
          >
            {content}
          </Link>
        ) : (
          <Button
            key={label}
            variant="outline"
            size={size}
            aria-label={iconOnly ? label : undefined}
            disabled
          >
            {content}
          </Button>
        ),
      )}
    </div>
  )
}
