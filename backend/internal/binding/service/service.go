// Package service 绑定的业务层。绑定：一集与一个弹幕源的对应关系。HTTP 在同级的 handler 包，查询在 dao 包（sqlc）。
//   - service.go：Service、错误，以及包内共用的取、锁；
//   - binding.go：不分种类的绑定操作：JSON 视图、剧详情里按集列出、改偏移、删除；
//   - remote.go：贴链接创建（拉取弹幕源的全部弹幕落库）、重新拉取、失效与恢复；
//   - file.go：用弹幕文件建的绑定（创建、追加文件、重新解析、列出与删除单份文件）；
//   - danmaku_write.go：把弹幕写进绑定，远端、文件、槽位共用；danmaku_read.go：查看保存的弹幕、读取一集各绑定的弹幕；
//   - season_slot.go：供季绑定与目录领域调用的事务内方法（CreateFileSetInTx、DeleteFileSetsInTx、
//     CreateRemoteSlotInTx、CreateFileSlotInTx、DeleteSlotsInTx、SetSeasonBindingSlotOffsetsInTx、
//     DeltaSeasonBindingSlotOffsetsInTx）；建出的绑定不能单独删除、追加文件；
//   - scheduled_fetch.go：定时拉取；
//   - season_binding_refetch.go：按季绑定批量重新拉取（按季绑定租约防重入、支持清空后重新拉取、按适配器遇限流中止）。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/kzw200015/danfuse/backend/internal/locks"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/background"
	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

var (
	errSeasonBindingNotFound       = apierr.ErrNotFound.WithMessage("季绑定不存在")
	errNotCollectionSeasonBinding  = apierr.ErrBadRequest.WithMessage("文件夹的季绑定不能重新拉取")
	errEpisodeNotFound             = apierr.ErrNotFound.WithMessage("集不存在")
	errEpisodeDeleted              = apierr.ErrNotFound.WithMessage("这一集已被删除")
	errBindingExists               = apierr.ErrConflict.WithMessage("这一集已经绑定过这个弹幕源")
	errBindingNotFound             = apierr.ErrNotFound.WithMessage("绑定不存在")
	errBindingDeleted              = apierr.ErrNotFound.WithMessage("绑定已被删除")
	errNotRemoteBinding            = apierr.ErrBadRequest.WithMessage("用弹幕文件建的绑定不能重新拉取")
	errSeasonBindingRefetchRunning = apierr.ErrConflict.WithMessage("这个季绑定正在批量重新拉取")
	errShuttingDown                = apierr.ErrServiceUnavailable.WithMessage("服务正在关闭")
	errInvalidOffset               = apierr.ErrBadRequest.WithMessage("偏移须在正负一天以内")
	errBatchOffsetOutOfRange       = apierr.ErrBadRequest.WithMessage("批量叠加后部分绑定的偏移超出正负一天范围，未做修改")
)

// errBuiltBinding 季绑定建出的绑定不能单独删除、追加文件，title 是建出它的季绑定的名称。
func errBuiltBinding(title string) error {
	return apierr.ErrConflict.WithMessage(fmt.Sprintf("这个绑定由季绑定「%s」建出，不能单独删除或追加文件；要改，去季面板编辑季绑定", title))
}

// 绑定的 kind：弹幕源的形态（见 docs/adr/0012）。
const (
	KindRemote = "remote" // 贴链接或合集补建出的，按适配器和 ref 能重新拉取
	KindFile   = "file"   // 上传的一组弹幕文件或文件夹条目，关联一个 file_set
)

// Service 绑定：贴链接创建，拉取弹幕源的全部弹幕落库；重新拉取、改偏移与删除。
// 用弹幕文件建的绑定（创建、追加文件、重新解析）见 file.go，季绑定的槽位与文件集见 season_slot.go。
// 拉取（网络请求）都在事务之外，拉完才开写入事务，写入事务开头按全局偏序获取事务级咨询锁（结构共享锁 → 绑定对象锁），
// 并发靠事务级咨询锁、外键级联和唯一约束。
type Service struct {
	pool    *pgxpool.Pool
	q       *dao.Queries
	sources *source.Registry
	bg      *background.Manager
	logger  *slog.Logger
	taskSeq atomic.Uint64
}

