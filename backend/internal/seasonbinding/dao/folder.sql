-- name: ListSeasonBindingEntries :many
-- 文件夹的季绑定保存的条目（不含文件），按位置排列。
SELECT id, label, "position", file_set_id
FROM season_binding_folder_entries
WHERE season_binding_id = $1
ORDER BY "position";

-- name: InsertFolderSeasonBinding :one
-- 文件夹的季绑定，标题为文件夹名。
INSERT INTO season_bindings (season_id, kind, title, mapping_from, mapping_to, episode_patterns)
VALUES (@season_id, 'folder', @title, @mapping_from::int, @mapping_to::int, @episode_patterns::text[])
RETURNING *;

-- name: UpdateFolderSeasonBinding :one
-- 保存文件夹的季绑定的表单：标题（换文件夹时为新的文件夹名）、集号规则、集号对应。返回更新后的季绑定。
UPDATE season_bindings
SET title            = @title,
    mapping_from     = @mapping_from::int,
    mapping_to       = @mapping_to::int,
    episode_patterns = @episode_patterns::text[]
WHERE id = @id
RETURNING *;

-- name: ListSeasonBindingEntryHashes :many
-- 文件夹的季绑定的各条目的文件哈希集合（按字节序拼接，file_set_files 已有 (file_set_id, sha256) 唯一约束），
-- 换文件夹时按"名称 + 文件哈希集合"对上保存的条目。
SELECT fe.id AS entry_id,
       string_agg(fsf.sha256, ''::bytea ORDER BY fsf.sha256)::bytea AS hashes
FROM file_set_files fsf
JOIN season_binding_folder_entries fe ON fe.file_set_id = fsf.file_set_id
WHERE fe.season_binding_id = $1
GROUP BY fe.id;

-- name: InsertSeasonBindingEntries :exec
-- 文件夹的条目，名称不带文件夹名，各数组按下标一一对应。
-- file_set_id 由调用方事先通过 binding.Service.CreateFileSetInTx 建好。
INSERT INTO season_binding_folder_entries (season_binding_id, kind, label, "position", file_set_id)
SELECT @season_binding_id::bigint,
       'folder',
       unnest(@labels::text[]),
       unnest(@positions::int[]),
       unnest(@file_set_ids::bigint[]);

-- name: SetSeasonBindingEntryPositions :exec
-- 换文件夹时沿用的条目，位置改为在新文件夹里的，两个数组按下标一一对应。
UPDATE season_binding_folder_entries fe
SET "position" = p."position"
FROM (SELECT unnest(@ids::bigint[]) AS id, unnest(@positions::int[]) AS "position") AS p
WHERE fe.id = p.id;

-- name: DeleteSeasonBindingEntries :many
-- 换文件夹时删掉没对上的条目；它们建出的绑定由调用方事先删掉（DeleteSlotsInTx），孤儿 file_set 由调用方在删条目后调用 ReclaimOrphanFileSetsInTx 回收。
DELETE FROM season_binding_folder_entries
WHERE id = ANY (@ids::bigint[])
RETURNING file_set_id;

-- name: ListSeasonBindingEntryFiles :many
-- 一组文件集的弹幕文件连同内容，按文件集、加入的顺序，建出文件绑定时解析。
SELECT file_set_id, name, content
FROM file_set_files
WHERE file_set_id = ANY (@file_set_ids::bigint[])
ORDER BY file_set_id, id;
