package database_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

func TestAdvisoryLockStructureMatrix(t *testing.T) {
	t.Parallel()

	t.Run("shared locks are compatible", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := dbtest.BeginTx(t, pool)
		tx2 := dbtest.BeginTx(t, pool)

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
			tx1 := dbtest.BeginTx(t, pool)
			if err := tc.first(t.Context(), tx1); err != nil {
				t.Fatalf("tx1 lock: %v", err)
			}

			acquired := make(chan error, 1)
			go func() {
				acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
					return tc.second(t.Context(), tx)
				})
			}()

			dbtest.WaitLockWaiters(t, pool, 1)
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
			tx1 := dbtest.BeginTx(t, pool)
			txOther := dbtest.BeginTx(t, pool)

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

			dbtest.WaitLockWaiters(t, pool, 1)
			if err := tx1.Commit(t.Context()); err != nil {
				t.Fatalf("tx1 commit: %v", err)
			}
			if err := <-acquired; err != nil {
				t.Fatalf("tx2 lock(%d): %v", tc.id, err)
			}
		})
	}

	t.Run("namespaces isolate identical numeric ids including extreme values", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := dbtest.BeginTx(t, pool)
		tx2 := dbtest.BeginTx(t, pool)

		for _, id := range []int64{-1, 0, 7, math.MaxInt64} {
			if err := database.LockSeasonBinding(t.Context(), tx1, id); err != nil {
				t.Fatalf("LockSeasonBinding(%d): %v", id, err)
			}
			if err := database.LockBinding(t.Context(), tx2, id); err != nil {
				t.Fatalf("LockBinding(%d): %v", id, err)
			}
		}
	})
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
