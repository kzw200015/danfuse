package database_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
)

const slowSQLTestQuery = `SELECT $1::text`

var slowSQLTestThresholds = config.SlowSQL{
	QueryThreshold:   time.Second,
	AcquireThreshold: 100 * time.Millisecond,
	HoldThreshold:    5 * time.Second,
}

func newSlowSQLLogger(logs *bytes.Buffer) *slog.Logger {
	return slog.New(logger.NewContextHandler(slog.NewJSONHandler(logs, nil)))
}

func decodeSlowSQLLogs(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var entries []map[string]any
	decoder := json.NewDecoder(logs)
	for decoder.More() {
		var entry map[string]any
		if err := decoder.Decode(&entry); err != nil {
			t.Fatal(err)
		}
		delete(entry, "time")
		entries = append(entries, entry)
	}
	return entries
}

// TestTraceSlowSQL 用一条未关闭的查询占住唯一的连接：持有超时时先告警，归还后记录查询慢、持有久、排队的取连接慢。
// 日志带上各自请求的 request_id，不含绑定参数。
func TestTraceSlowSQL(t *testing.T) {
	t.Parallel()

	cfg := dbtest.Config(t)
	cfg.MaxConns = 1
	cfg.MinConns = 0

	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		database.TraceSlowSQL(cfg, slowSQLTestThresholds, newSlowSQLLogger(&logs))
		pool := dbtest.Open(t, cfg)

		rows, err := pool.Query(logger.WithAttrs(t.Context(), slog.String("request_id", "holder")), slowSQLTestQuery, "secret-arg")
		if err != nil {
			t.Fatal(err)
		}

		waiterDone := make(chan struct{})
		go func() {
			defer close(waiterDone)
			conn, err := pool.Acquire(logger.WithAttrs(t.Context(), slog.String("request_id", "waiter")))
			if err != nil {
				t.Error(err)
				return
			}
			conn.Release()
		}()

		time.Sleep(5*time.Second + time.Millisecond)
		rows.Close()
		<-waiterDone

		want := []map[string]any{
			{"level": "WARN", "msg": "connection still held", "elapsed_ms": 5000.0, "request_id": "holder"},
			{"level": "WARN", "msg": "slow sql", "elapsed_ms": 5001.0, "sql": slowSQLTestQuery, "request_id": "holder"},
			{"level": "WARN", "msg": "long connection hold", "elapsed_ms": 5001.0, "request_id": "holder"},
			{
				"level": "WARN", "msg": "slow connection acquire", "elapsed_ms": 5001.0,
				"acquired_conns": 1.0, "max_conns": 1.0, "request_id": "waiter",
			},
		}
		if diff := cmp.Diff(want, decodeSlowSQLLogs(t, &logs)); diff != "" {
			t.Errorf("慢 SQL 日志 (-want +got):\n%s", diff)
		}
	})
}

// TestTraceSlowSQLTruncates 超长 SQL 按字符截断后写入日志。
func TestTraceSlowSQLTruncates(t *testing.T) {
	t.Parallel()
	const prefix = "SELECT 1 /* "

	cfg := dbtest.Config(t)

	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		database.TraceSlowSQL(cfg, slowSQLTestThresholds, newSlowSQLLogger(&logs))
		pool := dbtest.Open(t, cfg)

		rows, err := pool.Query(t.Context(), prefix+strings.Repeat("慢", 3000)+" */")
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second + time.Millisecond)
		rows.Close()

		want := []map[string]any{{
			"level": "WARN", "msg": "slow sql", "elapsed_ms": 1001.0,
			"sql": prefix + strings.Repeat("慢", 2000-len(prefix)) + " (truncated)...",
		}}
		if diff := cmp.Diff(want, decodeSlowSQLLogs(t, &logs)); diff != "" {
			t.Errorf("截断后的慢 SQL 日志 (-want +got):\n%s", diff)
		}
	})
}

// TestTraceSlowSQLBatch 批量查询按整批耗时记录一条慢 SQL，不含绑定参数。
func TestTraceSlowSQLBatch(t *testing.T) {
	t.Parallel()

	cfg := dbtest.Config(t)

	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		database.TraceSlowSQL(cfg, slowSQLTestThresholds, newSlowSQLLogger(&logs))
		pool := dbtest.Open(t, cfg)

		batch := &pgx.Batch{}
		batch.Queue(slowSQLTestQuery, "secret-arg")
		batch.Queue(slowSQLTestQuery, "secret-arg")
		batch.Queue(`SELECT 1`)
		results := pool.SendBatch(logger.WithAttrs(t.Context(), slog.String("request_id", "batch")), batch)
		rows, err := results.Query()
		if err != nil {
			t.Fatal(err)
		}

		time.Sleep(time.Second + time.Millisecond)
		rows.Close()
		if err := results.Close(); err != nil {
			t.Fatal(err)
		}

		want := []map[string]any{
			{
				"level": "WARN", "msg": "slow sql", "elapsed_ms": 1001.0, "batch_size": 3.0,
				"sql": slowSQLTestQuery + "; " + slowSQLTestQuery + "; SELECT 1", "request_id": "batch",
			},
		}
		if diff := cmp.Diff(want, decodeSlowSQLLogs(t, &logs)); diff != "" {
			t.Errorf("批量慢 SQL 日志 (-want +got):\n%s", diff)
		}
	})
}
