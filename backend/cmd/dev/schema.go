package main

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgxpool"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	tclog "github.com/testcontainers/testcontainers-go/log"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

//go:embed schema.sql
var schemaQuery string

func cmdSchema(ctx context.Context) error {
	tclog.SetDefault(tclog.NewNoopLogger())

	ctr, dsn, err := dbtest.StartContainer(ctx, 0)
	if err != nil {
		return err
	}
	defer func() { terminateContainer("postgres", ctr) }()

	pool, err := database.Connect(ctx, config.Database{DSN: dsn}, slog.New(slog.DiscardHandler))
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool, slog.New(slog.DiscardHandler)); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	ddls, err := querySchemaDDL(ctx, pool)
	if err != nil {
		return fmt.Errorf("export schema ddl: %w", err)
	}

	const header = "-- 由 go run ./cmd/dev schema 根据 db/migrations 生成，不要手改。表结构以迁移为准，这里只用来查看。\n\n"
	content := header + strings.Join(ddls, "\n\n") + "\n"
	outPath := filepath.Join("db", "schema.sql")

	// 把导出的 DDL 执行到另一个空库，比对两边的 pg_dump，确认无遗漏后再落盘
	if _, err := pool.Exec(ctx, "CREATE DATABASE rebuilt"); err != nil {
		return fmt.Errorf("create rebuilt database: %w", err)
	}
	rebuiltCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse dsn: %w", err)
	}
	wantDB := rebuiltCfg.ConnConfig.Database
	rebuiltCfg.ConnConfig.Database = "rebuilt"
	rebuiltPool, err := pgxpool.NewWithConfig(ctx, rebuiltCfg)
	if err != nil {
		return fmt.Errorf("connect rebuilt database: %w", err)
	}
	defer rebuiltPool.Close()

	if _, err := rebuiltPool.Exec(ctx, content); err != nil {
		return fmt.Errorf("execute %s on rebuilt database: %w", outPath, err)
	}

	wantDump, err := pgDumpSchema(ctx, ctr, wantDB)
	if err != nil {
		return err
	}
	gotDump, err := pgDumpSchema(ctx, ctr, "rebuilt")
	if err != nil {
		return err
	}
	if diff := cmp.Diff(wantDump, gotDump); diff != "" {
		return fmt.Errorf("%s 与迁移建出的表结构不一致（-migrations +db/schema.sql），需要在 cmd/dev/schema.sql 里补上漏掉的部分:\n%s", outPath, diff)
	}

	if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	fmt.Println("wrote db/schema.sql")
	return nil
}

func querySchemaDDL(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, schemaQuery)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ddls []string
	for rows.Next() {
		var ddl string
		if err := rows.Scan(&ddl); err != nil {
			return nil, err
		}
		ddls = append(ddls, ddl)
	}
	return ddls, rows.Err()
}

func pgDumpSchema(ctx context.Context, ctr *postgres.PostgresContainer, dbName string) (string, error) {
	code, reader, err := ctr.Exec(ctx, []string{
		"pg_dump", "-U", "postgres", "-d", dbName,
		"--schema-only", "--no-owner", "--no-privileges",
		"-T", "public.goose_db_version",
		"-T", "public.goose_lock",
	}, tcexec.Multiplexed())
	if err != nil {
		return "", fmt.Errorf("pg_dump %s: %w", dbName, err)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return "", fmt.Errorf("read pg_dump %s: %w", dbName, err)
	}
	if code != 0 {
		return "", fmt.Errorf("pg_dump %s exited %d: %s", dbName, code, strings.TrimSpace(string(raw)))
	}

	// pg_dump 首尾的 \restrict 带每次随机的密钥，比对前去掉
	var lines []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.HasPrefix(line, `\restrict `) || strings.HasPrefix(line, `\unrestrict `) {
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}
