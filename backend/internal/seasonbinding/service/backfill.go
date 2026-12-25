package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// 合集的后台补建与追更：后台循环、租约、追更的扫描、一轮补建。

// errSeasonBindingGone 补建期间季绑定被删除：这一轮随即结束，什么都不再写。
var errSeasonBindingGone = errors.New("season binding deleted")

// 补建的触发方式，只用于日志，取值同同步（catalog 包里 sync_runs.trigger 的取值）。
const (
	triggerManual   = "manual"   // 创建、保存、立即补建、打开追更
	triggerSchedule = "schedule" // 追更的扫描
)

// internalErrorMessage 补建遇到服务器内部错误时存在季绑定、条目上给管理界面看的原因，完整的错误进日志。
const internalErrorMessage = "服务器内部错误，详见日志"

// followTaskID 追更定时扫描在后台任务管理器里的唯一标识。
const followTaskID = "season-binding:follow"

// followConfigPollInterval 多实例部署下兜底复核 follow_settings 变化的最长间隔。
const followConfigPollInterval = time.Minute

// Start 向后台任务管理器注册追更调度循环：实时读取 follow_settings，启动时不立即扫描；
// 结合本机 WakeFollow 与最长 1 分钟兜底感知 scan_interval / check_interval 变更并按新间隔重调度，
// 已投递的 follow-scan 与手动补建执行体独立归属 Manager 根 ctx，不受重调度影响。
func (s *Service) Start() error {
	return s.bg.Add(followTaskID, s.runFollow)
}

// WakeFollow 非阻塞唤醒追更调度循环，使其立即读取最新追更配置并重算下次扫描时机。
func (s *Service) WakeFollow() {
	select {
	case s.followWake <- struct{}{}:
	default:
	}
}

func (s *Service) runFollow(ctx context.Context) {
	lastScanAt := time.Now()
	var (
		hasPrev   bool
		prevCheck time.Duration
	)
	timer := time.NewTimer(0)
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	defer timer.Stop()

	for {
		cfg, err := s.loadFollow(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logger.ErrorContext(ctx, "load follow settings failed", "error", err)
			if !waitTimerOrWake(ctx, timer, followConfigPollInterval, s.followWake) {
				return
			}
			continue
		}

		now := time.Now()
		checkShortened := hasPrev && cfg.CheckInterval < prevCheck
		hasPrev = true
		prevCheck = cfg.CheckInterval

		nextScanAt := lastScanAt.Add(cfg.ScanInterval)
		if checkShortened || !now.Before(nextScanAt) {
			s.scan(ctx, cfg)
			if ctx.Err() != nil {
				return
			}
			lastScanAt = time.Now()
			if !waitTimerOrWake(ctx, timer, min(cfg.ScanInterval, followConfigPollInterval), s.followWake) {
				return
			}
			continue
		}

		wait := min(nextScanAt.Sub(now), followConfigPollInterval)
		if !waitTimerOrWake(ctx, timer, wait, s.followWake) {
			return
		}
	}
}

func waitTimerOrWake(ctx context.Context, timer *time.Timer, wait time.Duration, wake <-chan struct{}) bool {
	timer.Reset(wait)
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	case <-wake:
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		return ctx.Err() == nil
	}
}

// trigger 立即向后台任务管理器提交一次补建子任务。正在补建时返回 errBackfillRunning；
// 管理器停止接收（服务正在关闭）时返回 errShuttingDown（503），它包着 background.ErrStopped。
func (s *Service) trigger(id int64, initial *listedSnapshot) error {
	ready := make(chan error, 1)
	taskID := fmt.Sprintf("season-binding:backfill:%d:%d", id, s.taskSeq.Add(1))
	err := s.bg.Add(taskID, func(taskCtx context.Context) {
		lease, err := s.tryBackfillLease(taskCtx, id)
		if err != nil {
			ready <- err
			return
		}
		ready <- nil
		defer lease.Release()
		s.backfill(lease, id, triggerManual, nil, initial)
	})
	if errors.Is(err, background.ErrStopped) {
		return errShuttingDown.Wrap(err)
	}
	if err != nil {
		return fmt.Errorf("start backfill task %d: %w", id, err)
	}
	return <-ready
}

