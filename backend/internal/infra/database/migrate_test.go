package database_test

import (
	"testing"

	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/database/dbtest"
)

// TestRebuildSearchVectorMigration 验证 00017 Go 数据迁移能重算已有季的 seasons.search_vector，使繁体剧可被简体检索命中。
func TestRebuildSearchVectorMigration(t *testing.T) {
	t.Parallel()
	pool := dbtest.Pool(t)
	ctx := t.Context()

	// 插入一条未归一化的繁体剧，并将 goose 版本回退到 16 以重放 00017 迁移
	var seriesID, seasonID int64
	if err := pool.QueryRow(ctx, `INSERT INTO series (type, title) VALUES ('tv', '進擊的巨人') RETURNING id`).Scan(&seriesID); err != nil {
		t.Fatalf("seed series: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO seasons (series_id, number, search_vector) VALUES ($1, 1, to_tsvector('simple', '進擊')) RETURNING id`, seriesID).Scan(&seasonID); err != nil {
		t.Fatalf("seed stale search_vector: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM goose_db_version WHERE version_id >= 17`); err != nil {
		t.Fatalf("rewind goose version: %v", err)
	}

	if err := database.Migrate(ctx, pool, discard); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	var matched bool
	if err := pool.QueryRow(ctx, `SELECT search_vector @@ to_tsquery('simple', '进击') FROM seasons WHERE id = $1`, seasonID).Scan(&matched); err != nil {
		t.Fatalf("query rebuilt search_vector: %v", err)
	}
	if !matched {
		t.Errorf("00017 迁移重算后应支持简体查询 '进击' 命中繁体标题「進擊的巨人」")
	}
}
