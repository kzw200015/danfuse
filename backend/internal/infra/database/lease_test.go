package database_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

var discard = slog.New(slog.DiscardHandler)

// 测试用的租约键。
const (
	keyA = "test_a"
	keyB = "test_b"
)

func tryLease(t *testing.T, pool *pgxpool.Pool, key string) (*database.Lease, bool) {
	t.Helper()
	lease, ok, err := database.TryLease(t.Context(), pool, discard, key)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Cleanup(lease.Release) // 在关闭连接池之前
	}
	return lease, ok
}

// leaseTest 在 synctest 气泡里运行 f：续约的定时器用假时间推进。连接池在气泡里创建、在气泡里关闭。
func leaseTest(t *testing.T, f func(t *testing.T, pool *pgxpool.Pool)) {
	t.Helper()
	cfg := dbtest.Config(t)
	synctest.Test(t, func(t *testing.T) {
		f(t, dbtest.Open(t, cfg))
	})
}

func TestTryLease(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)

	first, ok := tryLease(t, pool, keyA)
	if !ok {
		t.Fatal("第一次应拿到")
	}
	if got := pool.Stat().AcquiredConns(); got != 0 {
		t.Errorf("持有租约时占用 %d 个连接，want 0", got)
	}
	if _, ok := tryLease(t, pool, keyA); ok {
		t.Error("租约被占用时不应拿到")
	}
	if _, ok := tryLease(t, pool, keyB); !ok {
		t.Error("不同的键互不影响")
	}

	first.Release()
	if err := first.Context().Err(); err == nil {
		t.Error("释放后 Context 应已取消")
	}
	first.Release() // 可以重复调用
	second, ok := tryLease(t, pool, keyA)
	if !ok {
		t.Fatal("释放后应能再次拿到")
	}
	if second.Token() <= first.Token() {
		t.Errorf("token = %d，应大于上一次的 %d", second.Token(), first.Token())
	}
}

// TestLeaseRenews 持有期间每 10 秒续约一次，过期时间回到 30 秒之后。
func TestLeaseRenews(t *testing.T) {
	t.Parallel()
	leaseTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		lease, _ := tryLease(t, pool, keyA)
		exec(t, pool, `UPDATE leases SET expires_at = now() + interval '1 second'`)

		time.Sleep(11 * time.Second) // 假时间越过 10 秒时续约已经做完
		var left time.Duration
		if err := pool.QueryRow(t.Context(), `SELECT expires_at - now() FROM leases`).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left < 20*time.Second {
			t.Errorf("续约后剩余 %v，want 接近 30 秒", left)
		}
		if err := lease.Context().Err(); err != nil {
			t.Errorf("续约成功时 Context 被取消：%v", err)
		}
	})
}

// TestLeaseTakenOver 过期的租约被别人接管：新的 token 更大；原持有者下次续约时发现，取消 Context；
// 原持有者释放时不删别人的租约。
func TestLeaseTakenOver(t *testing.T) {
	t.Parallel()
	leaseTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		old, _ := tryLease(t, pool, keyA)
		exec(t, pool, `UPDATE leases SET expires_at = now() - interval '1 second'`)
		current, ok := tryLease(t, pool, keyA)
		if !ok {
			t.Fatal("过期的租约应能被接管")
		}
		if current.Token() <= old.Token() {
			t.Errorf("接管得到的 token = %d，应大于原来的 %d", current.Token(), old.Token())
		}

		<-old.Context().Done()
		if cause := context.Cause(old.Context()); !errors.Is(cause, database.ErrLeaseLost) || !strings.Contains(cause.Error(), "taken over") {
			t.Errorf("Cause = %v，want 已被接管", cause)
		}
		old.Release()
		if _, ok := tryLease(t, pool, keyA); ok {
			t.Error("原持有者释放后，接管者的租约不应被删掉")
		}
		if err := current.Context().Err(); err != nil {
			t.Errorf("接管者的 Context 被取消：%v", err)
		}
	})
}