// startBackfill 创建、保存、打开追更之后随即在后台补建一次：正在补建时不另起一轮；服务正在关闭时不补建，
// 追更开着的季绑定重启后由扫描接着做。都不是这次请求的错误，只记日志。
func (s *Service) startBackfill(ctx context.Context, id int64, initial *listedSnapshot) {
	err := s.trigger(id, initial)
	if err != nil && !errors.Is(err, errBackfillRunning) && !errors.Is(err, background.ErrStopped) && ctx.Err() == nil {
		s.logger.ErrorContext(ctx, "start backfill failed", "season_binding_id", id, "error", err)
	}
}

// tryBackfillLease 拿按季绑定的补建租约：补建与保存表单都要持有它；拿不到（正在补建）时返回 errBackfillRunning。
func (s *Service) tryBackfillLease(ctx context.Context, id int64) (*database.Lease, error) {
	lease, ok, err := database.TryLease(ctx, s.pool, s.logger, database.LeaseSeasonBackfill(id))
	if err != nil {
		return nil, fmt.Errorf("acquire backfill lease of season binding %d: %w", id, err)
	}
	if !ok {
		return nil, errBackfillRunning
	}
	return lease, nil
}

// scan 追更的扫描，每隔 follow.scan_interval 执行一次：先做只读短查询列出到期的季绑定（ListDueSeasonBindings），
// 无到期项时直接返回不创建子任务；有到期项时交给后台任务管理器异步按上次检查时间从早到晚、一次一个地补建。
// 上一次补建还没做完时两次扫描可并发进行：正在补建的（另一次扫描、手动触发或其他实例）跳过，
// 列出之后才检查过的（拿到租约之后再确认一次）也跳过，同一个季绑定不会重复补建。
// 与同步不耦合：新集靠"这一季里有集晚于上次检查时间建出"在一个扫描间隔内被发现。
// 有到期的季绑定时，扫描做完记一条 "follow scan finished"：到期几个、补建了几个、跳过了几个；没有到期的不记，免得每次扫描一条。
func (s *Service) scan(ctx context.Context, cfg config.Follow) {
	start := time.Now()
	due, err := s.q.ListDueSeasonBindings(ctx, followDueParams(cfg, nil))
	if err != nil {
		if ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "list due season bindings failed", "error", err)
		}
		return
	}
	if len(due) == 0 || ctx.Err() != nil {
		return
	}
	taskID := fmt.Sprintf("season-binding:follow-scan:%d", s.taskSeq.Add(1))
	if err := s.bg.Add(taskID, func(taskCtx context.Context) {
		s.backfillDue(taskCtx, due, start)
	}); err != nil && ctx.Err() == nil && !errors.Is(err, background.ErrStopped) {
		s.logger.ErrorContext(ctx, "start follow scan failed", "error", err)
	}
}

func (s *Service) backfillDue(ctx context.Context, due []dao.ListDueSeasonBindingsRow, start time.Time) {
	backfilled := 0
	for _, d := range due {
		if ctx.Err() != nil {
			return
		}
		if s.scanOne(ctx, d.ID) {
			backfilled++
		}
	}
	s.logger.InfoContext(ctx, "follow scan finished",
		"due", len(due), "backfilled", backfilled, "skipped", len(due)-backfilled, "duration", time.Since(start))
}

