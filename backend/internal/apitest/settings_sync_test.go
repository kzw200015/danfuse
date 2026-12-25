package apitest

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/app"
	"github.com/kzw200015/danfuse/backend/internal/catalog"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	catalogsvc "github.com/kzw200015/danfuse/backend/internal/catalog/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

func TestUpdateSyncSettingsAPI(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	env := testenv.NewWithPool(t, pool)

	var wakeCount int
	env.Settings.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { wakeCount++ })

	srv := newServer(app.Handlers{
		Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry()),
	}, nil)

	// 1. 未配置目录源时允许独立保存非零定时同步间隔与保留次数，返回最新完整 Settings 并触发唤醒回调
	_, _, data := call(t, srv, http.MethodPut, "/api/settings/sync", `{"interval":21600,"keepRuns":35}`, http.StatusOK)
	obj := decodeObject(t, data)
	testutil.AssertJSON(t, obj["catalogSource"], `null`)
	testutil.AssertJSON(t, obj["sync"], `{"interval":21600,"keepRuns":35}`)
	if wakeCount != 1 {
		t.Fatalf("wakeCount = %d, want 1", wakeCount)
	}

	// 2. 支持毫秒级小数秒，随后可设为 0 关闭定时同步
	_, _, data = call(t, srv, http.MethodPut, "/api/settings/sync", `{"interval":1.5,"keepRuns":12}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["sync"], `{"interval":1.5,"keepRuns":12}`)

	_, _, data = call(t, srv, http.MethodPut, "/api/settings/sync", `{"interval":0,"keepRuns":5}`, http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, data)["sync"], `{"interval":0,"keepRuns":5}`)
	if wakeCount != 3 {
		t.Fatalf("wakeCount = %d, want 3", wakeCount)
	}

	// 3. 参数校验失败返回 400 且不触发回调、不改变已保存设置
	assertAPIErrors(t, srv, []apiError{
		{http.MethodPut, "/api/settings/sync", `{"keepRuns":10}`, http.StatusBadRequest, "请提供定时同步间隔"},
		{http.MethodPut, "/api/settings/sync", `{"interval":3600}`, http.StatusBadRequest, "请提供同步记录保留次数"},
		{http.MethodPut, "/api/settings/sync", `{"interval":-1,"keepRuns":10}`, http.StatusBadRequest, "定时同步间隔必须为 0 或大于等于 1 毫秒"},
		{http.MethodPut, "/api/settings/sync", `{"interval":0.0001,"keepRuns":10}`, http.StatusBadRequest, "定时同步间隔必须为 0 或大于等于 1 毫秒"},
		{http.MethodPut, "/api/settings/sync", `{"interval":1e12,"keepRuns":10}`, http.StatusBadRequest, "定时同步间隔必须为 0 或大于等于 1 毫秒"},
		{http.MethodPut, "/api/settings/sync", `{"interval":3600,"keepRuns":0}`, http.StatusBadRequest, "同步记录保留次数必须为大于等于 1 的整数"},
		{http.MethodPut, "/api/settings/sync", `{"interval":3600,"keepRuns":-2}`, http.StatusBadRequest, "同步记录保留次数必须为大于等于 1 的整数"},
		{http.MethodPut, "/api/settings/sync", fmt.Sprintf(`{"interval":3600,"keepRuns":%d}`, int64(math.MaxInt32)+1), http.StatusBadRequest, "同步记录保留次数必须为大于等于 1 的整数"},
	})
	if wakeCount != 3 {
		t.Fatalf("invalid requests mutated wakeCount = %d, want 3", wakeCount)
	}

	_, _, after := call(t, srv, http.MethodGet, "/api/settings", "", http.StatusOK)
	testutil.AssertJSON(t, decodeObject(t, after)["sync"], `{"interval":0,"keepRuns":5}`)
}

func TestSyncSettingsKeepRunsHotEffectAPI(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		env := testenv.NewWithPool(t, pool)
		bg := background.NewManager()
		syncSvc := catalogsvc.NewSyncService(pool, catalog.StaticSource(&testenv.FakeCatalog{}), env.Settings.Sync, bg, testenv.Logger(t))
		env.Settings.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { syncSvc.Wake() })
		testenv.StartBackground(t, bg, syncSvc)

		srv := newServer(app.Handlers{
			Settings: settingshandler.NewHandler(env.Settings, source.NewRegistry()),
			Sync:     cataloghandler.NewSyncHandler(syncSvc),
		}, nil)

		for range 4 {
			call(t, srv, http.MethodPost, "/api/sync-runs", "", http.StatusAccepted)
			synctest.Wait()
		}

		// 在线修改 keepRuns=2：GET /api/sync-runs 立即只返回最新 2 条
		call(t, srv, http.MethodPut, "/api/settings/sync", `{"interval":0,"keepRuns":2}`, http.StatusOK)

		readRunIDs := func() []int64 {
			t.Helper()
			_, _, data := call(t, srv, http.MethodGet, "/api/sync-runs", "", http.StatusOK)
			var runs []struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(data, &runs); err != nil {
				t.Fatal(err)
			}
			ids := make([]int64, len(runs))
			for i, r := range runs {
				ids[i] = r.ID
			}
			return ids
		}
		if got := readRunIDs(); !slices.Equal(got, []int64{4, 3}) {
			t.Fatalf("调整 keepRuns=2 后列表 = %v, want [4 3]", got)
		}

		// 新建第 5 次同步后，旧记录按 keepRuns=2 清理（#3 应返回 404）
		call(t, srv, http.MethodPost, "/api/sync-runs", "", http.StatusAccepted)
		synctest.Wait()
		if got := readRunIDs(); !slices.Equal(got, []int64{5, 4}) {
			t.Fatalf("新建同步 #5 后列表 = %v, want [5 4]", got)
		}
		call(t, srv, http.MethodGet, "/api/sync-runs/3", "", http.StatusNotFound)
	})
}
