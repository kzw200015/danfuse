package migrations

import (
	"context"
	"database/sql"

	"github.com/pressly/goose/v3"
)

// GoMigrations 返回所有需要随 SQL 迁移按版本号一起执行的 Go 数据迁移。
//   - 00017 原用于重算 seasons.search_vector；00019 已删除该列并切换为 pg_trgm 规范化文本列，
//     保留 17 号版本占位为空操作以维持历史数据库升级序列连续。
//   - 00020 为存量 series 和 seasons 回填规范化搜索文本列（见 00020_backfill_search_text.go）。
func GoMigrations() []*goose.Migration {
	noop := &goose.GoFunc{RunTx: func(context.Context, *sql.Tx) error { return nil }}
	return []*goose.Migration{
		goose.NewGoMigration(17, noop, noop),
		goose.NewGoMigration(
			20,
			&goose.GoFunc{RunTx: backfillSearchTextUp},
			noop,
		),
	}
}