// scanOne 拿到季绑定的租约、确认仍然到期后补建一轮，补建完随即释放；正在补建时跳过。补建了返回 true。
func (s *Service) scanOne(ctx context.Context, id int64) bool {
	lease, err := s.tryBackfillLease(ctx, id)
	if err != nil {
		if !errors.Is(err, errBackfillRunning) && ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "acquire backfill lease failed", "season_binding_id", id, "error", err)
		}
		return false
	}
	defer lease.Release()
	ctx = lease.Context()

	cfg, err := s.loadFollow(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "load follow settings failed", "season_binding_id", id, "error", err)
		}
		return false
	}

	// 列出之后、拿到租约之前，它可能刚被手动补建或其他实例的扫描检查过
	due, err := s.q.ListDueSeasonBindings(ctx, followDueParams(cfg, &id))
	if err != nil {
		if ctx.Err() == nil {
			s.logger.ErrorContext(ctx, "check season binding due failed", "season_binding_id", id, "error", err)
		}
		return false
	}
	if len(due) == 0 {
		return false
	}
	s.backfill(lease, id, triggerSchedule, dueReasons(due[0]), nil)
	return true
}

// dueReasons 追更到期的原因，按 ListDueSeasonBindings 的列名，只用于日志。
func dueReasons(d dao.ListDueSeasonBindingsRow) []string {
	var reasons []string
	for _, r := range []struct {
		name string
		ok   bool
	}{
		{"never_checked", d.NeverChecked},
		{"interval_due", d.IntervalDue},
		{"new_episodes", d.NewEpisodes},
		{"retry_due", d.RetryDue},
	} {
		if r.ok {
			reasons = append(reasons, r.name)
		}
	}
	return reasons
}

// followDueParams 按现在的时间和追更的检查周期（follow.check_interval）判定追更是否到期的参数；
// id 不为 nil 时只判定这一个季绑定。
func followDueParams(cfg config.Follow, id *int64) dao.ListDueSeasonBindingsParams {
	now := time.Now()
	return dao.ListDueSeasonBindingsParams{
		ID:        id,
		Now:       now,
		DueBefore: now.Add(-cfg.CheckInterval),
	}
}

// backfillRound 一轮补建的进度与结果。
type backfillRound struct {
	id              int64
	start           time.Time // 这一轮的开始时间，结束时写为上次检查时间
	seasonID        int64     // 读到季绑定之后才有
	defaultOffsetMs int32     // 季绑定默认偏移（毫秒），新建或替换槽位时继承
	finished        bool      // 本轮列出的合集是否已完结

	items        int   // 列出的合集条目数
	created      int   // 新建的绑定
	replaced     int   // 替换的绑定
	alreadyBound int   // 对到的集上已有同一个弹幕源的绑定而跳过的条目（含写入时才撞上的）
	unmatched    int   // 对不上的条目
	beforeStart  int   // 序号在集号对应的起点之前的条目
	noEpisode    int   // 目录里没有对到的集的条目
	ignored      int   // 被条目覆盖显式忽略的条目
	failed       int   // 拉取失败的条目
	danmakuAdded int64 // 建出的绑定新增的弹幕条数

	rateLimited bool // 因限流结束
	lastError   *string
	dead        bool // 合集已不存在
}

