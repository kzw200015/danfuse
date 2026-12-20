package service_test

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func bgmEntry(name string, n int, unmatched string, bgmID int64) source.CollectionItem {
	return source.CollectionItem{
		Ref:              source.Ref(`{"name":"` + name + `"}`),
		Label:            name,
		Number:           n,
		Unmatched:        unmatched,
		BangumiEpisodeID: bgmID,
	}
}

// TestCollectionOverridesLifecycle 合集季绑定的条目覆盖生命周期：
//   - 创建与保存自动清理不在当前合集中的过期覆盖；
//   - 补建只读覆盖表，条目临时从合集消失时不删除覆盖行；
//   - 保存交换两条手动指定集号时不触发部分唯一索引冲突；
//   - 详情与剧详情列表（含 pendingItemCount）均按覆盖口径派生。
func TestCollectionOverridesLifecycle(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		refA := `{"name":"a"}`
		refB := `{"name":"b"}`
		refSP := `{"name":"sp"}`
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "某番剧", Items: []source.CollectionItem{
				entry("a", 1),
				entry("b", 1), // 与 a 撞号，忽略 a 后 b 自动匹配第 1 集
				odd("sp", "集号「SP」不是整数"),
			}}},
			Videos: testenv.FakeVideos("a", "b", "sp"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)

		f := collectionForm("list/s")
		f.Overrides = []service.Override{
			ignoreOverride(refA),
			pinOverride(refSP, 2),
			pinOverride(`{"name":"stale"}`, 9), // 不在当前合集中，创建时应自动清理
		}
		created := env.createWith(f)

		assertStrings(t, "创建后绑定", env.bindings(), []string{"1 b 1", "2 sp 1"})
		wantSaved := []service.Override{
			{EntryKey: refA, Action: service.OverrideIgnore},
			{EntryKey: refSP, Action: service.OverridePin, Episode: new(2)},
		}
		d := env.get(created.ID)
		if diff := cmp.Diff(wantSaved, d.Overrides); diff != "" {
			t.Errorf("Get().Overrides (-want +got):\n%s", diff)
		}
		assertStrings(t, "创建后条目", states(d), []string{
			"a ignored -",
			"b keep 1",
			"sp keep 2",
		})
		if d.Items[0].MatchSource != service.MatchSourceOverride ||
			d.Items[1].MatchSource != service.MatchSourceAuto ||
			d.Items[2].MatchSource != service.MatchSourceOverride {
			t.Errorf("matchSources = %q, %q, %q", d.Items[0].MatchSource, d.Items[1].MatchSource, d.Items[2].MatchSource)
		}

		// ListBySeries 返回同样的 overrides，且 pendingItemCount 计入覆盖
		views, err := env.svc.ListBySeries(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(wantSaved, views[1][0].Overrides); diff != "" {
			t.Errorf("ListBySeries().Overrides (-want +got):\n%s", diff)
		}
		if views[1][0].PendingItemCount != 0 {
			t.Errorf("PendingItemCount = %d, want 0", views[1][0].PendingItemCount)
		}

		// 上游临时抖动丢失 sp 后执行补建：绝不删除 sp 的覆盖行
		src.Collections["s"] = source.Collection{Title: "某番剧", Items: []source.CollectionItem{
			entry("a", 1),
			entry("b", 1),
		}}
		env.backfill(created.ID)
		if diff := cmp.Diff(wantSaved, env.get(created.ID).Overrides); diff != "" {
			t.Errorf("补建后覆盖不应被清理 (-want +got):\n%s", diff)
		}

		// 保存表单时：a、b 互相交换手动指定集号（验证先删后插不撞部分唯一索引），同时自动清理已不在合集中的 sp 覆盖
		saveForm := collectionForm("list/s")
		saveForm.Overrides = []service.Override{
			pinOverride(refA, 2),
			pinOverride(refB, 1),
			pinOverride(refSP, 3), // sp 已不在当前合集中，保存时应清理
		}
		if _, err := env.svc.SaveCollection(t.Context(), created.ID, saveForm); err != nil {
			t.Fatalf("SaveCollection: %v", err)
		}
		synctest.Wait()
		assertStrings(t, "保存后绑定", env.bindings(), []string{"1 b 1", "2 a 1"})
		wantAfterSave := []service.Override{
			{EntryKey: refA, Action: service.OverridePin, Episode: new(2)},
			{EntryKey: refB, Action: service.OverridePin, Episode: new(1)},
		}
		if diff := cmp.Diff(wantAfterSave, env.get(created.ID).Overrides); diff != "" {
			t.Errorf("保存后应清理过期覆盖 (-want +got):\n%s", diff)
		}

		// 再次保存，把 a 和 b 的 pin 目标互换（1 <-> 2）
		swapForm := collectionForm("list/s")
		swapForm.Overrides = []service.Override{
			pinOverride(refA, 1),
			pinOverride(refB, 2),
		}
		if _, err := env.svc.SaveCollection(t.Context(), created.ID, swapForm); err != nil {
			t.Fatalf("SaveCollection(swap): %v", err)
		}
		synctest.Wait()
		assertStrings(t, "交换 pin 后绑定", env.bindings(), []string{"1 a 1", "2 b 1"})
	})
}