// TestLeaseRenewFails 续约一直失败（这里让表暂时不存在）：到本地估计的过期时间取消 Context。
func TestLeaseRenewFails(t *testing.T) {
	t.Parallel()
	leaseTest(t, func(t *testing.T, pool *pgxpool.Pool) {
		lease, _ := tryLease(t, pool, keyA)
		exec(t, pool, `ALTER TABLE leases RENAME TO leases_gone`)

		time.Sleep(25 * time.Second)
		if err := lease.Context().Err(); err != nil {
			t.Fatalf("还没到过期时间就取消了：%v", err)
		}
		<-lease.Context().Done()
		if cause := context.Cause(lease.Context()); !errors.Is(cause, database.ErrLeaseLost) || !strings.Contains(cause.Error(), "not renewed") {
			t.Errorf("Cause = %v，want 没能续约", cause)
		}
		exec(t, pool, `ALTER TABLE leases_gone RENAME TO leases`)
	})
}

// TestLeaseParentCanceled 传入的 ctx 取消时 Context 随之取消，租约仍持有到 Release。
func TestLeaseParentCanceled(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	ctx, cancel := context.WithCancel(t.Context())
	lease, ok, err := database.TryLease(ctx, pool, discard, keyA)
	if err != nil || !ok {
		t.Fatalf("TryLease = %v, %v", ok, err)
	}
	cancel()
	if lease.Context().Err() == nil {
		t.Error("传入的 ctx 取消后 Context 应已取消")
	}
	if _, ok := tryLease(t, pool, keyA); ok {
		t.Error("Release 之前租约应仍被持有")
	}
	lease.Release()
	if _, ok := tryLease(t, pool, keyA); !ok {
		t.Error("Release 之后应能拿到")
	}
}

// TestLeaseAssertInTx 验证租约事务校验：局部超时、同持有者共享锁并发、持锁阻断接管、失锁立即拒绝并取消 Context。
func TestLeaseAssertInTx(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	old, ok := tryLease(t, pool, keyA)
	if !ok {
		t.Fatal("初次拿租约应成功")
	}

	var beforeTxTimeout, beforeIdleTimeout string
	if err := pool.QueryRow(t.Context(), `SHOW transaction_timeout`).Scan(&beforeTxTimeout); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SHOW idle_in_transaction_session_timeout`).Scan(&beforeIdleTimeout); err != nil {
		t.Fatal(err)
	}
	var txTimeout, idleTimeout string
	if err := old.InTx(old.Context(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(old.Context(), `SHOW transaction_timeout`).Scan(&txTimeout); err != nil {
			return err
		}
		return tx.QueryRow(old.Context(), `SHOW idle_in_transaction_session_timeout`).Scan(&idleTimeout)
	}); err != nil {
		t.Fatalf("持锁期 InTx 失败：%v", err)
	}
	if txTimeout != "15s" || idleTimeout != "5s" {
		t.Fatalf("事务局部超时 = %q / %q，want 15s / 5s", txTimeout, idleTimeout)
	}
	var poolTxTimeout, poolIdleTimeout string
	if err := pool.QueryRow(t.Context(), `SHOW transaction_timeout`).Scan(&poolTxTimeout); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SHOW idle_in_transaction_session_timeout`).Scan(&poolIdleTimeout); err != nil {
		t.Fatal(err)
	}
	if poolTxTimeout != beforeTxTimeout || poolIdleTimeout != beforeIdleTimeout {
		t.Fatalf("局部超时污染连接池：%q / %q，want %q / %q", poolTxTimeout, poolIdleTimeout, beforeTxTimeout, beforeIdleTimeout)
	}

	entered := make(chan struct{}, 2)
	releaseBoth := make(chan struct{})
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			errs <- old.InTx(old.Context(), func(pgx.Tx) error {
				entered <- struct{}{}
				<-releaseBoth
				return nil
			})
		}()
	}
	<-entered
	<-entered
	close(releaseBoth)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("同持有者并发 InTx 失败：%v", err)
		}
	}

	exec(t, pool, `UPDATE leases SET expires_at = now() - interval '1 second'`)
	inTx := make(chan struct{})
	releaseTx := make(chan struct{})
	txDone := make(chan error, 1)
	go func() {
		txDone <- old.InTx(old.Context(), func(pgx.Tx) error {
			close(inTx)
			<-releaseTx
			return nil
		})
	}()
	<-inTx

	type takeoverResult struct {
		lease *database.Lease
		ok    bool
		err   error
	}
	taken := make(chan takeoverResult, 1)
	go func() {
		l, ok, err := database.TryLease(t.Context(), pool, discard, keyA)
		taken <- takeoverResult{l, ok, err}
	}()
	waitForLockWaiter(t, pool)

	close(releaseTx)
	if err := <-txDone; err != nil {
		t.Fatalf("持锁事务提交失败：%v", err)
	}
	res := <-taken
	if res.err != nil || !res.ok {
		t.Fatalf("事务提交后接管失败：%v, %v", res.ok, res.err)
	}
	t.Cleanup(res.lease.Release)
	if res.lease.Token() <= old.Token() {
		t.Fatalf("接管 token = %d，应大于 %d", res.lease.Token(), old.Token())
	}

	if err := old.Context().Err(); err != nil {
		t.Fatalf("预期尚未到达续约检查点，Context 已提前取消：%v", err)
	}
	called := false
	err := old.InTx(old.Context(), func(pgx.Tx) error {
		called = true
		return nil
	})
	if !errors.Is(err, database.ErrLeaseLost) {
		t.Fatalf("失锁后 InTx err = %v，want ErrLeaseLost", err)
	}
	if called {
		t.Fatal("失锁后不应执行事务回调")
	}
	if cause := context.Cause(old.Context()); !errors.Is(cause, database.ErrLeaseLost) {
		t.Fatalf("失锁后 Context cause = %v，want ErrLeaseLost", cause)
	}
}

