package testenv

import (
	"context"
	"crypto/sha256"
	"path"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
)

// InsertCollectionSeasonBinding 直接写入一个合集的季绑定（season_bindings + season_binding_collections）：
// 适配器 fake，合集 ref 为 {"list":"<name>"}，链接 list/<name>，标题为"合集 <name>"，默认的集号规则，
// 合集第 from 集为本地第 to 集，追更开着。返回季绑定 ID。
func InsertCollectionSeasonBinding(t testing.TB, pool *pgxpool.Pool, seasonID int64, name string, from, to int) int64 {
	t.Helper()
	var id int64
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `
			INSERT INTO season_bindings (season_id, kind, title, mapping_from, mapping_to, episode_patterns)
			VALUES ($1, 'collection', '合集 ' || $2, $3, $4, $5)
			RETURNING id`, seasonID, name, from, to, seasonbinding.DefaultEpisodeRule().Patterns()).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `
			INSERT INTO season_binding_collections (season_binding_id, kind, adapter, ref, link, numbered_by_rule)
			VALUES ($1, 'collection', 'fake', jsonb_build_object('list', $2::text), 'list/' || $2, false)`,
			id, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// FolderEntry 文件夹的季绑定里的一个条目：名称（不带文件夹名）和它的弹幕文件。
type FolderEntry struct {
	Label string
	Files []danmakufile.File
}

// InsertFolderSeasonBinding 直接写入一个文件夹的季绑定（标题为文件夹名 title）、file_sets / file_set_files（uploaded_at = NULL）
// 与 season_binding_folder_entries，默认的集号规则，第 from 集为本地第 to 集；不建槽位绑定。
// 返回季绑定的 ID 和各条目关联的 file_set_id（与 entries 一一对应）。
func InsertFolderSeasonBinding(t testing.TB, pool *pgxpool.Pool, seasonID int64, title string, from, to int, entries ...FolderEntry) (int64, []int64) {
	t.Helper()
	var id int64
	fileSetIDs := make([]int64, len(entries))
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		ctx := context.Background()
		if err := tx.QueryRow(ctx, `
			INSERT INTO season_bindings (season_id, kind, title, mapping_from, mapping_to, episode_patterns)
			VALUES ($1, 'folder', $2, $3, $4, $5)
			RETURNING id`, seasonID, title, from, to, seasonbinding.DefaultEpisodeRule().Patterns()).Scan(&id); err != nil {
			return err
		}
		for i, e := range entries {
			if len(e.Files) == 0 {
				t.Fatalf("InsertFolderSeasonBinding: entry %q has no files", e.Label)
			}
			var fsID int64
			if err := tx.QueryRow(ctx, `INSERT INTO file_sets (file_count) VALUES (0) RETURNING id`).Scan(&fsID); err != nil {
				return err
			}
			var fileCount int
			for _, f := range e.Files {
				sum := sha256.Sum256(f.Data)
				tag, err := tx.Exec(ctx, `
					INSERT INTO file_set_files (file_set_id, name, sha256, size, content, uploaded_at)
					VALUES ($1, $2, $3, $4, $5, NULL)
					ON CONFLICT (file_set_id, sha256) DO NOTHING`,
					fsID, path.Base(f.Name), sum[:], len(f.Data), f.Data)
				if err != nil {
					return err
				}
				fileCount += int(tag.RowsAffected())
			}
			if _, err := tx.Exec(ctx, `UPDATE file_sets SET file_count = $2 WHERE id = $1`, fsID, fileCount); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO season_binding_folder_entries (season_binding_id, kind, label, "position", file_set_id)
				VALUES ($1, 'folder', $2, $3, $4)`,
				id, e.Label, i+1, fsID); err != nil {
				return err
			}
			fileSetIDs[i] = fsID
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id, fileSetIDs
}

// InTx 在一个事务里执行 f（例如调用 binding.Service 的 XxxInTx），返回 f 的错误或提交的错误。
func InTx(t testing.TB, pool *pgxpool.Pool, f func(tx pgx.Tx) error) error {
	t.Helper()
	return pgx.BeginFunc(t.Context(), pool, f)
}
