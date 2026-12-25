import { ErrorNote } from '@/components/ErrorNote'
import { StickyHeader } from '@/components/StickyHeader'
import { useSettings } from '@/hooks/use-settings'
import { BlockedWordsSection } from '@/views/settings/BlockedWordsSection'
import { CatalogSourceCard } from '@/views/settings/CatalogSourceCard'
import { ChConvertCard } from '@/views/settings/ChConvertCard'
import { DandanApiCard } from '@/views/settings/DandanApiCard'
import { DanmakuFileCard } from '@/views/settings/DanmakuFileCard'
import { FollowSettingsCard } from '@/views/settings/FollowSettingsCard'
import { ScheduledFetchCard } from '@/views/settings/ScheduledFetchCard'
import { SourceCard } from '@/views/settings/SourceCard'
import { SyncSettingsCard } from '@/views/settings/SyncSettingsCard'
import { ThemeCard } from '@/views/settings/ThemeCard'

const SETTINGS_DESCRIPTION =
  '系统设置保存在数据库中，各项分组独立保存并免重启生效；底层服务监听、日志与数据库连接仍通过启动配置管理'

export default function SettingsView() {
  // 进入设置页时刷新一次设置，以获取运行期自动标记的源凭据健康状态与多实例最新配置
  const { data, error } = useSettings({ refetchOnMount: 'always' })

  return (
    <>
      <StickyHeader
        className="px-4 md:static md:mx-auto md:max-w-3xl md:border-0 md:bg-transparent md:px-5 md:pt-5 md:backdrop-blur-none"
        contentClassName="md:h-auto"
      >
        <h1 className="text-base font-semibold md:text-lg">设置</h1>
      </StickyHeader>

      <div className="mx-auto grid max-w-3xl gap-4 px-4 py-4 md:gap-5 md:px-5 md:pt-1 md:pb-5">
        <p className="text-sm text-muted-foreground">{SETTINGS_DESCRIPTION}</p>

        <ThemeCard />
        <BlockedWordsSection />

        {error ? (
          <ErrorNote>{error.message}</ErrorNote>
        ) : !data ? (
          <p className="text-sm text-muted-foreground">加载中…</p>
        ) : (
          <>
            <DandanApiCard settings={data} />
            <ChConvertCard settings={data} />
            <CatalogSourceCard settings={data} />
            <SyncSettingsCard settings={data} />
            {data.sources.map((source) => (
              <SourceCard key={source.id} source={source} />
            ))}

            <section aria-label="高级调优" className="grid gap-3 pt-2">
              <h2 className="text-xs font-medium text-muted-foreground">高级调优</h2>
              <ScheduledFetchCard settings={data} />
              <FollowSettingsCard settings={data} />
              <DanmakuFileCard settings={data} />
            </section>
          </>
        )}
      </div>
    </>
  )
}
