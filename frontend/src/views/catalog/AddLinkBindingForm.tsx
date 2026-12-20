import { useMemo, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { LinkIcon, Loader2Icon, SearchIcon } from 'lucide-react'
import { toast } from 'sonner'

import { createBinding, createTargetBinding } from '@/api/bindings'
import { listSourceWorkEpisodes, type SourceWorkEpisode } from '@/api/sources'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useElapsed } from '@/hooks/use-elapsed'
import { useReloadSeries } from '@/hooks/use-series'
import { hasSourceCapability, usableSearchSources, useSettings } from '@/hooks/use-settings'

import { FormFrame } from './shared'
import SourceSearchBox from './SourceSearchBox'

type CreateInput =
  | { kind: 'link'; url: string }
  | { kind: 'target'; adapter: string; target: string }

/**
 * 集面板上"绑定链接"展开的表单：支持贴链接/分享文本创建绑定，存在可用可搜源时也可切换到「搜索源」
 * 按剧名或原名搜索作品并展开分集点选绑定。后端当场拉取全部弹幕，进行中显示已用秒数；成功后收起。
 */
export default function AddLinkBindingForm({
  episodeId,
  seriesTitle = '',
  originalTitle,
  initialLink,
  onClose,
}: {
  episodeId: number
  seriesTitle?: string
  originalTitle?: string | null
  initialLink?: string
  onClose: () => void
}) {
  const reload = useReloadSeries()
  const { data: settings } = useSettings()
  const canLink = hasSourceCapability(settings, 'link')
  const searchSources = usableSearchSources(settings)
  const [mode, setMode] = useState<'link' | 'search'>(initialLink || canLink ? 'link' : 'search')
  const activeMode = searchSources.length === 0 ? 'link' : !canLink ? 'search' : mode

  const [link, setLink] = useState(initialLink ?? '')
  const [expandedWork, setExpandedWork] = useState<{
    adapter: string
    workId: string
  } | null>(null)
  const [pendingTarget, setPendingTarget] = useState<string | null>(null)

  const create = useMutation({
    mutationFn: (input: CreateInput) =>
      input.kind === 'link'
        ? createBinding(episodeId, input.url)
        : createTargetBinding(episodeId, input.adapter, input.target),
    onMutate: (input) => {
      setPendingTarget(input.kind === 'target' ? input.target : null)
    },
    onSuccess: (binding) => {
      toast.success(`已绑定，拉取到 ${binding.danmakuCount.toLocaleString()} 条弹幕`)
      onClose()
      // 集面板显示新的绑定
      return reload()
    },
    onSettled: () => {
      setPendingTarget(null)
    },
  })
  const elapsed = useElapsed(create.isPending)

  const episodesQuery = useQuery({
    queryKey: ['source-work-episodes', expandedWork?.adapter, expandedWork?.workId],
    queryFn: () => listSourceWorkEpisodes(expandedWork!.adapter, expandedWork!.workId),
    enabled: activeMode === 'search' && expandedWork !== null,
    gcTime: 0,
  })

  const episodeGroups = useMemo(() => {
    const items = episodesQuery.data?.items ?? []
    const groups: { group: string; label: string; items: SourceWorkEpisode[] }[] = []
    for (const ep of items) {
      let bucket = groups.find((g) => g.group === ep.group)
      if (!bucket) {
        bucket = { group: ep.group, label: ep.groupLabel || ep.group, items: [] }
        groups.push(bucket)
      }
      bucket.items.push(ep)
    }
    return groups
  }, [episodesQuery.data])

  return (
    <FormFrame label="绑定链接">
      {canLink && searchSources.length > 0 && (
        <div role="tablist" aria-label="绑定方式" className="flex items-center gap-1">
          <Button
            type="button"
            role="tab"
            aria-selected={activeMode === 'link'}
            variant={activeMode === 'link' ? 'secondary' : 'ghost'}
            size="xs"
            disabled={create.isPending}
            onClick={() => {
              create.reset()
              setMode('link')
            }}
          >
            <LinkIcon />
            粘贴链接
          </Button>
          <Button
            type="button"
            role="tab"
            aria-selected={activeMode === 'search'}
            variant={activeMode === 'search' ? 'secondary' : 'ghost'}
            size="xs"
            disabled={create.isPending}
            onClick={() => {
              create.reset()
              setMode('search')
            }}
          >
            <SearchIcon />
            搜索源
          </Button>
        </div>
      )}

      {activeMode === 'link' ? (
        <form
          className="grid gap-1.5"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate({ kind: 'link', url: link.trim() })
          }}
        >
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
            <Input
              autoFocus
              aria-label="弹幕源链接"
              placeholder="粘贴视频、番剧链接或分享文本"
              value={link}
              disabled={create.isPending}
              onChange={(e) => setLink(e.target.value)}
            />
            <div className="flex items-center gap-2 sm:contents">
              <Button type="submit" disabled={create.isPending || !link.trim()}>
                {create.isPending ? <Loader2Icon className="animate-spin" /> : <LinkIcon />}
                {create.isPending ? `拉取中 ${elapsed}s` : '绑定'}
              </Button>
              <Button type="button" variant="ghost" disabled={create.isPending} onClick={onClose}>
                取消
              </Button>
            </div>
          </div>
          {create.isPending && (
            <p className="text-xs text-muted-foreground">
              正在解析链接并拉取全部弹幕，最长约 25 秒…
            </p>
          )}
          {create.error && <ErrorNote onClose={create.reset}>{create.error.message}</ErrorNote>}
        </form>
      ) : (
        <div className="grid gap-2">
          <SourceSearchBox
            sources={searchSources}
            seriesTitle={seriesTitle}
            originalTitle={originalTitle}
            disabled={create.isPending}
            selectedWorkId={expandedWork?.workId ?? null}
            onSelectWork={(source, work) => {
              create.reset()
              setExpandedWork((prev) =>
                prev?.adapter === source.id && prev.workId === work.workId
                  ? null
                  : { adapter: source.id, workId: work.workId },
              )
            }}
            renderAfterWork={(source) => (
              <div className="grid gap-2 border-t px-3 py-2">
                {episodesQuery.isLoading ? (
                  <p className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
                    <Loader2Icon className="size-3.5 animate-spin" />
                    正在加载分集列表…
                  </p>
                ) : episodesQuery.error ? (
                  <ErrorNote>{episodesQuery.error.message}</ErrorNote>
                ) : episodeGroups.length === 0 ? (
                  <p className="text-xs text-muted-foreground">该作品没有可绑定的分集。</p>
                ) : (
                  episodeGroups.map((grp) => (
                    <div key={grp.group} className="grid gap-1">
                      <div className="text-[11px] font-medium text-muted-foreground">
                        {grp.label}
                      </div>
                      <div className="grid gap-1 sm:grid-cols-2">
                        {grp.items.map((ep) => {
                          const isPulling = create.isPending && pendingTarget === ep.target
                          return (
                            <Button
                              key={ep.target}
                              type="button"
                              variant="outline"
                              size="sm"
                              disabled={create.isPending}
                              className="h-auto justify-start py-1.5 text-left font-normal"
                              onClick={() =>
                                create.mutate({
                                  kind: 'target',
                                  adapter: source.id,
                                  target: ep.target,
                                })
                              }
                            >
                              {isPulling && (
                                <Loader2Icon className="size-3.5 shrink-0 animate-spin" />
                              )}
                              <span className="shrink-0 font-mono text-xs text-muted-foreground">
                                {ep.episodeNumber}
                              </span>
                              <span className="min-w-0 flex-1 truncate text-xs">{ep.title}</span>
                              {isPulling && (
                                <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
                                  拉取中 {elapsed}s
                                </span>
                              )}
                            </Button>
                          )
                        })}
                      </div>
                    </div>
                  ))
                )}
              </div>
            )}
          />
          {create.isPending && (
            <p className="text-xs text-muted-foreground">
              正在拉取该分集的全部弹幕，最长约 25 秒（{elapsed}s）…
            </p>
          )}
          {create.error && <ErrorNote onClose={create.reset}>{create.error.message}</ErrorNote>}
          <div className="flex justify-end">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={create.isPending}
              onClick={onClose}
            >
              取消
            </Button>
          </div>
        </div>
      )}
    </FormFrame>
  )
}
