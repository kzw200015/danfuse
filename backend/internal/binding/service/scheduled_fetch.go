package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
)

// scheduledFetchScanInterval 定时拉取的扫描与配置兜底间隔：到期的绑定或多实例配置变更最迟过这么久生效。
// 不设配置项：与 scheduled_fetch.interval 相比只是一点延迟，没有调它的理由。
const scheduledFetchScanInterval = time.Minute

const (
	// scheduledFetchTaskID 定时拉取调度循环在后台任务管理器里的唯一标识。
	scheduledFetchTaskID = "binding:scheduled-fetch"
	// scheduledFetchRunTaskID 单轮实际拉取在后台任务管理器里的固定标识，保证同实例不重叠执行且不受调度热重载打断。
	scheduledFetchRunTaskID = "binding:scheduled-fetch:run"
)

// ScheduledFetchService 定时拉取：能重新拉取的绑定，建出后 scheduled_fetch.window 之内，
// 距上次尝试拉取满 scheduled_fetch.interval 时自动重新拉取，不论绑定是手动建的还是补建出的，与追更无关。
//
// Start 向中心后台任务管理器注册常驻调度循环：结合本机 Wake 信号与最长 scheduledFetchScanInterval 兜底
// 实时读取最新规则。window == 0 时跳过拉取保持休眠；window > 0 时将单轮实际拉取投递为固定 ID 的独立子任务
// （同实例由 Manager 防重入不重叠、多实例继续由 database.LeaseScheduledFetch 互斥），配置热重载不打断在途拉取；
// 服务关闭时 Manager 取消全部子任务并等待收尾。
type ScheduledFetchService struct {
	pool     *pgxpool.Pool // 拿定时拉取的租约
	q        *dao.Queries
	bindings *Service // 复用它的 refetch
	bg       *background.Manager
	loadRule func(context.Context) (config.ScheduledFetch, error)
	wake     chan struct{}
	logger   *slog.Logger
}

func NewScheduledFetchService(
	pool *pgxpool.Pool,
	bindings *Service,
	bg *background.Manager,
	loadRule func(context.Context) (config.ScheduledFetch, error),
	logger *slog.Logger,
) *ScheduledFetchService {
	if loadRule == nil {
		panic("binding: nil scheduled fetch rule loader")
	}
	return &ScheduledFetchService{
		pool:     pool,
		q:        dao.New(pool),
		bindings: bindings,
		bg:       bg,
		loadRule: loadRule,
		wake:     make(chan struct{}, 1),
		logger:   logger,
	}
}

// Start 向后台任务管理器注册定时拉取调度循环（即使初始 window == 0 也会常驻，便于后续在线开启）。
func (s *ScheduledFetchService) Start() error {
	return s.bg.Add(scheduledFetchTaskID, s.run)
}

// Wake 非阻塞唤醒调度循环，使其立即读取最新定时拉取设置并按需触发扫描。
func (s *ScheduledFetchService) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *ScheduledFetchService) run(ctx context.Context) {
	timer := time.NewTimer(scheduledFetchScanInterval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.wake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		s.triggerScan(ctx)
		if ctx.Err() != nil {
			return
		}
		timer.Reset(scheduledFetchScanInterval)
	}
}

func (s *ScheduledFetchService) triggerScan(ctx context.Context) {
	rule, err := s.loadRule(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "load scheduled fetch settings failed", "error", err)
		}
		return
	}
	if rule.Window == 0 || ctx.Err() != nil {
		return
	}
	err = s.bg.Add(scheduledFetchRunTaskID, func(taskCtx context.Context) {
		s.scan(taskCtx, rule)
	})
	if err != nil && !errors.Is(err, background.ErrTaskExists) && !errors.Is(err, background.ErrStopped) && ctx.Err() == nil {
		s.logger.ErrorContext(ctx, "start scheduled fetch run failed", "error", err)
	}
}

