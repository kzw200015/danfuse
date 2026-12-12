-- name: EpisodeExists :one
-- 创建绑定前确认这一集存在，拉取之前就能返回 404。
SELECT EXISTS (SELECT 1 FROM episodes WHERE id = $1);

-- name: RemoteBindingExists :one
-- 这一集是否已经绑定过这个远端弹幕源。只用于在拉取前省掉一次注定 409 的拉取，并发时以唯一约束为准。
SELECT EXISTS (
    SELECT 1
    FROM binding_remotes
    WHERE episode_id = @episode_id
      AND adapter = @adapter::text
      AND ref = @ref::jsonb
);

-- name: InsertBinding :one
-- 插入远端绑定主表行（贴链接建的或季绑定建出的）；建出时间由应用写入（与 binding_remotes.created_at 一致）。
INSERT INTO bindings (episode_id, kind, title, season_binding_id, created_at)
VALUES (@episode_id, 'remote', @title, sqlc.narg(season_binding_id)::bigint, @created_at)
RETURNING id;

-- name: InsertBindingRemote :execrows
-- 插入远端绑定子表行（首次建出即视为完成一次拉取，拉取时间与建出时间相同）；
-- 撞上同源唯一约束 (episode_id, adapter, ref) 时返回 0，由调用方立刻清理主表行并返回 ErrSourceBound。
INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at, created_at)
VALUES (@binding_id, @episode_id, 'remote', @adapter::text, @ref::jsonb, sqlc.narg(duration)::int, @created_at::timestamptz, @created_at::timestamptz, @created_at::timestamptz)
ON CONFLICT (episode_id, adapter, ref) DO NOTHING;

-- name: MarkBindingRemoteDead :exec
-- 重新拉取时弹幕源已不存在：标为失效。已保存的弹幕、计数、标题和时长都不动；
-- 这次拉取得到了确定的结果，拉取时间与上次尝试拉取的时间照常更新，由应用写入（同 RecordRemoteFetch）。
UPDATE binding_remotes
SET status             = 'dead',
    last_fetched_at    = sqlc.arg(fetched_at)::timestamptz,
    fetch_attempted_at = sqlc.arg(fetched_at)::timestamptz
WHERE binding_id = sqlc.arg(binding_id);

-- name: RecordRemoteFetchAttempt :exec
-- 拉取失败（弹幕源不存在之外的上游错误、限流）：只记下尝试拉取的时间，定时拉取等满一个间隔再试。
-- 单条语句，不锁绑定；绑定已被删除时什么都不做。
UPDATE binding_remotes
SET fetch_attempted_at = sqlc.arg(attempted_at)::timestamptz
WHERE binding_id = sqlc.arg(binding_id);

-- name: RecordRemoteFetch :exec
-- 一次拉取成功后更新弹幕源的信息：标题、时长用这次拉取的值覆盖，拉取成功即为 active。
-- 只更新拉取相关的列，不覆盖 offset；计数由 RecordDanmaku 维护。
WITH updated_binding AS (
    UPDATE bindings
    SET title = @title
    WHERE id = @binding_id
)
UPDATE binding_remotes
SET duration           = sqlc.narg(duration)::int,
    status             = 'active',
    last_fetched_at    = @fetched_at::timestamptz,
    fetch_attempted_at = @fetched_at::timestamptz
WHERE binding_id = @binding_id;

-- name: ListDueScheduledFetches :many
-- 定时拉取到期的绑定：直接通过 binding_remotes_created_at_idx 查询建出时间晚于 created_after、
-- 上次尝试拉取不晚于 due_before 的远端绑定，按上次尝试拉取的时间从早到晚。
-- id 不为空时只看这一个绑定：拉取它之前再确认一次仍然到期。
SELECT binding_id AS id, adapter
FROM binding_remotes
WHERE created_at > sqlc.arg(created_after)::timestamptz
  AND (fetch_attempted_at IS NULL OR fetch_attempted_at <= sqlc.arg(due_before)::timestamptz)
  AND (sqlc.narg(id)::bigint IS NULL OR binding_id = sqlc.narg(id)::bigint)
ORDER BY fetch_attempted_at NULLS FIRST, binding_id;
