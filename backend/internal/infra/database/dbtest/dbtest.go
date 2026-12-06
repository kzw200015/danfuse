// Package dbtest 为数据库测试提供真实的 PostgreSQL。测试包第一次用到数据库时才懒启动一个 postgres:18 容器，
// 第一次用到模板库时执行一次迁移；每个测试从模板复制出自己的库，互不干扰，可以并行。
// 在 TestMain 中调用 dbtest.Main(m) 可在所有测试结束后主动清理已启动的容器（本次未用到数据库时不起容器）：
//
//	func TestMain(m *testing.M) { dbtest.Main(m) }
//
//	func TestXxx(t *testing.T) {
//		t.Parallel()
//		pool := dbtest.Pool(t)
//		svc := binding.NewService(pool, sources, logger)
//		...
//	}
//
// 要在别处创建连接池时（例如在 testing/synctest 的气泡里），先在外面用 dbtest.Config(t) 复制出新库，再在气泡里 dbtest.Open(t, cfg)。
//
// 迁移的测试用 NewMigrator 建一个空库，自己迁到指定的版本（不会触发模板库迁移）：
//
//	m := dbtest.NewMigrator(t)
//	m.UpTo(t, 7)   // 迁到旧版本，用 m.Pool 造出老数据
//	m.UpTo(t, 8)   // 执行要测的迁移，核对数据
//	m.DownTo(t, 7) // 回退，核对数据
//
// 需要 Docker。go test -short 跳过数据库测试；不加 -short 而 Docker 不可用时直接失败。
// 若设置了 DANFUSE_TEST_PG_DSN（指向已迁好且无活跃连接的模板库，例如 go run ./cmd/dev test 起的共享临时容器），
// 则直接复用该实例，不再为每个测试包单独启停容器。
package dbtest

import (
	"context"
	"crypto/rand"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	tclog "github.com/testcontainers/testcontainers-go/log"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/kzw200015/danfuse/backend/db"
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
	ctr           *postgres.PostgresContainer // 仅自启容器时非 nil
	dsn           string                      // 指向模板库，用于懒迁移
	admin         *pgxpool.Pool               // 连到维护库 postgres，用来建库、删库
	base          *pgxpool.Config             // 各测试库的连接配置，复制后换掉库名
	templateName  string
	runPrefix     string // 当前测试进程专属前缀，多包共用同一 PG 实例时避免库名冲突
	dropAfterTest bool   // 复用外部共享实例时逐测试删库，及时释放 tmpfs/磁盘空间
}

var (
	serverOnce sync.Once
	server     *serverState
	serverErr  error

	migrateOnce sync.Once
	migrateErr  error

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

func ensureTemplate(t testing.TB) *serverState {
	t.Helper()
	s := ensureServer(t)
	// 复用外部共享实例时模板库已由调用方迁好；仅自启容器需要懒迁移一次
	if s.ctr != nil {
		migrateOnce.Do(func() {
			migrateErr = migrateTemplate(context.Background(), s.dsn)
		})
		if migrateErr != nil {
			t.Fatalf("dbtest: %v", migrateErr)
		}
	}
	return s
}

func initServer() {
	ctx := context.Background()
	if dsn := os.Getenv(EnvPGDSN); dsn != "" {
		s, err := buildState(ctx, dsn, nil, true)
		if err != nil {
			serverErr = err
			return
		}
		server = s
		return
	}

	ctr, dsn, err := StartContainer(ctx, 0)
	if err != nil {
		serverErr = fmt.Errorf("数据库测试需要 Docker，启动 %s 容器失败：%w\n没有 Docker 时用 go test -short 跳过数据库测试。", image, err)
		return
	}

	s, err := buildState(ctx, dsn, ctr, false)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		serverErr = err
		return
	}
	server = s
}