// TestFolderOverridesLifecycle 文件夹季绑定的条目覆盖：创建清理过期覆盖、保存清槽位与过期覆盖、立即补建只读覆盖表并按覆盖建新集。
func TestFolderOverridesLifecycle(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		env := newSeasonEnv(t, pool, &testenv.FakeCollector{}, 1, 2)
		files := []danmakufile.File{
			testenv.Snapshot1("星海旅人/01.xml"),
			testenv.Snapshot2("星海旅人/花絮.xml"),
		}
		f := service.FolderForm{
			Mapping: seasonbinding.Mapping{From: 1, To: 1},
			Rule:    seasonbinding.DefaultEpisodeRule(),
			Overrides: []service.Override{
				ignoreOverride("01"),
				pinOverride("花絮", 2),
				pinOverride("不存在", 3),
			},
		}
		created, err := env.svc.CreateFolder(t.Context(), 1, files, f)
		if err != nil {
			t.Fatalf("CreateFolder: %v", err)
		}
		assertStrings(t, "创建后绑定", env.bindings(), []string{"2 花絮 1"})
		want := []service.Override{
			{EntryKey: "01", Action: service.OverrideIgnore},
			{EntryKey: "花絮", Action: service.OverridePin, Episode: new(2)},
		}
		if diff := cmp.Diff(want, created.Overrides); diff != "" {
			t.Errorf("CreateFolder().Overrides (-want +got):\n%s", diff)
		}

		// 改覆盖：把花絮预指到尚未同步的第 3 集、取消 01 的忽略 -> 第 2 集槽位被保存清掉，第 1 集建出 01
		f2 := service.FolderForm{
			Mapping:   seasonbinding.Mapping{From: 1, To: 1},
			Rule:      seasonbinding.DefaultEpisodeRule(),
			Overrides: []service.Override{pinOverride("花絮", 3)},
		}
		saved, err := env.svc.SaveFolder(t.Context(), created.ID, nil, f2)
		if err != nil {
			t.Fatalf("SaveFolder: %v", err)
		}
		assertStrings(t, "保存后绑定", env.bindings(), []string{"1 01 1"})
		assertStrings(t, "保存后条目", states(saved), []string{"星海旅人 / 01 keep 1", "星海旅人 / 花絮 noEpisode 3"})

		// 同步来第 3 集后立即补建：只读既有覆盖并建出第 3 集绑定
		env.addEpisode(3)
		if _, err := env.svc.Backfill(t.Context(), created.ID); err != nil {
			t.Fatalf("Backfill(folder): %v", err)
		}
		assertStrings(t, "补建后绑定", env.bindings(), []string{"1 01 1", "3 花絮 1"})

		// 换文件夹且去掉「花絮」条目：保存自动清理过期覆盖
		replacedFiles := []danmakufile.File{testenv.Snapshot1("星海旅人 BD/01.xml")}
		replaced, err := env.svc.SaveFolder(t.Context(), created.ID, replacedFiles, f2)
		if err != nil {
			t.Fatalf("SaveFolder(replace): %v", err)
		}
		if len(replaced.Overrides) != 0 {
			t.Errorf("换文件夹后过期覆盖应清理，got %+v", replaced.Overrides)
		}
		assertStrings(t, "换文件夹后绑定", env.bindings(), []string{"1 01 1"})
	})
}

