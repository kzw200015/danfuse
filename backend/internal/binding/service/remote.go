package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/locks"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// SourceAPIError 把适配器的 *source.Error 转成管理 API 的错误：InvalidLink 为 400，NotFound 为 422，其余为 502；
// 提示用适配器写的 Message，底层原因 Err 只进日志（不再包一层 *source.Error，日志里提示不重复）。
// 其他错误原样返回，按服务器内部错误处理。转换后取不出 Kind，要按 Kind 分支的调用方（定时拉取）用转换之前的错误。
func SourceAPIError(err error) error {
	srcErr, ok := errors.AsType[*source.Error](err)
	if !ok {
		return err
	}
	base := apierr.ErrBadGateway
	switch srcErr.Kind {
	case source.InvalidLink:
		base = apierr.ErrBadRequest
	case source.NotFound:
		base = apierr.ErrUnprocessable
	}
	return base.WithMessage(srcErr.Message).Wrap(srcErr.Err)
}

// Create 贴链接创建绑定：解析链接 → 确认这一集存在（404）→ 查重（409）→ 拉取 → 写入。拉取失败就不创建。
// 拉取期间这一集被删除时返回 404"这一集已被删除"；同时两次给同一集贴同一个弹幕源时，后提交的撞上唯一约束返回 409。
func (s *Service) Create(ctx context.Context, episodeID int64, link string) (View, error) {
	// 解析短链也要联网：解析链接与拉取共用 source.FetchTimeout，从解析开始计时；查库和写入事务仍用 ctx
	netCtx, cancel := context.WithTimeout(ctx, source.FetchTimeout)
	defer cancel()
	adapter, ref, err := s.sources.ParseEpisodeLink(netCtx, link)
	if err != nil {
		return View{}, SourceAPIError(err)
	}
	return s.createRemote(ctx, netCtx, episodeID, adapter, ref)
}

// CreateFromTarget 通过不透明分集目标创建绑定（搜索源与作品链接展开共用）：校验适配器与目标并还原规范化 Ref，
// 随后复用存在性校验（404）、同源查重（409）、拉取与事务写入流程。
func (s *Service) CreateFromTarget(ctx context.Context, episodeID int64, adapterID, target string) (View, error) {
	adapter, err := s.sources.Get(adapterID)
	if err != nil {
		if errors.Is(err, source.ErrAdapterNotFound) {
			return View{}, apierr.ErrBadRequest.WithMessage("找不到指定的弹幕源")
		}
		return View{}, err
	}
	ref, err := adapter.ResolveTarget(target)
	if err != nil {
		return View{}, SourceAPIError(err)
	}
	netCtx, cancel := context.WithTimeout(ctx, source.FetchTimeout)
	defer cancel()
	return s.createRemote(ctx, netCtx, episodeID, adapter, ref)
}

func (s *Service) createRemote(ctx, netCtx context.Context, episodeID int64, adapter source.Adapter, ref source.Ref) (View, error) {
	if err := ensureEpisodeExists(ctx, s.q, episodeID, errEpisodeNotFound); err != nil {
		return View{}, err
	}
	// 只是省掉一次注定 409 的拉取；并发时以写入事务里的唯一约束为准
	switch bound, err := s.q.RemoteBindingExists(ctx, dao.RemoteBindingExistsParams{EpisodeID: episodeID, Adapter: adapter.ID(), Ref: ref}); {
	case err != nil:
		return View{}, fmt.Errorf("check binding of episode %d: %w", episodeID, err)
	case bound:
		return View{}, errBindingExists
	}

	fetched, err := adapter.Fetch(netCtx, ref)
	if err != nil {
		return View{}, SourceAPIError(err)
	}
	fetchedAt := time.Now()

	var (
		saved Saved
		view  View
	)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockShared, database.NewLockKey(locks.LockStructure)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		var err error
		saved, err = insertRemoteBinding(ctx, q, remoteInsertParams{
			EpisodeID: episodeID,
			Adapter:   adapter.ID(),
			Ref:       ref,
			CreatedAt: fetchedAt,
		}, fetched, errEpisodeDeleted)
		if err != nil {
			return err
		}
		view, err = s.viewWith(ctx, q, saved.binding.ID)
		return err
	})
	if errors.Is(err, ErrSourceBound) {
		return View{}, errBindingExists
	}
	if err != nil {
		return View{}, err
	}
	s.logFetched(ctx, saved.binding, saved.adapter, fetched, saved.Added)
	return view, nil
}

// Saved 写入一次拉取的结果，事务提交之后交给 LogFetched 记日志。
type Saved struct {
	Added   int64 // 新增的弹幕条数
	binding dao.Binding
	adapter string
	fetched source.Fetched
}

