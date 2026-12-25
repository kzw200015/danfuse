import { useId, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CopyIcon, Loader2Icon } from 'lucide-react'
import { toast } from 'sonner'

import { updateDandanplaySettings, type Settings } from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Separator } from '@/components/ui/separator'
import { useCopyFeedback } from '@/hooks/use-copy'
import { settingsKeys } from '@/hooks/use-settings'
import { dandanUrl } from '@/lib/dandan-url'

import { useSettingsDraft } from './use-settings-draft'

const identity = (s: string) => s

/** 弹弹 API 访问令牌在线编辑、独立保存与完整地址一键复制卡片 */
export function DandanApiCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const inputId = useId()
  const savedToken = settings.dandanplayToken ?? ''
  const { draft, setDraft, syncFromServer } = useSettingsDraft(savedToken, identity, savedToken)

  const url = dandanUrl(location.origin, settings.dandanplayToken)
  const {
    copy,
    error: copyError,
    clearError: clearCopyError,
  } = useCopyFeedback('浏览器不允许这个页面写剪贴板，请点一下地址选中后手动复制')

  const save = useMutation({
    mutationFn: (token: string) => updateDandanplaySettings(token),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const nextToken = next.dandanplayToken ?? ''
      syncFromServer(nextToken, nextToken)
      toast.success(next.dandanplayToken ? '弹弹 API 令牌已保存' : '已清空弹弹 API 令牌')
    },
  })

  const dirty = draft !== savedToken

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!dirty || save.isPending) return
    save.mutate(draft)
  }

  return (
    <Card size="sm" role="region" aria-label="弹弹 API">
      <CardHeader>
        <CardTitle>弹弹 API</CardTitle>
      </CardHeader>
      <CardContent className="grid gap-4">
        <section className="grid gap-2">
          <h2 className="text-sm font-medium">弹弹 API 地址</h2>
          <div className="flex flex-wrap items-center gap-2 sm:flex-nowrap">
            <code className="min-w-0 flex-1 rounded bg-muted px-2.5 py-1.5 font-mono text-xs break-all whitespace-normal select-all sm:truncate">
              {url}
            </code>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void copy(url, '已复制弹弹 API 地址')}
            >
              <CopyIcon />
              复制
            </Button>
          </div>
          {copyError && <ErrorNote onClose={clearCopyError}>{copyError}</ErrorNote>}
          <p className="text-xs text-muted-foreground">
            填进 jellyfin-danmaku 插件或播放器的自定义弹幕 API，它们会在后面拼
            /api/v2。通过反向代理访问时，把前半段换成反代的地址。
          </p>
        </section>

        <Separator />

        <form className="grid gap-2.5" onSubmit={handleSubmit}>
          <label htmlFor={inputId} className="text-sm font-medium">
            访问令牌
          </label>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              id={inputId}
              value={draft}
              onChange={(e) => {
                setDraft(e.target.value)
                if (save.error) save.reset()
              }}
              placeholder="留空表示不启用访问令牌"
              className="min-w-0 flex-1 font-mono"
            />
            {draft !== '' && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={save.isPending}
                onClick={() => {
                  setDraft('')
                  if (save.error) save.reset()
                }}
              >
                清空
              </Button>
            )}
            <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
              {save.isPending && <Loader2Icon className="size-3.5 animate-spin" />}
              保存
            </Button>
          </div>
          <p className="text-xs text-muted-foreground">
            仅允许字母、数字和 - . _ ~，且不能为 . 或 ..；保存后新地址立即生效，旧地址立刻返回 404。
          </p>
          {save.error && <ErrorNote onClose={save.reset}>{save.error.message}</ErrorNote>}
        </form>
      </CardContent>
    </Card>
  )
}
