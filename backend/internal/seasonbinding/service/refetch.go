package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/kzw200015/gokit/background"
	"github.com/kzw200015/gokit/database"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/locks"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
)

// RefetchResult 按季绑定批量重新拉取的受理结果。
type RefetchResult struct {
	Queued  int  `json:"queued"`  // 纳入本轮批量重新拉取的远端绑定数
	Running bool `json:"running"` // 是否已在后台启动
}

// Refetch 按合集的季绑定在后台顺序重新拉取其建出的全部（或仅失效的）远端绑定。
// replace 为 false 时只增不删，为 true 时逐条先拉后替（单条失败保留原弹幕，不删除绑定也不改动偏移）。
// 按季绑定持独立租约防并发（正在重拉时返回 409），不阻塞补建、编辑保存或删除；
// 季绑定不存在返回 404，文件夹的季绑定返回 400，无符合条件的绑定时直接返回 queued=0 且不拿租约。
func (s *Service) Refetch(ctx context.Context, id int64, deadOnly, replace bool) (RefetchResult, error) {
	row, err := s.getSeasonBinding(ctx, id, errSeasonBindingNotFound)
	if err != nil {
		return RefetchResult{}, err
	}
	if row.SeasonBinding.Kind != KindCollection {
		return RefetchResult{}, errNotCollectionRefetch
	}

	rows, err := s.q.ListSeasonBindingRemoteBindings(ctx, dao.ListSeasonBindingRemoteBindingsParams{
		SeasonBindingID: id,
		DeadOnly:        deadOnly,
	})
	if err != nil {
		return RefetchResult{}, fmt.Errorf("list remote bindings of season binding %d: %w", id, err)
	}
	if len(rows) == 0 {
		return RefetchResult{Queued: 0, Running: false}, nil
	}

	targets := make([]bindingsvc.BatchRefetchTarget, len(rows))
	for i, r := range rows {
		targets[i] = bindingsvc.BatchRefetchTarget{ID: r.ID, Adapter: r.Adapter}
	}

	_, err = background.Start(ctx, s.bg, fmt.Sprintf("season-binding:refetch:%d", id), func(taskCtx context.Context) (struct{}, func(), error) {
		lease, ok, err := database.TryLease(taskCtx, s.pool, s.logger, locks.LeaseSeasonBindingRefetch(id))
		if err != nil {
			return struct{}{}, nil, fmt.Errorf("acquire season binding refetch lease %d: %w", id, err)
		}
		if !ok {
			return struct{}{}, nil, errRefetchRunning
		}
		return struct{}{}, func() {
			defer lease.Release()
			s.runRefetch(lease, id, deadOnly, replace, targets)
		}, nil
	})
	if errors.Is(err, background.ErrStopped) {
		return RefetchResult{}, errShuttingDown.Wrap(err)
	}
	if err != nil {
		return RefetchResult{}, err
	}
	return RefetchResult{Queued: len(targets), Running: true}, nil
}

func (s *Service) runRefetch(lease *database.Lease, seasonBindingID int64, deadOnly, replace bool, targets []bindingsvc.BatchRefetchTarget) {
	ctx := lease.Context()
	start := time.Now()
	report := s.bindings.RefetchBatch(lease, targets, replace, func(bindingID int64, err error) {
		s.logger.Error("season binding refetch item failed",
			"season_binding_id", seasonBindingID,
			"binding_id", bindingID,
			"clear", replace,
			"error", err,
		)
	})
	attrs := []slog.Attr{
		slog.Int64("season_binding_id", seasonBindingID),
		slog.Bool("dead_only", deadOnly),
		slog.Bool("clear", replace),
		slog.Duration("duration", time.Since(start)),
		slog.Int("queued", len(targets)),
		slog.Int("fetched", report.Fetched),
		slog.Int("failed", report.Failed),
		slog.Int("dead", report.Dead),
		slog.Int64("danmaku_added", report.DanmakuAdded),
		slog.Bool("rate_limited", report.RateLimited),
	}
	if ctx.Err() != nil {
		attrs = append(attrs, slog.Any("cause", context.Cause(ctx)))
		s.logger.LogAttrs(context.WithoutCancel(ctx), slog.LevelInfo, "season binding refetch interrupted", attrs...)
		return
	}
	level := slog.LevelInfo
	if report.Failed > 0 || report.RateLimited {
		level = slog.LevelWarn
	}
	s.logger.LogAttrs(ctx, level, "season binding refetch finished", attrs...)
}