func NewService(pool *pgxpool.Pool, sources *source.Registry, bg *background.Manager, logger *slog.Logger) *Service {
	return &Service{pool: pool, q: dao.New(pool), sources: sources, bg: bg, logger: logger}
}

// inTx 在短事务里执行 fn；持有租约时先校验 fencing token 并收紧服务端事务超时。
func (s *Service) inTx(ctx context.Context, lease *database.Lease, fn func(pgx.Tx) error) error {
	if lease != nil {
		return lease.InTx(ctx, fn)
	}
	return pgx.BeginFunc(ctx, s.pool, fn)
}

// ensureEpisodeExists 在已持结构锁的事务内确认这一集仍然存在；已被删除时返回 gone。
func ensureEpisodeExists(ctx context.Context, q *dao.Queries, id int64, gone error) error {
	exists, err := q.EpisodeExists(ctx, id)
	if err != nil {
		return fmt.Errorf("check episode %d: %w", id, err)
	}
	if !exists {
		return gone
	}
	return nil
}

// getBinding 取出绑定连同其子表信息，不存在时返回 404"绑定不存在"。
func (s *Service) getBinding(ctx context.Context, id int64) (dao.GetBindingRow, error) {
	return getBindingWith(ctx, s.q, id)
}

func getBindingWith(ctx context.Context, q *dao.Queries, id int64) (dao.GetBindingRow, error) {
	b, err := q.GetBinding(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return dao.GetBindingRow{}, errBindingNotFound
		}
		return dao.GetBindingRow{}, fmt.Errorf("get binding %d: %w", id, err)
	}
	return b, nil
}

// lockBindingTx 按全局偏序依次获取结构共享锁与绑定排他咨询锁。
func lockBindingTx(ctx context.Context, tx pgx.Tx, id int64) error {
	if err := database.AdvisoryLock(ctx, tx, database.LockShared, database.NewLockKey(locks.LockStructure)); err != nil {
		return err
	}
	return database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(locks.LockBinding, id))
}

// lockBinding 重新拉取、追加文件写入事务开头：
// 依次获取结构共享锁与绑定排他咨询锁，再确认绑定仍然存在；绑定已被删除时返回 404"绑定已被删除"。
func lockBinding(ctx context.Context, tx pgx.Tx, q *dao.Queries, id int64) error {
	if err := lockBindingTx(ctx, tx, id); err != nil {
		return err
	}
	exists, err := q.BindingExists(ctx, id)
	if err != nil {
		return fmt.Errorf("check binding %d: %w", id, err)
	}
	if !exists {
		return errBindingDeleted
	}
	return nil
}

// lockBindingWithSource 修改标题、重新解析、删单份文件或删除绑定的写入事务开头：
// 依次获取结构共享锁与绑定排他咨询锁，再读取校验与 file_set 回收所需的列；不存在时返回 404"绑定不存在"。
func lockBindingWithSource(ctx context.Context, tx pgx.Tx, q *dao.Queries, id int64) (dao.GetBindingWithSourceRow, error) {
	if err := lockBindingTx(ctx, tx, id); err != nil {
		return dao.GetBindingWithSourceRow{}, err
	}
	row, err := q.GetBindingWithSource(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dao.GetBindingWithSourceRow{}, errBindingNotFound
	}
	if err != nil {
		return dao.GetBindingWithSourceRow{}, fmt.Errorf("get binding %d: %w", id, err)
	}
	return row, nil
}

// checkNotBuilt 季绑定建出的绑定（随季绑定的表单增删）不能单独删除、追加文件：返回 409，提示写明建出它的季绑定。
func checkNotBuilt(ctx context.Context, q *dao.Queries, bindingID int64, seasonBindingID *int64) error {
	if seasonBindingID == nil {
		return nil
	}
	title, err := q.GetSeasonBindingTitle(ctx, *seasonBindingID)
	if errors.Is(err, pgx.ErrNoRows) { // 季绑定刚被删除，它建出的绑定随之删除
		return errBindingNotFound
	}
	if err != nil {
		return fmt.Errorf("get season binding %d of binding %d: %w", *seasonBindingID, bindingID, err)
	}
	return errBuiltBinding(title)
}