// TestBangumiExactMatchPersistenceAndManualBackfill 验证：
//  1. 合集条目的 bangumi_episode_id 持久化到 season_binding_collection_items，离线 Get 与本地编辑预览均还原精确匹配；
//  2. 修改旧集的 episodes.bangumi_episode_id 不触发追更扫描（ListDueSeasonBindings 触发条件不变）；
//  3. 手动点击「立即补建」立即按新 Bangumi ID 替换对应槽位。
func TestBangumiExactMatchPersistenceAndManualBackfill(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "特别篇", Items: []source.CollectionItem{
				bgmEntry("spA", 0, "集号「29.1」不是整数", 9001),
				bgmEntry("spB", 0, "集号「29.2」不是整数", 9002),
			}}},
			Videos: testenv.FakeVideos("spA", "spB"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)
		env.exec(`UPDATE episodes SET bangumi_episode_id = 9001 WHERE season_id = 1 AND number = 1`)
		env.exec(`UPDATE episodes SET bangumi_episode_id = 9002 WHERE season_id = 1 AND number = 2`)

		created := env.create()
		assertStrings(t, "精确匹配建出的绑定", env.bindings(), []string{"1 spA 1", "2 spB 1"})

		// 离线详情与本地编辑预览（FromSavedItems=true）都应还原 bangumi_episode_id 与精确匹配
		d := env.get(created.ID)
		if d.Items[0].MatchSource != service.MatchSourceBangumiID || d.Items[1].MatchSource != service.MatchSourceBangumiID {
			t.Errorf("离线详情 matchSource = %q, %q, want bangumiId", d.Items[0].MatchSource, d.Items[1].MatchSource)
		}
		localPreview, err := env.svc.PreviewCollectionEdit(t.Context(), created.ID, collectionForm("list/s"))
		if err != nil {
			t.Fatal(err)
		}
		if !localPreview.FromSavedItems {
			t.Error("未传 refresh 时应命中本地已保存条目预览")
		}
		if got := localPreview.Candidates[0].Items; got[0].MatchSource != service.MatchSourceBangumiID || got[0].Status != service.StatusKeep {
			t.Errorf("本地预览首条 = %+v, want keep + bangumiId", got[0])
		}

		// 修正旧集 1 与集 2 的 Bangumi ID 互换：追更扫描间隔到达后不会触发自动补建
		listsBefore := src.ListCount()
		env.exec(`UPDATE episodes SET bangumi_episode_id = 9002 WHERE season_id = 1 AND number = 1`)
		env.exec(`UPDATE episodes SET bangumi_episode_id = 9001 WHERE season_id = 1 AND number = 2`)
		time.Sleep(testFollow.ScanInterval + time.Second)
		synctest.Wait()
		if src.ListCount() != listsBefore {
			t.Errorf("修改旧集 bangumi_episode_id 不应触发追更扫描：ListCount %d -> %d", listsBefore, src.ListCount())
		}
		assertStrings(t, "未手动补建前槽位不变", env.bindings(), []string{"1 spA 1", "2 spB 1"})

		// 手动立即补建：按新的 Bangumi ID 立即替换两个槽位
		env.backfill(created.ID)
		assertStrings(t, "手动立即补建后按新 ID 替换", env.bindings(), []string{"1 spB 1", "2 spA 1"})
	})
}

// TestOverrideValidationPreviewVsSave 预览允许同层 pin 撞车并透出 HasPinConflict=true，创建/保存直接返回 400。
func TestOverrideValidationPreviewVsSave(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "合集", Items: []source.CollectionItem{
				entry("a", 1), entry("b", 2),
			}}},
			Videos: testenv.FakeVideos("a", "b"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)

		conflictForm := collectionForm("list/s")
		conflictForm.Overrides = []service.Override{
			pinOverride(`{"name":"a"}`, 1),
			pinOverride(`{"name":"b"}`, 1),
		}

		p, err := env.svc.PreviewNewCollection(t.Context(), 1, conflictForm)
		if err != nil {
			t.Fatalf("PreviewNewCollection 应允许同层 pin 撞车以便前端展示: %v", err)
		}
		if !p.Candidates[0].HasPinConflict {
			t.Error("PreviewNewCollection 同层 pin 撞车时 HasPinConflict = false, want true")
		}
		assertStrings(t, "预览撞车条目", candidateStates(p.Candidates[0]), []string{
			"a unmatched - 手动指定的集号重复",
			"b unmatched - 手动指定的集号重复",
		})

		_, err = env.svc.CreateCollection(t.Context(), 1, conflictForm)
		testutil.AssertAppError(t, err, http.StatusBadRequest, "手动指定的集号重复")
	})
}

