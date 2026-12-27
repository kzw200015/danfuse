package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/gokit/background"
	"github.com/kzw200015/gokit/database"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/locks"
)

const seasonBindingKindCollection = "collection"

// SeasonBindingRefetchResult 按季绑定批量重新拉取的受理结果。
type SeasonBindingRefetchResult struct {
	Queued  int  `json:"queued"`  // 纳入本轮批量重新拉取的远端绑定数
	Running bool `json:"running"` // 是否已在后台启动
}

// RefetchSeasonBinding 按合集的季绑定在后台顺序重新拉取其建出的全部（或仅失效的）远端绑定。
// replace 为 false 时只增不删，为 true 时逐条先拉后替（单条失败保留原弹幕，不删除绑定也不改动偏移）。
// 按季绑定持独立租约防并发（正在重拉时返回 409），不阻塞补建、编辑保存或删除；
// 季绑定不存在返回 404，文件夹的季绑定返回 400，无符合条件的绑定时直接返回 queued=0 且不拿租约。
func (s *Service) RefetchSeasonBinding(ctx context.Context, seasonBindingID int64, deadOnly, replace bool) (SeasonBindingRefetchResult, error) {
	kind, err := s.q.GetSeasonBindingKindForRefetch(ctx, seasonBindingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SeasonBindingRefetchResult{}, errSeasonBindingNotFound
		}
		return SeasonBindingRefetchResult{}, fmt.Errorf("get season binding %d kind: %w", seasonBindingID, err)
	}
	if kind != seasonBindingKindCollection {
		return SeasonBindingRefetchResult{}, errNotCollectionSeasonBinding
	}

	targets, err := s.q.ListSeasonBindingRemoteBindings(ctx, dao.ListSeasonBindingRemoteBindingsParams{
		SeasonBindingID: seasonBindingID,
		DeadOnly:        deadOnly,
	})
	if err != nil {
		return SeasonBindingRefetchResult{}, fmt.Errorf("list remote bindings of season binding %d: %w", seasonBindingID, err)
	}
	if len(targets) == 0 {
		return SeasonBindingRefetchResult{Queued: 0, Running: false}, nil
	}

	if err := ctx.Err(); err != nil {
		return SeasonBindingRefetchResult{}, err
	}
	ready := make(chan error, 1)
	taskID := fmt.Sprintf("binding:season-binding-refetch:%d:%d", seasonBindingID, s.taskSeq.Add(1))
	err = s.bg.Add(taskID, func(taskCtx context.Context) {
		lease, ok, err := database.TryLease(taskCtx, s.pool, s.logger, locks.LeaseSeasonBindingRefetch(seasonBindingID))
		if err != nil {
			if taskCtx.Err() != nil {
				ready <- errShuttingDown.Wrap(err)
				return
			}
			ready <- fmt.Errorf("acquire season binding refetch lease %d: %w", seasonBindingID, err)
			return
		}
		if !ok {
			ready <- errSeasonBindingRefetchRunning
			return
		}
		if taskCtx.Err() != nil {
			lease.Release()
			ready <- errShuttingDown.Wrap(taskCtx.Err())
			return
		}
		ready <- nil
		defer lease.Release()
		s.runSeasonBindingRefetch(lease, seasonBindingID, deadOnly, replace, targets)
	})
	if errors.Is(err, background.ErrStopped) {
		return SeasonBindingRefetchResult{}, errShuttingDown.Wrap(err)
	}
	if err != nil {
		return SeasonBindingRefetchResult{}, fmt.Errorf("start season binding refetch task %d: %w", seasonBindingID, err)
	}
	select {
	case err := <-ready:
		if err != nil {
			return SeasonBindingRefetchResult{}, err
		}
		return SeasonBindingRefetchResult{Queued: len(targets), Running: true}, nil
	case <-ctx.Done():
		return SeasonBindingRefetchResult{}, ctx.Err()
	}
}

func (s *Service) runSeasonBindingRefetch(lease *database.Lease, seasonBindingID int64, deadOnly, replace bool, targets []dao.ListSeasonBindingRemoteBindingsRow) {
	ctx := lease.Context()
	start := time.Now()
	r := newRefetchBatchRound()
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		if r.skipped(target.Adapter) {
			continue
		}
		added, err := s.refetch(ctx, lease, target.ID, replace, false)
		if err := r.record(ctx, target.Adapter, added, err); err != nil {
			if ctx.Err() != nil {
				break
			}
			r.failed++
			s.logger.Error("season binding refetch item failed",
				"season_binding_id", seasonBindingID,
				"binding_id", target.ID,
				"clear", replace,
				"error", err,
			)
		}
	}
	attrs := []slog.Attr{
		slog.Int64("season_binding_id", seasonBindingID),
		slog.Bool("dead_only", deadOnly),
		slog.Bool("clear", replace),
		slog.Duration("duration", time.Since(start)),
		slog.Int("queued", len(targets)),
		slog.Int("fetched", r.fetched),
		slog.Int("failed", r.failed),
		slog.Int("dead", r.dead),
		slog.Int64("danmaku_added", r.danmakuAdded),
		slog.Bool("rate_limited", r.isRateLimited()),
	}
	if ctx.Err() != nil {
		attrs = append(attrs, slog.Any("cause", context.Cause(ctx)))
		s.logger.LogAttrs(context.WithoutCancel(ctx), slog.LevelInfo, "season binding refetch interrupted", attrs...)
		return
	}
	level := slog.LevelInfo
	if r.failed > 0 || r.isRateLimited() {
		level = slog.LevelWarn
	}
	s.logger.LogAttrs(ctx, level, "season binding refetch finished", attrs...)
}
