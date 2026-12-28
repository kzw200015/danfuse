package service_test

import (
	"errors"
	"net/http"
	"testing"
	"testing/synctest"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestRefetchShutdown 验证服务优雅关闭期间拒绝新的季绑定批量重拉请求（503），
// 并能取消正在阻塞的批量重拉任务、等待其收尾退出并释放租约。
func TestRefetchShutdown(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		src := &testenv.FakeCollector{
			Collections: map[string]source.Collection{
				"s": {Items: []source.CollectionItem{entry("s1", 1)}},
			},
			Videos: testenv.FakeVideos("s1"),
		}
		env := newSeasonEnv(t, pool, src, 1)
		sb := env.create()

		src.Gate()
		res, err := env.svc.Refetch(t.Context(), sb.ID, false, false)
		if err != nil {
			t.Fatalf("Refetch: %v", err)
		}
		if res.Queued != 1 || !res.Running {
			t.Fatalf("Refetch = %+v, want queued=1 running=true", res)
		}
		<-src.Started

		// 关闭后台任务管理器：应取消正在执行的重拉任务并等待退出、释放租约
		env.stop()
		synctest.Wait()
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM leases`); n != 0 {
			t.Errorf("停机后不应残留租约，got %d", n)
		}

		// 停机后再触发新的批量重拉返回 503
		_, err = env.svc.Refetch(t.Context(), sb.ID, false, false)
		apiErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || apiErr.HTTPStatus != http.StatusServiceUnavailable {
			t.Fatalf("停机后触发 err = %v, want 503", err)
		}
	})
}
