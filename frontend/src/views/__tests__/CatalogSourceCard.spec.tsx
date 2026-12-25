import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import { listBlockedWords } from '@/api/blocked-words'
import { getSeries, listSeries } from '@/api/series'
import {
  getSettings,
  testCatalogSource,
  updateCatalogSourceSettings,
  type Settings,
} from '@/api/settings'
import { listSyncRuns } from '@/api/sync'
import { mockRootLayout, renderRoutes, settings } from '@/__tests__/utils'

vi.mock('@/api/blocked-words')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

beforeEach(() => {
  vi.mocked(listBlockedWords).mockResolvedValue([])
  vi.mocked(listSeries).mockResolvedValue([])
  vi.mocked(listSyncRuns).mockResolvedValue([])
  mockRootLayout()
})

async function openCatalogSourceCard() {
  const result = renderRoutes('/settings')
  const card = await screen.findByRole('region', { name: '目录源' })
  return { ...result, card }
}

describe('目录源设置卡片', () => {
  it('支持开启 Jellyfin、测试连接拉取并勾选媒体库、手动增删媒体库、配置秒级超时并保存刷新全站缓存', async () => {
    let current: Settings = settings({ catalogSource: null })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(testCatalogSource).mockResolvedValue({
      libraries: [
        { name: '番剧', collectionType: 'tvshows', supported: true },
        { name: '电影', collectionType: 'movies', supported: true },
        { name: '混合', collectionType: '', supported: true },
        { name: '音乐', collectionType: 'music', supported: false },
      ],
    })
    vi.mocked(updateCatalogSourceSettings).mockImplementation(async (payload) => {
      if (payload.kind === '') {
        current = settings({ ...current, catalogSource: null })
      } else {
        current = settings({
          ...current,
          catalogSource: {
            kind: 'jellyfin',
            url: payload.url ?? '',
            publicUrl: payload.publicUrl ?? '',
            libraries: payload.libraries ?? [],
            listTimeoutMs: payload.listTimeoutMs ?? 120_000,
            posterTimeoutMs: payload.posterTimeoutMs ?? 30_000,
            apiKeyConfigured: true,
          },
        })
      }
      return structuredClone(current)
    })

    const { card } = await openCatalogSourceCard()

    const toggle = within(card).getByRole('switch', { name: '启用 Jellyfin 目录源' })
    expect(toggle).toHaveAttribute('aria-checked', 'false')

    // 开启目录源开关，展现编辑表单
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-checked', 'true')

    fireEvent.change(within(card).getByLabelText('接口地址'), {
      target: { value: 'http://jellyfin:8096' },
    })
    fireEvent.change(within(card).getByLabelText('公网地址'), {
      target: { value: 'https://media.example.com/jf' },
    })
    fireEvent.change(within(card).getByLabelText('API Key'), {
      target: { value: 'jf-secret-key' },
    })

    // 点击测试连接：传入未保存地址与 API Key
    fireEvent.click(within(card).getByRole('button', { name: '测试连接' }))
    await waitFor(() =>
      expect(testCatalogSource).toHaveBeenCalledWith({
        kind: 'jellyfin',
        url: 'http://jellyfin:8096',
        apiKey: 'jf-secret-key',
        listTimeoutMs: 120_000,
      }),
    )

    // 返回媒体库清单：支持的库可勾选，不支持的音乐库禁用且点击不生效
    const animeCheckbox = await within(card).findByRole('checkbox', { name: /番剧/ })
    const musicCheckbox = within(card).getByRole('checkbox', { name: /音乐/ })
    expect(musicCheckbox).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(musicCheckbox)
    expect(musicCheckbox).toHaveAttribute('aria-checked', 'false')

    fireEvent.click(animeCheckbox)
    expect(animeCheckbox).toHaveAttribute('aria-checked', 'true')

    // 手动新增与删除媒体库
    const manualInput = within(card).getByLabelText('手动添加媒体库')
    fireEvent.change(manualInput, { target: { value: '特摄' } })
    fireEvent.click(within(card).getByRole('button', { name: '添加' }))
    expect(within(card).getByRole('button', { name: '移除媒体库 特摄' })).toBeInTheDocument()

    fireEvent.change(manualInput, { target: { value: '临时库' } })
    fireEvent.click(within(card).getByRole('button', { name: '添加' }))
    fireEvent.click(within(card).getByRole('button', { name: '移除媒体库 临时库' }))
    expect(
      within(card).queryByRole('button', { name: '移除媒体库 临时库' }),
    ).not.toBeInTheDocument()

    // 修改秒级超时
    fireEvent.change(within(card).getByLabelText('列表超时（秒）'), { target: { value: '90' } })
    fireEvent.change(within(card).getByLabelText('海报超时（秒）'), { target: { value: '15' } })

    // 独立保存
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(updateCatalogSourceSettings).toHaveBeenCalledWith({
        kind: 'jellyfin',
        url: 'http://jellyfin:8096',
        publicUrl: 'https://media.example.com/jf',
        apiKey: 'jf-secret-key',
        libraries: ['番剧', '特摄'],
        listTimeoutMs: 90_000,
        posterTimeoutMs: 15_000,
      }),
    )
    expect(await screen.findByText('目录源已保存')).toBeInTheDocument()

    // 保存成功后 API Key 框清空并显示已配置状态，且导航到同步页可见全站缓存已更新（立即同步按钮可用）
    expect(within(card).getByLabelText('API Key')).toHaveValue('')
    expect(within(card).getByText('已配置')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('link', { name: /^同步/ }))
    const syncButton = await screen.findByRole('button', { name: '立即同步' })
    expect(syncButton).toBeEnabled()
  })

  it('已配置目录源时支持 API Key 三态（留空保原值、清除提交空串与撤销、复用库内密钥测试连接）及停用目录源', async () => {
    let current: Settings = settings({
      catalogSource: {
        kind: 'jellyfin',
        url: 'http://jellyfin:8096',
        publicUrl: '',
        libraries: ['番剧'],
        listTimeoutMs: 120_000,
        posterTimeoutMs: 30_000,
        apiKeyConfigured: true,
      },
    })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(testCatalogSource).mockResolvedValue({
      libraries: [{ name: '番剧', collectionType: 'tvshows', supported: true }],
    })
    vi.mocked(updateCatalogSourceSettings).mockImplementation(async (payload) => {
      if (payload.kind === '') {
        current = settings({ ...current, catalogSource: null })
      } else {
        current = settings({
          ...current,
          catalogSource: {
            kind: 'jellyfin',
            url: payload.url ?? '',
            publicUrl: payload.publicUrl ?? '',
            libraries: payload.libraries ?? [],
            listTimeoutMs: payload.listTimeoutMs ?? 120_000,
            posterTimeoutMs: payload.posterTimeoutMs ?? 30_000,
            apiKeyConfigured: true,
          },
        })
      }
      return structuredClone(current)
    })

    const { card } = await openCatalogSourceCard()

    // 1. 留空 API Key 直接测试连接：不传 apiKey 字段（复用库内已保存密钥）
    fireEvent.click(within(card).getByRole('button', { name: '测试连接' }))
    await waitFor(() =>
      expect(testCatalogSource).toHaveBeenCalledWith({
        kind: 'jellyfin',
        url: 'http://jellyfin:8096',
        listTimeoutMs: 120_000,
      }),
    )

    // 2. 仅修改公网地址，留空 API Key 保存：请求体省略 apiKey 字段
    fireEvent.change(within(card).getByLabelText('公网地址'), {
      target: { value: 'https://public.example.com' },
    })
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(updateCatalogSourceSettings).toHaveBeenCalledWith({
        kind: 'jellyfin',
        url: 'http://jellyfin:8096',
        publicUrl: 'https://public.example.com',
        libraries: ['番剧'],
        listTimeoutMs: 120_000,
        posterTimeoutMs: 30_000,
      }),
    )
    expect(await screen.findByText('目录源已保存')).toBeInTheDocument()

    // 3. 点击清除 API Key 并尝试保存：提交 apiKey: '' 并展示后端校验错误，点击撤销恢复
    vi.mocked(updateCatalogSourceSettings).mockRejectedValueOnce(
      new Error('请填写 Jellyfin API Key'),
    )
    fireEvent.click(within(card).getByRole('button', { name: '清除' }))
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    await waitFor(() =>
      expect(updateCatalogSourceSettings).toHaveBeenLastCalledWith(
        expect.objectContaining({ apiKey: '' }),
      ),
    )
    expect(await within(card).findByRole('alert')).toHaveTextContent('请填写 Jellyfin API Key')

    fireEvent.click(within(card).getByRole('button', { name: '撤销' }))
    expect(within(card).queryByRole('alert')).not.toBeInTheDocument()

    // 4. 关闭开关停用目录源：提交 { kind: '' }
    fireEvent.click(within(card).getByRole('switch', { name: '启用 Jellyfin 目录源' }))
    fireEvent.click(within(card).getByRole('button', { name: '保存' }))
    await waitFor(() => expect(updateCatalogSourceSettings).toHaveBeenLastCalledWith({ kind: '' }))
    expect(await screen.findByText('已停用目录源')).toBeInTheDocument()
  })

  it('测试连接失败时展示可读错误提示', async () => {
    vi.mocked(getSettings).mockResolvedValue(
      settings({
        catalogSource: {
          kind: 'jellyfin',
          url: 'http://jellyfin:8096',
          publicUrl: '',
          libraries: ['番剧'],
          listTimeoutMs: 120_000,
          posterTimeoutMs: 30_000,
          apiKeyConfigured: true,
        },
      }),
    )
    vi.mocked(testCatalogSource).mockRejectedValueOnce(
      new Error('连接 Jellyfin 失败：Jellyfin 拒绝了请求，请检查 API Key（HTTP 401）'),
    )

    const { card } = await openCatalogSourceCard()
    fireEvent.click(within(card).getByRole('button', { name: '测试连接' }))

    expect(await within(card).findByRole('alert')).toHaveTextContent(
      '连接 Jellyfin 失败：Jellyfin 拒绝了请求，请检查 API Key（HTTP 401）',
    )
  })

  it('支持小数秒级超时、表单统一走中文 ErrorNote 校验，且保存成功后联动失效剧详情缓存刷新外链', async () => {
    let currentPublicUrl = 'https://old.example.com'
    let current: Settings = settings({
      catalogSource: {
        kind: 'jellyfin',
        url: 'http://jellyfin:8096',
        publicUrl: currentPublicUrl,
        libraries: ['番剧'],
        listTimeoutMs: 120_000,
        posterTimeoutMs: 30_000,
        apiKeyConfigured: true,
      },
    })
    vi.mocked(getSettings).mockImplementation(async () => structuredClone(current))
    vi.mocked(listSeries).mockImplementation(async () => [
      {
        id: 1,
        type: 'tv',
        title: '星海旅人',
        originalTitle: null,
        year: 2025,
        premiereDate: null,
        tmdbId: 1001,
        posterHash: null,
        seasonCount: 1,
        episodeCount: 1,
        boundEpisodeCount: 0,
        bindingCount: 0,
        deadSourceCount: 0,
        seasonBindingFailureCount: 0,
        following: false,
      },
    ])
    vi.mocked(getSeries).mockImplementation(async () => ({
      id: 1,
      type: 'tv',
      title: '星海旅人',
      originalTitle: null,
      year: 2025,
      premiereDate: null,
      tmdbId: 1001,
      posterHash: null,
      sourceLink: { url: `${currentPublicUrl}/web/#/details?id=jf-1`, label: 'Jellyfin' },
      seasons: [],
    }))
    vi.mocked(updateCatalogSourceSettings).mockImplementation(async (payload) => {
      currentPublicUrl = (payload.publicUrl ?? '').replace(/\/+$/, '')
      current = settings({
        ...current,
        catalogSource: {
          kind: 'jellyfin',
          url: payload.url ?? '',
          publicUrl: currentPublicUrl,
          libraries: payload.libraries ?? [],
          listTimeoutMs: payload.listTimeoutMs ?? 120_000,
          posterTimeoutMs: payload.posterTimeoutMs ?? 30_000,
          apiKeyConfigured: true,
        },
      })
      return structuredClone(current)
    })

    // 1. 先进入目录页加载剧详情，使其进入 TanStack Query 缓存
    const { router } = renderRoutes('/catalog/1')
    const oldLink = await screen.findByRole('link', { name: 'Jellyfin' })
    expect(oldLink).toHaveAttribute('href', 'https://old.example.com/web/#/details?id=jf-1')

    // 2. 前往设置页：表单具备 noValidate，非法 0 秒超时走中文 ErrorNote，0.5 秒小数超时正常提交
    await router.navigate('/settings')
    const card = await screen.findByRole('region', { name: '目录源' })
    expect(card.querySelector('form')).toHaveAttribute('novalidate')

    const listTimeoutInput = within(card).getByLabelText('列表超时（秒）')
    const posterTimeoutInput = within(card).getByLabelText('海报超时（秒）')
    const saveButton = within(card).getByRole('button', { name: '保存' })

    fireEvent.change(listTimeoutInput, { target: { value: '0' } })
    fireEvent.click(saveButton)
    expect(await within(card).findByRole('alert')).toHaveTextContent('列表超时必须为大于 0 的数字')
    expect(updateCatalogSourceSettings).not.toHaveBeenCalled()

    fireEvent.change(within(card).getByLabelText('公网地址'), {
      target: { value: 'https://new.example.com/' },
    })
    fireEvent.change(listTimeoutInput, { target: { value: '0.5' } })
    fireEvent.change(posterTimeoutInput, { target: { value: '0.5' } })
    fireEvent.click(saveButton)

    await waitFor(() =>
      expect(updateCatalogSourceSettings).toHaveBeenCalledWith({
        kind: 'jellyfin',
        url: 'http://jellyfin:8096',
        publicUrl: 'https://new.example.com/',
        libraries: ['番剧'],
        listTimeoutMs: 500,
        posterTimeoutMs: 500,
      }),
    )
    expect(await screen.findByText('目录源已保存')).toBeInTheDocument()

    // 3. 切回目录页剧详情：由于 seriesKeys.list 已失效，立即重新拉取并显示新外链
    await router.navigate('/catalog/1')
    await waitFor(() =>
      expect(screen.getByRole('link', { name: 'Jellyfin' })).toHaveAttribute(
        'href',
        'https://new.example.com/web/#/details?id=jf-1',
      ),
    )
  })
})
