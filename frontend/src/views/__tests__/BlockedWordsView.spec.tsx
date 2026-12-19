import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  batchCreateBlockedWords,
  createBlockedWord,
  deleteBlockedWord,
  listBlockedWords,
  testBlockedWord,
  type BlockedWord,
} from '@/api/blocked-words'
import { ApiError } from '@/api/request'
import { mockRootLayout, mockViewport, renderRoutes } from '@/__tests__/utils'

vi.mock('@/api/blocked-words')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

function word(id: number, kind: BlockedWord['kind'], pattern: string): BlockedWord {
  return { id, kind, pattern, createdAt: '2026-10-10T08:00:00Z' }
}

/** 服务端的屏蔽词，新加的在前；接口按它返回，增删也改它 */
let words: BlockedWord[]

beforeEach(() => {
  mockRootLayout()
  words = [word(2, 'regex', '^\\d+$'), word(1, 'keyword', '剧透')]
  vi.mocked(listBlockedWords).mockImplementation(async () => structuredClone(words))
  vi.mocked(createBlockedWord).mockImplementation(async (kind, pattern) => {
    const created = word(Math.max(0, ...words.map((w) => w.id)) + 1, kind, pattern.trim())
    words = [created, ...words]
    return created
  })
  vi.mocked(deleteBlockedWord).mockImplementation(async (id) => {
    words = words.filter((w) => w.id !== id)
    return null
  })
  vi.mocked(batchCreateBlockedWords).mockResolvedValue({ created: 0, skipped: 0, items: [] })
  vi.mocked(testBlockedWord).mockResolvedValue({ total: 0, matched: 0, samples: [] })
})

/** 屏蔽词列表里每条写成"类型 内容" */
function listed(container: HTMLElement) {
  const list = within(container).queryByRole('list', { name: '屏蔽词列表' })
  if (!list) return []
  return within(list)
    .queryAllByRole('listitem')
    .map((li) => li.textContent)
}

