package database_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

const (
	testLockClassA database.LockNamespace = 101
	testLockClassB database.LockNamespace = 102
)

func TestAdvisoryLockMatrix(t *testing.T) {
	t.Parallel()

	key := database.NewLockKey(testLockClassA)

	t.Run("shared locks are compatible", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := dbtest.BeginTx(t, pool)
		tx2 := dbtest.BeginTx(t, pool)

		if err := database.AdvisoryLock(t.Context(), tx1, database.LockShared, key); err != nil {
			t.Fatalf("tx1 shared lock: %v", err)
		}
		if err := database.AdvisoryLock(t.Context(), tx2, database.LockShared, key); err != nil {
			t.Fatalf("tx2 shared lock: %v", err)
		}
	})

	exclusive := func(ctx context.Context, tx pgx.Tx) error {
		return database.AdvisoryLock(ctx, tx, database.LockExclusive, key)
	}
	shared := func(ctx context.Context, tx pgx.Tx) error {
		return database.AdvisoryLock(ctx, tx, database.LockShared, key)
	}

	blockingCases := []struct {
		name      string
		first     func(context.Context, pgx.Tx) error
		second    func(context.Context, pgx.Tx) error
		endTx     func(pgx.Tx, context.Context) error
		endAction string
	}{
		{"exclusive blocks shared until commit", exclusive, shared, pgx.Tx.Commit, "commit"},
		{"shared blocks exclusive until rollback", shared, exclusive, pgx.Tx.Rollback, "rollback"},
		{"exclusive blocks exclusive until commit", exclusive, exclusive, pgx.Tx.Commit, "commit"},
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

			dbtest.WaitForBlockedBy(t, pool, tx1.Conn().PgConn().PID())
			if err := tc.endTx(tx1, t.Context()); err != nil {
				t.Fatalf("tx1 %s: %v", tc.endAction, err)
			}
			if err := <-acquired; err != nil {
				t.Fatalf("tx2 lock: %v", err)
			}
		})
	}
}

func TestAdvisoryLockIsolationAndDynamicKeys(t *testing.T) {
	t.Parallel()

	t.Run("rejects non-positive namespace", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx := dbtest.BeginTx(t, pool)
		if err := database.AdvisoryLock(t.Context(), tx, database.LockExclusive, database.NewLockKey(0, 1)); err == nil {
			t.Fatal("expected error for zero namespace")
		}
	})

	t.Run("namespaces isolate identical single, composite and named keys", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := dbtest.BeginTx(t, pool)
		tx2 := dbtest.BeginTx(t, pool)

		for _, id := range []int64{-1, 0, 7, math.MaxInt64} {
			if err := database.AdvisoryLock(t.Context(), tx1, database.LockExclusive, database.NewLockKey(testLockClassA, id)); err != nil {
				t.Fatalf("classA lock(%d): %v", id, err)
			}
			if err := database.AdvisoryLock(t.Context(), tx2, database.LockExclusive, database.NewLockKey(testLockClassB, id)); err != nil {
				t.Fatalf("classB lock(%d): %v", id, err)
			}
		}

		if err := database.AdvisoryLock(t.Context(), tx1, database.LockExclusive,
			database.NewLockKey(testLockClassA, 1, 2),
			database.NewNamedLockKey(testLockClassA, "order:abc"),
		); err != nil {
			t.Fatalf("classA dynamic locks: %v", err)
		}
		if err := database.AdvisoryLock(t.Context(), tx2, database.LockExclusive,
			database.NewLockKey(testLockClassB, 1, 2),
			database.NewNamedLockKey(testLockClassB, "order:abc"),
		); err != nil {
			t.Fatalf("classB dynamic locks: %v", err)
		}
	})

	t.Run("same named key serializes while different named key proceeds", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.Pool(t)
		tx1 := dbtest.BeginTx(t, pool)
		txOther := dbtest.BeginTx(t, pool)

		keyA := database.NewNamedLockKey(testLockClassA, "sync:tenant-1")
		keyB := database.NewNamedLockKey(testLockClassA, "sync:tenant-2")
		if err := database.AdvisoryLock(t.Context(), tx1, database.LockExclusive, keyA); err != nil {
			t.Fatalf("tx1 lock: %v", err)
		}
		if err := database.AdvisoryLock(t.Context(), txOther, database.LockExclusive, keyB); err != nil {
			t.Fatalf("txOther lock: %v", err)
		}

		acquired := make(chan error, 1)
		go func() {
			acquired <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
				return database.AdvisoryLock(t.Context(), tx, database.LockExclusive, keyA)
			})
		}()

		dbtest.WaitForBlockedBy(t, pool, tx1.Conn().PgConn().PID())
		if err := tx1.Commit(t.Context()); err != nil {
			t.Fatalf("tx1 commit: %v", err)
		}
		if err := <-acquired; err != nil {
			t.Fatalf("tx2 lock: %v", err)
		}
	})
}

func TestAdvisoryLockBatchOrdersResources(t *testing.T) {
	t.Parallel()
	low := database.NewLockKey(testLockClassA, 1, 2)
	high := database.NewLockKey(testLockClassA, 1, 10)
	pool := dbtest.Pool(t)
	holder := dbtest.BeginTx(t, pool)
	batch := dbtest.BeginTx(t, pool)
	probe := dbtest.BeginTx(t, pool)

	if err := database.AdvisoryLock(t.Context(), holder, database.LockExclusive, high); err != nil {
		t.Fatal(err)
	}
	batchDone := make(chan error, 1)
	go func() {
		batchDone <- database.AdvisoryLock(t.Context(), batch, database.LockExclusive, high, low, low)
	}()
	dbtest.WaitForBlockedBy(t, pool, holder.Conn().PgConn().PID())

	// 批次必须先取得前序身份，再等待后序身份；不能按输入顺序或散列键排序。
	if _, err := probe.Exec(t.Context(), `SET LOCAL lock_timeout = '100ms'`); err != nil {
		t.Fatal(err)
	}
	err := database.AdvisoryLock(t.Context(), probe, database.LockShared, low)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "55P03" {
		t.Errorf("earlier resource must already be protected, got %v", err)
	}
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-batchDone; err != nil {
		t.Fatal(err)
	}
}

func TestIsCheckViolation(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)

	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `CREATE TEMP TABLE check_violation_probe (v INT CHECK (v > 0)) ON COMMIT DROP`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO check_violation_probe (v) VALUES (0)`)
		return err
	})
	if !database.IsCheckViolation(err) {
		t.Fatalf("IsCheckViolation(%v) = false, want true", err)
	}
	if database.IsCheckViolation(errors.New("plain error")) {
		t.Error("IsCheckViolation(plain) = true, want false")
	}
}
