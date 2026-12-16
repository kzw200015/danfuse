-- name: InsertFileSet :one
-- 创建一个空文件集，file_count 随后在同一个事务里随文件插入按实际新增份数累加。
INSERT INTO file_sets (file_count, created_at)
VALUES (0, @created_at)
RETURNING id;

-- name: InsertFileSetFile :execrows
-- 往文件集里加入一份弹幕文件。同一个文件集里已有内容相同的文件时什么都不做，返回 0。
INSERT INTO file_set_files (file_set_id, name, sha256, size, content, uploaded_at)
VALUES (@file_set_id, @name, @sha256, @size, @content, sqlc.narg(uploaded_at)::timestamptz)
ON CONFLICT (file_set_id, sha256) DO NOTHING;

-- name: AddFileSetFileCount :exec
-- 把新加入的份数计入 file_sets.file_count，与文件在同一个事务里。
UPDATE file_sets
SET file_count = file_count + @files::int
WHERE id = @id;

-- name: DeleteFileSets :exec
-- 批量删除文件集（file_set_files 随外键级联删除）。
DELETE FROM file_sets
WHERE id = ANY(@ids::bigint[]);

-- name: InsertFileBinding :one
-- 插入用弹幕文件建出的绑定（单集上传或季绑定文件夹槽位），随后写入 binding_file_sources 与弹幕。
INSERT INTO bindings (episode_id, kind, title, "offset", season_binding_id)
VALUES (@episode_id, 'file', @title, @binding_offset::double precision, sqlc.narg(season_binding_id)::bigint)
RETURNING id;

-- name: DeleteFileSetFile :execrows
-- 从文件集中删除指定的一份弹幕文件（调用方先加锁并校验非最后一份）。
DELETE FROM file_set_files
WHERE file_set_id = @file_set_id
  AND id = @id;

-- name: InsertBindingFileSource :exec
-- 建立文件绑定与文件集的关联。
INSERT INTO binding_file_sources (binding_id, kind, file_set_id)
VALUES (@binding_id, 'file', @file_set_id);

-- name: ListFileSetFiles :many
-- 文件集里的弹幕文件，不含内容，按加入的顺序排列。
SELECT id, name, size, uploaded_at
FROM file_set_files
WHERE file_set_id = $1
ORDER BY id;

-- name: GetFileSetFileContent :one
-- 重新解析时逐份读出文件内容，不一次读进全部文件。
SELECT content
FROM file_set_files
WHERE id = $1;
