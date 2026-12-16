package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/source"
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

	err = s.refetchLoop.Start(ctx, func(ctx context.Context) (background.Task, error) {
		lease, ok, err := database.TryLease(ctx, s.pool, s.logger, database.LeaseSeasonRefetch(seasonID))
		if err != nil {
			return nil, fmt.Errorf("acquire season refetch lease %d: %w", seasonID, err)
		}
		if !ok {
			return nil, errSeasonRefetchRunning
		}
		return func(context.Context) {
			defer lease.Release()
			s.runSeasonRefetch(lease, seasonID, deadOnly, targets)
		}, nil
	})
	if errors.Is(err, background.ErrStopped) {
		return SeasonRefetchResult{}, errShuttingDown.Wrap(err)
	}
	if err != nil {
		return SeasonRefetchResult{}, err
	}
	return SeasonRefetchResult{Queued: len(targets), Running: true}, nil
}

func (s *Service) runSeasonRefetch(lease *database.Lease, seasonID int64, deadOnly bool, targets []dao.ListSeasonRemoteBindingsRow) {
	ctx := lease.Context()
	start := time.Now()
	var (
		fetched      int
		failed       int
		dead         int
		danmakuAdded int64
		rateLimited  = make(map[string]struct{})
	)
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		if _, limited := rateLimited[target.Adapter]; limited {
			continue
		}
		_, added, err := s.refetch(ctx, target.ID, false, false)
		switch srcErr, _ := errors.AsType[*source.Error](err); {
		case err == nil:
			fetched++
			danmakuAdded += added
		case ctx.Err() != nil:
			s.logger.Info("season refetch interrupted", "season_id", seasonID, "cause", context.Cause(ctx))
			return
		case srcErr != nil && srcErr.Kind == source.RateLimited:
			rateLimited[target.Adapter] = struct{}{}
		case srcErr != nil && srcErr.Kind == source.NotFound:
			dead++
		case srcErr != nil:
			failed++
		case errors.Is(err, errBindingNotFound), errors.Is(err, errBindingDeleted):
		default:
			failed++
			s.logger.Error("season refetch item failed", "season_id", seasonID, "binding_id", target.ID, "error", err)
		}
	}
	level := slog.LevelInfo
	if failed > 0 || len(rateLimited) > 0 {
		level = slog.LevelWarn
	}
	s.logger.LogAttrs(ctx, level, "season refetch finished",
		slog.Int64("season_id", seasonID),
		slog.Bool("dead_only", deadOnly),
		slog.Duration("duration", time.Since(start)),
		slog.Int("queued", len(targets)),
		slog.Int("fetched", fetched),
		slog.Int("failed", failed),
		slog.Int("dead", dead),
		slog.Int64("danmaku_added", danmakuAdded),
		slog.Bool("rate_limited", len(rateLimited) > 0),
	)
}
