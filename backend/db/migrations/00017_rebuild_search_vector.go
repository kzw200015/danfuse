package migrations

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"

	"github.com/kzw200015/danfuse/backend/internal/fulltext"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

// GoMigrations 返回所有需要随 SQL 迁移按版本号一起执行的 Go 数据迁移。
func GoMigrations() []*goose.Migration {
	return []*goose.Migration{
		goose.NewGoMigration(
			17,
			&goose.GoFunc{RunTx: rebuildSearchVectorUp},
			&goose.GoFunc{RunTx: func(context.Context, *sql.Tx) error { return nil }},
		),
	}
}

// rebuildSearchVectorUp 在引入简繁字形归一后重算所有季的搜索列（seasons.search_vector）。
func rebuildSearchVectorUp(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `
SELECT s.id, sr.type, sr.title, COALESCE(sr.original_title, ''), s.number, COALESCE(s.title, '')
FROM seasons s
JOIN series sr ON sr.id = s.series_id
ORDER BY s.id`)
	if err != nil {
		return fmt.Errorf("list seasons for search_vector rebuild: %w", err)
	}
	defer func() { _ = rows.Close() }()
	type row struct {
		id            int64
		seriesType    string
		seriesTitle   string
		originalTitle string
		number        int
		seasonTitle   string
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.seriesType, &r.seriesTitle, &r.originalTitle, &r.number, &r.seasonTitle); err != nil {
			return fmt.Errorf("scan season for search_vector rebuild: %w", err)
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate seasons for search_vector rebuild: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close season rows: %w", err)
	}

	for _, r := range all {
		vec := fulltext.SearchVector(naming.SeriesType(r.seriesType), r.seriesTitle, r.originalTitle, r.number, r.seasonTitle)
		if _, err := tx.ExecContext(ctx, `
UPDATE seasons
SET search_vector = $1::tsvector
WHERE id = $2 AND search_vector IS DISTINCT FROM $1::tsvector`, vec, r.id); err != nil {
			return fmt.Errorf("update search_vector for season %d: %w", r.id, err)
		}
	}
	return nil
}
