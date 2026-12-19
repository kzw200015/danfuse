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

// waitAdvisoryWaiter 等到 pool 上有至少 1 个事务正在等待 advisory 锁。
func waitAdvisoryWaiter(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&n)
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

	t.Run("exclusive blocks shared until commit", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := beginTx(t, pool)
		if err := database.LockStructureExclusive(t.Context(), tx1); err != nil {
			t.Fatalf("tx1 LockStructureExclusive: %v", err)
		}

		acquired := make(chan error, 1)
		go func() {
			acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
				return database.LockStructureShared(t.Context(), tx)
			})
		}()

		waitAdvisoryWaiter(t, pool)
		if err := tx1.Commit(t.Context()); err != nil {
			t.Fatalf("tx1 commit: %v", err)
		}
		if err := <-acquired; err != nil {
			t.Fatalf("tx2 LockStructureShared: %v", err)
		}
	})

	t.Run("shared blocks exclusive until rollback", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := beginTx(t, pool)
		if err := database.LockStructureShared(t.Context(), tx1); err != nil {
			t.Fatalf("tx1 LockStructureShared: %v", err)
		}

		acquired := make(chan error, 1)
		go func() {
			acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
				return database.LockStructureExclusive(t.Context(), tx)
			})
		}()

		waitAdvisoryWaiter(t, pool)
		if err := tx1.Rollback(t.Context()); err != nil {
			t.Fatalf("tx1 rollback: %v", err)
		}
		if err := <-acquired; err != nil {
			t.Fatalf("tx2 LockStructureExclusive: %v", err)
		}
	})

	t.Run("exclusive blocks exclusive", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := beginTx(t, pool)
		if err := database.LockStructureExclusive(t.Context(), tx1); err != nil {
			t.Fatalf("tx1 LockStructureExclusive: %v", err)
		}

		acquired := make(chan error, 1)
		go func() {
			acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
				return database.LockStructureExclusive(t.Context(), tx)
			})
		}()

		waitAdvisoryWaiter(t, pool)
		if err := tx1.Commit(t.Context()); err != nil {
			t.Fatalf("tx1 commit: %v", err)
		}
		if err := <-acquired; err != nil {
			t.Fatalf("tx2 LockStructureExclusive: %v", err)
		}
	})
}

func TestAdvisoryLockEntityIsolation(t *testing.T) {
	t.Parallel()

	t.Run("same season binding id serializes while different ids proceed", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := beginTx(t, pool)
		txOther := beginTx(t, pool)

		if err := database.LockSeasonBinding(t.Context(), tx1, 42); err != nil {
			t.Fatalf("tx1 LockSeasonBinding(42): %v", err)
		}
		if err := database.LockSeasonBinding(t.Context(), txOther, 43); err != nil {
			t.Fatalf("txOther LockSeasonBinding(43): %v", err)
		}

		acquired := make(chan error, 1)
		go func() {
			acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
				return database.LockSeasonBinding(t.Context(), tx, 42)
			})
		}()

		waitAdvisoryWaiter(t, pool)
		if err := tx1.Commit(t.Context()); err != nil {
			t.Fatalf("tx1 commit: %v", err)
		}
		if err := <-acquired; err != nil {
			t.Fatalf("tx2 LockSeasonBinding(42): %v", err)
		}
	})

	t.Run("same binding id serializes while different ids proceed", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := beginTx(t, pool)
		txOther := beginTx(t, pool)

		if err := database.LockBinding(t.Context(), tx1, 99); err != nil {
			t.Fatalf("tx1 LockBinding(99): %v", err)
		}
		if err := database.LockBinding(t.Context(), txOther, 100); err != nil {
			t.Fatalf("txOther LockBinding(100): %v", err)
		}

		acquired := make(chan error, 1)
		go func() {
			acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
				return database.LockBinding(t.Context(), tx, 99)
			})
		}()

		waitAdvisoryWaiter(t, pool)
		if err := tx1.Commit(t.Context()); err != nil {
			t.Fatalf("tx1 commit: %v", err)
		}
		if err := <-acquired; err != nil {
			t.Fatalf("tx2 LockBinding(99): %v", err)
		}
	})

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
		if err := database.LockSeasonBinding(t.Context(), tx, id); err == nil {
			t.Errorf("LockSeasonBinding(%d) = nil, want error", id)
		}
		if err := database.LockBinding(t.Context(), tx, id); err == nil {
			t.Errorf("LockBinding(%d) = nil, want error", id)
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
