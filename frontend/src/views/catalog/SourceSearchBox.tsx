import { useState, type ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Loader2Icon, SearchIcon } from 'lucide-react'

import type { SourceSettings } from '@/api/settings'
import { searchSourceWorks, type SourceWork } from '@/api/sources'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

/**
 * 源搜索公共面板：季面板（选作品进预览）与集面板（选作品展开分集）共用。
 * - 默认预填当前剧名，剧有不同原名时提供一键切换搜索原名；
 * - 仅有一个可用可搜源时免选并标明来源名，多个可搜源时提供源切换。
 */
export default function SourceSearchBox({
  sources,
  seriesTitle,
  originalTitle,
  disabled = false,
  selectedWork,
  onSelectWork,
  onSourceChange,
  renderAfterWork,
}: {
  sources: SourceSettings[]
  seriesTitle: string
  originalTitle?: string | null
  disabled?: boolean
  selectedWork?: { adapter: string; workId: string } | null
  onSelectWork: (source: SourceSettings, work: SourceWork) => void
  onSourceChange?: (source: SourceSettings) => void
  renderAfterWork?: (source: SourceSettings, work: SourceWork) => ReactNode
}) {
  const [selectedSourceId, setSelectedSourceId] = useState(sources[0]?.id ?? '')
  const activeSource = sources.find((s) => s.id === selectedSourceId) ?? sources[0]
  const [keyword, setKeyword] = useState(seriesTitle)
  const [searchedSource, setSearchedSource] = useState<SourceSettings | null>(null)
  const [results, setResults] = useState<SourceWork[] | null>(null)

  const search = useMutation({
    mutationFn: ({ source, q }: { source: SourceSettings; q: string }) =>
      searchSourceWorks(source.id, q).then((res) => ({ source, items: res.items })),
    onSuccess: ({ source, items }) => {
      setSearchedSource(source)
      setResults(items)
    },
  })

  if (!activeSource) return null

  const trimmedOriginal = (originalTitle ?? '').trim()
  const trimmedTitle = seriesTitle.trim()
  const hasOriginal = trimmedOriginal !== '' && trimmedOriginal !== trimmedTitle
  const usingOriginal = hasOriginal && keyword.trim() === trimmedOriginal

  const runSearch = (q: string, source = activeSource) => {
    const trimmed = q.trim()
    if (!trimmed) return
    search.mutate({ source, q: trimmed })
  }

  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        {sources.length > 1 ? (
          <div
            role="radiogroup"
            aria-label="选择搜索源"
            className="flex flex-wrap items-center gap-1"
          >
            <span>搜索源：</span>
            {sources.map((s) => (
              <Button
                key={s.id}
                type="button"
                role="radio"
                aria-checked={s.id === activeSource.id}
                variant={s.id === activeSource.id ? 'secondary' : 'outline'}
                size="xs"
                disabled={disabled || search.isPending}
                onClick={() => {
                  if (s.id === activeSource.id) return
                  setSelectedSourceId(s.id)
                  setResults(null)
                  setSearchedSource(null)
                  search.reset()
                  onSourceChange?.(s)
                }}
              >
                {s.name}
              </Button>
            ))}
          </div>
        ) : (
          <span>搜索源：{activeSource.name}</span>
        )}
        {hasOriginal && (
          <Button
            type="button"
            variant="ghost"
            size="xs"
            disabled={disabled || search.isPending}
            onClick={() => {
              const next = usingOriginal ? trimmedTitle : trimmedOriginal
              setKeyword(next)
              runSearch(next)
            }}
          >
            {usingOriginal ? '用译名搜索' : '用原名搜索'}
          </Button>
        )}
      </div>

      <form
        className="flex flex-col gap-2 sm:flex-row sm:items-center"
        onSubmit={(e) => {
          e.preventDefault()
          runSearch(keyword)
        }}
      >
        <Input
          aria-label="搜索关键词"
          placeholder={`在 ${activeSource.name} 搜索作品名称`}
          value={keyword}
          disabled={disabled || search.isPending}
          onChange={(e) => setKeyword(e.target.value)}
        />
        <Button
          type="submit"
          variant="outline"
          className="shrink-0"
          disabled={disabled || search.isPending || !keyword.trim()}
        >
          {search.isPending ? <Loader2Icon className="animate-spin" /> : <SearchIcon />}
          {search.isPending ? '搜索中…' : '搜索'}
        </Button>
      </form>

      {search.error && <ErrorNote onClose={search.reset}>{search.error.message}</ErrorNote>}

      {results !== null && searchedSource && (
        <div className="grid gap-1.5" aria-label="搜索结果">
          {results.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              没有找到匹配的作品，可尝试换个关键词或使用原名搜索。
            </p>
          ) : (
            results.map((work) => {
              const isSelected =
                selectedWork != null &&
                selectedWork.adapter === searchedSource.id &&
                selectedWork.workId === work.workId
              const meta = [
                work.type,
                work.episodeCount && work.episodeCount > 0 ? `${work.episodeCount} 集` : null,
                work.startDate,
              ].filter(Boolean)
              return (
                <div
                  key={work.workId}
                  className={cn(
                    'grid gap-1.5 rounded-md border bg-background/70 transition-colors',
                    isSelected && 'border-primary',
                  )}
                >
                  <button
                    type="button"
                    disabled={disabled}
                    aria-pressed={selectedWork !== undefined ? isSelected : undefined}
                    className="grid gap-0.5 rounded-md px-3 py-2 text-left text-sm hover:bg-muted disabled:opacity-50"
                    onClick={() => onSelectWork(searchedSource, work)}
                  >
                    <span className="font-medium break-words">{work.title}</span>
                    {meta.length > 0 && (
                      <span className="text-xs text-muted-foreground">{meta.join(' · ')}</span>
                    )}
                  </button>
                  {isSelected && renderAfterWork?.(searchedSource, work)}
                </div>
              )
            })
          )}
        </div>
      )}
    </div>
  )
}
