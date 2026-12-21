import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { LinkIcon, Loader2Icon } from 'lucide-react'
import { Link } from 'react-router'
import { toast } from 'sonner'

import { createTargetBinding } from '@/api/bindings'
import {
  resolveSourceLink,
  type ResolvedLinkAdapter,
  type ResolveLinkResult,
  type SourceWorkEpisode,
} from '@/api/sources'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useElapsed } from '@/hooks/use-elapsed'
import { useReloadSeries } from '@/hooks/use-series'
import { hasSourceCapability, usableSearchSources, useSettings } from '@/hooks/use-settings'
import { useSourceWorkEpisodes } from '@/hooks/use-sources'

import {
  FormFrame,
  SourceModeTabs,
  SourceToggleGroup,
  useCatalogPath,
  useSourceInputMode,
} from './shared'
import SourceSearchBox from './SourceSearchBox'

type CreateTargetInput = { adapter: string; target: string; fromSingleLink?: boolean }
type ResolvedCollection = Extract<ResolveLinkResult, { kind: 'collection' }>

const FILTER_THRESHOLD = 12

/**
 * 集面板上"绑定链接"展开的表单：
 * - 粘贴单集链接：经只读解析识别后自动拉取并创建绑定（一步直达）；
 * - 粘贴作品页/合集链接：就地展开按分组排列的可选分集列表（多源共享先二选一），点选后创建普通独立绑定；
 * - 存在可用可搜源时也可切换到「搜索源」按剧名或原名搜索作品并展开分集点选绑定。
 */
