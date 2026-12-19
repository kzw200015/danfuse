package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

func beginTx(t *testing.T, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// waitAdvisoryWaiter 等到当前测试库上有至少 1 个事务正在等待 advisory 锁（按 database 过滤避免并行库互相干扰）。
func waitAdvisoryWaiter(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		err := pool.QueryRow(t.Context(), `
			SELECT count(*)
			FROM pg_locks
			WHERE locktype = 'advisory'
			  AND NOT granted
			  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n)
		if err != nil {
			t.Fatalf("query pg_locks: %v", err)
		}
		if n >= 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for advisory lock waiter")
}

func TestAdvisoryLockStructureMatrix(t *testing.T) {
	t.Parallel()

	t.Run("shared locks are compatible", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := beginTx(t, pool)
		tx2 := beginTx(t, pool)

		if err := database.LockStructureShared(t.Context(), tx1); err != nil {
			t.Fatalf("tx1 LockStructureShared: %v", err)
		}
		if err := database.LockStructureShared(t.Context(), tx2); err != nil {
			t.Fatalf("tx2 LockStructureShared: %v", err)
		}
	})

	blockingCases := []struct {
		name      string
		first     func(context.Context, pgx.Tx) error
		second    func(context.Context, pgx.Tx) error
		endTx     func(pgx.Tx, context.Context) error
		endAction string
	}{
		{"exclusive blocks shared until commit", database.LockStructureExclusive, database.LockStructureShared, pgx.Tx.Commit, "commit"},
		{"shared blocks exclusive until rollback", database.LockStructureShared, database.LockStructureExclusive, pgx.Tx.Rollback, "rollback"},
		{"exclusive blocks exclusive until commit", database.LockStructureExclusive, database.LockStructureExclusive, pgx.Tx.Commit, "commit"},
	}
	for _, tc := range blockingCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.Pool(t)
			tx1 := beginTx(t, pool)
			if err := tc.first(t.Context(), tx1); err != nil {
				t.Fatalf("tx1 lock: %v", err)
			}

			acquired := make(chan error, 1)
			go func() {
				acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
					return tc.second(t.Context(), tx)
				})
			}()

			waitAdvisoryWaiter(t, pool)
			if err := tc.endTx(tx1, t.Context()); err != nil {
				t.Fatalf("tx1 %s: %v", tc.endAction, err)
			}
			if err := <-acquired; err != nil {
				t.Fatalf("tx2 lock: %v", err)
			}
		})
	}
}

func TestAdvisoryLockEntityIsolation(t *testing.T) {
	t.Parallel()

	entityCases := []struct {
		name    string
		lock    func(context.Context, pgx.Tx, int64) error
		id      int64
		otherID int64
	}{
		{"season binding id serializes while different ids proceed", database.LockSeasonBinding, 42, 43},
		{"binding id serializes while different ids proceed", database.LockBinding, 99, 100},
	}
	for _, tc := range entityCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.Pool(t)
			tx1 := beginTx(t, pool)
			txOther := beginTx(t, pool)

			if err := tc.lock(t.Context(), tx1, tc.id); err != nil {
				t.Fatalf("tx1 lock(%d): %v", tc.id, err)
			}
			if err := tc.lock(t.Context(), txOther, tc.otherID); err != nil {
				t.Fatalf("txOther lock(%d): %v", tc.otherID, err)
			}

			acquired := make(chan error, 1)
			go func() {
				acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
					return tc.lock(t.Context(), tx, tc.id)
				})
			}()

			waitAdvisoryWaiter(t, pool)
			if err := tx1.Commit(t.Context()); err != nil {
				t.Fatalf("tx1 commit: %v", err)
			}
			if err := <-acquired; err != nil {
				t.Fatalf("tx2 lock(%d): %v", tc.id, err)
			}
		})
	}

	t.Run("namespaces isolate identical numeric ids", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := beginTx(t, pool)
		tx2 := beginTx(t, pool)

		if err := database.LockSeasonBinding(t.Context(), tx1, 7); err != nil {
			t.Fatalf("LockSeasonBinding(7): %v", err)
		}
		if err := database.LockBinding(t.Context(), tx2, 7); err != nil {
			t.Fatalf("LockBinding(7): %v", err)
		}
	})
}

func TestAdvisoryLockRejectsInvalidID(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	tx := beginTx(t, pool)

	const overflowID = int64(1) << 56
	for _, id := range []int64{-1, overflowID} {
		if err := database.LockSeasonBinding(t.Context(), tx, id); !errors.Is(err, database.ErrLockIDOutOfRange) {
			t.Errorf("LockSeasonBinding(%d) = %v, want ErrLockIDOutOfRange", id, err)
		}
		if err := database.LockBinding(t.Context(), tx, id); !errors.Is(err, database.ErrLockIDOutOfRange) {
			t.Errorf("LockBinding(%d) = %v, want ErrLockIDOutOfRange", id, err)
		}
	}
}

func TestIsCheckViolation(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)

	// ch_convert_settings 有 CHECK (id = 1) 约束，用真实 PostgreSQL 触发 23514
	_, err := pool.Exec(t.Context(), `INSERT INTO ch_convert_settings (id, mode) VALUES (2, 'follow')`)
	if !database.IsCheckViolation(err) {
		t.Fatalf("IsCheckViolation(%v) = false, want true", err)
	}
	if database.IsCheckViolation(errors.New("plain error")) {
		t.Error("IsCheckViolation(plain) = true, want false")
	}
}
