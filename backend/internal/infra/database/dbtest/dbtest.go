// Package dbtest 为数据库测试提供真实的 PostgreSQL。测试包第一次用到数据库时才懒启动一个 postgres:18 容器，
// 第一次用到模板库时执行一次迁移；每个测试从模板复制出自己的库，互不干扰，可以并行。
// 在 TestMain 中调用 dbtest.Main(m) 可在所有测试结束后主动清理已启动的容器（本次未用到数据库时不起容器）：
//
//	func TestMain(m *testing.M) { dbtest.Main(m) }
//
//	func TestXxx(t *testing.T) {
//		t.Parallel()
//		pool := dbtest.Pool(t)
//		svc := binding.NewService(pool, sources, bg, logger)
//		...
//	}
//
// 要在别处创建连接池时（例如在 testing/synctest 的气泡里），先在外面用 dbtest.Config(t) 复制出新库，再在气泡里 dbtest.Open(t, cfg)。
//
// 需要 Docker。go test -short 跳过数据库测试；不加 -short 而 Docker 不可用时直接失败。
// 若设置了 DANFUSE_TEST_PG_DSN（指向已迁好且无活跃连接的模板库，例如 go run ./cmd/dev test 起的共享临时容器），
// 则直接复用该实例，不再为每个测试包单独启停容器。
package dbtest

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tclog "github.com/testcontainers/testcontainers-go/log"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
)

const (
	// EnvPGDSN 指向已迁好且无活跃连接的外部测试模板库 DSN（例如 go run ./cmd/dev test 起的共享临时容器）。
	EnvPGDSN = "DANFUSE_TEST_PG_DSN"

	image               = "postgres:18"
	defaultTemplateName = "danfuse" // 容器启动时建好的库，执行迁移后作为模板
	defaultMaxConns     = 500
)

// StartContainer 启动一个临时 postgres:18 容器（启用 tmpfs 与测试向调优参数），返回容器句柄与指向模板库的 DSN。
// maxConns <= 0 时默认 500；出错时自动清理已创建的容器。
func StartContainer(ctx context.Context, maxConns int) (*postgres.PostgresContainer, string, error) {
	if maxConns <= 0 {
		maxConns = defaultMaxConns
	}
	ctr, err := postgres.Run(ctx, image,
		testcontainers.WithLogger(tclog.NewNoopLogger()),
		postgres.WithDatabase(defaultTemplateName),
		testcontainers.WithTmpfs(map[string]string{"/var/lib/postgresql": "rw"}),
		// 追加在模块默认的 -c fsync=off 之后：
		// - 并行的测试各有连接池，默认的 100 个连接不够用；
		// - 一次性测试容器无需崩溃恢复与后台清理，关闭同步提交、整页写和 autovacuum 减少 I/O 争抢。
		testcontainers.WithCmdArgs(
			"-c", fmt.Sprintf("max_connections=%d", maxConns),
			"-c", "synchronous_commit=off",
			"-c", "full_page_writes=off",
			"-c", "autovacuum=off",
		),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		return nil, "", fmt.Errorf("start %s: %w", image, err)
	}
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		return nil, "", fmt.Errorf("get connection string: %w", err)
	}
	return ctr, dsn, nil
}

type serverState struct {
	ctr          *postgres.PostgresContainer // 仅自启容器时非 nil
	admin        *pgxpool.Pool               // 连到维护库 postgres，用来建库、删库
	baseURL      *url.URL                    // 模板库 DSN 的 URL 表示，复制后替换库名再 ParseConfig
	templateName string
	runPrefix    string // 当前测试进程专属前缀，多包共用同一 PG 实例时避免库名冲突
}

var (
	serverOnce sync.Once
	server     *serverState
	serverErr  error

	seq atomic.Int64
)

