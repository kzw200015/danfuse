import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { updateChConvertSettings, type ChConvertMode, type Settings } from '@/api/settings'
import { ErrorNote } from '@/components/ErrorNote'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { settingsKeys } from '@/hooks/use-settings'

const chConvertOptions: { value: ChConvertMode; label: string }[] = [
  { value: 'follow', label: '遵循客户端' },
  { value: 'none', label: '不转换' },
  { value: 'simplified', label: '转简体' },
  { value: 'traditional', label: '转繁体' },
]

/** 简繁转换策略卡片：点选即保存并更新全站 settings 缓存 */
export function ChConvertCard({ settings }: { settings: Settings }) {
  const queryClient = useQueryClient()
  const update = useMutation({
    mutationFn: (mode: ChConvertMode) => updateChConvertSettings(mode),
    onSuccess: (next) => {
      queryClient.setQueryData(settingsKeys.detail, next)
      const label = chConvertOptions.find((o) => o.value === next.chConvert)?.label ?? ''
      toast.success(`简繁转换已改为${label}`)
    },
  })

  return (
    <Card size="sm" role="region" aria-label="简繁转换">
      <CardHeader>
        <CardTitle>简繁转换</CardTitle>
      </CardHeader>
      <CardContent className="grid gap-2">
        <div role="group" aria-label="简繁转换" className="flex flex-wrap gap-2">
          {chConvertOptions.map((opt) => {
            const selected = settings.chConvert === opt.value
            return (
              <Button
                key={opt.value}
                size="sm"
                variant={selected ? 'secondary' : 'outline'}
                aria-pressed={selected}
                disabled={update.isPending}
                onClick={() => {
                  if (!selected) update.mutate(opt.value)
                }}
              >
                {opt.label}
              </Button>
            )
          })}
        </div>
        <p className="text-xs text-muted-foreground">
          遵循客户端时按请求参数 chConvert
          决定；选其他项时强制覆盖客户端参数并作用于合并导出，仅转换字形，不影响已保存的弹幕与原始导出
        </p>
        {update.error && <ErrorNote onClose={update.reset}>{update.error.message}</ErrorNote>}
      </CardContent>
    </Card>
  )
}