// backfill 补建一轮，调用方持有这个季绑定的租约，ctx 是租约的 ctx：
//  1. 在事务之外列出合集：NotFound 标为失效、限流和其他上游错误记下原因，都结束这一轮，不动绑定和条目表。
//  2. 在一个事务里保存列出的结果、派生（见 runBackfill）。
//  3. 逐个处理"新建"和"替换"的条目（见 backfillItem）。补建从不删除没有条目的槽位。
//  4. 正常结束或因错误、限流结束时，把上次检查时间写为这一轮的开始时间：补建期间同步进来的集仍算"上次检查之后才有的"，
//     下一次扫描会再扫到。被 ctx 取消（关闭服务、租约丢失）时不写，下一次扫描接着做。
//
// trigger、due 只用于日志：due 是追更的扫描触发时到期的原因（dueReasons），手动触发时为 nil。
// 结束时记一条 "backfill finished"：为什么到期、条目各自停在哪一步、建出了多少弹幕；记下了错误时为 warn 级别。
func (s *Service) backfill(lease *database.Lease, id int64, trigger string, due []string, initial *listedSnapshot) {
	ctx := lease.Context()
	r := &backfillRound{id: id, start: time.Now()}
	err := s.runBackfill(lease, r, initial)
	switch {
	case ctx.Err() != nil:
		s.logger.Info("backfill interrupted", "season_binding_id", id, "trigger", trigger, "cause", context.Cause(ctx))
		return
	case errors.Is(err, errSeasonBindingGone):
		s.logger.Info("season binding deleted during backfill", "season_binding_id", id)
		return
	case err != nil:
		s.logger.Error("backfill failed", "season_binding_id", id, "error", err)
		r.lastError = new(internalErrorMessage)
	}
	var retryAfter *time.Time
	if r.rateLimited {
		t := time.Now().Add(source.RateLimitBackoff)
		retryAfter = &t
	}
	autoUnfollow := !r.rateLimited && r.lastError == nil && !r.dead && r.finished && r.failed == 0 && r.noEpisode == 0
	err = lease.InTx(ctx, func(tx pgx.Tx) error {
		return s.q.WithTx(tx).FinishSeasonBindingCheck(ctx, dao.FinishSeasonBindingCheckParams{
			ID:           id,
			CheckedAt:    r.start,
			Error:        r.lastError,
			RetryAfter:   retryAfter,
			Dead:         r.dead,
			AutoUnfollow: autoUnfollow,
		})
	})
	if err != nil {
		if ctx.Err() != nil {
			s.logger.Info("backfill interrupted", "season_binding_id", id, "trigger", trigger, "cause", context.Cause(ctx))
			return
		}
		s.logger.Error("save backfill result failed", "season_binding_id", id, "error", err)
	}
	level := slog.LevelInfo
	if r.lastError != nil {
		level = slog.LevelWarn
	}
	s.logger.LogAttrs(ctx, level, "backfill finished",
		slog.Int64("season_binding_id", id),
		slog.Int64("season_id", r.seasonID),
		slog.String("trigger", trigger),
		slog.String("due", strings.Join(due, ",")),
		slog.Duration("duration", time.Since(r.start)),
		slog.Int("items", r.items),
		slog.Int("created", r.created),
		slog.Int("replaced", r.replaced),
		slog.Int("already_bound", r.alreadyBound),
		slog.Int("unmatched", r.unmatched),
		slog.Int("before_start", r.beforeStart),
		slog.Int("no_episode", r.noEpisode),
		slog.Int("ignored", r.ignored),
		slog.Int("failed", r.failed),
		slog.Int64("danmaku_added", r.danmakuAdded),
		slog.Bool("rate_limited", r.rateLimited),
		slog.Bool("dead", r.dead),
		slog.Bool("auto_unfollow", autoUnfollow),
		slog.String("error", emptyIfNull(r.lastError)),
	)
}