type remoteInsertParams struct {
	EpisodeID       int64
	Adapter         string
	Ref             []byte
	OffsetMs        int32
	SeasonBindingID *int64
	CreatedAt       time.Time
}

// insertRemoteBinding 在已持结构锁的写入事务里两步建出远端绑定：确认集仍存在（集已被删除时返回 gone），
// 插入 bindings 主表行再插入 binding_remotes（撞上同源唯一约束 (episode_id, adapter, ref) 时立刻删除刚插入的
// bindings 主表行再返回 ErrSourceBound，不留孤儿主表行），最后写入拉取结果与弹幕。
func insertRemoteBinding(ctx context.Context, q *dao.Queries, p remoteInsertParams, fetched source.Fetched, gone error) (Saved, error) {
	if err := ensureEpisodeExists(ctx, q, p.EpisodeID, gone); err != nil {
		return Saved{}, err
	}
	id, err := q.InsertBinding(ctx, dao.InsertBindingParams{
		EpisodeID:       p.EpisodeID,
		Title:           fetched.Title,
		OffsetMs:        p.OffsetMs,
		SeasonBindingID: p.SeasonBindingID,
		CreatedAt:       p.CreatedAt,
	})
	if err != nil {
		return Saved{}, fmt.Errorf("insert binding of episode %d: %w", p.EpisodeID, err)
	}
	n, err := q.InsertBindingRemote(ctx, dao.InsertBindingRemoteParams{
		BindingID: id,
		EpisodeID: p.EpisodeID,
		Adapter:   p.Adapter,
		Ref:       p.Ref,
		Duration:  durationInt32(fetched.Duration),
		FetchedAt: p.CreatedAt,
	})
	if err != nil {
		return Saved{}, fmt.Errorf("insert binding remote of episode %d: %w", p.EpisodeID, err)
	}
	if n == 0 {
		if delErr := q.DeleteBindingByID(ctx, id); delErr != nil {
			return Saved{}, fmt.Errorf("cleanup orphan binding %d: %w", id, delErr)
		}
		return Saved{}, ErrSourceBound
	}
	binding, added, err := writeDanmaku(ctx, q, id, fetched.Danmaku, false)
	if err != nil {
		return Saved{}, err
	}
	return Saved{Added: added, binding: binding, adapter: p.Adapter, fetched: fetched}, nil
}

// LogFetched 季绑定建出的远端绑定写入提交之后记一条 "danmaku fetched"，与其他拉取的日志相同。
func (s *Service) LogFetched(ctx context.Context, saved Saved) {
	s.logFetched(ctx, saved.binding, saved.adapter, saved.fetched, saved.Added)
}

// Refetch 重新拉取一个绑定的全部弹幕，返回更新后的绑定和新增条数，见 refetch；适配器的错误转成管理 API 的错误。
func (s *Service) Refetch(ctx context.Context, id int64, replace bool) (View, int64, error) {
	added, err := s.refetch(ctx, nil, id, replace, false)
	if err != nil {
		return View{}, 0, SourceAPIError(err)
	}
	view, err := s.view(ctx, id)
	return view, added, err
}

// refetchBatchRound 一轮顺序批量拉取（定时拉取、按季绑定批量重拉共用）的统计与适配器限流隔离。
type refetchBatchRound struct {
	fetched      int
	failed       int
	dead         int
	danmakuAdded int64
	rateLimited  map[string]struct{} // 本轮已触发限流的适配器 ID，只跳过同适配器剩余绑定
}

func newRefetchBatchRound() *refetchBatchRound {
	return &refetchBatchRound{rateLimited: make(map[string]struct{})}
}

func (r *refetchBatchRound) isRateLimited() bool {
	return len(r.rateLimited) > 0
}

func (r *refetchBatchRound) skipped(adapter string) bool {
	_, limited := r.rateLimited[adapter]
	return limited
}

// record 按 refetch 的返回归类统计；返回非 nil 错误时由调用方决定中止本轮还是继续下一条。
func (r *refetchBatchRound) record(ctx context.Context, adapter string, added int64, err error) error {
	switch srcErr, _ := errors.AsType[*source.Error](err); {
	case err == nil:
		r.fetched++
		r.danmakuAdded += added
	case ctx.Err() != nil:
		return ctx.Err()
	case srcErr != nil && srcErr.Kind == source.RateLimited:
		r.rateLimited[adapter] = struct{}{}
	case srcErr != nil && srcErr.Kind == source.NotFound: // 已标为失效
		r.dead++
	case srcErr != nil:
		r.failed++
	case errors.Is(err, errBindingNotFound), errors.Is(err, errBindingDeleted): // 绑定刚被删除
	default:
		return err
	}
	return nil
}

