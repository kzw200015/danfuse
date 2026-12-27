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
-- 插入远端绑定主表行（贴链接建的或季绑定建出的）；建出时间由应用写入，供定时拉取按窗口扫描。
INSERT INTO bindings (episode_id, kind, title, offset_ms, season_binding_id, created_at)
VALUES (@episode_id, 'remote', @title, @offset_ms::int, sqlc.narg(season_binding_id)::bigint, @created_at)
RETURNING id;

-- name: InsertBindingRemote :execrows
-- 插入远端绑定子表行（首次建出即视为完成一次拉取，拉取时间与建出时间相同）；
-- 撞上同源唯一约束 (episode_id, adapter, ref) 时返回 0，由调用方立刻清理主表行并返回 ErrSourceBound。
INSERT INTO binding_remotes (binding_id, episode_id, kind, adapter, ref, duration, last_fetched_at, fetch_attempted_at)
VALUES (@binding_id, @episode_id, 'remote', @adapter::text, @ref::jsonb, sqlc.narg(duration)::int, @fetched_at::timestamptz, @fetched_at::timestamptz)
ON CONFLICT (episode_id, adapter, ref) DO NOTHING;

-- name: MarkBindingRemoteDead :execrows
-- 重新拉取时弹幕源已不存在：标为失效，记录失败原因并清除限流退避。已保存的弹幕、计数、标题和时长都不动；
-- 定时拉取触发失效时递增连续空拉计数以防 60 天窗口内持续空转，手动重拉仍可随时恢复。
UPDATE binding_remotes
SET status                    = 'dead',
    last_error                = sqlc.narg(error)::text,
    retry_after               = NULL,
    consecutive_empty_fetches = CASE WHEN @scheduled::boolean THEN consecutive_empty_fetches + 1 ELSE consecutive_empty_fetches END,
    last_fetched_at           = sqlc.arg(fetched_at)::timestamptz,
    fetch_attempted_at        = sqlc.arg(fetched_at)::timestamptz
WHERE binding_id = sqlc.arg(binding_id);

-- name: RecordRemoteFetchAttempt :exec
-- 拉取失败（弹幕源不存在与限流之外的上游错误）：记录尝试拉取时间与失败原因，并清除残留的限流短退避；
-- 不递增连续无新增计数。单条语句，不锁绑定；绑定已被删除时什么都不做。
UPDATE binding_remotes
SET fetch_attempted_at = sqlc.arg(attempted_at)::timestamptz,
    last_error         = sqlc.narg(error)::text,
    retry_after        = NULL
WHERE binding_id = sqlc.arg(binding_id);

-- name: RecordRemoteFetchRateLimited :exec
-- 拉取遇平台限流：仅写入失败原因与短退避截止时间 retry_after，不覆盖 fetch_attempted_at，
-- 避免污染常规拉取尝试历史展示，也不递增连续无新增计数。
UPDATE binding_remotes
SET last_error  = sqlc.narg(error)::text,
    retry_after = sqlc.arg(retry_after)::timestamptz
WHERE binding_id = sqlc.arg(binding_id);

-- name: RecordRemoteFetch :exec
-- 一次拉取成功后更新弹幕源的信息与连续无新增计数：标题、时长用这次拉取的值覆盖，拉取成功即为 active 并清除 last_error 与 retry_after；
-- 有新增弹幕时连续无新增计数归零，定时拉取无新增时递增 1。只更新拉取相关的列，不覆盖 offset；计数由 RecordDanmaku 维护。
WITH updated_binding AS (
    UPDATE bindings
    SET title = @title
    WHERE id = @binding_id
)
UPDATE binding_remotes
SET duration                  = sqlc.narg(duration)::int,
    status                    = 'active',
    last_error                = NULL,
    retry_after               = NULL,
    consecutive_empty_fetches = CASE
                                    WHEN @added::bigint > 0 THEN 0
                                    WHEN @scheduled::boolean THEN consecutive_empty_fetches + 1
                                    ELSE consecutive_empty_fetches
                                END,
    last_fetched_at           = @fetched_at::timestamptz,
    fetch_attempted_at        = @fetched_at::timestamptz
WHERE binding_id = @binding_id;

-- name: ListDueScheduledFetches :many
-- 定时拉取到期的绑定：经 bindings_remote_created_at_idx 查出建出时间在窗口内的远端绑定，
-- 跳过连续无新增已达收敛阈值（3 次）的绑定；
-- 到期条件分为限流短退避到期（retry_after <= now）或按绑定年龄 4 段阶梯间隔（1x/2x/4x/8x）到期。
-- id 不为空时只看这一个绑定：拉取它之前再确认一次仍然到期。
SELECT br.binding_id AS id, br.adapter
FROM bindings b
JOIN binding_remotes br ON br.binding_id = b.id
WHERE b.kind = 'remote'
  AND b.created_at > sqlc.arg(created_after)::timestamptz
  AND br.consecutive_empty_fetches < 3
  AND (
      (br.retry_after IS NOT NULL AND br.retry_after <= sqlc.arg(now)::timestamptz)
      OR (
          br.retry_after IS NULL
          AND br.fetch_attempted_at <= CASE
              WHEN b.created_at > sqlc.arg(tier1_after)::timestamptz THEN sqlc.arg(due1)::timestamptz
              WHEN b.created_at > sqlc.arg(tier2_after)::timestamptz THEN sqlc.arg(due2)::timestamptz
              WHEN b.created_at > sqlc.arg(tier3_after)::timestamptz THEN sqlc.arg(due3)::timestamptz
              ELSE sqlc.arg(due4)::timestamptz
          END
      )
  )
  AND (sqlc.narg(id)::bigint IS NULL OR b.id = sqlc.narg(id)::bigint)
ORDER BY COALESCE(br.retry_after, br.fetch_attempted_at), br.binding_id;

-- name: GetSeasonBindingKindForRefetch :one
-- 按季绑定批量重新拉取前确认季绑定存在并区分种类（仅合集的季绑定支持重新拉取）。
SELECT kind
FROM season_bindings
WHERE id = $1;

-- name: ListSeasonBindingRemoteBindings :many
-- 按季绑定批量重新拉取：列出该季绑定建出的全部（或仅失效的）远端绑定 ID 与适配器（含尚未清理的空槽位绑定）。
SELECT br.binding_id AS id, br.adapter
FROM bindings b
JOIN binding_remotes br ON br.binding_id = b.id
JOIN episodes e ON e.id = b.episode_id
WHERE b.season_binding_id = @season_binding_id::bigint
  AND b.kind = 'remote'
  AND (NOT @dead_only::boolean OR br.status = 'dead')
ORDER BY e.number, br.binding_id;
