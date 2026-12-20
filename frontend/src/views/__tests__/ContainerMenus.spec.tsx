import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'

import {
  binding,
  card,
  defaultPatterns,
  deferred,
  fileBinding,
  folderSeasonBinding,
  mockCatalog,
  mockRootLayout,
  mockViewport,
  renderRoutes,
  seasonBinding,
} from '@/__tests__/utils'
import {
  appendBindingFiles,
  deleteBinding,
  refetchBinding,
  refetchSeason,
  reparseBinding,
  updateBinding,
  type RefetchResult,
} from '@/api/bindings'
import { ApiError } from '@/api/request'
import {
  deleteSeasonBinding,
  getDefaultEpisodePatterns,
  getSeasonBinding,
  previewCollectionEdit,
  previewFolderEdit,
  updateSeasonBindingOffset,
} from '@/api/season-bindings'
import type { SeriesDetail } from '@/api/series'

vi.mock('@/api/bindings')
vi.mock('@/api/season-bindings')
vi.mock('@/api/series')
vi.mock('@/api/settings')
vi.mock('@/api/sync')

function makeSeries(): SeriesDetail {
  return {
    id: 1,
    type: 'tv',
    title: '星海旅人',
    originalTitle: 'Star Voyager',
    year: 2019,
    premiereDate: '2019-04-06',
    tmdbId: 60735,
    posterHash: null,
    sourceLink: null,
    seasons: [
      {
        id: 11,
        number: 1,
        title: '远航篇',
        bangumiSubjectId: null,
        seasonBindings: [seasonBinding(1), folderSeasonBinding(2)],
        episodes: [
          {
            id: 110,
            number: 1,
            title: '启程',
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [
              binding(1),
              binding(2, { status: 'dead', danmakuCount: 0, seasonBindingId: 1 }),
              fileBinding(3, { title: '手传弹幕' }),
              fileBinding(4, { title: '季目录弹幕', seasonBindingId: 2 }),
            ],
          },
          {
            id: 111,
            number: 2,
            title: '重逢',
            duration: 1420,
            bangumiEpisodeId: null,
            bindings: [],
          },
        ],
      },
      {
        id: 12,
        number: 2,
        title: '空季',
        bangumiSubjectId: null,
        seasonBindings: [],
        episodes: [
          { id: 120, number: 1, title: null, duration: 1420, bangumiEpisodeId: null, bindings: [] },
        ],
      },
    ],
  }
}

let all: SeriesDetail[]

beforeEach(() => {
  all = [makeSeries()]
  mockRootLayout()
  mockCatalog(() => all)
  vi.mocked(getDefaultEpisodePatterns).mockResolvedValue({ episodePatterns: defaultPatterns })
  vi.mocked(getSeasonBinding).mockImplementation(async (id) => {
    const sb = all[0]!.seasons[0]!.seasonBindings.find((b) => b.id === id) ?? seasonBinding(id)
    return sb.kind === 'collection'
      ? { ...sb, items: [], emptySlots: [] }
      : { ...sb, items: [], emptySlots: [] }
  })
})

