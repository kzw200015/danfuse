package service_test

import (
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/background"
	"github.com/kzw200015/gokit/database/dbtest"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// TestRefetchSeasonBindingShutdown 验证服务优雅关闭期间拒绝新的批量重拉请求（503），
// 并能取消正在阻塞的批量重拉任务、等待其收尾退出并释放租约。
func TestRefetchSeasonBindingShutdown(t *testing.T) {
	t.Parallel()
	testenv.SyncTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		testenv.SeedEpisodes(t, pool)
		t.Cleanup(func() { testenv.AssertInvariants(t, pool) })

		sbID := testenv.InsertCollectionSeasonBinding(t, pool, 1, "col", 1, 1)
		if _, err := pool.Exec(t.Context(), `
			WITH ins AS (
				INSERT INTO bindings (episode_id, season_binding_id, kind, title)
				VALUES (1, $1, 'remote', '弹幕源 s1')
				RETURNING id, episode_id, created_at
			)
			INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
			SELECT id, episode_id, 'remote', 'fake', '{"name":"s1"}'::jsonb, 1420, created_at, created_at FROM ins`,
			sbID); err != nil {
			t.Fatal(err)
		}

		adapter := &fakeAdapter{sources: map[string]source.Fetched{"s1": video}}
		adapter.gate()
		bg := background.NewManager()
		svc := service.NewService(pool, source.NewRegistry(adapter), bg, slog.New(slog.DiscardHandler))

		res, err := svc.RefetchSeasonBinding(t.Context(), sbID, false, false)
		if err != nil {
			t.Fatalf("RefetchSeasonBinding: %v", err)
		}
		if res.Queued != 1 || !res.Running {
			t.Fatalf("RefetchSeasonBinding = %+v, want queued=1 running=true", res)
		}
		<-adapter.started

		// 关闭后台任务管理器：应取消正在执行的重拉任务并等待退出、释放租约
		bg.Shutdown()
		if n := dbtest.QueryInt(t, pool, `SELECT count(*) FROM leases`); n != 0 {
			t.Errorf("停机后不应残留租约，got %d", n)
		}

		// 停机后再触发新的批量重拉返回 503
		_, err = svc.RefetchSeasonBinding(t.Context(), sbID, false, false)
		apiErr, ok := errors.AsType[*apierr.Error](err)
		if !ok || apiErr.HTTPStatus != http.StatusServiceUnavailable {
			t.Fatalf("停机后触发 err = %v, want 503", err)
		}
	})
}