// Main 在 TestMain 中调用：运行测试并在结束时清理本次懒启动的容器与连接池。
// 本次若没有测试访问数据库，不会拉起容器。
func Main(m *testing.M) {
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func cleanup() {
	if server == nil {
		return
	}
	if server.admin != nil {
		server.admin.Close()
	}
	if server.ctr != nil {
		if err := testcontainers.TerminateContainer(server.ctr); err != nil {
			fmt.Fprintln(os.Stderr, "dbtest:", err)
		}
	}
}

func ensureServer(t testing.TB) *serverState {
	t.Helper()
	serverOnce.Do(initServer)
	if serverErr != nil {
		t.Fatalf("dbtest: %v", serverErr)
	}
	return server
}

func initServer() {
	ctx := context.Background()
	if dsn := os.Getenv(EnvPGDSN); dsn != "" {
		s, err := buildState(ctx, dsn, nil)
		if err != nil {
			serverErr = err
			return
		}
		server = s
		return
	}

	ctr, dsn, err := StartContainer(ctx, 0)
	if err != nil {
		serverErr = fmt.Errorf("database tests require Docker; start %s container: %w (use go test -short to skip)", image, err)
		return
	}
	if err := MigrateTemplate(ctx, dsn); err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		serverErr = err
		return
	}

	s, err := buildState(ctx, dsn, ctr)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		serverErr = err
		return
	}
	server = s
}

func buildState(ctx context.Context, dsn string, ctr *postgres.PostgresContainer) (*serverState, error) {
	baseURL, err := url.Parse(dsn)
	if err != nil || (baseURL.Scheme != "postgres" && baseURL.Scheme != "postgresql") {
		return nil, fmt.Errorf("connection string must be a postgres:// URL")
	}
	parsed, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse connection string: %w", err)
	}
	if parsed.ConnConfig.Database == "" || parsed.ConnConfig.Database == "postgres" {
		return nil, fmt.Errorf("connection string must specify a non-maintenance template database name")
	}

	adminURL := *baseURL
	adminURL.Path = "/postgres"
	adminURL.RawPath = ""
	adminCfg, err := pgxpool.ParseConfig(adminURL.String())
	if err != nil {
		return nil, fmt.Errorf("parse maintenance connection string: %w", err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		return nil, fmt.Errorf("connect maintenance database: %w", err)
	}
	return &serverState{
		ctr:          ctr,
		admin:        admin,
		baseURL:      baseURL,
		templateName: parsed.ConnConfig.Database,
		runPrefix:    strings.ToLower(rand.Text()[:8]),
	}, nil
}

// MigrateTemplate 与服务启动走同一条路径迁移模板库，完成后立即关闭连接：模板库上有连接时不能被复制。
func MigrateTemplate(ctx context.Context, dsn string) error {
	template, err := database.Connect(ctx, config.Database{DSN: dsn}, slog.New(slog.DiscardHandler))
	if err != nil {
		return fmt.Errorf("connect template database: %w", err)
	}
	err = database.Migrate(ctx, template, slog.New(slog.DiscardHandler))
	template.Close()
	if err != nil {
		return fmt.Errorf("migrate template database: %w", err)
	}
	return nil
}

// Config 从模板复制出一个新库，返回连到它的连接配置。
// 需要自己控制连接池在哪里创建、关闭时用它，例如 testing/synctest 的气泡里。-short 时跳过当前测试。
func Config(t testing.TB) *pgxpool.Config {
	t.Helper()
	if testing.Short() {
		t.Skip("数据库测试，-short 时跳过")
	}
	s := ensureServer(t)

	name := fmt.Sprintf("test_%s_%d", s.runPrefix, seq.Add(1))
	if _, err := s.admin.Exec(t.Context(), "CREATE DATABASE "+name+" TEMPLATE "+pgx.Identifier{s.templateName}.Sanitize()); err != nil {
		t.Fatalf("dbtest: create database %s: %v", name, err)
	}
	// 自启容器在 TestMain 退出时整体销毁，不逐个 DROP DATABASE；复用外部共享实例时逐测试删库回收空间
	if s.ctr == nil {
		t.Cleanup(func() {
			// t.Context() 在 Cleanup 之前已被取消
			if _, err := s.admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
				t.Errorf("dbtest: drop database %s: %v", name, err)
			}
		})
	}

	// 按新库名重新构造 DSN 再 ParseConfig，使 cfg.ConnString() 与 cfg.ConnConfig.Database 一致：
	// pgxpool.Config.ConnString() 返回 ParseConfig 时的原始串，仅修改 ConnConfig.Database
	// 会导致调用方拿 ConnString() 误连模板库，阻塞并发 CREATE DATABASE ... TEMPLATE。
	u := *s.baseURL
	u.Path = "/" + name
	u.RawPath = ""
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		t.Fatalf("dbtest: parse config for %s: %v", name, err)
	}
	// 与服务启动时一致：timestamptz 按 UTC 解码（见 database.ScanTimesInUTC）
	database.ScanTimesInUTC(cfg)
	return cfg
}