describe('绑定卡片（远端）收敛菜单与确认闭环', () => {
  it('「更多操作」包含导出 XML、清空后重新拉取与删除；季绑定派生的远端绑定不提供删除', async () => {
    renderRoutes('/catalog/1/11/110')

    const standalone = await card('弹幕源 1')
    fireEvent.click(standalone.getByRole('button', { name: '更多操作' }))

    const exportItem = await screen.findByRole('menuitem', { name: '导出 XML' })
    expect(exportItem).toHaveAttribute('href', '/api/bindings/1/export')
    expect(exportItem).toHaveAttribute('download')
    expect(screen.getByRole('menuitem', { name: '清空后重新拉取' })).toBeEnabled()
    expect(screen.getByRole('menuitem', { name: '删除' })).toBeEnabled()

    // 关闭菜单，检查季绑定派生且 0 条弹幕的绑定
    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    await waitFor(() =>
      expect(screen.queryByRole('menuitem', { name: '清空后重新拉取' })).not.toBeInTheDocument(),
    )

    const derived = await card('弹幕源 2')
    fireEvent.click(derived.getByRole('button', { name: '更多操作' }))

    const disabledExport = await screen.findByRole('menuitem', { name: '导出 XML' })
    expect(disabledExport).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('menuitem', { name: '清空后重新拉取' })).toBeEnabled()
    expect(screen.queryByRole('menuitem', { name: '删除' })).not.toBeInTheDocument()
  })

  it('经「更多操作」触发清空后重新拉取：完整经过确认框，确认后立即关闭并在卡片原地展示进行中与失败提示', async () => {
    const pending = deferred<RefetchResult>()
    vi.mocked(refetchBinding).mockReturnValueOnce(pending.promise)

    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')

    fireEvent.click(first.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '清空后重新拉取' }))

    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(/源上已经删除或不可用的弹幕可能会丢失/)).toBeInTheDocument()

    // 取消不触发请求
    fireEvent.click(dialog.getByRole('button', { name: '取消' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(refetchBinding).not.toHaveBeenCalled()

    // 再次打开并确认：确认框立即关闭，卡片原地展示拉取中提示
    fireEvent.click(first.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '清空后重新拉取' }))
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: '清空并重新拉取',
      }),
    )

    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(refetchBinding).toHaveBeenCalledWith(1, true)
    expect(await first.findByText('正在拉取全部弹幕，最长约 25 秒…')).toBeInTheDocument()

    pending.resolve({ binding: binding(1, { danmakuCount: 88 }), added: 88 })
    expect(await screen.findByText('已清空并重新拉取，共 88 条弹幕')).toBeInTheDocument()

    // 失败时错误提示展示在卡片原地
    vi.mocked(refetchBinding).mockRejectedValueOnce(new ApiError('上游超时', 1, 502))
    fireEvent.click(first.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '清空后重新拉取' }))
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: '清空并重新拉取',
      }),
    )
    expect(await first.findByRole('alert')).toHaveTextContent('上游超时')
  })

  it('经「更多操作」触发删除绑定：完整经过确认框，确认后立即关闭并在卡片原地展示进行中与失败提示', async () => {
    const pending = deferred<null>()
    vi.mocked(deleteBinding).mockReturnValueOnce(pending.promise)

    renderRoutes('/catalog/1/11/110')
    const first = await card('弹幕源 1')

    fireEvent.click(first.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '删除' }))

    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(/弹幕会一起删除/)).toHaveTextContent(
      '「弹幕源 1」的 1,234 条弹幕会一起删除，无法恢复。',
    )

    fireEvent.click(dialog.getByRole('button', { name: '删除' }))

    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(deleteBinding).toHaveBeenCalledWith(1)
    expect(await first.findByText('正在删除绑定…')).toBeInTheDocument()

    pending.resolve(null)
    expect(await screen.findByText('已删除绑定')).toBeInTheDocument()

    // 失败时错误提示留在卡片原地
    vi.mocked(deleteBinding).mockRejectedValueOnce(new ApiError('删除失败：已被占用', 1, 500))
    fireEvent.click(first.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '删除' }))
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: '删除' }),
    )
    expect(await first.findByRole('alert')).toHaveTextContent('删除失败：已被占用')
  })
})

