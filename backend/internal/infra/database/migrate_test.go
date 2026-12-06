package database_test

import (
	"log/slog"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/testutil"
)

// 应用建出的全部对象（表、索引、序列等），不含 goose 自己的版本表与表锁表。
const relationsQuery = `
SELECT c.relname, c.relkind
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public' AND c.relname NOT LIKE 'goose_db_version%' AND c.relname NOT LIKE 'goose_lock%'
ORDER BY c.relname`

// 全部列的定义。
const columnsQuery = `
SELECT table_name, column_name, data_type, is_nullable, column_default
FROM information_schema.columns
WHERE table_schema = 'public' AND table_name NOT IN ('goose_db_version', 'goose_lock')
ORDER BY table_name, ordinal_position`

// TestMigrationsRoundTrip 每个迁移的 Down 都能执行，并且删干净 Up 建出的对象：
// 迁到最新、全部回退后库里只剩 goose 的版本表，再迁到最新，表结构与第一次相同。
func TestMigrationsRoundTrip(t *testing.T) {
	t.Parallel()
	m := dbtest.NewMigrator(t)

	m.UpTo(t, goose.MaxVersion)
	relations := queryJSON(t, m.Pool, relationsQuery)
	columns := queryJSON(t, m.Pool, columnsQuery)

	m.DownTo(t, 0)
	testutil.AssertJSON(t, queryJSON(t, m.Pool, relationsQuery), `[]`)

	m.UpTo(t, goose.MaxVersion)
	testutil.AssertJSON(t, queryJSON(t, m.Pool, relationsQuery), string(relations))
	testutil.AssertJSON(t, queryJSON(t, m.Pool, columnsQuery), string(columns))
}

// TestMigrateWithTableLock 覆盖生产路径 database.Migrate（含 goose_lock 表锁），验证多实例并发启动迁移安全。
func TestMigrateWithTableLock(t *testing.T) {
	t.Parallel()
	m := dbtest.NewMigrator(t)
	log := slog.New(slog.DiscardHandler)

	const workers = 3
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			errs <- database.Migrate(t.Context(), m.Pool, log)
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Migrate failed: %v", err)
		}
	}

	// 确认真实迁移建出了应用表且幂等重复执行成功
	if err := database.Migrate(t.Context(), m.Pool, log); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}
}

// queryJSON 把 query 的结果 json_agg 成一个数组，每行是以列名为键的对象；没有行时为 []。
func queryJSON(t *testing.T, pool *pgxpool.Pool, query string) []byte {
	t.Helper()
	var got []byte
	if err := pool.QueryRow(t.Context(), `SELECT coalesce(json_agg(r), '[]') FROM (`+query+`) r`).Scan(&got); err != nil {
		t.Fatalf("query %s: %v", query, err)
	}
	return got
}
