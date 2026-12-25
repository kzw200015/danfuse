package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/catalog/dao"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

const (
	maxSyncWarnings = 200 // 每次同步最多保存 200 条警告，另记总数

	// saveResultTimeout 写入最终状态的超时。最终状态在 ctx 取消后也要写，数据库不可达时不能让关闭永远挂住。
	saveResultTimeout = 5 * time.Second
)

// 同步的触发方式与状态，与 sync_runs 的 trigger、status 列的取值一致。
const (
	triggerManual   = "manual"
	triggerSchedule = "schedule"

	statusRunning     = "running"
	statusSucceeded   = "succeeded"
	statusFailed      = "failed"
	statusInterrupted = "interrupted"
)

var (
	errSyncRunning     = apierr.ErrConflict.WithMessage("同步正在进行")
	errNoCatalogSource = apierr.ErrConflict.WithMessage("未配置目录源")
	errSyncRunNotFound = apierr.ErrNotFound.WithMessage("同步记录不存在")
	errShuttingDown    = apierr.ErrServiceUnavailable.WithMessage("服务正在关闭")
)

// internalErrorMessage 同步遇到服务器内部错误时存在同步记录上给管理界面看的原因，完整的错误进日志。
const internalErrorMessage = "服务器内部错误，详见日志"

// syncScheduleTaskID 定时同步在后台任务管理器里的唯一标识。
const syncScheduleTaskID = "catalog:sync:schedule"

// SyncService 同步：触发、定时、互斥、同步核心（按剧写入目录，见 sync_write.go）、同步记录。
//
// 生命周期：Start 向中心后台任务管理器（background.Manager）注册清理与定时同步任务；
// 手动触发与定时到点均经 Manager.Add 启动独立生命周期的同步子任务，同步开始后返回。
// 每次同步在独立的 goroutine 里执行，使用的是子任务独立的后台 ctx，不是 HTTP 请求的 ctx。
// ctx 取消时这次同步记为 interrupted，Manager.Shutdown 等它写完记录再返回，之后 main 才关闭连接池。
//
// 互斥靠同步的租约（database.LeaseSync），多实例同样成立：每次同步持有租约直到结束，用租约的 ctx 执行，
// 租约丢失时这次同步同样记为 interrupted。已有同步在跑时，定时的触发被丢弃、只记日志，手动的触发返回 409。
type SyncService struct {
	pool          *pgxpool.Pool // 开事务，拿同步的租约
	q             *dao.Queries
	catalogSource catalog.SourceProvider // nil 或返回 nil 表示未配置目录源
	bg            *background.Manager
	interval      time.Duration
	keepRuns      int32 // 同步记录保留最近几次
	logger        *slog.Logger
	taskSeq       atomic.Uint64
}

func NewSyncService(pool *pgxpool.Pool, catalogSource catalog.SourceProvider, bg *background.Manager, cfg config.Sync, logger *slog.Logger) *SyncService {
	return &SyncService{
		pool:          pool,
		q:             dao.New(pool),
		catalogSource: catalogSource,
		bg:            bg,
		interval:      cfg.Interval,
		keepRuns:      cfg.KeepRuns,
		logger:        logger,
	}
}

func (s *SyncService) currentSource(ctx context.Context) (catalog.Source, error) {
	if s.catalogSource == nil {
		return nil, nil
	}
	src, err := s.catalogSource(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve catalog source: %w", err)
	}
	return src, nil
}

// Start 向后台任务管理器注册启动清理与定时同步任务。
// 任务启动时先清理残留的 running；配置了目录源且 interval > 0 时，距最近一次同步（含手动触发的，按开始时间）满一个间隔就定时同步：
// 下一次的时间从同步记录算，重启不会推迟，启动时已经到期（或从没同步过）就立即同步。
func (s *SyncService) Start() error {
	return s.bg.Add(syncScheduleTaskID, s.runSchedule)
}

func (s *SyncService) runSchedule(ctx context.Context) {
	s.cleanupStale(ctx)
	src, err := s.currentSource(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Error("resolve catalog source failed", "error", err)
		}
		return
	}
	if ctx.Err() != nil || src == nil || s.interval <= 0 {
		return
	}

	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()

	for {
		// 启动时和每次到点时都重算：定时器设下之后可能有过手动触发的同步。
		d := s.untilDue(ctx)
		if ctx.Err() != nil {
			return
		}
		if d <= 0 {
			next, ok := s.nextAfterScheduled(ctx)
			if !ok {
				return
			}
			d = next
		}
		if ctx.Err() != nil {
			return
		}

		if timer == nil {
			timer = time.NewTimer(d)
		} else {
			timer.Reset(d)
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// nextAfterScheduled 发起一次定时同步并算出距下一次检查的等待时长；管理器关闭或 ctx 取消时返回 ok=false。
func (s *SyncService) nextAfterScheduled(ctx context.Context) (time.Duration, bool) {
	next, err := s.startScheduled()
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, background.ErrStopped) {
			return 0, false
		}
		s.logger.Error("schedule sync task failed", "error", err)
		return s.interval, true
	}
	// 已有同步在跑（next == 0）时按正在进行的那次同步算下一次；仍到期则兜底一个间隔，不连续重试。
	if next <= 0 {
		if next = s.untilDue(ctx); next <= 0 {
			next = s.interval
		}
	}
	return next, true
}