func buildState(ctx context.Context, dsn string, ctr *postgres.PostgresContainer, dropAfterTest bool) (*serverState, error) {
	parsed, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse connection string: %w", err)
	}
	if parsed.ConnConfig.Database == "" || parsed.ConnConfig.Database == "postgres" {
		return nil, fmt.Errorf("connection string must specify a non-maintenance template database name")
	}
	// 与服务启动时一致：timestamptz 按 UTC 解码（见 database.ScanTimesInUTC）
	database.ScanTimesInUTC(parsed)

	cfg := parsed.Copy()
	cfg.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect maintenance database: %w", err)
	}
	return &serverState{
		ctr:           ctr,
		dsn:           dsn,
		admin:         admin,
		base:          parsed,
		templateName:  parsed.ConnConfig.Database,
		runPrefix:     strings.ToLower(rand.Text()[:8]),
		dropAfterTest: dropAfterTest,
	}, nil
}

// migrateTemplate 与服务启动走同一条路径执行迁移，完成后立即关闭连接：模板库上有连接时不能复制。
func migrateTemplate(ctx context.Context, dsn string) error {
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
	s := ensureTemplate(t)
	return createDatabase(t, s, " TEMPLATE "+pgx.Identifier{s.templateName}.Sanitize())
}

// createDatabase 按 options（CREATE DATABASE 的选项）新建一个库，返回连到它的连接配置。
// 自启容器在 TestMain 退出时整体销毁，不逐个 DROP DATABASE；复用外部共享实例时在 Cleanup 删库以回收空间。
func createDatabase(t testing.TB, s *serverState, options string) *pgxpool.Config {
	t.Helper()

	name := fmt.Sprintf("test_%s_%d", s.runPrefix, seq.Add(1))
	if _, err := s.admin.Exec(t.Context(), "CREATE DATABASE "+name+options); err != nil {
		t.Fatalf("dbtest: create database %s: %v", name, err)
	}
	if s.dropAfterTest {
		t.Cleanup(func() {
			// t.Context() 在 Cleanup 之前已被取消
			if _, err := s.admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
				t.Errorf("dbtest: drop database %s: %v", name, err)
			}
		})
	}

	cfg := s.base.Copy()
	cfg.ConnConfig.Database = name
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

// Migrator 迁移的测试用：一个没有执行过迁移的库，由测试自己按版本迁移。
type Migrator struct {
	Pool     *pgxpool.Pool // 连到这个库，测试结束时关闭
	provider *goose.Provider
}

// NewMigrator 新建一个空库（不从模板复制、也不触发模板库迁移），返回迁移它的 Migrator。-short 时跳过当前测试。
func NewMigrator(t testing.TB) *Migrator {
	t.Helper()
	if testing.Short() {
		t.Skip("数据库测试，-short 时跳过")
	}
	pool := Open(t, createDatabase(t, ensureServer(t), ""))

	migrations, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		t.Fatalf("dbtest: load migrations: %v", err)
	}
	// 关闭 provider 会关闭包装出的 *sql.DB，不会关闭底层的 pgxpool；要在关闭连接池之前，所以晚于 Open 登记
	provider, err := goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(pool), migrations)
	if err != nil {
		t.Fatalf("dbtest: create migration provider: %v", err)
	}
	t.Cleanup(func() {
		if err := provider.Close(); err != nil {
			t.Errorf("dbtest: close migration provider: %v", err)
		}
	})
	return &Migrator{Pool: pool, provider: provider}
}

// UpTo 执行到 version（含）为止还没执行的迁移；goose.MaxVersion 表示全部。
func (m *Migrator) UpTo(t testing.TB, version int64) {
	t.Helper()
	if _, err := m.provider.UpTo(t.Context(), version); err != nil {
		t.Fatalf("dbtest: migrate up to %d: %v", version, err)
	}
}

// DownTo 回退 version 之后的迁移，回到 version。
func (m *Migrator) DownTo(t testing.TB, version int64) {
	t.Helper()
	if _, err := m.provider.DownTo(t.Context(), version); err != nil {
		t.Fatalf("dbtest: migrate down to %d: %v", version, err)
	}
}