describe('绑定卡片（文件）收敛菜单', () => {
  it('独立文件绑定：「更多操作」支持追加文件、重新解析、导出 XML、修改标题与删除', async () => {
    const pendingReparse = deferred<ReturnType<typeof fileBinding>>()
    vi.mocked(reparseBinding).mockReturnValueOnce(pendingReparse.promise)
    vi.mocked(updateBinding).mockImplementation(async (id, patch) => {
      const b = all[0]!.seasons[0]!.episodes[0]!.bindings.find((x) => x.id === id)!
      Object.assign(b, patch)
      return b
    })
    vi.mocked(appendBindingFiles).mockResolvedValue({
      binding: fileBinding(3, { title: '手传弹幕' }),
      files: 1,
      skipped: 0,
      added: 120,
    })
    vi.mocked(deleteBinding).mockResolvedValue(null)

    renderRoutes('/catalog/1/11/110')
    const fileCard = await card('手传弹幕')

    // 追加文件：菜单项触发外部 <input type="file"> 的点击，选文件后正常上传
    const fileInput = fileCard.getByLabelText('追加文件')
    const inputClick = vi.spyOn(fileInput, 'click')
    fireEvent.click(fileCard.getByRole('button', { name: '更多操作' }))
    expect(await screen.findByRole('menuitem', { name: '导出 XML' })).toHaveAttribute(
      'href',
      '/api/bindings/3/export',
    )
    fireEvent.click(screen.getByRole('menuitem', { name: '追加文件' }))
    expect(inputClick).toHaveBeenCalled()

    const uploaded = new File(['<i></i>'], 'extra.xml', { type: 'text/xml' })
    fireEvent.change(fileInput, { target: { files: [uploaded] } })
    await waitFor(() =>
      expect(appendBindingFiles).toHaveBeenCalledWith(3, [uploaded], expect.any(Function)),
    )
    expect(await screen.findByText(/已加入 1 份文件/)).toBeInTheDocument()
    // 等待追加后的列表刷新结束、写锁定释放后再触发重新解析
    await waitFor(() => expect(fileCard.getByRole('button', { name: '重新解析' })).toBeEnabled())

    // 重新解析：卡片原地展示进行中，完成后弹 toast
    fireEvent.click(fileCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '重新解析' }))
    await waitFor(() => expect(reparseBinding).toHaveBeenCalledWith(3))
    expect(await fileCard.findByText('正在重新解析弹幕…')).toBeInTheDocument()
    pendingReparse.resolve(fileBinding(3, { danmakuCount: 2800 }))
    expect(
      await screen.findByText('重新解析完成，共 2,800 条弹幕（之前 3,000 条）'),
    ).toBeInTheDocument()
    await waitFor(() => expect(fileCard.getByRole('button', { name: '重新解析' })).toBeEnabled())

    // 重新解析失败：错误提示留在卡片原地
    vi.mocked(reparseBinding).mockRejectedValueOnce(new ApiError('XML 损坏', 1, 422))
    fireEvent.click(fileCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '重新解析' }))
    expect(await fileCard.findByRole('alert')).toHaveTextContent('XML 损坏')

    // 修改标题：进入行内编辑态并保存
    fireEvent.click(fileCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '修改标题' }))
    const titleInput = await fileCard.findByRole('textbox', { name: '绑定标题' })
    fireEvent.change(titleInput, { target: { value: '精校手传' } })
    fireEvent.click(fileCard.getByRole('button', { name: '保存标题' }))
    await waitFor(() => expect(updateBinding).toHaveBeenCalledWith(3, { title: '精校手传' }))

    // 删除：经过确认框写明包含上传文件，确认后删除
    const renamedCard = await card('精校手传')
    fireEvent.click(renamedCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '删除' }))
    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(/和上传的弹幕文件会一起删除，无法恢复/)).toBeInTheDocument()
    fireEvent.click(dialog.getByRole('button', { name: '删除' }))
    await waitFor(() => expect(deleteBinding).toHaveBeenCalledWith(3))
  })

  it('季绑定派生的文件绑定：「更多操作」仅保留重新解析与导出 XML，隐藏追加文件、修改标题与删除', async () => {
    renderRoutes('/catalog/1/11/110')
    const derivedFile = await card('季目录弹幕')

    fireEvent.click(derivedFile.getByRole('button', { name: '更多操作' }))
    expect(await screen.findByRole('menuitem', { name: '重新解析' })).toBeEnabled()
    expect(screen.getByRole('menuitem', { name: '导出 XML' })).toHaveAttribute(
      'href',
      '/api/bindings/4/export',
    )
    expect(screen.queryByRole('menuitem', { name: '追加文件' })).not.toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: '修改标题' })).not.toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: '删除' })).not.toBeInTheDocument()
  })
})

