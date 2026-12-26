package db_test

import (
	"bytes"
	"io/fs"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/kzw200015/gokit/database/dbtest"

	"github.com/kzw200015/danfuse/backend/db"
	dbmigrations "github.com/kzw200015/danfuse/backend/db/migrations"
	"github.com/kzw200015/danfuse/backend/internal/testpg"
)

var (
	testDB  = dbtest.New(testpg.Config)
	discard = slog.New(slog.DiscardHandler)
)

func TestMain(m *testing.M) {
	testDB.Main(m)
}

func newMigrationProvider(t *testing.T, pool *pgxpool.Pool) *goose.Provider {
	t.Helper()
	migrationsFS, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	provider, err := goose.NewProvider(
		goose.DialectPostgres,
		sqlDB,
		migrationsFS,
		goose.WithAllowOutofOrder(true),
		goose.WithGoMigrations(dbmigrations.GoMigrations()...),
	)
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("create provider: %v", err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	return provider
}

// TestPgTrgmSearchMigration 验证 00019 + 00020 迁移能启用 pg_trgm、删除 search_vector、新增规范化搜索列并回填存量数据，且支持回滚再升级。
func TestPgTrgmSearchMigration(t *testing.T) {
	t.Parallel()
	pool := testDB.Pool(t)
	ctx := t.Context()
	provider := newMigrationProvider(t, pool)

	// 先回滚到 18，按旧表结构写入繁体剧与季标题，再升级触发 00019 + 00020 回填
	if _, err := provider.DownTo(ctx, 18); err != nil {
		t.Fatalf("DownTo(18): %v", err)
	}
	var seriesID, seasonID int64
	if err := pool.QueryRow(ctx, `INSERT INTO series (type, title, original_title) VALUES ('tv', '進擊的巨人', '剣と桜') RETURNING id`).Scan(&seriesID); err != nil {
		t.Fatalf("seed v18 series: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO seasons (series_id, number, title) VALUES ($1, 1, '歸航篇') RETURNING id`, seriesID).Scan(&seasonID); err != nil {
		t.Fatalf("seed v18 season: %v", err)
	}

	if err := db.Migrate(ctx, pool, discard); err != nil {
		t.Fatalf("Migrate to latest: %v", err)
	}

	var searchTitle, searchOrig, seasonSearchTitle string
	if err := pool.QueryRow(ctx, `SELECT search_title, search_original_title FROM series WHERE id = $1`, seriesID).
		Scan(&searchTitle, &searchOrig); err != nil {
		t.Fatalf("read backfilled series search columns: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT search_title FROM seasons WHERE id = $1`, seasonID).Scan(&seasonSearchTitle); err != nil {
		t.Fatalf("read backfilled season search_title: %v", err)
	}
	if searchTitle != "进击的巨人" || searchOrig != "剑と樱" || seasonSearchTitle != "归航篇" {
		t.Errorf("backfilled = (%q, %q, %q), want (进击的巨人, 剑と樱, 归航篇)",
			searchTitle, searchOrig, seasonSearchTitle)
	}

	// 验证 pg_trgm 扩展与表达式索引可用
	var sim float32
	if err := pool.QueryRow(ctx, `SELECT similarity('进击的巨人', replace(search_title, ' ', '')) FROM series WHERE id = $1`, seriesID).Scan(&sim); err != nil {
		t.Fatalf("query pg_trgm similarity: %v", err)
	}
	if sim < 0.99 {
		t.Errorf("pg_trgm similarity = %v, want 1.0", sim)
	}
}

// TestTightenSchemaAndInlinePostersMigration 验证 00018 迁移能无损回填内联海报、偏移毫秒、清理存量脏数据，并支持 Down 回滚再 Up。
func TestTightenSchemaAndInlinePostersMigration(t *testing.T) {
	t.Parallel()
	pool := testDB.Pool(t)
	ctx := t.Context()
	provider := newMigrationProvider(t, pool)

	// 先回滚到 17，按旧表结构写入真实数据（含残留多条 running、空串 link、无图 poster_tag、.0005 秒偏移）
	if _, err := provider.DownTo(ctx, 17); err != nil {
		t.Fatalf("DownTo(17): %v", err)
	}
	posterBytes := []byte("poster-v18-bytes")
	if _, err := pool.Exec(ctx, `INSERT INTO images (content_type, data, sha256) VALUES ('image/jpeg', $1, sha256($1))`, posterBytes); err != nil {
		t.Fatalf("seed v17 image: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO series (type, title, poster_image_id, poster_tag) VALUES
			('tv', '星海旅人', 1, 'tag-1'),
			('movie', '无图残留标记', NULL, 'stale-tag');
		INSERT INTO seasons (series_id, number) VALUES (1, 1);
		INSERT INTO episodes (season_id, number) VALUES (1, 1);
		INSERT INTO season_bindings (season_id, kind, title, mapping_from, mapping_to, episode_patterns, default_offset)
			VALUES (1, 'collection', '合集', 1, 1, ARRAY['EP(\d+)'], 2.5);
		INSERT INTO season_binding_collections (season_binding_id, kind, adapter, ref, link, numbered_by_rule)
			VALUES (1, 'collection', 'bilibili', '{"id": 1}', '', false);
		INSERT INTO bindings (episode_id, kind, title, "offset") VALUES
			(1, 'remote', '弹幕源', -1.25),
			(1, 'remote', '半毫秒舍入', 0.0005);
		INSERT INTO file_sets (file_count) VALUES (1);
		INSERT INTO file_set_files (file_set_id, name, sha256, size, content)
			VALUES (1, 'a.xml', sha256('<i></i>'::bytea), 7, '<i></i>'::bytea);
		INSERT INTO sync_runs (trigger, status) VALUES
			('manual', 'running'),
			('schedule', 'running');
	`); err != nil {
		t.Fatalf("seed v17 data: %v", err)
	}

	// 升回 18，校验海报内联、残留脏数据清理及偏移毫秒换算（numeric 舍入与 Go math.Round 对齐）
	if err := db.Migrate(ctx, pool, discard); err != nil {
		t.Fatalf("Migrate up to 18: %v", err)
	}
	var contentType, tag, clearedTag string
	var data []byte
	if err := pool.QueryRow(ctx, `SELECT poster_content_type, poster_data, poster_tag FROM series WHERE id = 1`).Scan(&contentType, &data, &tag); err != nil {
		t.Fatalf("read inlined poster: %v", err)
	}
	if contentType != "image/jpeg" || !bytes.Equal(data, posterBytes) || tag != "tag-1" {
		t.Errorf("inlined poster = (%q, %q, %q), want (image/jpeg, %q, tag-1)", contentType, data, tag, posterBytes)
	}
	if err := pool.QueryRow(ctx, `SELECT poster_tag FROM series WHERE id = 2`).Scan(&clearedTag); err != nil {
		t.Fatalf("read cleared poster_tag: %v", err)
	}
	if clearedTag != "" {
		t.Errorf("无图剧残留 poster_tag = %q, want empty", clearedTag)
	}
	var link *string
	if err := pool.QueryRow(ctx, `SELECT link FROM season_binding_collections WHERE season_binding_id = 1`).Scan(&link); err != nil {
		t.Fatalf("read link: %v", err)
	}
	if link != nil {
		t.Errorf("空串 link 迁移后应为 NULL，got %q", *link)
	}
	var run1Status, run2Status string
	if err := pool.QueryRow(ctx, `SELECT status FROM sync_runs WHERE id = 1`).Scan(&run1Status); err != nil {
		t.Fatalf("read sync_run 1: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM sync_runs WHERE id = 2`).Scan(&run2Status); err != nil {
		t.Fatalf("read sync_run 2: %v", err)
	}
	if run1Status != "interrupted" || run2Status != "running" {
		t.Errorf("sync_runs statuses = (%q, %q), want (interrupted, running)", run1Status, run2Status)
	}
	var bindingOffsetMs, halfMs, sbDefaultOffsetMs int32
	if err := pool.QueryRow(ctx, `SELECT offset_ms FROM bindings WHERE id = 1`).Scan(&bindingOffsetMs); err != nil {
		t.Fatalf("read offset_ms 1: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT offset_ms FROM bindings WHERE id = 2`).Scan(&halfMs); err != nil {
		t.Fatalf("read offset_ms 2: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT default_offset_ms FROM season_bindings WHERE id = 1`).Scan(&sbDefaultOffsetMs); err != nil {
		t.Fatalf("read default_offset_ms: %v", err)
	}
	if bindingOffsetMs != -1250 || halfMs != 1 || sbDefaultOffsetMs != 2500 {
		t.Errorf("offsets = (%d, %d, %d), want (-1250, 1, 2500)", bindingOffsetMs, halfMs, sbDefaultOffsetMs)
	}

	// 验证新约束生效：非法 danmaku mode 应被拦截
	if _, err := pool.Exec(ctx, `INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text) VALUES (1, '', 'x', 0, 9, 0, 'bad')`); err == nil {
		t.Errorf("expected danmaku_mode_check violation for mode=9")
	}

	// 再回滚到 17 并验证数据还原无损
	if _, err := provider.DownTo(ctx, 17); err != nil {
		t.Fatalf("second DownTo(17): %v", err)
	}
	var restoredData []byte
	var restoredOffset float64
	var restoredFileCount int32
	if err := pool.QueryRow(ctx, `SELECT i.data FROM series s JOIN images i ON i.id = s.poster_image_id WHERE s.id = 1`).Scan(&restoredData); err != nil {
		t.Fatalf("read restored image: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT "offset" FROM bindings WHERE id = 1`).Scan(&restoredOffset); err != nil {
		t.Fatalf("read restored offset: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT file_count FROM file_sets WHERE id = 1`).Scan(&restoredFileCount); err != nil {
		t.Fatalf("read restored file_count: %v", err)
	}
	if !bytes.Equal(restoredData, posterBytes) || restoredOffset != -1.25 || restoredFileCount != 1 {
		t.Errorf("restored = (%q, %v, %d), want (%q, -1.25, 1)", restoredData, restoredOffset, restoredFileCount, posterBytes)
	}

	// 最后重新升回 18，保持库处于最新状态
	if err := db.Migrate(ctx, pool, discard); err != nil {
		t.Fatalf("final Migrate: %v", err)
	}
}

// TestMigrateAllowsOutOfOrder 验证库里已有更高时间戳版本时，早于该版本的未执行迁移仍会被补跑（并行分支合并场景）。
func TestMigrateAllowsOutOfOrder(t *testing.T) {
	t.Parallel()
	pool := testDB.Pool(t)
	ctx := t.Context()
	provider := newMigrationProvider(t, pool)

	if _, err := provider.DownTo(ctx, 21); err != nil {
		t.Fatalf("DownTo(21): %v", err)
	}
	const futureVersion int64 = 99991231235959
	if _, err := pool.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)`, futureVersion); err != nil {
		t.Fatalf("seed future migration version: %v", err)
	}

	if err := db.Migrate(ctx, pool, discard); err != nil {
		t.Fatalf("Migrate with out-of-order pending migration: %v", err)
	}

	var applied bool
	if err := pool.QueryRow(ctx, `SELECT is_applied FROM goose_db_version WHERE version_id = 22`).Scan(&applied); err != nil {
		t.Fatalf("query version 22 status: %v", err)
	}
	if !applied {
		t.Errorf("version 22 is_applied = false, want true")
	}
}