describe('屏蔽词页', () => {
  it('可直接通过 /blocked-words 访问，以独立页面展示列表（非模态框）且导航项高亮', async () => {
    mockViewport('desktop')
    renderRoutes('/blocked-words')

    expect(await screen.findByRole('heading', { level: 1, name: '屏蔽词' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '屏蔽词' })).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    const page = await screen.findByRole('main')
    await waitFor(() => expect(listed(page)).toEqual(['正则^\\d+$', '关键词剧透']))
    expect(within(page).getByText('共 2 条')).toBeInTheDocument()
  })

  it('支持切换关键词与正则、回车连续录入不失焦并刷新列表', async () => {
    mockViewport('desktop')
    renderRoutes('/blocked-words')

    const page = await screen.findByRole('main')
    await waitFor(() => expect(listed(page)).toEqual(['正则^\\d+$', '关键词剧透']))

    const regexBtn = within(page).getByRole('button', { name: '正则' })
    fireEvent.click(regexBtn)
    expect(regexBtn).toHaveAttribute('aria-pressed', 'true')

    const input = within(page).getByRole('textbox', { name: '屏蔽词' })
    input.focus()
    fireEvent.change(input, { target: { value: '(?i)awsl' } })
    fireEvent.submit(input)

    expect(await screen.findByText('已添加屏蔽词「(?i)awsl」')).toBeInTheDocument()
    expect(createBlockedWord).toHaveBeenCalledWith('regex', '(?i)awsl')
    expect(input).toHaveValue('')
    expect(input).toHaveFocus()
    await waitFor(() => expect(listed(page)[0]).toBe('正则(?i)awsl'))
  })

  it('添加失败时错误留在输入框下方且不清空输入', async () => {
    vi.mocked(createBlockedWord).mockRejectedValue(new ApiError('已有相同的屏蔽词', 1, 409))
    mockViewport('desktop')
    renderRoutes('/blocked-words')

    const page = await screen.findByRole('main')
    const input = await within(page).findByRole('textbox', { name: '屏蔽词' })
    fireEvent.change(input, { target: { value: 'Ｊ U 透' } })
    fireEvent.click(within(page).getByRole('button', { name: '添加' }))

    expect(await within(page).findByRole('alert')).toHaveTextContent('已有相同的屏蔽词')
    expect(createBlockedWord).toHaveBeenCalledWith('keyword', 'Ｊ U 透')
    expect(input).toHaveValue('Ｊ U 透')
  })

  it('列表支持关键词搜索与条数统计', async () => {
    mockViewport('desktop')
    renderRoutes('/blocked-words')

    const page = await screen.findByRole('main')
    await waitFor(() => expect(listed(page)).toEqual(['正则^\\d+$', '关键词剧透']))

    const search = within(page).getByRole('textbox', { name: '搜索屏蔽词' })
    fireEvent.change(search, { target: { value: '剧透' } })
    expect(listed(page)).toEqual(['关键词剧透'])
    expect(within(page).getByText('1 / 2 条')).toBeInTheDocument()

    fireEvent.change(search, { target: { value: '不存在的词' } })
    expect(listed(page)).toEqual([])
    expect(within(page).getByText('0 / 2 条')).toBeInTheDocument()
    expect(within(page).getByText('没有匹配的屏蔽词')).toBeInTheDocument()
  })

  it('直接删除无需确认，支持通过 Toast 撤销恢复', async () => {
    mockViewport('desktop')
    renderRoutes('/blocked-words')

    const page = await screen.findByRole('main')
    fireEvent.click(await within(page).findByRole('button', { name: '删除屏蔽词 剧透' }))

    expect(await screen.findByText('已删除屏蔽词「剧透」')).toBeInTheDocument()
    expect(deleteBlockedWord).toHaveBeenCalledWith(1)
    await waitFor(() => expect(listed(page)).toEqual(['正则^\\d+$']))

    fireEvent.click(await screen.findByRole('button', { name: '撤销' }))
    expect(await screen.findByText('已恢复屏蔽词「剧透」')).toBeInTheDocument()
    expect(createBlockedWord).toHaveBeenCalledWith('keyword', '剧透')
    await waitFor(() => expect(listed(page)).toEqual(['关键词剧透', '正则^\\d+$']))
  })

  it('桌面宽屏（>= lg）左右双区同时展示列表、按集试测与批量导入工具区', async () => {
    vi.mocked(testBlockedWord).mockResolvedValue({
      total: 100,
      matched: 2,
      samples: [{ timeMs: 12_000, text: '剧透警告' }],
    })
    vi.mocked(batchCreateBlockedWords).mockImplementation(async (items) => {
      for (const item of items) {
        words = [
          word(Math.max(0, ...words.map((w) => w.id)) + 1, item.kind, item.pattern),
          ...words,
        ]
      }
      return { created: items.length, skipped: 1, items: [] }
    })

    mockViewport('laptop')
    renderRoutes('/blocked-words')

    const page = await screen.findByRole('main')
    await waitFor(() => expect(listed(page)).toEqual(['正则^\\d+$', '关键词剧透']))

    // 宽屏下无需展开按钮，试测与批量导入面板直接可见
    expect(within(page).queryByRole('button', { name: '试测' })).not.toBeInTheDocument()
    expect(within(page).queryByRole('button', { name: '批量添加' })).not.toBeInTheDocument()

    const epInput = within(page).getByRole('textbox', { name: '试测集 ID' })
    const batchInput = within(page).getByRole('textbox', { name: '批量屏蔽词' })
    expect(epInput).toBeInTheDocument()
    expect(batchInput).toBeInTheDocument()

    // 左侧录入框输入词，右侧直接按集试测
    fireEvent.change(within(page).getByRole('textbox', { name: '屏蔽词' }), {
      target: { value: '剧透' },
    })
    fireEvent.change(epInput, { target: { value: '42' } })
    fireEvent.click(within(page).getByRole('button', { name: '开始试测' }))
    await waitFor(() => expect(testBlockedWord).toHaveBeenCalledWith('keyword', '剧透', 42))
    expect(await within(page).findByText('剧透警告')).toBeInTheDocument()

    // 修改屏蔽词内容后，旧试测结果自动清除
    fireEvent.change(within(page).getByRole('textbox', { name: '屏蔽词' }), {
      target: { value: '新词' },
    })
    expect(within(page).queryByText('剧透警告')).not.toBeInTheDocument()

    // 右侧直接批量导入，成功后清空输入框并刷新列表
    fireEvent.change(batchInput, { target: { value: '词一\n\n词二' } })
    fireEvent.click(within(page).getByRole('button', { name: /导入 2 条/ }))
    await waitFor(() =>
      expect(batchCreateBlockedWords).toHaveBeenCalledWith([
        { kind: 'keyword', pattern: '词一' },
        { kind: 'keyword', pattern: '词二' },
      ]),
    )
    expect(await screen.findByText('已新增 2 条，跳过重复 1 条')).toBeInTheDocument()
    expect(batchInput).toHaveValue('')
    await waitFor(() => expect(listed(page)).toContain('关键词词二'))
  })

  it('地址栏携带 ?episode= 参数时自动预填试测集 ID 并可直接试测，非法参数忽略', async () => {
    vi.mocked(testBlockedWord).mockResolvedValue({
      total: 50,
      matched: 1,
      samples: [{ timeMs: 3_000, text: '片尾彩蛋剧透' }],
    })

    mockViewport('desktop')
    renderRoutes('/blocked-words?episode=110')

    const page = await screen.findByRole('main')
    const epInput = await within(page).findByRole('textbox', { name: '试测集 ID' })
    expect(epInput).toHaveValue('110')

    fireEvent.change(within(page).getByRole('textbox', { name: '屏蔽词' }), {
      target: { value: '彩蛋' },
    })
    fireEvent.click(within(page).getByRole('button', { name: '开始试测' }))
    await waitFor(() => expect(testBlockedWord).toHaveBeenCalledWith('keyword', '彩蛋', 110))
    expect(await within(page).findByText('片尾彩蛋剧透')).toBeInTheDocument()
  })

  it('地址栏携带非法 ?episode= 参数时不预填集 ID', async () => {
    mockViewport('desktop')
    renderRoutes('/blocked-words?episode=abc')

    const page = await screen.findByRole('main')
    const epInput = await within(page).findByRole('textbox', { name: '试测集 ID' })
    expect(epInput).toHaveValue('')
  })

  it('中窄屏（< lg）默认收起工具面板，经工具按钮展开试测与批量导入且切换不残留旧试测结果', async () => {
    vi.mocked(testBlockedWord).mockResolvedValue({
      total: 10,
      matched: 2,
      samples: [{ timeMs: 1_500, text: '剧透警告' }],
    })
    vi.mocked(batchCreateBlockedWords).mockImplementation(async (items) => {
      for (const item of items) {
        words = [
          word(Math.max(0, ...words.map((w) => w.id)) + 1, item.kind, item.pattern),
          ...words,
        ]
      }
      return { created: items.length, skipped: 0, items: [] }
    })

    mockViewport('tablet')
    renderRoutes('/blocked-words')

    const page = await screen.findByRole('main')
    await waitFor(() => expect(listed(page)).toEqual(['正则^\\d+$', '关键词剧透']))

    const testBtn = within(page).getByRole('button', { name: '试测' })
    const batchBtn = within(page).getByRole('button', { name: '批量添加' })
    expect(testBtn).toHaveAttribute('aria-expanded', 'false')
    expect(batchBtn).toHaveAttribute('aria-expanded', 'false')
    expect(within(page).queryByRole('textbox', { name: '试测集 ID' })).not.toBeInTheDocument()
    expect(within(page).queryByRole('textbox', { name: '批量屏蔽词' })).not.toBeInTheDocument()

    // 展开按集试测
    fireEvent.change(within(page).getByRole('textbox', { name: '屏蔽词' }), {
      target: { value: '剧透' },
    })
    fireEvent.click(testBtn)
    expect(testBtn).toHaveAttribute('aria-expanded', 'true')
    fireEvent.change(within(page).getByRole('textbox', { name: '试测集 ID' }), {
      target: { value: '42' },
    })
    fireEvent.click(within(page).getByRole('button', { name: '开始试测' }))
    expect(await within(page).findByText('剧透警告')).toBeInTheDocument()

    // 切换到批量添加：收起试测，展开批量导入；取消后再次展开试测不残留旧结果
    fireEvent.click(batchBtn)
    expect(batchBtn).toHaveAttribute('aria-expanded', 'true')
    expect(testBtn).toHaveAttribute('aria-expanded', 'false')
    expect(within(page).queryByText('剧透警告')).not.toBeInTheDocument()

    fireEvent.click(within(page).getByRole('button', { name: '取消' }))
    expect(batchBtn).toHaveAttribute('aria-expanded', 'false')

    fireEvent.click(testBtn)
    expect(within(page).queryByText('剧透警告')).not.toBeInTheDocument()

    // 批量导入成功后自动收起面板并刷新列表
    fireEvent.click(batchBtn)
    fireEvent.change(within(page).getByRole('textbox', { name: '批量屏蔽词' }), {
      target: { value: '移动端词' },
    })
    fireEvent.click(within(page).getByRole('button', { name: /导入 1 条/ }))
    await waitFor(() =>
      expect(batchCreateBlockedWords).toHaveBeenCalledWith([
        { kind: 'keyword', pattern: '移动端词' },
      ]),
    )
    await waitFor(() =>
      expect(within(page).queryByRole('textbox', { name: '批量屏蔽词' })).not.toBeInTheDocument(),
    )
    await waitFor(() => expect(listed(page)).toContain('关键词移动端词'))
  })

  it('移动端携带 ?episode= 参数访问时自动展开试测面板并预填集 ID', async () => {
    vi.mocked(testBlockedWord).mockResolvedValue({
      total: 30,
      matched: 1,
      samples: [{ timeMs: 4_000, text: '手机端命中弹幕' }],
    })

    mockViewport('mobile')
    renderRoutes('/blocked-words?episode=208')

    expect(await screen.findByRole('heading', { level: 1, name: '屏蔽词' })).toBeInTheDocument()
    const page = screen.getByRole('main')
    const epInput = within(page).getByRole('textbox', { name: '试测集 ID' })
    expect(epInput).toHaveValue('208')
    expect(within(page).getByRole('button', { name: '试测' })).toHaveAttribute(
      'aria-expanded',
      'true',
    )

    fireEvent.change(within(page).getByRole('textbox', { name: '屏蔽词' }), {
      target: { value: '命中' },
    })
    fireEvent.click(within(page).getByRole('button', { name: '开始试测' }))
    await waitFor(() => expect(testBlockedWord).toHaveBeenCalledWith('keyword', '命中', 208))
    expect(await within(page).findByText('手机端命中弹幕')).toBeInTheDocument()
  })

  it('跨 lg 断点动态切换时保留已选择的类型与输入内容', async () => {
    const viewport = mockViewport('tablet')
    renderRoutes('/blocked-words')

    const page = await screen.findByRole('main')
    await waitFor(() => expect(listed(page)).toEqual(['正则^\\d+$', '关键词剧透']))

    fireEvent.click(within(page).getByRole('button', { name: '正则' }))
    fireEvent.change(within(page).getByRole('textbox', { name: '屏蔽词' }), {
      target: { value: '^剧透.*' },
    })

    // 扩大到桌面宽屏：工具区常驻出现，类型与输入保留
    viewport.set('desktop')
    expect(within(page).getByRole('button', { name: '正则' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(within(page).getByRole('textbox', { name: '屏蔽词' })).toHaveValue('^剧透.*')
    expect(within(page).getByRole('textbox', { name: '试测集 ID' })).toBeInTheDocument()
    expect(within(page).getByRole('textbox', { name: '批量屏蔽词' })).toBeInTheDocument()

    // 缩回平板：切换为工具按钮，类型与输入仍保留
    viewport.set('tablet')
    expect(within(page).getByRole('button', { name: '正则' })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(within(page).getByRole('textbox', { name: '屏蔽词' })).toHaveValue('^剧透.*')
    expect(within(page).getByRole('button', { name: '试测' })).toBeInTheDocument()
  })
})