func (s *SyncService) nextTaskID(trigger string) string {
	return fmt.Sprintf("catalog:sync:%s:%d", trigger, s.taskSeq.Add(1))
}

// untilDue 距下一次定时同步还有多久：最近一次同步的开始时间加一个间隔，减去现在；已经到期时不大于 0，从没同步过时为 0。
// 读不到同步记录时记日志、按一个间隔算。
func (s *SyncService) untilDue(ctx context.Context) time.Duration {
	run, err := s.LatestRun(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Error("schedule sync failed", "error", err)
		}
		return s.interval
	}
	if run == nil {
		return 0
	}
	return time.Until(run.StartedAt.Add(s.interval))
}

// Trigger 手动触发一次同步，同步开始后立即返回它的 ID，同步在后台进行。
// 未配置目录源返回 errNoCatalogSource；已有同步在跑（包括其他实例）返回 errSyncRunning；
// 后台管理器已停止接收（服务正在关闭）时返回 errShuttingDown（503），不拖住优雅关闭。
func (s *SyncService) Trigger(ctx context.Context) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	src, err := s.currentSource(ctx)
	if err != nil {
		return 0, err
	}
	if src == nil {
		return 0, errNoCatalogSource
	}
	type triggerResult struct {
		runID int64
		err   error
	}
	ready := make(chan triggerResult, 1)
	err = s.bg.Add(s.nextTaskID(triggerManual), func(taskCtx context.Context) {
		lease, err := s.acquire(taskCtx)
		if err != nil {
			if taskCtx.Err() != nil {
				ready <- triggerResult{err: errShuttingDown.Wrap(err)}
				return
			}
			ready <- triggerResult{err: err}
			return
		}
		runID, err := s.createRun(lease, triggerManual)
		if err != nil {
			lease.Release()
			if taskCtx.Err() != nil {
				ready <- triggerResult{err: errShuttingDown.Wrap(err)}
				return
			}
			ready <- triggerResult{err: err}
			return
		}
		ready <- triggerResult{runID: runID}
		defer lease.Release()
		s.execute(lease, runID, src)
	})
	if errors.Is(err, background.ErrStopped) {
		return 0, errShuttingDown.Wrap(err)
	}
	if err != nil {
		return 0, fmt.Errorf("start manual sync task: %w", err)
	}
	select {
	case res := <-ready:
		return res.runID, res.err
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// SyncRunSummary 同步记录的列表项，不含警告正文。
type SyncRunSummary struct {
	ID              int64      `json:"id"`
	Trigger         string     `json:"trigger"`
	Status          string     `json:"status"`
	StartedAt       time.Time  `json:"startedAt"`
	FinishedAt      *time.Time `json:"finishedAt"`
	Total           *int32     `json:"total"`
	Done            int32      `json:"done"`
	CreatedSeries   int32      `json:"createdSeries"`
	CreatedSeasons  int32      `json:"createdSeasons"`
	CreatedEpisodes int32      `json:"createdEpisodes"`
	WarningCount    int32      `json:"warningCount"`
	Error           *string    `json:"error"`
}

// SyncRun 一次同步的详情，含警告。
type SyncRun struct {
	ID              int64      `json:"id"`
	Trigger         string     `json:"trigger"`
	Status          string     `json:"status"`
	StartedAt       time.Time  `json:"startedAt"`
	FinishedAt      *time.Time `json:"finishedAt"`
	Total           *int32     `json:"total"`
	Done            int32      `json:"done"`
	CreatedSeries   int32      `json:"createdSeries"`
	CreatedSeasons  int32      `json:"createdSeasons"`
	CreatedEpisodes int32      `json:"createdEpisodes"`
	Warnings        []string   `json:"warnings"`
	WarningCount    int32      `json:"warningCount"`
	Error           *string    `json:"error"`
}

// ListRuns 最近 sync.keep_runs 次同步，新的在前，不含警告正文。
func (s *SyncService) ListRuns(ctx context.Context) ([]SyncRunSummary, error) {
	rows, err := s.q.ListSyncRuns(ctx, s.keepRuns)
	if err != nil {
		return nil, fmt.Errorf("list sync runs: %w", err)
	}
	runs := make([]SyncRunSummary, len(rows))
	for i, r := range rows {
		runs[i] = SyncRunSummary(r)
	}
	return runs, nil
}

// LatestRun 最近一次同步，不含警告正文；一次都没有同步过时为 nil。
func (s *SyncService) LatestRun(ctx context.Context) (*SyncRunSummary, error) {
	rows, err := s.q.ListSyncRuns(ctx, 1)
	if err != nil {
		return nil, fmt.Errorf("get latest sync run: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	run := SyncRunSummary(rows[0])
	return &run, nil
}

// GetRun 一次同步的详情，含警告。
func (s *SyncService) GetRun(ctx context.Context, id int64) (SyncRun, error) {
	run, err := s.q.GetSyncRun(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SyncRun{}, errSyncRunNotFound
		}
		return SyncRun{}, fmt.Errorf("get sync run %d: %w", id, err)
	}
	return SyncRun(run), nil
}

// cleanupStale 启动时把残留的 running 改为 interrupted：拿得到同步的租约才清理（拿不到说明有同步正在跑），清理完释放。
// 失败只记日志：之后每次同步拿到租约时还会再清理。
func (s *SyncService) cleanupStale(ctx context.Context) {
	lease, ok, err := database.TryLease(ctx, s.pool, s.logger, database.LeaseSync)
	if err != nil {
		s.logger.Error("clean up stale sync runs failed", "error", err)
		return
	}
	if !ok {
		return
	}
	defer lease.Release()
	if err := lease.InTx(lease.Context(), func(tx pgx.Tx) error {
		return s.interruptStaleInTx(lease.Context(), s.q.WithTx(tx))
	}); err != nil {
		s.logger.Error("clean up stale sync runs failed", "error", err)
	}
}

// interruptStaleInTx 把残留的 running 改为 interrupted。调用方必须持有同步的租约并在租约事务内调用。
func (s *SyncService) interruptStaleInTx(ctx context.Context, q *dao.Queries) error {
	n, err := q.InterruptRunningSyncRuns(ctx)
	if err != nil {
		return fmt.Errorf("interrupt stale sync runs: %w", err)
	}
	if n > 0 {
		s.logger.Warn("stale running sync runs marked as interrupted", "count", n)
	}
	return nil
}

// startScheduled 向后台任务管理器提交一次定时同步子任务，等待其完成拿租约与写初始记录后返回下一次检查的等待时长，
// 业务出错（包括已有同步在跑）只记日志。
// 拿到租约之后再确认一次仍然到期（判定到期之后、拿到租约之前，其他实例可能刚做完一次同步），不到期时什么都不做，
// 多实例同时到点时不会接连同步两次。
func (s *SyncService) startScheduled() (time.Duration, error) {
	ready := make(chan time.Duration, 1)
	err := s.bg.Add(s.nextTaskID(triggerSchedule), func(taskCtx context.Context) {
		lease, runID, src, next := s.prepareScheduled(taskCtx)
		ready <- next
		if lease == nil {
			return
		}
		defer lease.Release()
		s.execute(lease, runID, src)
	})
	if err != nil {
		return 0, err
	}
	return <-ready, nil
}

// prepareScheduled 持租约准备一次定时同步：成功返回 (lease, runID, src, s.interval)；
// 跳过或出错时释放租约并返回 lease=nil 及下一次等待时长（已有同步在跑返回 0，交由调用方按那次同步算）。
func (s *SyncService) prepareScheduled(ctx context.Context) (*database.Lease, int64, catalog.Source, time.Duration) {
	src, err := s.currentSource(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Error("resolve catalog source failed", "trigger", triggerSchedule, "error", err)
		}
		return nil, 0, nil, s.interval
	}
	if src == nil {
		return nil, 0, nil, s.interval
	}
	lease, err := s.acquire(ctx)
	if err != nil {
		if errors.Is(err, errSyncRunning) {
			s.logger.Info("sync already running, skipped", "trigger", triggerSchedule)
			return nil, 0, nil, 0
		}
		if ctx.Err() == nil {
			s.logger.Error("start sync failed", "trigger", triggerSchedule, "error", err)
		}
		return nil, 0, nil, s.interval
	}
	if d := s.untilDue(lease.Context()); d > 0 {
		lease.Release()
		return nil, 0, nil, d
	}
	runID, err := s.createRun(lease, triggerSchedule)
	if err != nil {
		lease.Release()
		if ctx.Err() == nil {
			s.logger.Error("start sync failed", "trigger", triggerSchedule, "error", err)
		}
		return nil, 0, nil, s.interval
	}
	return lease, runID, src, s.interval
}

// acquire 拿同步的租约；拿不到时返回 errSyncRunning。
func (s *SyncService) acquire(ctx context.Context) (*database.Lease, error) {
	lease, ok, err := database.TryLease(ctx, s.pool, s.logger, database.LeaseSync)
	if err != nil {
		return nil, fmt.Errorf("acquire sync lease: %w", err)
	}
	if !ok {
		return nil, errSyncRunning
	}
	return lease, nil
}

func (s *SyncService) createRun(lease *database.Lease, trigger string) (int64, error) {
	ctx := lease.Context()
	var runID int64
	err := lease.InTx(ctx, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := s.interruptStaleInTx(ctx, q); err != nil {
			return err
		}
		if err := q.DeleteOldSyncRuns(ctx, s.keepRuns-1); err != nil {
			return fmt.Errorf("delete old sync runs: %w", err)
		}
		var err error
		runID, err = q.CreateSyncRun(ctx, dao.CreateSyncRunParams{Trigger: trigger, StartedAt: time.Now()})
		if err != nil {
			return fmt.Errorf("create sync run: %w", err)
		}
		return nil
	})
	return runID, err
}

