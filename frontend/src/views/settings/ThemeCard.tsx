import { MonitorIcon, MoonIcon, SunIcon } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useThemeStore } from '@/stores/theme'

const themeOptions = [
  { value: 'light', label: '浅色', icon: SunIcon },
  { value: 'dark', label: '深色', icon: MoonIcon },
  { value: 'system', label: '跟随系统', icon: MonitorIcon },
] as const

export function ThemeCard() {
  const theme = useThemeStore((s) => s.theme)
  const setTheme = useThemeStore((s) => s.setTheme)

  return (
    <Card size="sm" role="region" aria-label="外观">
      <CardHeader>
        <CardTitle>外观</CardTitle>
      </CardHeader>
      <CardContent>
        <div role="group" aria-label="外观主题" className="flex flex-wrap gap-2">
          {themeOptions.map((opt) => {
            const Icon = opt.icon
            const selected = theme === opt.value
            return (
              <Button
                key={opt.value}
                size="sm"
                variant={selected ? 'secondary' : 'outline'}
                aria-pressed={selected}
                onClick={() => setTheme(opt.value)}
              >
                <Icon className="size-3.5" />
                {opt.label}
              </Button>
            )
          })}
        </div>
      </CardContent>
    </Card>
  )
}
