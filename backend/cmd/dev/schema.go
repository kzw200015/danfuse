package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	tclog "github.com/testcontainers/testcontainers-go/log"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

func cmdSchema(ctx context.Context) error {
	tclog.SetDefault(tclog.NewNoopLogger())

	ctr, dsn, err := dbtest.StartContainer(ctx, 0)
	if err != nil {
		return err
	}
	defer terminatePostgres(ctr)

	if err := dbtest.MigrateTemplate(ctx, dsn); err != nil {
		return err
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse dsn: %w", err)
	}
	dump, err := pgDumpSchema(ctx, ctr, cfg.ConnConfig.Database)
	if err != nil {
		return err
	}

	const header = "-- 由 go run ./cmd/dev schema 根据 db/migrations 生成，不要手改。表结构以迁移为准，这里只用来查看。\n\n"
	outPath := filepath.Join("db", "schema.sql")
	if err := os.WriteFile(outPath, []byte(header+dump), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	fmt.Println("wrote db/schema.sql")
	return nil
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

	// 去掉 pg_dump 每次随机的 \restrict/\unrestrict、会话 SET、search_path 设定与冗余注释，保留纯 DDL
	var lines []string
	prevBlank := true
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, `\restrict `) ||
			strings.HasPrefix(trimmed, `\unrestrict `) ||
			strings.HasPrefix(trimmed, "--") ||
			strings.HasPrefix(trimmed, "SET ") ||
			strings.HasPrefix(trimmed, "SELECT pg_catalog.set_config(") {
			continue
		}
		if trimmed == "" {
			if prevBlank {
				continue
			}
			prevBlank = true
			lines = append(lines, "")
			continue
		}
		prevBlank = false
		lines = append(lines, line)
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n") + "\n", nil
}