// execute 执行一次同步并写入最终状态：目录源或数据库出错记为 failed 并写明原因（见 failureReason），已提交的部分保留，不自动重试；
// ctx 取消（关闭服务、租约丢失）记为 interrupted。最终状态用 context.WithoutCancel 加超时写入，ctx 取消后也能写完。
func (s *SyncService) execute(lease *database.Lease, runID int64, src catalog.Source) {
	ctx := lease.Context()
	logger := s.logger.With("sync_run", runID)
	logger.Info("sync started")

	run := newSyncRun(runID)
	err := s.syncCatalog(lease, run, src)

	status, reason, cause := statusSucceeded, (*string)(nil), context.Cause(ctx)
	switch {
	case err == nil:
	case cause != nil:
		status = statusInterrupted
	default:
		status = statusFailed
		reason = new(failureReason(err))
	}
	finishedAt := time.Now()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveResultTimeout)
	defer cancel()
	if err := s.q.UpdateSyncRun(ctx, run.params(status, reason, &finishedAt)); err != nil {
		logger.Error("save sync result failed", "status", status, "error", err)
	}

	level, attrs := slog.LevelInfo, []any{"status", status}
	if run.total != nil {
		attrs = append(attrs, "total", *run.total)
	}
	attrs = append(attrs, "done", run.done, "created_series", run.createdSeries, "created_seasons", run.createdSeasons,
		"created_episodes", run.createdEpisodes, "warnings", run.warningCount)
	switch status {
	case statusInterrupted:
		level = slog.LevelWarn
		attrs = append(attrs, "cause", cause)
	case statusFailed:
		level = slog.LevelError
		attrs = append(attrs, "error", err)
	}
	logger.Log(ctx, level, "sync finished", attrs...)
}