// TestSaveOverridesWithStalePinConflict 编辑保存时若原有过期覆盖占了 pin:N、同时把当前有效条目 pin:N，
// 应先过滤掉过期覆盖再判同层 pin 冲突：合集与文件夹均可正常保存并清理过期覆盖，而两条有效条目 pin:N 仍返回 400。
func TestSaveOverridesWithStalePinConflict(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		refA := `{"name":"a"}`
		refB := `{"name":"b"}`
		refGone := `{"name":"gone"}`
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "合集", Items: []source.CollectionItem{
				entry("a", 1), entry("b", 2), entry("gone", 3),
			}}},
			Videos: testenv.FakeVideos("a", "b", "gone"),
		}
		env := newSeasonEnv(t, pool, src, 1, 2)

		// 1. 合集：先给 gone 设 pin:2，随后上游删掉 gone；编辑保存带入旧 gone->pin:2 与有效 a->pin:2
		createCol := collectionForm("list/s")
		createCol.Overrides = []service.Override{pinOverride(refGone, 2)}
		colID := env.createWith(createCol).ID

		src.Collections["s"] = source.Collection{Title: "合集", Items: []source.CollectionItem{
			entry("a", 1), entry("b", 2),
		}}

		preview, err := env.svc.PreviewCollectionEdit(t.Context(), colID, service.CollectionForm{
			Link:      "list/s",
			Mapping:   seasonbinding.Mapping{From: 1, To: 1},
			Rule:      seasonbinding.DefaultEpisodeRule(),
			Refresh:   true,
			Overrides: []service.Override{pinOverride(refGone, 2), pinOverride(refA, 2)},
		})
		if err != nil {
			t.Fatalf("PreviewCollectionEdit: %v", err)
		}
		if preview.Candidates[0].HasPinConflict {
			t.Error("过期 pin 与有效 pin 撞号时预览 HasPinConflict = true, want false")
		}

		saveCol := collectionForm("list/s")
		saveCol.Overrides = []service.Override{pinOverride(refGone, 2), pinOverride(refA, 2)}
		savedCol, err := env.svc.SaveCollection(t.Context(), colID, saveCol)
		if err != nil {
			t.Fatalf("SaveCollection(stale + active pin:2): %v", err)
		}
		synctest.Wait()
		if diff := cmp.Diff([]service.Override{{EntryKey: refA, Action: service.OverridePin, Episode: new(2)}}, savedCol.Overrides); diff != "" {
			t.Errorf("SaveCollection 保存后覆盖应清理过期项 (-want +got):\n%s", diff)
		}
		assertStrings(t, "合集保存后绑定", env.bindings(), []string{"2 a 1"})

		// 合集两条有效条目 pin:2 仍返回 400
		conflictCol := collectionForm("list/s")
		conflictCol.Overrides = []service.Override{pinOverride(refA, 2), pinOverride(refB, 2)}
		_, err = env.svc.SaveCollection(t.Context(), colID, conflictCol)
		testutil.AssertAppError(t, err, http.StatusBadRequest, "手动指定的集号重复")

		// 2. 文件夹：创建时给 gone 设 pin:2，换文件夹去掉 gone 后，把有效条目 01 pin:2，同时带入旧 gone->pin:2
		folderID := env.createFolder(
			testenv.Snapshot1("星海旅人/01.xml"),
			testenv.Snapshot2("星海旅人/02.xml"),
			testenv.Snapshot1("星海旅人/gone.xml"),
		).ID
		saveFolderFiles := []danmakufile.File{
			testenv.Snapshot1("星海旅人 v2/01.xml"),
			testenv.Snapshot2("星海旅人 v2/02.xml"),
		}
		saveFolderForm := folderForm()
		saveFolderForm.Overrides = []service.Override{pinOverride("gone", 2), pinOverride("01", 2)}
		savedFolder, err := env.svc.SaveFolder(t.Context(), folderID, saveFolderFiles, saveFolderForm)
		if err != nil {
			t.Fatalf("SaveFolder(stale + active pin:2): %v", err)
		}
		if diff := cmp.Diff([]service.Override{{EntryKey: "01", Action: service.OverridePin, Episode: new(2)}}, savedFolder.Overrides); diff != "" {
			t.Errorf("SaveFolder 保存后覆盖应清理过期项 (-want +got):\n%s", diff)
		}

		// 文件夹两条有效条目 pin:2 仍返回 400 且回滚不破坏原覆盖
		conflictFolder := folderForm()
		conflictFolder.Overrides = []service.Override{pinOverride("01", 2), pinOverride("02", 2)}
		_, err = env.svc.SaveFolder(t.Context(), folderID, nil, conflictFolder)
		testutil.AssertAppError(t, err, http.StatusBadRequest, "手动指定的集号重复")
		if diff := cmp.Diff([]service.Override{{EntryKey: "01", Action: service.OverridePin, Episode: new(2)}}, env.get(folderID).Overrides); diff != "" {
			t.Errorf("SaveFolder 冲突回滚后覆盖应保持不变 (-want +got):\n%s", diff)
		}
	})
}