// scan 一轮定时拉取：列出到期的绑定（ListDueScheduledFetches），有到期的才拿租约（其他实例正在拉取时拿不到，跳过这次扫描），
// 按上次尝试拉取的时间从早到晚一个接一个地重新拉取（只增不删，见 fetchOne）；限流时本轮跳过该适配器剩余绑定，下一次扫描接着做。
// 列出时不持有租约：其他实例可能刚拉取过其中一些，fetchOne 拉取每个绑定之前会再确认一次仍然到期。
// 有到期的绑定时，结束时记一条 "scheduled fetch finished"；没有的不记，免得每次扫描一条。
func (s *ScheduledFetchService) scan(ctx context.Context, rule config.ScheduledFetch) {
	start := time.Now()
	due, err := s.q.ListDueScheduledFetches(ctx, scheduledFetchDueParams(rule, nil))
	if err != nil {
		if ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "list due scheduled fetches failed", "error", err)
		}
		return
	}
	if len(due) == 0 {
		return
	}
	lease, ok, err := database.TryLease(ctx, s.pool, s.logger, database.LeaseScheduledFetch)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "acquire scheduled fetch lease failed", "error", err)
		}
		return
	}
	if !ok {
		return
	}
	defer lease.Release()
	ctx = lease.Context()

	r := newRefetchBatchRound()
	for _, item := range due {
		if r.skipped(item.Adapter) {
			continue
		}
		if err = s.fetchOne(ctx, lease, r, rule, item); err != nil {
			break
		}
	}
	if ctx.Err() != nil {
		s.logger.Info("scheduled fetch interrupted", "cause", context.Cause(ctx))
		return
	}
	if err != nil {
		s.logger.Error("scheduled fetch failed", "error", err)
	}
	level := slog.LevelInfo
	if err != nil || r.isRateLimited() {
		level = slog.LevelWarn
	}
	s.logger.LogAttrs(ctx, level, "scheduled fetch finished",
		slog.Duration("duration", time.Since(start)),
		slog.Int("due", len(due)),
		slog.Int("fetched", r.fetched),
		slog.Int("failed", r.failed),
		slog.Int("dead", r.dead),
		slog.Int64("danmaku_added", r.danmakuAdded),
		slog.Bool("rate_limited", r.isRateLimited()),
	)
}

// scheduledFetchDueParams 按现在的时间和定时拉取的 4 段阶梯规则判定是否到期的参数；id 不为 nil 时只判定这一个绑定。
func scheduledFetchDueParams(rule config.ScheduledFetch, id *int64) dao.ListDueScheduledFetchesParams {
	now := time.Now()
	base := rule.Interval
	return dao.ListDueScheduledFetchesParams{
		ID:           id,
		Now:          now,
		CreatedAfter: now.Add(-rule.Window),
		Tier1After:   now.Add(-3 * 24 * time.Hour),
		Tier2After:   now.Add(-7 * 24 * time.Hour),
		Tier3After:   now.Add(-14 * 24 * time.Hour),
		Due1:         now.Add(-base),
		Due2:         now.Add(-2 * base),
		Due3:         now.Add(-4 * base),
		Due4:         now.Add(-8 * base),
	}
}

// fetchOne 重新拉取一个到期的绑定。拉取之前用同一条查询按当时的时间再确认一次仍然到期：列出之后它可能刚被手动重新拉取过，
// 或者已被删除，都跳过。复用 Service.refetch：失败时记下尝试拉取的时间，弹幕源不存在时标为失效；
// 限流记在 r.rateLimited 上，本轮只跳过该适配器剩余的绑定。返回的错误是服务器内部错误（或 ctx 的错误），结束这一轮。
func (s *ScheduledFetchService) fetchOne(ctx context.Context, lease *database.Lease, r *refetchBatchRound, rule config.ScheduledFetch, item dao.ListDueScheduledFetchesRow) error {
	due, err := s.q.ListDueScheduledFetches(ctx, scheduledFetchDueParams(rule, &item.ID))
	if err != nil {
		return fmt.Errorf("check binding %d due: %w", item.ID, err)
	}
	if len(due) == 0 {
		return nil
	}

	added, err := s.bindings.refetch(ctx, lease, item.ID, false, true)
	return r.record(ctx, item.Adapter, added, err)
}