// BatchRefetchTarget 一条待批量重新拉取的远端绑定（附带适配器 ID 以按适配器隔离限流）。
type BatchRefetchTarget struct {
	ID      int64
	Adapter string
}

// BatchRefetchReport 一轮批量重新拉取的统计结果。
type BatchRefetchReport struct {
	Fetched      int
	Failed       int
	Dead         int
	DanmakuAdded int64
	RateLimited  bool
}

// RefetchBatch 在已持租约下顺序重新拉取一组远端绑定（replace 为 true 时清空后重新拉取）：
// 按适配器隔离限流、跳过已删除的绑定，遇到非预期内部错误时交由 onItemError 记录并计入 Failed 后继续下一条，
// 直到全部处理完或 lease.Context() 取消。
func (s *Service) RefetchBatch(
	lease *database.Lease,
	targets []BatchRefetchTarget,
	replace bool,
	onItemError func(bindingID int64, err error),
) BatchRefetchReport {
	ctx := lease.Context()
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
			if onItemError != nil {
				onItemError(target.ID, err)
			}
		}
	}
	return BatchRefetchReport{
		Fetched:      r.fetched,
		Failed:       r.failed,
		Dead:         r.dead,
		DanmakuAdded: r.danmakuAdded,
		RateLimited:  r.isRateLimited(),
	}
}