// runBackfill 一轮补建的步骤 1 到 3。上游错误记在 r 里正常返回；季绑定被删除时返回 errSeasonBindingGone；
// 其余返回的错误是服务器内部错误。只会遇到合集的季绑定：文件夹的季绑定追更恒为关，立即补建按种类分派。
func (s *Service) runBackfill(lease *database.Lease, r *backfillRound, initial *listedSnapshot) error {
	ctx := lease.Context()
	row, err := s.getSeasonBinding(ctx, r.id, errSeasonBindingGone)
	if err != nil {
		return err
	}
	r.seasonID = row.SeasonBinding.SeasonID
	if row.Adapter == nil {
		return fmt.Errorf("season binding %d: missing collection adapter", r.id)
	}
	adapter, err := s.sources.GetCollector(ctx, *row.Adapter)
	if err != nil {
		return err
	}

	var col source.Collection
	if initial != nil && initial.adapter == *row.Adapter && initial.ref == source.CanonicalRef(source.Ref(row.Ref)) {
		col = initial.col
	} else {
		listCtx, cancel := context.WithTimeout(ctx, source.FetchTimeout)
		col, err = adapter.ListCollection(listCtx, row.Ref)
		cancel()
		if err != nil {
			srcErr, ok := errors.AsType[*source.Error](err)
			if !ok {
				return err
			}
			r.lastError, r.dead, r.rateLimited = &srcErr.Message, srcErr.Kind == source.NotFound, srcErr.Kind == source.RateLimited
			return nil
		}
	}
	r.finished = col.Finished

	var plan Result
	err = lease.InTx(ctx, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockShared, database.NewLockKey(database.LockStructure)); err != nil {
			return err
		}
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockSeasonBinding, r.id)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		// 表单在持季绑定咨询锁后读取并更新：保存表单或删除季绑定的事务要么已经提交，要么等这个事务提交
		listed, err := q.RecordCollectionListed(ctx, dao.RecordCollectionListedParams{
			ID: r.id, Title: col.Title, NumberedByRule: col.NumberedByRule, Finished: col.Finished,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errSeasonBindingGone
			}
			return fmt.Errorf("record season binding %d listed: %w", r.id, err)
		}
		form := dao.SeasonBinding(listed)
		r.defaultOffsetMs = form.DefaultOffsetMs
		if err := saveItems(ctx, q, r.id, col); err != nil {
			return err
		}
		rule, err := formRule(form)
		if err != nil {
			return err
		}
		overrides, err := loadOverrides(ctx, q, form.ID)
		if err != nil {
			return err
		}
		episodes, err := episodeSlots(ctx, q, form.SeasonID, &form.ID, adapter.ID())
		if err != nil {
			return err
		}
		plan = Derive(collectionEntries(col, rule), formMapping(form), episodes, overridesToMap(overrides))
		return clearNonPendingItemErrors(ctx, q, r.id, plan.Items)
	})
	if err != nil {
		return err
	}

	r.items = len(plan.Items)
	for _, it := range plan.Items {
		switch it.Status {
		case StatusAlreadyBound:
			r.alreadyBound++
		case StatusUnmatched:
			r.unmatched++
		case StatusBeforeStart:
			r.beforeStart++
		case StatusNoEpisode:
			r.noEpisode++
		case StatusIgnored:
			r.ignored++
		case StatusCreate, StatusReplace:
			if err := s.backfillItem(lease, r, adapter, it); err != nil || r.rateLimited {
				return err
			}
		}
	}
	return nil
}

// backfillItem 新建或替换一个槽位：在事务之外拉取，再写入（见 saveSlot）。
// 拉取失败时：限流置 r.rateLimited 结束这一轮；其他错误记在条目上，继续下一个。
func (s *Service) backfillItem(lease *database.Lease, r *backfillRound, adapter source.Collector, it Item) error {
	ctx := lease.Context()
	ref := source.Ref(it.Entry.Source) // 规范化的 ref 是合法的 JSON，原样交给适配器
	fetchCtx, cancel := context.WithTimeout(ctx, source.FetchTimeout)
	fetched, err := adapter.Fetch(fetchCtx, ref)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		srcErr, ok := errors.AsType[*source.Error](err)
		if ok && srcErr.Kind == source.RateLimited {
			r.lastError, r.rateLimited = &srcErr.Message, true
			return nil
		}
		message := internalErrorMessage
		if ok {
			message = srcErr.Message
		}
		s.logger.Info("backfill item failed", "season_binding_id", r.id, "episode_id", it.EpisodeID, "error", err)
		r.failed++
		return s.setItemError(lease, r.id, ref, &message)
	}
	return s.saveSlot(lease, r, adapter.ID(), it, ref, fetched)
}

