package db

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/database"

	dbmigrations "github.com/kzw200015/danfuse/backend/db/migrations"
)

// Migrate 执行所有未应用的 goose 迁移（SQL 迁移嵌入在 Migrations 中，Go 数据迁移由 migrations.GoMigrations 注册）。
// 使用 goose 表锁保证多实例同时启动时只有一个实例执行迁移。
func Migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	migrations, err := fs.Sub(Migrations, "migrations")
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	return database.Migrate(ctx, pool, log, database.MigrateOptions{
		FS:           migrations,
		GoMigrations: dbmigrations.GoMigrations(),
	})
}
