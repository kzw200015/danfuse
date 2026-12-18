package service_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestAutoUnfollowAndLocalPreviewAndRateLimitBackoff(t *testing.T) {
	t.Parallel()

	t.Run("已完结且全集补齐自动关闭追更；缺本地集时不自动关闭", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{
				Collections: map[string]source.Collection{
					"fin": {
						Title:    "完结番",
						Finished: true,
						Items:    []source.CollectionItem{entry("e1", 1), entry("e2", 2)},
					},
				},
				Videos: testenv.FakeVideos("e1", "e2"),
			}
			// 先只有第 1 集（缺第 2 集）
			env := newSeasonEnv(t, pool, src, 1)
			d := env.createWith(collectionForm("list/fin"))
			synctest.Wait()

			// 因为缺本地第 2 集，follow 应保持 true，且保存后补建复用了快照仅列 1 次
			got := env.get(d.ID)
			if !got.Follow || !got.Finished {
				t.Fatalf("缺集时 follow=%v finished=%v, want true, true", got.Follow, got.Finished)
			}
			if src.ListCount() != 1 {
				t.Errorf("创建后紧接补建 ListCount = %d, want 1（复用快照）", src.ListCount())
			}

			// 编辑态本地预览（不刷新）不请求远端平台
			prev, err := env.svc.PreviewCollectionEdit(t.Context(), d.ID, collectionForm("list/fin"))
			if err != nil {
				t.Fatalf("PreviewCollectionEdit local: %v", err)
			}
			if len(prev.Candidates) != 1 || !prev.Candidates[0].Current || !prev.Candidates[0].Finished || !prev.FromSavedItems {
				t.Fatalf("unexpected local preview: %+v", prev)
			}
			if src.ListCount() != 1 {
				t.Errorf("本地预览不应调用 ListCollection，ListCount = %d, want 1", src.ListCount())
			}

			// 补齐本地第 2 集（推进时间使其 created_at > last_checked_at），等待追更扫描补建完成 -> 自动关闭追更
			time.Sleep(time.Minute)
			synctest.Wait()
			env.addEpisode(2)
			time.Sleep(testFollow.ScanInterval)
			synctest.Wait()

			got = env.get(d.ID)
			if got.Follow {
				t.Errorf("完结且全集补齐后 follow = true, want false")
			}
			if got.BindingCount != 2 {
				t.Errorf("BindingCount = %d, want 2", got.BindingCount)
			}
		})
	})

	t.Run("新建完结番传 follow=false 默认不追更且继承默认偏移", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{
				Collections: map[string]source.Collection{
					"old": {
						Title:    "老番",
						Finished: true,
						Items:    []source.CollectionItem{entry("e1", 1)},
					},
				},
				Videos: testenv.FakeVideos("e1"),
			}
			env := newSeasonEnv(t, pool, src, 1)
			f := collectionForm("list/old")
			off := false
			f.Follow = &off
			f.DefaultOffsetMs = 5500
			d := env.createWith(f)
			synctest.Wait()

			got := env.get(d.ID)
			if got.Follow || got.DefaultOffset != 5.5 {
				t.Fatalf("got follow=%v defaultOffset=%v, want false, 5.5", got.Follow, got.DefaultOffset)
			}
			var boundOffsetMs int32
			if err := pool.QueryRow(t.Context(), `SELECT offset_ms FROM bindings WHERE season_binding_id = $1`, d.ID).Scan(&boundOffsetMs); err != nil {
				t.Fatalf("query offset: %v", err)
			}
			if boundOffsetMs != 5500 {
				t.Errorf("新建槽位偏移 = %dms, want 5500ms", boundOffsetMs)
			}

			// 批量 delta 偏移并同步更新默认偏移
			if _, err := env.svc.UpdateOffset(t.Context(), d.ID, service.OffsetUpdate{
				Mode: service.OffsetModeDelta, ValueMs: -1500, UpdateDefault: true, ApplyToSlots: true,
			}); err != nil {
				t.Fatalf("UpdateOffset delta: %v", err)
			}
			if err := pool.QueryRow(t.Context(), `SELECT offset_ms FROM bindings WHERE season_binding_id = $1`, d.ID).Scan(&boundOffsetMs); err != nil {
				t.Fatalf("query offset after delta: %v", err)
			}
			if boundOffsetMs != 4000 {
				t.Errorf("delta 后槽位偏移 = %dms, want 4000ms", boundOffsetMs)
			}
		})
	})

	t.Run("补建遇限流后走短退避重试，不等满 12 小时", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{
				Collections: map[string]source.Collection{
					"rl": {
						Title: "限流番",
						Items: []source.CollectionItem{entry("e1", 1), entry("e2", 2)},
					},
				},
				Videos: testenv.FakeVideos("e1", "e2"),
				FetchErrs: map[string]error{
					"e2": &source.Error{Kind: source.RateLimited, Message: "限流"},
				},
			}
			env := newSeasonEnv(t, pool, src, 1, 2)
			d := env.createWith(collectionForm("list/rl"))
			synctest.Wait()

			if got := env.get(d.ID); got.BindingCount != 1 {
				t.Fatalf("限流中止后 BindingCount = %d, want 1", got.BindingCount)
			}

			// 解除限流，推进 25 分钟（远小于 12 小时 check_interval），应触发短退避重试补齐第 2 集
			src.SetFetchErrs(nil)
			time.Sleep(25 * time.Minute)
			synctest.Wait()

			if got := env.get(d.ID); got.BindingCount != 2 {
				t.Errorf("短退避后 BindingCount = %d, want 2", got.BindingCount)
			}
		})
	})

	t.Run("新建预览与编辑刷新后调规则复用缓存不重复请求远端，摘要返回准确待补建数", func(t *testing.T) {
		t.Parallel()
		testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
			src := &testenv.FakeCollector{
				Collections: map[string]source.Collection{
					"cache": {
						Title: "缓存番",
						Items: []source.CollectionItem{entry("e1", 1), entry("e2", 2)},
					},
				},
				Videos: testenv.FakeVideos("e1", "e2"),
				FetchErrs: map[string]error{
					"e2": &source.Error{Kind: source.Upstream, Message: "临时上游故障"},
				},
			}
			env := newSeasonEnv(t, pool, src, 1, 2)

			// 1. 新建预览连续调整映射，只请求 1 次远端
			f1 := collectionForm("list/cache")
			if _, err := env.svc.PreviewNewCollection(t.Context(), 1, f1); err != nil {
				t.Fatalf("PreviewNewCollection #1: %v", err)
			}
			f2 := collectionForm("list/cache")
			f2.Mapping.From = 2
			if _, err := env.svc.PreviewNewCollection(t.Context(), 1, f2); err != nil {
				t.Fatalf("PreviewNewCollection #2: %v", err)
			}
			if src.ListCount() != 1 {
				t.Errorf("新建预览调映射应命中缓存，ListCount = %d, want 1", src.ListCount())
			}

			// 2. 创建后 e2 失败，摘要 ListBySeries 应同时给出 FailedItemCount=1 与 PendingItemCount=1
			d := env.createWith(collectionForm("list/cache"))
			synctest.Wait()
			bySeries, err := env.svc.ListBySeries(t.Context(), 1)
			if err != nil {
				t.Fatalf("ListBySeries: %v", err)
			}
			list := bySeries[1]
			if len(list) != 1 || list[0].FailedItemCount != 1 || list[0].PendingItemCount != 1 {
				t.Fatalf("折叠态摘要计数不符：%+v", list)
			}

			// 3. 编辑态点刷新（Refresh=true）请求 1 次远端，随后再调规则（Refresh=false）复用缓存不重拉
			beforeRefresh := src.ListCount()
			rf := collectionForm("list/cache")
			rf.Refresh = true
			if p, err := env.svc.PreviewCollectionEdit(t.Context(), d.ID, rf); err != nil {
				t.Fatalf("PreviewCollectionEdit refresh: %v", err)
			} else if p.FromSavedItems {
				t.Errorf("显式刷新后 FromSavedItems = true, want false")
			}
			if src.ListCount() != beforeRefresh+1 {
				t.Fatalf("显式刷新应请求远端，ListCount = %d, want %d", src.ListCount(), beforeRefresh+1)
			}
			rf.Refresh = false
			rf.Mapping.From = 2
			if p, err := env.svc.PreviewCollectionEdit(t.Context(), d.ID, rf); err != nil {
				t.Fatalf("PreviewCollectionEdit after refresh: %v", err)
			} else if p.FromSavedItems {
				t.Errorf("刷新后复用远端缓存时 FromSavedItems = true, want false")
			}
			if src.ListCount() != beforeRefresh+1 {
				t.Errorf("刷新后调规则应复用缓存，ListCount = %d, want %d", src.ListCount(), beforeRefresh+1)
			}
		})
	})
}