// saveSlot 补建一个槽位的写入事务：经租约 token 校验后按偏序获取结构锁（替换时排他、仅新建时共享）与季绑定锁，
// 确认季绑定仍存在（没有了就结束这一轮，返回 errSeasonBindingGone）；替换时先删掉槽位里原来的绑定，
// 再由 binding.Service.CreateRemoteSlotInTx 建出绑定、写入弹幕，最后清掉条目的失败原因。
// 拉取期间集被删除（ErrEpisodeGone）时跳过这个条目；有人在那一集绑定了同一个弹幕源（ErrSourceBound）时整个事务回滚，
// 原来的绑定保留，计入 alreadyBound，再另外清掉条目的失败原因。
func (s *Service) saveSlot(lease *database.Lease, r *backfillRound, adapterID string, it Item, ref source.Ref, fetched source.Fetched) error {
	ctx := lease.Context()
	now := time.Now()
	var saved bindingsvc.Saved
	err := lease.InTx(ctx, func(tx pgx.Tx) error {
		if it.Status == StatusReplace {
			if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockStructure)); err != nil {
				return err
			}
		} else {
			if err := database.AdvisoryLock(ctx, tx, database.LockShared, database.NewLockKey(database.LockStructure)); err != nil {
				return err
			}
		}
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockSeasonBinding, r.id)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		exists, err := q.SeasonBindingExists(ctx, r.id)
		if err != nil {
			return fmt.Errorf("check season binding %d: %w", r.id, err)
		}
		if !exists {
			return errSeasonBindingGone
		}
		if it.Status == StatusReplace {
			if err := s.bindings.DeleteSlotsInTx(ctx, tx, r.id, []int64{it.EpisodeID}); err != nil {
				return err
			}
		}
		saved, err = s.bindings.CreateRemoteSlotInTx(ctx, tx, bindingsvc.RemoteSlot{
			SeasonBindingID: r.id, EpisodeID: it.EpisodeID, Adapter: adapterID, Ref: ref, OffsetMs: r.defaultOffsetMs, Fetched: fetched, CreatedAt: now,
		})
		if err != nil {
			return err
		}
		return q.SetSeasonBindingItemError(ctx, dao.SetSeasonBindingItemErrorParams{SeasonBindingID: r.id, Ref: ref})
	})
	switch {
	case errors.Is(err, bindingsvc.ErrEpisodeGone):
		return nil
	case errors.Is(err, bindingsvc.ErrSourceBound):
		r.alreadyBound++
		return s.setItemError(lease, r.id, ref, nil) // 跳过不算失败，清掉上次失败的原因
	case err != nil:
		return err
	}
	if it.Status == StatusReplace {
		r.replaced++
	} else {
		r.created++
	}
	r.danmakuAdded += saved.Added
	s.bindings.LogFetched(ctx, saved)
	return nil
}

// setItemError 记下条目补建失败的原因和时间，下次补建再试；message 为 nil 时清掉两者。
func (s *Service) setItemError(lease *database.Lease, id int64, ref []byte, message *string) error {
	ctx := lease.Context()
	p := dao.SetSeasonBindingItemErrorParams{SeasonBindingID: id, Ref: ref, Error: message}
	if message != nil {
		p.ErrorAt = new(time.Now())
	}
	err := lease.InTx(ctx, func(tx pgx.Tx) error {
		return s.q.WithTx(tx).SetSeasonBindingItemError(ctx, p)
	})
	if err != nil {
		return fmt.Errorf("set item error of season binding %d: %w", id, err)
	}
	return nil
}

// clearNonPendingItemErrors 在保存表单或补建派生后的事务内，批量清掉不再需要新建或替换拉取的条目残留的失败记录。
func clearNonPendingItemErrors(ctx context.Context, q *dao.Queries, id int64, items []Item) error {
	keepRefs := []string{}
	for _, it := range items {
		if it.Status == StatusCreate || it.Status == StatusReplace {
			keepRefs = append(keepRefs, it.Entry.Source)
		}
	}
	if len(keepRefs) == len(items) {
		return nil
	}
	if err := q.ClearSeasonBindingItemErrors(ctx, dao.ClearSeasonBindingItemErrorsParams{
		SeasonBindingID: id,
		KeepRefs:        keepRefs,
	}); err != nil {
		return fmt.Errorf("clear non-pending item errors of season binding %d: %w", id, err)
	}
	return nil
}
