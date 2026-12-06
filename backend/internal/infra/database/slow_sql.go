package database

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

const (
	heldConnKey = "app.held_conn"

	// 写入日志的 SQL 长度上限（字符数），避免超长 SQL 撑大单条日志
	maxLoggedSQLLength = 2000
)

// TraceSlowSQL 让连接池在 SQL 执行慢、取连接慢、持有连接久时记 warn 日志，阈值见 cfg。
func TraceSlowSQL(poolCfg *pgxpool.Config, cfg config.SlowSQL, logger *slog.Logger) {
	poolCfg.ConnConfig.Tracer = &slowSQLTracer{cfg: cfg, logger: logger}
}

// traceStart 是一次操作的开始信息，经 pgx 传回的 context 带到结束回调。
type traceStart struct {
	at    time.Time
	sql   string     // 单条查询的 SQL
	batch *pgx.Batch // 批量查询的语句
}

type traceStartKey struct{}

// heldConn 是一次借出的信息，存在连接上：释放回调拿不到 context。
// 借出期间连接只属于当前持有者，读写它不需要加锁。
type heldConn struct {
	ctx        context.Context // 只用于日志带上 request_id，取消了也不影响
	acquiredAt time.Time
	watch      *time.Timer
}

type slowSQLTracer struct {
	cfg    config.SlowSQL
	logger *slog.Logger
}

var (
	_ pgx.QueryTracer       = (*slowSQLTracer)(nil)
	_ pgx.BatchTracer       = (*slowSQLTracer)(nil)
	_ pgxpool.AcquireTracer = (*slowSQLTracer)(nil)
	_ pgxpool.ReleaseTracer = (*slowSQLTracer)(nil)
)

func (t *slowSQLTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, traceStartKey{}, traceStart{at: time.Now(), sql: data.SQL})
}

// TraceQueryEnd 在结果集关闭时调用，耗时包含调用方读取结果的时间。
// 只记录带占位符的 SQL：绑定参数可能含敏感信息，不写入日志。
func (t *slowSQLTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	start := ctx.Value(traceStartKey{}).(traceStart)
	elapsed := time.Since(start.at)
	if elapsed > t.cfg.QueryThreshold {
		t.logger.WarnContext(ctx, "slow sql", "elapsed_ms", elapsed.Milliseconds(), "sql", truncateSQL(start.sql))
	}
}

func (t *slowSQLTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchStartData) context.Context {
	return context.WithValue(ctx, traceStartKey{}, traceStart{at: time.Now(), batch: data.Batch})
}

// TraceBatchQuery 不做事：批量按整批判断，见 TraceBatchEnd。
func (t *slowSQLTracer) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}

// TraceBatchEnd 在批量结果关闭时调用，按整批耗时判断：每条都不慢但加起来慢的批量也要发现。
// 与单条查询一样只记录带占位符的 SQL。
func (t *slowSQLTracer) TraceBatchEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchEndData) {
	start := ctx.Value(traceStartKey{}).(traceStart)
	elapsed := time.Since(start.at)
	if elapsed > t.cfg.QueryThreshold {
		t.logger.WarnContext(ctx, "slow sql",
			"elapsed_ms", elapsed.Milliseconds(),
			"batch_size", start.batch.Len(),
			"sql", truncateSQL(joinBatchSQL(start.batch)),
		)
	}
}

func joinBatchSQL(batch *pgx.Batch) string {
	statements := make([]string, 0, batch.Len())
	for _, query := range batch.QueuedQueries {
		statements = append(statements, query.SQL)
	}
	return strings.Join(statements, "; ")
}

// truncateSQL 按字符截断，SQL 里的中文注释不会被切成非法 UTF-8。
func truncateSQL(sql string) string {
	runes := []rune(sql)
	if len(runes) <= maxLoggedSQLLength {
		return sql
	}
	return string(runes[:maxLoggedSQLLength]) + " (truncated)..."
}

func (t *slowSQLTracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	return context.WithValue(ctx, traceStartKey{}, traceStart{at: time.Now()})
}

// TraceAcquireEnd 失败的取连接同样判断耗时：排队等到超时是最需要发现的情况。
// 连接池的占用数用来区分是连接被占满，还是新建连接慢。
func (t *slowSQLTracer) TraceAcquireEnd(ctx context.Context, pool *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	now := time.Now()
	if data.Conn != nil {
		data.Conn.PgConn().CustomData()[heldConnKey] = heldConn{ctx: ctx, acquiredAt: now, watch: t.watchHold(ctx, now)}
	}

	start := ctx.Value(traceStartKey{}).(traceStart)
	elapsed := now.Sub(start.at)
	if elapsed > t.cfg.AcquireThreshold {
		stat := pool.Stat()
		t.logger.WarnContext(ctx, "slow connection acquire",
			"elapsed_ms", elapsed.Milliseconds(),
			"acquired_conns", stat.AcquiredConns(),
			"max_conns", stat.MaxConns(),
		)
	}
}

// watchHold 在持有超过阈值时记一条日志：一直不归还的连接没有释放回调，只能靠定时器发现。
func (t *slowSQLTracer) watchHold(ctx context.Context, acquiredAt time.Time) *time.Timer {
	return time.AfterFunc(t.cfg.HoldThreshold, func() {
		t.logger.WarnContext(ctx, "connection still held", "elapsed_ms", time.Since(acquiredAt).Milliseconds())
	})
}

// TraceRelease 记录超过阈值的连接最终持有了多久。
func (t *slowSQLTracer) TraceRelease(_ *pgxpool.Pool, data pgxpool.TraceReleaseData) {
	customData := data.Conn.PgConn().CustomData()
	held := customData[heldConnKey].(heldConn)
	// 连接回到池里后不再引用这次请求的 context
	delete(customData, heldConnKey)

	held.watch.Stop()
	elapsed := time.Since(held.acquiredAt)
	if elapsed > t.cfg.HoldThreshold {
		t.logger.WarnContext(held.ctx, "long connection hold", "elapsed_ms", elapsed.Milliseconds())
	}
}
