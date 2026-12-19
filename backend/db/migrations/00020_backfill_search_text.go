package migrations

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
)

// backfillSearchTextUp 在 00019 切换为 pg_trgm 规范化文本列后，单语句批量回填已有 series 和 seasons 的搜索文本列。
func backfillSearchTextUp(ctx context.Context, tx *sql.Tx) error {
	if err := backfillSeriesSearchText(ctx, tx); err != nil {
		return err
	}
	return backfillSeasonsSearchText(ctx, tx)
}

func backfillSeriesSearchText(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, title, COALESCE(original_title, '') FROM series`)
	if err != nil {
		return fmt.Errorf("list series for search_text backfill: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var (
		ids      []int64
		titles   []string
		origs    []string
		id       int64
		titleRaw string
		origRaw  string
	)
	for rows.Next() {
		if err := rows.Scan(&id, &titleRaw, &origRaw); err != nil {
			return fmt.Errorf("scan series for search_text backfill: %w", err)
		}
		ids = append(ids, id)
		titles = append(titles, catalog.SearchTextWords(titleRaw))
		origs = append(origs, catalog.SearchTextWords(origRaw))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate series for search_text backfill: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close series rows: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE series s
SET search_title          = u.search_title,
    search_original_title = u.search_original_title
FROM (
    SELECT unnest($1::bigint[]) AS id,
           unnest($2::text[])   AS search_title,
           unnest($3::text[])   AS search_original_title
) u
WHERE s.id = u.id
  AND (s.search_title IS DISTINCT FROM u.search_title
    OR s.search_original_title IS DISTINCT FROM u.search_original_title)`, ids, titles, origs); err != nil {
		return fmt.Errorf("batch update series search_text: %w", err)
	}
	return nil
}

func backfillSeasonsSearchText(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `
SELECT id, COALESCE(title, '')
FROM seasons
WHERE (title IS NOT NULL AND title <> '') OR search_title <> ''`)
	if err != nil {
		return fmt.Errorf("list seasons for search_text backfill: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var (
		ids      []int64
		titles   []string
		id       int64
		titleRaw string
	)
	for rows.Next() {
		if err := rows.Scan(&id, &titleRaw); err != nil {
			return fmt.Errorf("scan seasons for search_text backfill: %w", err)
		}
		ids = append(ids, id)
		titles = append(titles, catalog.SearchTextWords(titleRaw))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate seasons for search_text backfill: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close season rows: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE seasons se
SET search_title = u.search_title
FROM (
    SELECT unnest($1::bigint[]) AS id,
           unnest($2::text[])   AS search_title
) u
WHERE se.id = u.id
  AND se.search_title IS DISTINCT FROM u.search_title`, ids, titles); err != nil {
		return fmt.Errorf("batch update seasons search_text: %w", err)
	}
	return nil
}
