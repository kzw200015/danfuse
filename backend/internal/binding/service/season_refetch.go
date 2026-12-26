package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/locks"

	"github.com/kzw200015/gokit/background"
	"github.com/kzw200015/gokit/database"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
)

// SeasonRefetchResult 按季批量重新拉取的受理结果。
type SeasonRefetchResult struct {
	Queued  int  `json:"queued"`  // 纳入本轮批量重新拉取的远端绑定数
	Running bool `json:"running"` // 是否已在后台启动
}

// RefetchSeason 按季在后台顺序重新拉取该季下所有（或仅失效）的远端绑定。
// 单季持租约防并发（正在重拉时返回 409）；无符合条件的绑定时直接返回 queued=0，不拿租约。
func (s *Service) RefetchSeason(ctx context.Context, seasonID int64, deadOnly bool) (SeasonRefetchResult, error) {
	targets, err := s.q.ListSeasonRemoteBindings(ctx, dao.ListSeasonRemoteBindingsParams{
		SeasonID: seasonID,
		DeadOnly: deadOnly,
	})
	if err != nil {
		return SeasonRefetchResult{}, fmt.Errorf("list remote bindings of season %d: %w", seasonID, err)
	}
	if len(targets) == 0 {
		exists, err := s.q.SeasonExistsForRefetch(ctx, seasonID)
		if err != nil {
			return SeasonRefetchResult{}, fmt.Errorf("check season %d exists: %w", seasonID, err)
		}
		if !exists {
			return SeasonRefetchResult{}, errSeasonNotFound
		}
		return SeasonRefetchResult{Queued: 0, Running: false}, nil
	}

	if err := ctx.Err(); err != nil {
		return SeasonRefetchResult{}, err
	}
	ready := make(chan error, 1)
	taskID := fmt.Sprintf("binding:season-refetch:%d:%d", seasonID, s.taskSeq.Add(1))
	err = s.bg.Add(taskID, func(taskCtx context.Context) {
		lease, ok, err := database.TryLease(taskCtx, s.pool, s.logger, locks.LeaseSeasonRefetch(seasonID))
		if err != nil {
			if taskCtx.Err() != nil {
				ready <- errShuttingDown.Wrap(err)
				return
			}
			ready <- fmt.Errorf("acquire season refetch lease %d: %w", seasonID, err)
			return
		}
		if !ok {
			ready <- errSeasonRefetchRunning
			return
		}
		if taskCtx.Err() != nil {
			lease.Release()
			ready <- errShuttingDown.Wrap(taskCtx.Err())
			return
		}
		ready <- nil
		defer lease.Release()
		s.runSeasonRefetch(lease, seasonID, deadOnly, targets)
	})
	if errors.Is(err, background.ErrStopped) {
		return SeasonRefetchResult{}, errShuttingDown.Wrap(err)
	}
	if err != nil {
		return SeasonRefetchResult{}, fmt.Errorf("start season refetch task %d: %w", seasonID, err)
	}
	select {
	case err := <-ready:
		if err != nil {
			return SeasonRefetchResult{}, err
		}
		return SeasonRefetchResult{Queued: len(targets), Running: true}, nil
	case <-ctx.Done():
		return SeasonRefetchResult{}, ctx.Err()
	}
}

func (s *Service) runSeasonRefetch(lease *database.Lease, seasonID int64, deadOnly bool, targets []dao.ListSeasonRemoteBindingsRow) {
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
		added, err := s.refetch(ctx, lease, target.ID, false, false)
		if err := r.record(ctx, target.Adapter, added, err); err != nil {
			if ctx.Err() != nil {
				break
			}
			r.failed++
			s.logger.Error("season refetch item failed", "season_id", seasonID, "binding_id", target.ID, "error", err)
		}
	}
	if ctx.Err() != nil {
		s.logger.Info("season refetch interrupted", "season_id", seasonID, "cause", context.Cause(ctx))
		return
	}
	level := slog.LevelInfo
	if r.failed > 0 || r.isRateLimited() {
		level = slog.LevelWarn
	}
	s.logger.LogAttrs(ctx, level, "season refetch finished",
		slog.Int64("season_id", seasonID),
		slog.Bool("dead_only", deadOnly),
		slog.Duration("duration", time.Since(start)),
		slog.Int("queued", len(targets)),
		slog.Int("fetched", r.fetched),
		slog.Int("failed", r.failed),
		slog.Int("dead", r.dead),
		slog.Int64("danmaku_added", r.danmakuAdded),
		slog.Bool("rate_limited", r.isRateLimited()),
	)
}
