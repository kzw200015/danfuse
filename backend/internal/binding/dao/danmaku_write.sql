-- name: InsertDanmaku :execrows
-- 写入一批弹幕，六个等长的数组按下标一一对应（SELECT 列表里的多个 unnest 同步展开）。
-- 按主键 (binding_id, platform, source_id) 去重：已有的、以及同一批里重复的都跳过，返回实际插入的条数。
INSERT INTO danmaku (binding_id, platform, source_id, time_ms, mode, color, text)
SELECT @binding_id::bigint,
       unnest(@platforms::text[]),
       unnest(@source_ids::text[]),
       unnest(@time_ms::int[]),
       unnest(@modes::smallint[]),
       unnest(@colors::int[]),
       unnest(@texts::text[])
ON CONFLICT DO NOTHING;

-- name: DeleteDanmaku :exec
-- 清空后重新拉取：在写入这次结果的同一个事务里，先删掉这个绑定的全部弹幕。
DELETE FROM danmaku
WHERE binding_id = $1;

-- name: RecordDanmaku :one
-- 写入弹幕之后更新绑定的计数（拉取、追加文件、重新解析共用）：
-- 追加时仅有新增才增加版本，替换时重置计数且始终增加版本。
-- 同一来源 ID 的时间可能变化，跳过的重复弹幕不参与最晚时间计算；通过 (binding_id, time_ms) 取实际落库的最大值。
UPDATE bindings
SET danmaku_count   = CASE WHEN @replace::boolean THEN 0 ELSE danmaku_count END + @added::int,
    content_version = content_version + (@replace::boolean OR @added::int > 0)::int,
    max_time_ms     = GREATEST(0, (SELECT max(d.time_ms) FROM danmaku d WHERE d.binding_id = @id))
WHERE id = @id
RETURNING *;