describe('季绑定卡片收敛菜单与确认闭环', () => {
  it('「更多操作」支持批量调整偏移、打开编辑表单与经确认框删除季绑定', async () => {
    vi.mocked(updateSeasonBindingOffset).mockResolvedValue({
      ...seasonBinding(1, { defaultOffset: 2.5 }),
      items: [],
      emptySlots: [],
    })
    vi.mocked(previewCollectionEdit).mockResolvedValue({
      fromSavedItems: true,
      candidates: [],
    })
    const pendingDelete = deferred<null>()
    vi.mocked(deleteSeasonBinding).mockReturnValueOnce(pendingDelete.promise)

    all[0]!.seasons[0]!.seasonBindings[0] = seasonBinding(1, { running: true })

    renderRoutes('/catalog/1/11')
    const sbCard = await card('星海旅人 第一季')

    // 1. 批量调整偏移：菜单关闭后弹层仍正常挂载并提交
    fireEvent.click(sbCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '批量调整偏移' }))
    const offsetInput = await screen.findByRole('textbox', { name: '批量偏移（秒）' })
    fireEvent.change(offsetInput, { target: { value: '2.5' } })
    fireEvent.click(screen.getByRole('button', { name: '应用' }))
    await waitFor(() =>
      expect(updateSeasonBindingOffset).toHaveBeenCalledWith(1, {
        mode: 'set',
        value: 2.5,
        updateDefault: true,
        applyToSlots: true,
      }),
    )

    // 2. 编辑表单
    fireEvent.click(sbCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '编辑' }))
    expect(await sbCard.findByRole('region', { name: '编辑季绑定' })).toBeInTheDocument()
    fireEvent.click(
      within(sbCard.getByRole('region', { name: '编辑季绑定' })).getByRole('button', {
        name: '取消',
      }),
    )

    // 3. 删除季绑定：经确认框（含补建中提示），确认后立即关闭并在卡片原地展示进行中与失败提示
    fireEvent.click(sbCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '删除' }))
    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(/它建出的 1 个绑定会连同弹幕一起删除/)).toBeInTheDocument()
    expect(dialog.getByText('正在进行的补建会随即停下。')).toBeInTheDocument()

    fireEvent.click(dialog.getByRole('button', { name: '删除' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(deleteSeasonBinding).toHaveBeenCalledWith(1)
    expect(await sbCard.findByText('正在删除季绑定…')).toBeInTheDocument()

    pendingDelete.resolve(null)
    expect(await screen.findByText('已删除季绑定')).toBeInTheDocument()

    // 失败时错误留在卡片原地
    vi.mocked(deleteSeasonBinding).mockRejectedValueOnce(new ApiError('删除季绑定失败', 1, 500))
    fireEvent.click(sbCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '删除' }))
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: '删除' }),
    )
    expect(await sbCard.findByRole('alert')).toHaveTextContent('删除季绑定失败')
  })

  it('文件夹季绑定在手机端「整季绑定」Tab 内也可经「更多操作」编辑与删除', async () => {
    mockViewport('mobile')
    vi.mocked(previewFolderEdit).mockResolvedValue({
      fromSavedItems: true,
      candidates: [
        {
          collectionKind: 'folder',
          title: '来自新世界',
          sourceUrl: null,
          sourceLabel: '上传的弹幕文件夹',
          finished: false,
          numberedByRule: true,
          current: true,
          defaultSelected: true,
          items: [],
          removed: [],
          overrides: [],
          hasPinConflict: false,
          summary: { create: 0, replace: 0, remove: 0, keep: 0 },
        },
      ],
    })
    vi.mocked(deleteSeasonBinding).mockResolvedValue(null)

    renderRoutes('/catalog/1/11')
    fireEvent.click(await screen.findByRole('tab', { name: '整季绑定' }))

    const folderCard = await card('来自新世界')
    fireEvent.click(folderCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '编辑' }))
    expect(
      await folderCard.findByRole('region', { name: '编辑「来自新世界」' }),
    ).toBeInTheDocument()
    fireEvent.click(
      within(folderCard.getByRole('region', { name: '编辑「来自新世界」' })).getByRole('button', {
        name: '取消',
      }),
    )

    fireEvent.click(folderCard.getByRole('button', { name: '更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: '删除' }))
    const dialog = within(await screen.findByRole('alertdialog'))
    expect(dialog.getByText(/上传的文件也一起删除，无法恢复/)).toBeInTheDocument()
    fireEvent.click(dialog.getByRole('button', { name: '删除' }))
    await waitFor(() => expect(deleteSeasonBinding).toHaveBeenCalledWith(2))
  })
})

