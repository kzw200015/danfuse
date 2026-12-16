import { useEffect, useState } from 'react'
import { ChevronLeftIcon, ChevronRightIcon, LinkIcon, UploadIcon } from 'lucide-react'
import { Link, useNavigate } from 'react-router'

import type { Binding } from '@/api/bindings'
import { episodeExportUrl } from '@/api/export'
import { deleteEpisode, type Episode, type Season, type SeriesDetail } from '@/api/series'
import { Button, buttonVariants } from '@/components/ui/button'
import { hasSourceCapability, useSettings } from '@/hooks/use-settings'
import { formatDuration } from '@/lib/time'

import AddFileBindingForm from './AddFileBindingForm'
import AddLinkBindingForm from './AddLinkBindingForm'
import BindingCard from './BindingCard'
import { hasDanmaku, seasonLabel, seasonName } from './catalog'
import DeleteButton from './DeleteButton'
import ExportButton from './ExportButton'
import { PlatformSearchLinks, SeriesHeader } from './SeriesColumn'
import { DrillHeader, useCatalogPath } from './shared'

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
  /** < lg 时中栏不挂载，电影的剧头信息整合到集面板顶部（桌面端留在中栏，不重复渲染） */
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
      const target = e.target as HTMLElement | null
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        return
      }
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

  const episodeNavActions = !movie && (prevEpisode || nextEpisode) && (
    <div className="flex items-center gap-0.5">
      {prevEpisode ? (
        <Link
          to={path(series.id, season.id, prevEpisode.id)}
          aria-label="上一集"
          title={`上一集：第 ${prevEpisode.number} 集（Alt+↑）`}
          className={buttonVariants({ variant: 'outline', size: 'icon-xs' })}
        >
          <ChevronLeftIcon className="size-3.5" />
        </Link>
      ) : (
        <Button variant="outline" size="icon-xs" aria-label="上一集" disabled>
          <ChevronLeftIcon className="size-3.5" />
        </Button>
      )}
      {nextEpisode ? (
        <Link
          to={path(series.id, season.id, nextEpisode.id)}
          aria-label="下一集"
          title={`下一集：第 ${nextEpisode.number} 集（Alt+↓）`}
          className={buttonVariants({ variant: 'outline', size: 'icon-xs' })}
        >
          <ChevronRightIcon className="size-3.5" />
        </Link>
      ) : (
        <Button variant="outline" size="icon-xs" aria-label="下一集" disabled>
          <ChevronRightIcon className="size-3.5" />
        </Button>
      )}
    </div>
  )

  return (
    <div>
      {movie ? (
        <DrillHeader backTo={path()} backLabel="目录" title={series.title} className="md:hidden" />
      ) : (
        <DrillHeader
          backTo={path(series.id, season.id)}
          backLabel={`${series.title} · ${seasonLabel(season)}`}
          title={`第 ${episode.number} 集`}
          actions={episodeNavActions}
          className="lg:hidden"
        />
      )}
      <div className="mx-auto grid max-w-3xl gap-4 p-5">
        {movie && compact && (
          <SeriesHeader series={series} asHeading={false} className="border-b pb-4" />
        )}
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
          {!movie && (prevEpisode || nextEpisode) && (
            <div className="hidden items-center gap-1 lg:flex">
              {prevEpisode ? (
                <Link
                  to={path(series.id, season.id, prevEpisode.id)}
                  title={`上一集：第 ${prevEpisode.number} 集（Alt+↑）`}
                  className={buttonVariants({ variant: 'outline', size: 'xs' })}
                >
                  <ChevronLeftIcon className="size-3.5" />
                  上一集
                </Link>
              ) : (
                <Button variant="outline" size="xs" disabled>
                  <ChevronLeftIcon className="size-3.5" />
                  上一集
                </Button>
              )}
              {nextEpisode ? (
                <Link
                  to={path(series.id, season.id, nextEpisode.id)}
                  title={`下一集：第 ${nextEpisode.number} 集（Alt+↓）`}
                  className={buttonVariants({ variant: 'outline', size: 'xs' })}
                >
                  下一集
                  <ChevronRightIcon className="size-3.5" />
                </Link>
              ) : (
                <Button variant="outline" size="xs" disabled>
                  下一集
                  <ChevronRightIcon className="size-3.5" />
                </Button>
              )}
            </div>
          )}
        </div>

        <section aria-label="绑定" className="grid gap-3 border-t pt-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-medium">绑定（{episode.bindings.length}）</h3>
            <div className="flex flex-wrap items-center gap-1">
              <ExportButton
                label="导出弹幕"
                title="导出这一集的弹幕（可选原始 ZIP 或合并单 XML）"
                disabled={!hasDanmaku(episode)}
                options={[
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
                ]}
              />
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
            </div>
          </div>
          {open === 'remote' && <AddLinkBindingForm episodeId={episode.id} onClose={close} />}
          {open === 'file' && <AddFileBindingForm episodeId={episode.id} onClose={close} />}
          {episode.bindings.map((b) => (
            <BindingCard
              key={b.id}
              binding={b}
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