export default function AddLinkBindingForm({
  episodeId,
  seriesId,
  seasonId,
  isMovie = false,
  seriesTitle = '',
  originalTitle,
  initialLink,
  initialAdapter,
  autoResolve = false,
  onClose,
}: {
  episodeId: number
  seriesId?: number
  seasonId?: number
  isMovie?: boolean
  seriesTitle?: string
  originalTitle?: string | null
  initialLink?: string
  initialAdapter?: string
  /** 为真时挂载后自动发起一次只读链接解析（电影「从 Bangumi 绑定」用） */
  autoResolve?: boolean
  onClose: () => void
}) {
  const path = useCatalogPath()
  const reload = useReloadSeries()
  const { data: settings } = useSettings()
  const canLink =
    hasSourceCapability(settings, 'link') || hasSourceCapability(settings, 'collectionLink')
  const searchSources = usableSearchSources(settings)
  const [activeMode, setMode] = useSourceInputMode(
    canLink,
    searchSources.length > 0,
    Boolean(initialLink),
  )

  const [link, setLink] = useState(initialLink ?? '')
  const [selectedAdapter, setSelectedAdapter] = useState<string | undefined>(initialAdapter)
  const [disambigAdapters, setDisambigAdapters] = useState<ResolvedLinkAdapter[]>([])
  const [resolvedCollection, setResolvedCollection] = useState<ResolvedCollection | null>(null)
  const [filterText, setFilterText] = useState('')
  const [expandedWork, setExpandedWork] = useState<{
    adapter: string
    workId: string
  } | null>(null)

  // 序号防串台：用户改链接、切换来源或关闭表单时作废在途解析结果
  const resolveSeqRef = useRef(0)

  const create = useMutation({
    mutationFn: (input: CreateTargetInput) =>
      createTargetBinding(episodeId, input.adapter, input.target),
    onSuccess: (binding) => {
      toast.success(`已绑定，拉取到 ${binding.danmakuCount.toLocaleString()} 条弹幕`)
      onClose()
      return reload()
    },
  })

  const resolve = useMutation({
    mutationFn: ({ url, adapter }: { url: string; adapter?: string; seq: number }) =>
      resolveSourceLink(url, adapter),
    onSuccess: (res, vars) => {
      if (vars.seq !== resolveSeqRef.current) return
      if (res.kind === 'episode') {
        create.mutate({ adapter: res.adapter, target: res.target, fromSingleLink: true })
        return
      }
      if (res.kind === 'adapters') {
        setDisambigAdapters(res.adapters)
        setSelectedAdapter(undefined)
        setResolvedCollection(null)
        setFilterText('')
        return
      }
      setResolvedCollection(res)
      setSelectedAdapter(res.adapter)
      setFilterText('')
    },
  })

  const { reset: resetCreate } = create
  const { mutate: triggerResolve, reset: resetResolve } = resolve

  const runResolve = useCallback(
    (rawLink: string, adapter?: string) => {
      const trimmed = rawLink.trim()
      if (!trimmed) return
      const seq = ++resolveSeqRef.current
      resetCreate()
      resetResolve()
      triggerResolve({ url: trimmed, adapter, seq })
    },
    [resetCreate, resetResolve, triggerResolve],
  )

  // 电影点「从 Bangumi 绑定」时自动发起只读展开，避免用户多点一次提交
  useEffect(() => {
    if (!autoResolve || !initialLink?.trim()) return
    runResolve(initialLink, initialAdapter)
    return () => {
      resolveSeqRef.current += 1
    }
  }, [autoResolve, initialAdapter, initialLink, runResolve])

  const busy = resolve.isPending || create.isPending
  const elapsed = useElapsed(busy)
  const linkError = resolve.error ?? create.error
  const clearLinkError = () => {
    resolve.reset()
    create.reset()
  }

  const episodesQuery = useSourceWorkEpisodes(expandedWork, activeMode === 'search')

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

  const totalResolvedItems = useMemo(
    () =>
      resolvedCollection
        ? resolvedCollection.groups.reduce((sum, g) => sum + g.items.length, 0)
        : 0,
    [resolvedCollection],
  )

  const filteredResolvedGroups = useMemo(() => {
    if (!resolvedCollection) return []
    const q = filterText.trim().toLowerCase()
    if (!q) return resolvedCollection.groups
    return resolvedCollection.groups
      .map((g) => ({
        ...g,
        items: g.items.filter(
          (it) => it.episodeNumber.toLowerCase().includes(q) || it.title.toLowerCase().includes(q),
        ),
      }))
      .filter((g) => g.items.length > 0)
  }, [filterText, resolvedCollection])

  return (
    <FormFrame label="绑定链接">
      {canLink && searchSources.length > 0 && (
        <SourceModeTabs
          mode={activeMode}
          disabled={busy}
          onChange={(nextMode) => {
            resolveSeqRef.current += 1
            resolve.reset()
            create.reset()
            setExpandedWork(null)
            setMode(nextMode)
          }}
        />
      )}

      {activeMode === 'link' ? (
        <form
          className="grid gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            runResolve(link, disambigAdapters.length > 0 ? selectedAdapter : undefined)
          }}
        >
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
            <Input
              autoFocus
              aria-label="弹幕源链接"
              placeholder="粘贴视频、番剧、作品页链接或分享文本"
              value={link}
              disabled={busy}
              onChange={(e) => {
                setLink(e.target.value)
                resolveSeqRef.current += 1
                resolve.reset()
                create.reset()
                setDisambigAdapters([])
                setSelectedAdapter(undefined)
                setResolvedCollection(null)
                setFilterText('')
              }}
            />
            <div className="flex items-center gap-2 sm:contents">
              <Button type="submit" disabled={busy || !link.trim()}>
                {busy ? <Loader2Icon className="animate-spin" /> : <LinkIcon />}
                {create.isPending && create.variables?.fromSingleLink
                  ? `拉取中 ${elapsed}s`
                  : resolve.isPending
                    ? `解析中 ${elapsed}s`
                    : '绑定'}
              </Button>
              <Button type="button" variant="ghost" disabled={busy} onClick={onClose}>
                取消
              </Button>
            </div>
          </div>

          {disambigAdapters.length > 1 && (
            <SourceToggleGroup
              label="选择弹幕源"
              prompt="该链接支持多个来源，请选择："
              options={disambigAdapters}
              value={selectedAdapter ?? null}
              disabled={busy}
              onChange={(adapterId) => {
                setSelectedAdapter(adapterId)
                setResolvedCollection(null)
                setFilterText('')
                runResolve(link, adapterId)
              }}
            />
          )}

          {resolve.isPending && (
            <p className="text-xs text-muted-foreground">正在解析链接，最长约 25 秒…</p>
          )}
          {create.isPending && create.variables?.fromSingleLink && (
            <p className="text-xs text-muted-foreground">
              正在解析链接并拉取全部弹幕，最长约 25 秒…
            </p>
          )}

          {resolvedCollection && (
            <div className="grid gap-2 rounded-md border bg-background p-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <span className="font-medium">
                  {resolvedCollection.title
                    ? `${resolvedCollection.title} · ${resolvedCollection.adapterName}`
                    : resolvedCollection.adapterName}
                </span>
                <span className="text-muted-foreground">点选一集创建绑定</span>
              </div>

              {!isMovie && seriesId !== undefined && seasonId !== undefined && (
                <p className="text-xs text-muted-foreground">
                  此处仅绑定单集；如需批量绑定整季各集，可
                  <Link
                    to={path(seriesId, seasonId)}
                    className="mx-0.5 text-foreground underline underline-offset-2"
                  >
                    前往季面板
                  </Link>
                  。
                </p>
              )}

              {totalResolvedItems > FILTER_THRESHOLD && (
                <Input
                  aria-label="筛选分集"
                  placeholder="按集号或标题筛选分集"
                  value={filterText}
                  disabled={create.isPending}
                  className="h-7 text-xs"
                  onChange={(e) => setFilterText(e.target.value)}
                />
              )}

              <div className="grid max-h-72 gap-2 overflow-y-auto pr-1">
                {totalResolvedItems === 0 ? (
                  <p className="text-xs text-muted-foreground">该作品没有可绑定的分集。</p>
                ) : filteredResolvedGroups.length === 0 ? (
                  <p className="text-xs text-muted-foreground">没有匹配的分集。</p>
                ) : (
                  filteredResolvedGroups.map((grp) => (
                    <div key={grp.group} className="grid gap-1">
                      <div className="text-[11px] font-medium text-muted-foreground">
                        {grp.groupLabel || grp.group}
                      </div>
                      <div className="grid gap-1 sm:grid-cols-2">
                        {grp.items.map((ep) => {
                          const isPulling =
                            create.isPending &&
                            !create.variables?.fromSingleLink &&
                            create.variables?.target === ep.target
                          return (
                            <Button
                              key={ep.target}
                              type="button"
                              variant="outline"
                              size="sm"
                              disabled={busy}
                              className="h-auto justify-start py-1.5 text-left font-normal"
                              onClick={() =>
                                create.mutate({
                                  adapter: resolvedCollection.adapter,
                                  target: ep.target,
                                })
                              }
                            >
                              {isPulling && (
                                <Loader2Icon className="size-3.5 shrink-0 animate-spin" />
                              )}
                              {ep.episodeNumber && (
                                <span className="shrink-0 font-mono text-xs text-muted-foreground">
                                  {ep.episodeNumber}
                                </span>
                              )}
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

              {create.isPending && !create.variables?.fromSingleLink && (
                <p className="text-xs text-muted-foreground">
                  正在拉取该分集的全部弹幕，最长约 25 秒（{elapsed}s）…
                </p>
              )}
            </div>
          )}

          {linkError && <ErrorNote onClose={clearLinkError}>{linkError.message}</ErrorNote>}
        </form>
      ) : (
        <div className="grid gap-2">
          <SourceSearchBox
            sources={searchSources}
            seriesTitle={seriesTitle}
            originalTitle={originalTitle}
            disabled={create.isPending}
            selectedWork={expandedWork}
            onSourceChange={() => {
              create.reset()
              setExpandedWork(null)
            }}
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
                          const isPulling =
                            create.isPending &&
                            !create.variables?.fromSingleLink &&
                            create.variables?.target === ep.target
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