// TestClearItemErrorWhenIgnoredOrOutOfScope 条目补建失败写入 last_error 后：
//   - 通过条目覆盖显式忽略，或调整集号对应使其不再落到本季，保存表单后残留错误立即被清空；
//   - 仍处于补建队列且失败的条目保留错误；
//   - 删掉本地集使条目变为 noEpisode 后再次补建，残留错误同样被清空。
func TestClearItemErrorWhenIgnoredOrOutOfScope(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		refA := `{"name":"a"}`
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{"s": {Title: "某番剧", Items: []source.CollectionItem{
				entry("a", 1),
				entry("b", 2),
				entry("c", 3),
			}}},
			FetchErrs: map[string]error{
				"a": &source.Error{Kind: source.NotFound, Message: "第 1 集已下架"},
				"b": &source.Error{Kind: source.Upstream, Message: "第 2 集拉取超时"},
				"c": &source.Error{Kind: source.Upstream, Message: "第 3 集拉取超时"},
			},
		}
		env := newSeasonEnv(t, pool, src, 1, 2, 3)

		created := env.createWith(collectionForm("list/s"))
		before := env.get(created.ID)
		if before.FailedItemCount != 3 {
			t.Fatalf("初始 FailedItemCount = %d, want 3", before.FailedItemCount)
		}

		// 保存表单：忽略 a，且集号对应从第 3 集起（b 变为 beforeStart），仅 c 仍需补建
		f := collectionForm("list/s")
		f.Mapping = seasonbinding.Mapping{From: 3, To: 3}
		f.Overrides = []service.Override{ignoreOverride(refA)}
		saved, err := env.svc.SaveCollection(t.Context(), created.ID, f)
		if err != nil {
			t.Fatalf("SaveCollection: %v", err)
		}
		// 保存返回值就应已清掉 a、b 的残留错误
		if saved.FailedItemCount != 1 {
			t.Errorf("SaveCollection 返回 FailedItemCount = %d, want 1", saved.FailedItemCount)
		}
		synctest.Wait()

		afterSave := env.get(created.ID)
		if afterSave.FailedItemCount != 1 {
			t.Fatalf("保存补建后 FailedItemCount = %d, want 1", afterSave.FailedItemCount)
		}
		if afterSave.Items[0].LastError != nil || afterSave.Items[1].LastError != nil || afterSave.Items[2].LastError == nil {
			t.Errorf("条目错误状态不符合预期：a=%v b=%v c=%v",
				afterSave.Items[0].LastError, afterSave.Items[1].LastError, afterSave.Items[2].LastError)
		}

		// 删除本地第 3 集，使 c 变为 noEpisode，再次补建后 c 的残留错误也应被清掉
		if _, err := pool.Exec(t.Context(), `DELETE FROM episodes WHERE season_id = 1 AND number = 3`); err != nil {
			t.Fatal(err)
		}
		env.backfill(created.ID)
		afterDeleteEp := env.get(created.ID)
		if afterDeleteEp.FailedItemCount != 0 {
			t.Errorf("删集再补建后 FailedItemCount = %d, want 0", afterDeleteEp.FailedItemCount)
		}
		if afterDeleteEp.Items[2].LastError != nil {
			t.Errorf("c 变为 noEpisode 后 LastError = %q, want nil", *afterDeleteEp.Items[2].LastError)
		}
	})
}
