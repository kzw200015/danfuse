package service_test

import (
	"net/http"
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateOffset(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	svc, pool := newBindingService(t, adapter, testenv.Logger(t))
	id := createS1(t, svc)
	before := getBinding(t, pool, id)

	got, err := svc.Update(t.Context(), id, new(int32(-2500)), nil)
	if err != nil {
		t.Fatalf("Update offset: %v", err)
	}
	if got.Offset != -2.5 || got.DanmakuCount != 3 {
		t.Errorf("Update() = %+v, want 偏移 -2.5、3 条弹幕", got)
	}
	// 改偏移不改 content_version
	if after := getBinding(t, pool, id); after.Binding.OffsetMs != -2500 || after.Binding.ContentVersion != before.Binding.ContentVersion {
		t.Errorf("偏移 %dms、content_version %d，want -2500ms、%d",
			after.Binding.OffsetMs, after.Binding.ContentVersion, before.Binding.ContentVersion)
	}

	_, err = svc.Update(t.Context(), 2, new(int32(1000)), nil)
	testutil.AssertAppError(t, err, http.StatusNotFound, "绑定不存在")
}

// TestDeleteBinding 删除远端绑定与独立文件绑定：弹幕随外键级联删除，独立文件绑定的 file_set 也随之回收；
// 同一个弹幕源在别的集上的绑定不受影响。
func TestDeleteBinding(t *testing.T) {
	t.Parallel()
	adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
	svc, pool := newBindingService(t, adapter, testenv.Logger(t))
	id := createS1(t, svc)
	other, err := svc.Create(t.Context(), 2, "fake/s1")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	fileBinding, err := svc.CreateFromFiles(t.Context(), 1, []danmakufile.File{snapshot1, snapshot2})
	if err != nil {
		t.Fatalf("CreateFromFiles: %v", err)
	}

	if err := svc.Delete(t.Context(), id); err != nil {
		t.Fatalf("Delete remote: %v", err)
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM bindings WHERE id = $1`, id); n != 0 {
		t.Error("远端绑定还在")
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM binding_remotes WHERE binding_id = $1`, id); n != 0 {
		t.Error("binding_remotes 子表行还在")
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM danmaku WHERE binding_id = $1`, id); n != 0 {
		t.Errorf("还留着它的 %d 条弹幕", n)
	}
	if ids := sourceIDs(t, pool, other.ID); len(ids) != 3 {
		t.Errorf("别的集上的绑定有 %d 条弹幕，want 3", len(ids))
	}

	if err := svc.Delete(t.Context(), fileBinding.ID); err != nil {
		t.Fatalf("Delete file binding: %v", err)
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM file_sets`); n != 0 {
		t.Errorf("独立文件绑定删除后还留着 %d 个 file_sets", n)
	}
	if n := testenv.QueryInt(t, pool, `SELECT count(*) FROM file_set_files`); n != 0 {
		t.Errorf("独立文件绑定删除后还留着 %d 个 file_set_files", n)
	}

	testutil.AssertAppError(t, svc.Delete(t.Context(), id), http.StatusNotFound, "绑定不存在")
}