// TestConnectDefaultTimeouts 验证 Connect 默认设置全局事务/空闲超时，且允许通过 DSN 显式覆盖。
func TestConnectDefaultTimeouts(t *testing.T) {
	t.Parallel()
	cfg := dbtest.Config(t)
	dsn := cfg.ConnString()

	pool, err := database.Connect(t.Context(), config.Database{DSN: dsn}, discard)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if got := pool.Config().ConnConfig.Database; got != cfg.ConnConfig.Database {
		t.Fatalf("connected database = %q，want %q", got, cfg.ConnConfig.Database)
	}

	var txTimeout, idleTimeout string
	if err := pool.QueryRow(t.Context(), `SHOW transaction_timeout`).Scan(&txTimeout); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SHOW idle_in_transaction_session_timeout`).Scan(&idleTimeout); err != nil {
		t.Fatal(err)
	}
	if txTimeout != "5min" || idleTimeout != "10s" {
		t.Fatalf("默认超时 = %q / %q，want 5min / 10s", txTimeout, idleTimeout)
	}

	overrideDSN := dsn + "&transaction_timeout=30s&idle_in_transaction_session_timeout=2s"
	if !strings.Contains(dsn, "?") {
		overrideDSN = dsn + "?transaction_timeout=30s&idle_in_transaction_session_timeout=2s"
	}
	overridePool, err := database.Connect(t.Context(), config.Database{DSN: overrideDSN}, discard)
	if err != nil {
		t.Fatal(err)
	}
	defer overridePool.Close()

	if err := overridePool.QueryRow(t.Context(), `SHOW transaction_timeout`).Scan(&txTimeout); err != nil {
		t.Fatal(err)
	}
	if err := overridePool.QueryRow(t.Context(), `SHOW idle_in_transaction_session_timeout`).Scan(&idleTimeout); err != nil {
		t.Fatal(err)
	}
	if txTimeout != "30s" || idleTimeout != "2s" {
		t.Fatalf("DSN 覆盖后超时 = %q / %q，want 30s / 2s", txTimeout, idleTimeout)
	}
}

func waitForLockWaiter(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for lock waiter")
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