// refetch Refetch 的实现，适配器的错误原样返回（*source.Error）。不依赖 HTTP 请求，
// 定时拉取（ScheduledFetchService）和批量重拉（RefetchBatch）也复用它；
// 持租约的调用方传入 lease，所有数据库写入均经 lease.InTx 校验 fencing token。
//   - replace 为 false（重新拉取）：只插入新弹幕，从不删除，平台上已经删掉的弹幕继续保留。
//   - replace 为 true（清空后重新拉取，即管理 API 的 clear）：拉取成功后，在同一个事务里删掉这个绑定的全部弹幕、
//     写入这次的结果；新增条数为这次的总条数。
//   - scheduled 为 true（定时拉取）：成功且无新增弹幕或标失效时递增连续空拉计数；遇限流写短退避而不递增空拉计数。
//
// 拉取失败时记下尝试拉取的时间与失败原因；弹幕源不存在（NotFound）时把绑定标为失效，已保存的弹幕保留；
// 失效的绑定拉取成功后恢复正常并清除失败原因。
// 拉取期间绑定被删除时返回 404"绑定已被删除"，拉取结果丢弃。用弹幕文件建的绑定不能重新拉取（400）。
func (s *Service) refetch(ctx context.Context, lease *database.Lease, id int64, replace, scheduled bool) (int64, error) {
	b, err := s.getBinding(ctx, id)
	if err != nil {
		return 0, err
	}
	if b.Binding.Kind != KindRemote {
		return 0, errNotRemoteBinding
	}
	adapter, err := s.remoteAdapter(b.Binding.ID, b.Adapter)
	if err != nil {
		return 0, err
	}

	fetchCtx, cancel := context.WithTimeout(ctx, source.FetchTimeout) // 拉完才开写入事务
	fetched, err := adapter.Fetch(fetchCtx, b.Ref)
	cancel()
	if err != nil {
		switch srcErr, ok := errors.AsType[*source.Error](err); {
		case !ok || ctx.Err() != nil: // 服务器内部错误、关闭服务：不算一次尝试
		case srcErr.Kind == source.NotFound:
			if err := s.markDead(ctx, lease, b.Binding.ID, adapter.ID(), srcErr, scheduled); err != nil {
				return 0, err
			}
		case srcErr.Kind == source.RateLimited:
			retryAt := time.Now().Add(source.RateLimitBackoff)
			if err := s.recordFetchRateLimited(ctx, lease, b.Binding.ID, &srcErr.Message, retryAt); err != nil {
				return 0, err
			}
		default:
			if err := s.recordFetchAttempt(ctx, lease, b.Binding.ID, &srcErr.Message); err != nil {
				return 0, err
			}
		}
		return 0, err
	}
	fetchedAt := time.Now()

	var (
		updated dao.Binding
		added   int64
	)
	err = s.inTx(ctx, lease, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := lockBinding(ctx, tx, q, id); err != nil {
			return err
		}
		var err error
		updated, added, err = writeDanmaku(ctx, q, id, fetched.Danmaku, replace)
		if err != nil {
			return err
		}
		if err := q.RecordRemoteFetch(ctx, dao.RecordRemoteFetchParams{
			BindingID: id,
			Title:     fetched.Title,
			Duration:  durationInt32(fetched.Duration),
			Added:     added,
			Scheduled: scheduled,
			FetchedAt: fetchedAt,
		}); err != nil {
			return fmt.Errorf("record fetch of binding %d: %w", id, err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.logFetched(ctx, updated, adapter.ID(), fetched, added)
	return added, nil
}

// markDead 重新拉取时弹幕源已不存在：把绑定标为失效并记录原因，已保存的弹幕保留。
// 成功后记一条 info 日志，连同适配器给的原因：422 不经过 errorHandler 的日志，定时拉取时也能看出绑定失效了。
func (s *Service) markDead(ctx context.Context, lease *database.Lease, bindingID int64, adapterID string, reason *source.Error, scheduled bool) error {
	fetchedAt := time.Now()
	err := s.inTx(ctx, lease, func(tx pgx.Tx) error {
		if err := lockBindingTx(ctx, tx, bindingID); err != nil {
			return err
		}
		n, err := s.q.WithTx(tx).MarkBindingRemoteDead(ctx, dao.MarkBindingRemoteDeadParams{
			BindingID: bindingID,
			Error:     &reason.Message,
			Scheduled: scheduled,
			FetchedAt: fetchedAt,
		})
		if err != nil {
			return fmt.Errorf("mark binding %d dead: %w", bindingID, err)
		}
		if n == 0 {
			return errBindingDeleted
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.logger.LogAttrs(ctx, slog.LevelInfo, "binding marked dead",
		slog.Int64("binding_id", bindingID), slog.String("adapter", adapterID), slog.String("reason", reason.Error()))
	return nil
}

// execWithLease 持租约时经 lease.InTx 校验 fencing token 执行单条写入，否则直接落库。
func (s *Service) execWithLease(ctx context.Context, lease *database.Lease, fn func(*dao.Queries) error) error {
	if lease != nil {
		return lease.InTx(ctx, func(tx pgx.Tx) error { return fn(s.q.WithTx(tx)) })
	}
	return fn(s.q)
}

// recordFetchAttempt 拉取失败（弹幕源不存在与限流之外）时记下尝试拉取的时间与原因；绑定已被删除时什么都不做。
func (s *Service) recordFetchAttempt(ctx context.Context, lease *database.Lease, id int64, message *string) error {
	params := dao.RecordRemoteFetchAttemptParams{
		BindingID:   id,
		AttemptedAt: time.Now(),
		Error:       message,
	}
	return s.execWithLease(ctx, lease, func(q *dao.Queries) error {
		if err := q.RecordRemoteFetchAttempt(ctx, params); err != nil {
			return fmt.Errorf("record fetch attempt of binding %d: %w", id, err)
		}
		return nil
	})
}

// recordFetchRateLimited 拉取遇限流时只写入原因与短退避截止时间，不覆盖 fetch_attempted_at。
func (s *Service) recordFetchRateLimited(ctx context.Context, lease *database.Lease, id int64, message *string, retryAfter time.Time) error {
	params := dao.RecordRemoteFetchRateLimitedParams{
		BindingID:  id,
		Error:      message,
		RetryAfter: retryAfter,
	}
	return s.execWithLease(ctx, lease, func(q *dao.Queries) error {
		if err := q.RecordRemoteFetchRateLimited(ctx, params); err != nil {
			return fmt.Errorf("record rate limit backoff of binding %d: %w", id, err)
		}
		return nil
	})
}

// logFetched 每次拉取结束记一条 info 日志：适配器自己的统计加上新增条数和拉取后的总条数；
// 季绑定建出的绑定另记 season_binding_id，能和 "backfill finished" 对上。
func (s *Service) logFetched(ctx context.Context, b dao.Binding, adapterID string, f source.Fetched, added int64) {
	attrs := []slog.Attr{slog.Int64("binding_id", b.ID), slog.Int64("episode_id", b.EpisodeID), slog.String("adapter", adapterID)}
	if b.SeasonBindingID != nil {
		attrs = append(attrs, slog.Int64("season_binding_id", *b.SeasonBindingID))
	}
	attrs = append(attrs, f.LogAttrs...)
	attrs = append(attrs, slog.Int64("added", added), slog.Int("total", int(b.DanmakuCount)))
	s.logger.LogAttrs(ctx, slog.LevelInfo, "danmaku fetched", attrs...)
}

func durationInt32(d *int) *int32 {
	if d == nil {
		return nil
	}
	return new(int32(*d))
}

// remoteAdapter 取远端绑定的适配器；适配器没有注册时返回错误，调用方按服务器内部错误处理。
func (s *Service) remoteAdapter(bindingID int64, adapterID *string) (source.Adapter, error) {
	if adapterID == nil {
		return nil, fmt.Errorf("binding %d: remote binding has no adapter", bindingID)
	}
	adapter, err := s.sources.Get(*adapterID)
	if err != nil {
		return nil, fmt.Errorf("binding %d: %w", bindingID, err)
	}
	return adapter, nil
}
