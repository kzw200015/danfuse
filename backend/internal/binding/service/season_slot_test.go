package service_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/kzw200015/gokit/database/dbtest"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/gokit/testutil"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// remoteSlot 季绑定 sb 在集 episodeID 上建出弹幕源 name 的远端绑定，拉取结果为 video。
func remoteSlot(sb, episodeID int64, name string) service.RemoteSlot {
	return service.RemoteSlot{
		SeasonBindingID: sb, EpisodeID: episodeID, Adapter: "fake", Ref: source.Ref(`{"name": "` + name + `"}`),
		Fetched: video, CreatedAt: time.Now(),
	}
}

// TestRemoteSlot 季绑定建出远端绑定：带着季绑定 ID；集上已有同一个弹幕源时 ErrSourceBound（不留孤儿主表行）、
// 集已被删除时 ErrEpisodeGone，都什么都不写；删除槽位连同弹幕删掉，别的槽位不动。建出的绑定不能单独删除（409），偏移照常能改。
func TestRemoteSlot(t *testing.T) {
	t.Parallel()
	svc, pool := newBindingService(t, &fakeAdapter{sources: map[string]source.Fetched{"m": video}}, testutil.Logger(t))
	sb := testenv.InsertCollectionSeasonBinding(t, pool, 1, "s", 1, 1)
	other := testenv.InsertCollectionSeasonBinding(t, pool, 1, "t", 1, 1)

	var saved service.Saved
	err := testenv.InTx(t, pool, func(tx pgx.Tx) error {
		var err error
		saved, err = svc.CreateRemoteSlotInTx(t.Context(), tx, remoteSlot(sb, 1, "a"))
		return err
	})
	if err != nil {
		t.Fatalf("CreateRemoteSlotInTx: %v", err)
	}
	svc.LogFetched(t.Context(), saved)
	if saved.Added != 3 {
		t.Errorf("Added = %d, want 3", saved.Added)
	}
	b := getBinding(t, pool, 1)
	if b.Binding.SeasonBindingID == nil || *b.Binding.SeasonBindingID != sb || b.Binding.Title != video.Title || b.FileSetID != nil {
		t.Errorf("建出的绑定 = %+v", b)
	}

	// 别的季绑定、手动绑定撞上同一个弹幕源；集已被删除
	manual, err := svc.Create(t.Context(), 2, "fake/m")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		slot service.RemoteSlot
		want error
	}{
		{"别的季绑定建出的同源", remoteSlot(other, 1, "a"), service.ErrSourceBound},
		{"手动绑定的同源", remoteSlot(sb, 2, "m"), service.ErrSourceBound},
		{"集已被删除", remoteSlot(sb, 9, "b"), service.ErrEpisodeGone},
	} {
		err := testenv.InTx(t, pool, func(tx pgx.Tx) error {
			_, err := svc.CreateRemoteSlotInTx(t.Context(), tx, tt.slot)
			return err
		})
		if !errors.Is(err, tt.want) {
			t.Errorf("%s：err = %v, want %v", tt.name, err, tt.want)
		}
	}

	// 即使调用方在同一个事务里恢复了 ErrSourceBound（不回滚事务），也不能留下孤儿 bindings 主表行
	err = testenv.InTx(t, pool, func(tx pgx.Tx) error {
		_, slotErr := svc.CreateRemoteSlotInTx(t.Context(), tx, remoteSlot(other, 1, "a"))
		if !errors.Is(slotErr, service.ErrSourceBound) {
			return slotErr
		}
		return nil // 故意提交事务，验证两步插入冲突已清理主表行
	})
	if err != nil {
		t.Fatalf("recover in tx: %v", err)
	}
	if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM bindings`); n != 2 {
		t.Errorf("有 %d 个绑定，want 2（无孤儿主表行）", n)
	}

	testutil.AssertAppError(t, svc.Delete(t.Context(), b.Binding.ID), http.StatusConflict,
		"这个绑定由季绑定「合集 s」建出，不能单独删除或追加文件；要改，去季面板编辑季绑定")
	if _, err := svc.Update(t.Context(), b.Binding.ID, new(int32(2000)), nil); err != nil {
		t.Errorf("Update offset: %v", err)
	}

	// 删除槽位：只删这个季绑定在这些集上的
	err = testenv.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := svc.CreateRemoteSlotInTx(t.Context(), tx, remoteSlot(other, 2, "c")); err != nil {
			return err
		}
		return svc.DeleteSlotsInTx(t.Context(), tx, sb, []int64{1, 2})
	})
	if err != nil {
		t.Fatalf("DeleteSlotsInTx: %v", err)
	}
	got := dbtest.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE id = $1`, b.Binding.ID)
	rows := dbtest.QueryInt(t, pool, `SELECT count(*) FROM danmaku WHERE binding_id = $1`, b.Binding.ID)
	left := dbtest.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE id = $1 OR season_binding_id = $2`, manual.ID, other)
	if got != 0 || rows != 0 || left != 2 {
		t.Errorf("删除槽位之后：绑定 %d 个、弹幕 %d 条、手动绑定和别的季绑定的槽位 %d 个，want 0、0、2", got, rows, left)
	}
}

// TestFileSlot 文件夹的季绑定按条目的 file_set_id 建出文件绑定：标题是条目名称，标签写 file_set 的份数；
// 查看文件、重新解析通过 file_set_id 读文件。不能单独删除、追加文件（409）。集已被删除时 ErrEpisodeGone。
func TestFileSlot(t *testing.T) {
	t.Parallel()
	svc, pool := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))
	sb, fileSetIDs := testenv.InsertFolderSeasonBinding(t, pool, 1, "星海旅人", 1, 1,
		testenv.FolderEntry{Label: "第1话", Files: []danmakufile.File{snapshot1, snapshot2}})
	parsed, err := danmakufile.ParseAll([]danmakufile.File{snapshot1, snapshot2})
	if err != nil {
		t.Fatal(err)
	}
	var items []danmaku.Danmaku
	for _, p := range parsed {
		items = append(items, p.Danmaku...)
	}
	slot := service.FileSlot{SeasonBindingID: sb, EpisodeID: 1, FileSetID: fileSetIDs[0], Title: "第1话", Danmaku: items}

	if err := testenv.InTx(t, pool, func(tx pgx.Tx) error { return svc.CreateFileSlotInTx(t.Context(), tx, slot) }); err != nil {
		t.Fatalf("CreateFileSlotInTx: %v", err)
	}
	views, err := svc.ListBySeries(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	v := views[1][0]
	if v.Kind != service.KindFile || v.Status != "active" || v.Duration != nil || v.SourceURL != nil ||
		v.Title != "第1话" || v.SourceLabel != "弹幕文件 · 2 份" || v.DanmakuCount != 3 ||
		v.SeasonBindingID == nil || *v.SeasonBindingID != sb {
		t.Errorf("建出的文件绑定 = %+v", v)
	}
	if names := testenv.FileNames(t, svc, v.ID); !slices.Equal(names, []string{"20130709.xml", "20130711.xml"}) {
		t.Errorf("弹幕文件 = %q", names)
	}
	// 文件夹条目的文件没有 uploaded_at
	files, err := svc.ListFiles(t.Context(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.UploadedAt != nil {
			t.Errorf("文件夹条目文件 %q 的 uploadedAt = %v, want nil", f.Name, f.UploadedAt)
		}
	}

	if _, err := pool.Exec(t.Context(), `DELETE FROM danmaku WHERE source_id = '3'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE bindings SET danmaku_count = 2`); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Reparse(t.Context(), v.ID)
	if err != nil {
		t.Fatalf("Reparse: %v", err)
	}
	if got.DanmakuCount != 3 || got.SourceLabel != "弹幕文件 · 2 份" {
		t.Errorf("Reparse() = %+v, want 3 条、2 份", got)
	}
	if items := readDanmaku(t, pool, v.ID); !slices.Equal(items, snapshotDanmaku) {
		t.Errorf("重新解析之后的弹幕 = %+v\nwant %+v", items, snapshotDanmaku)
	}

	const message = "这个绑定由季绑定「星海旅人」建出，不能单独删除或追加文件；要改，去季面板编辑季绑定"
	testutil.AssertAppError(t, svc.Delete(t.Context(), v.ID), http.StatusConflict, message)
	_, err = svc.AppendFiles(t.Context(), v.ID, []danmakufile.File{snapshot1})
	testutil.AssertAppError(t, err, http.StatusConflict, message)

	slot.EpisodeID = 9
	err = testenv.InTx(t, pool, func(tx pgx.Tx) error { return svc.CreateFileSlotInTx(t.Context(), tx, slot) })
	if !errors.Is(err, service.ErrEpisodeGone) {
		t.Errorf("集已被删除：err = %v, want ErrEpisodeGone", err)
	}
}

// TestFileSetInTx 校验 CreateFileSetInTx 拒绝空文件切片，以及 ReclaimOrphanFileSetsInTx 只回收未引用的孤儿文件集。
func TestFileSetInTx(t *testing.T) {
	t.Parallel()
	svc, pool := newBindingService(t, &fakeAdapter{}, testutil.Logger(t))

	err := testenv.InTx(t, pool, func(tx pgx.Tx) error {
		_, err := svc.CreateFileSetInTx(t.Context(), tx, nil, nil)
		return err
	})
	if err == nil {
		t.Fatal("CreateFileSetInTx(nil) 应报错")
	}

	// 只有本次删除涉及且不再被引用的文件集才可回收。
	b, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1})
	if err != nil {
		t.Fatalf("CreateFromFiles: %v", err)
	}
	boundID := *getBinding(t, pool, b.ID).FileSetID
	parsed, err := danmakufile.ParseAll([]danmakufile.File{snapshot2})
	if err != nil {
		t.Fatalf("ParseAll: %v", err)
	}
	var orphanID int64
	if err := testenv.InTx(t, pool, func(tx pgx.Tx) error {
		var err error
		orphanID, err = svc.CreateFileSetInTx(t.Context(), tx, parsed, nil)
		return err
	}); err != nil {
		t.Fatalf("CreateFileSetInTx: %v", err)
	}
	if err := testenv.InTx(t, pool, func(tx pgx.Tx) error {
		return svc.ReclaimOrphanFileSetsInTx(t.Context(), tx, []int64{boundID})
	}); err != nil {
		t.Fatalf("ReclaimOrphanFileSetsInTx: %v", err)
	}
	if got := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); got != 2 {
		t.Fatalf("仍在使用的文件集与候选范围外的孤儿都应保留，剩余 %d 个", got)
	}
	if err := testenv.InTx(t, pool, func(tx pgx.Tx) error {
		return svc.ReclaimOrphanFileSetsInTx(t.Context(), tx, []int64{boundID, orphanID})
	}); err != nil {
		t.Fatalf("ReclaimOrphanFileSetsInTx: %v", err)
	}
	if got := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets WHERE id = $1`, orphanID); got != 0 {
		t.Fatalf("孤儿 file_set %d 未被回收", orphanID)
	}
	if got := dbtest.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); got != 1 {
		t.Fatalf("已引用 file_set 被误删：count = %d, want 1", got)
	}
}