// Pool 从模板复制出一个新库，返回连到它的连接池；测试结束时关闭连接池。
// -short 时跳过当前测试。
func Pool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	return Open(t, Config(t))
}

// Open 按 cfg（来自 Config）新建连接池，当前测试结束时关闭。
func Open(t testing.TB, cfg *pgxpool.Config) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("dbtest: connect database %s: %v", cfg.ConnConfig.Database, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// BeginTx 开启测试事务，并在测试结束时自动回滚兜底。
func BeginTx(t testing.TB, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("dbtest: begin tx: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// HoldRowLock 在独立事务里执行带锁 SQL，返回幂等的回滚释放函数（测试结束时亦自动兜底回滚）。
func HoldRowLock(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) (release func()) {
	t.Helper()
	tx := BeginTx(t, pool)
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		_ = tx.Rollback(context.Background())
		t.Fatalf("dbtest: hold row lock: %v", err)
	}
	return sync.OnceFunc(func() { _ = tx.Rollback(context.Background()) })
}

// WaitLockWaiters 等到当前测试库上有至少 n 个连接阻塞在数据库锁（行锁或咨询锁）上。
// 未就绪时通过服务端 pg_sleep(0.005) 退避：既避免高频空转轰炸 pg_stat_activity，
// 又属于真实网络 I/O 而不依赖 Go 定时器，兼容 testing/synctest 气泡。
func WaitLockWaiters(t testing.TB, pool *pgxpool.Pool, n int) {
	t.Helper()
	const maxAttempts = 1000 // ~5s
	for range maxAttempts {
		var count int
		err := pool.QueryRow(t.Context(), `
			SELECT count(*)
			FROM pg_stat_activity
			WHERE datname = current_database()
			  AND wait_event_type = 'Lock'`).Scan(&count)
		if err != nil {
			t.Fatalf("dbtest: query lock waiters: %v", err)
		}
		if count >= n {
			return
		}
		if _, err := pool.Exec(t.Context(), `SELECT pg_sleep(0.005)`); err != nil {
			t.Fatalf("dbtest: sleep while waiting lock waiters: %v", err)
		}
	}
	t.Fatalf("dbtest: timed out waiting for %d lock waiter(s)", n)
}

// WaitForBlockedBy 等到被 holderPID 阻塞的等待连接出现并返回其 PID，避免依赖全局锁等待计数。
func WaitForBlockedBy(t testing.TB, pool *pgxpool.Pool, holderPID uint32) uint32 {
	t.Helper()
	const maxAttempts = 1000 // ~5s
	for range maxAttempts {
		var waiter uint32
		err := pool.QueryRow(t.Context(), `
			SELECT coalesce(min(pid), 0)
			FROM pg_stat_activity
			WHERE datname = current_database()
			  AND $1::int = ANY(pg_blocking_pids(pid))`, holderPID).Scan(&waiter)
		if err != nil {
			t.Fatalf("dbtest: query blocked by pid %d: %v", holderPID, err)
		}
		if waiter != 0 {
			return waiter
		}
		if _, err := pool.Exec(t.Context(), `SELECT pg_sleep(0.005)`); err != nil {
			t.Fatalf("dbtest: sleep while waiting blocker pid %d: %v", holderPID, err)
		}
	}
	t.Fatalf("dbtest: timed out waiting for waiter blocked by pid %d", holderPID)
	return 0
}