// failureReason 同步页上显示的失败原因：目录源的错误用适配写的提示，其他错误（写库失败等）不展示细节。
// 完整的错误由 execute 记进 "sync finished" 日志。
func failureReason(err error) string {
	if catalogErr, ok := errors.AsType[*catalog.Error](err); ok {
		return catalogErr.Message
	}
	return internalErrorMessage
}

// syncRun 一次同步的进度，对应 sync_runs 的一行。
type syncRun struct {
	id                                             int64
	total                                          *int32 // 列完媒体库之前为空
	done                                           int32
	createdSeries, createdSeasons, createdEpisodes int32
	warnings                                       []string // 只保留前 maxSyncWarnings 条
	warningCount                                   int32    // 警告总数
	savedWarnings                                  int      // 上次写入进度时 warnings 的条数
}

func newSyncRun(id int64) *syncRun {
	// warnings 列 NOT NULL，nil 切片会被 pgx 编码为 NULL
	return &syncRun{id: id, warnings: []string{}}
}

func (r *syncRun) warn(msg string) {
	r.warningCount++
	if len(r.warnings) < maxSyncWarnings {
		r.warnings = append(r.warnings, msg)
	}
}

func (r *syncRun) params(status string, reason *string, finishedAt *time.Time) dao.UpdateSyncRunParams {
	return dao.UpdateSyncRunParams{
		ID:              r.id,
		Status:          status,
		Total:           r.total,
		Done:            r.done,
		CreatedSeries:   r.createdSeries,
		CreatedSeasons:  r.createdSeasons,
		CreatedEpisodes: r.createdEpisodes,
		Warnings:        r.warnings,
		WarningCount:    r.warningCount,
		Error:           reason,
		FinishedAt:      finishedAt,
	}
}
