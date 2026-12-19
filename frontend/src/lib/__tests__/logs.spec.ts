import { describe, expect, it } from 'vitest'

import type { LogEntry } from '@/api/logs'
import { countLogsByLevel, filterAndSortLogs, formatLogLine } from '@/lib/logs'

const sampleEntries: LogEntry[] = [
  {
    seq: 1,
    time: '2026-12-20T00:00:01.005Z',
    level: 'debug',
    message: 'rate limit wait',
    attrs: [{ key: 'wait', value: '200ms' }],
  },
  {
    seq: 2,
    time: '2026-12-20T00:00:02.123Z',
    level: 'info',
    message: 'sync started',
    attrs: [{ key: 'sync_run', value: '7' }],
  },
  {
    seq: 3,
    time: '2026-12-20T00:00:03.456Z',
    level: 'warn',
    message: 'download poster failed',
    attrs: [
      { key: 'series', value: '星海旅人' },
      { key: 'error', value: 'request timeout' },
    ],
  },
  {
    seq: 4,
    time: '2026-12-20T00:00:04.789Z',
    level: 'error',
    message: 'fetch failed',
    attrs: [{ key: 'status', value: '502' }],
  },
]

describe('logs 工具函数', () => {
  it('按级别统计日志条数', () => {
    expect(countLogsByLevel(sampleEntries)).toEqual({ debug: 1, info: 1, warn: 1, error: 1 })
    expect(countLogsByLevel([])).toEqual({ debug: 0, info: 0, warn: 0, error: 0 })
  })

  it.each([
    { name: '全部倒序', level: 'all' as const, q: '', order: 'desc' as const, want: [4, 3, 2, 1] },
    { name: '全部正序', level: 'all' as const, q: '', order: 'asc' as const, want: [1, 2, 3, 4] },
    { name: '按级别过滤', level: 'warn' as const, q: '', order: 'desc' as const, want: [3] },
    {
      name: '按消息关键词过滤',
      level: 'all' as const,
      q: 'SYNC',
      order: 'asc' as const,
      want: [2],
    },
    {
      name: '按字段值过滤',
      level: 'all' as const,
      q: '星海旅人',
      order: 'asc' as const,
      want: [3],
    },
    {
      name: '按 key=value 过滤',
      level: 'all' as const,
      q: 'status=502',
      order: 'asc' as const,
      want: [4],
    },
    {
      name: '级别与关键词叠加',
      level: 'error' as const,
      q: 'timeout',
      order: 'desc' as const,
      want: [],
    },
  ])('筛选与排序：$name', ({ level, q, order, want }) => {
    expect(filterAndSortLogs(sampleEntries, level, q, order).map((e) => e.seq)).toEqual(want)
  })

  it('格式化单行日志，含空白字符的字段值加引号', () => {
    const line = formatLogLine(sampleEntries[2]!)
    expect(line).toContain('[WARN] download poster failed series=星海旅人 error="request timeout"')
    expect(formatLogLine({ ...sampleEntries[1]!, attrs: [] })).toMatch(/\[INFO\] sync started$/)
  })
})