describe('集面板与季面板页头收敛菜单', () => {
  it('集面板页头：外露绑定链接与上传弹幕文件，经「本集更多操作」菜单完成原始与合并导出，无弹幕时禁用', async () => {
    const { router } = renderRoutes('/catalog/1/11/110')

    expect(await screen.findByRole('button', { name: '绑定链接' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '上传弹幕文件' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '本集更多操作' }))
    const rawItem = await screen.findByRole('menuitem', { name: /原始导出（ZIP）/ })
    expect(rawItem).toHaveAttribute('href', '/api/episodes/110/export')
    expect(rawItem).toHaveAttribute('download')
    const mergedItem = screen.getByRole('menuitem', { name: /合并导出（XML）/ })
    expect(mergedItem).toHaveAttribute('href', '/api/episodes/110/export?merged=true')
    expect(mergedItem).toHaveAttribute('download')

    // 切到没有弹幕的第 2 集：导出菜单项禁用
    await router.navigate('/catalog/1/11/111')
    expect(await screen.findByRole('heading', { name: '第 2 集重逢' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '本集更多操作' }))
    expect(await screen.findByRole('menuitem', { name: /原始导出（ZIP）/ })).toHaveAttribute(
      'aria-disabled',
      'true',
    )
    expect(screen.getByRole('menuitem', { name: /合并导出（XML）/ })).toHaveAttribute(
      'aria-disabled',
      'true',
    )
  })

  it('季面板页头：外露绑定合集与上传弹幕文件夹，经「本季更多操作」菜单触发批量重新拉取与导出 ZIP', async () => {
    vi.mocked(refetchSeason)
      .mockResolvedValueOnce({ queued: 2, running: true })
      .mockResolvedValueOnce({ queued: 1, running: true })
      .mockRejectedValueOnce(new ApiError('批量拉取失败', 1, 500))

    const { router } = renderRoutes('/catalog/1/11')

    expect(await screen.findByRole('button', { name: '绑定合集' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '上传弹幕文件夹' })).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: '本季更多操作' }))
    const rawExport = await screen.findByRole('menuitem', { name: /原始导出（ZIP）/ })
    expect(rawExport).toHaveAttribute('href', '/api/seasons/11/export')
    expect(rawExport).toHaveAttribute('download')
    const mergedExport = screen.getByRole('menuitem', { name: /合并导出（ZIP）/ })
    expect(mergedExport).toHaveAttribute('href', '/api/seasons/11/export?merged=true')
    expect(mergedExport).toHaveAttribute('download')

    // 批量重新拉取全部远端绑定
    fireEvent.click(screen.getByRole('menuitem', { name: /全部远端绑定（2）/ }))
    await waitFor(() => expect(refetchSeason).toHaveBeenCalledWith(11, 'all'))
    expect(await screen.findByText('已在后台开始批量重新拉取 2 个远端绑定')).toBeInTheDocument()

    // 仅重试失效绑定
    fireEvent.click(screen.getByRole('button', { name: '本季更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: /仅重试失效绑定（1）/ }))
    await waitFor(() => expect(refetchSeason).toHaveBeenCalledWith(11, 'dead'))

    // 失败时错误留在季面板原地
    fireEvent.click(screen.getByRole('button', { name: '本季更多操作' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: /全部远端绑定（2）/ }))
    expect(await screen.findByRole('alert')).toHaveTextContent('批量拉取失败')

    // 无远端绑定且无弹幕的空季：不展示批量重新拉取项，导出项禁用
    await router.navigate('/catalog/1/12')
    expect(await screen.findByRole('heading', { name: '第 2 季空季' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '本季更多操作' }))
    expect(await screen.findByRole('menuitem', { name: /原始导出（ZIP）/ })).toHaveAttribute(
      'aria-disabled',
      'true',
    )
    expect(screen.queryByRole('menuitem', { name: /全部远端绑定/ })).not.toBeInTheDocument()
  })
})
