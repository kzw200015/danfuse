// Package service 季绑定的业务层：合集与文件夹的季绑定、派生、补建与追更，文件划分见 Service 的注释。
// HTTP 在同级的 handler 包，查询在 dao 包（sqlc）。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/naming"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

var (
	errSeasonNotFound         = apierr.ErrNotFound.WithMessage("季不存在")
	errSeasonDeleted          = apierr.ErrNotFound.WithMessage("这一季已被删除")
	errMovieSeasonUnsupported = apierr.ErrBadRequest.WithMessage("电影不支持季绑定，请在正片直接绑定")
	errSeasonBindingNotFound  = apierr.ErrNotFound.WithMessage("季绑定不存在")
	errBackfillRunning        = apierr.ErrConflict.WithMessage("正在补建")
	errNotCollection          = apierr.ErrBadRequest.WithMessage("这不是合集的季绑定")
	errShuttingDown           = apierr.ErrServiceUnavailable.WithMessage("服务正在关闭")
)

// 季绑定的种类（season_bindings.kind）。
const (
	KindCollection = "collection" // 合集的季绑定：按表单在后台补建出远端绑定，可以追更
	KindFolder     = "folder"     // 文件夹的季绑定：按表单当场建出文件绑定，文件存在条目上
)

// Service 季绑定：一季与一个合集、或一个上传的弹幕文件夹的对应关系，保存着一份表单（见 GLOSSARY），
// 各集的绑定一律按表单建出，放在季绑定在那一集的槽位里（binding.Service 的 XxxSlotInTx）。
// 每个条目按集号对应落到哪一集、槽位要新建还是替换，都由派生函数 Derive 算出，输入的组装见 derive_input.go。
//
// 文件划分：service.go 是 Service、错误、预览缓存与共用的取、锁；season_binding.go 是不分种类的操作（详情、剧详情里的列表、开关追更、
// 按种类分派的立即补建、批量改偏移、删除）；collection.go、backfill.go 是合集（列出、创建、后台补建与追更），
// folder.go 与 folder_upload.go 是文件夹与上传分组；条目覆盖的校验、过滤与持久化在 override.go；
// 派生在 derive.go（纯计算）与 derive_input.go（组装输入）；JSON 的形状在 view.go。
//
// 后台补建的生命周期统一由 background.Manager 管理：Start 注册追更扫描任务，手动触发经 Manager.Add 启动独立子任务，
// 都使用各自独立的后台 ctx，不用 HTTP 请求的 ctx；关闭时 Manager 取消全部子任务并等它们返回，之后 main 才关闭连接池。
// "补建中"以按季绑定的租约（database.LeaseSeasonBackfill）为准，多实例同样成立，季绑定上不存运行状态。
// 网络请求都在事务之外；写入事务开头按全局偏序获取事务级咨询锁（结构锁 → 季绑定对象锁），
// 删季绑定、保存表单、补建替换槽位等涉及级联删绑定/回收文件集的操作持结构排他锁，日常创建、补建新增与改偏移持结构共享锁。
const (
	previewCacheTTL   = 5 * time.Minute
	previewCacheLimit = 32
)

// listedSnapshot 创建/保存后随本次触发透传给紧接补建的合集快照，避免重复列合集。
type listedSnapshot struct {
	adapter string
	ref     string // CanonicalRef
	col     source.Collection
}

type cachedPreview struct {
	adapter  source.Collector
	listed   []listedCandidate
	cachedAt time.Time
}

type Service struct {
	pool       *pgxpool.Pool // 开事务，拿按季绑定的租约
	q          *dao.Queries
	sources    *source.Registry
	bindings   *bindingsvc.Service                          // 槽位里的绑定由它写入
	bg         *background.Manager                          // 中心后台任务管理器：追更扫描与手动补建子任务
	loadFollow func(context.Context) (config.Follow, error) // 实时读取最新追更时间规则
	followWake chan struct{}                                // 非阻塞唤醒追更调度循环
	logger     *slog.Logger
	taskSeq    atomic.Uint64

	previewMu    sync.Mutex
	previewCache map[string]cachedPreview // 预览结果短时缓存（按链接），调整集号规则/集号对应时零远端请求
}

func NewService(
	pool *pgxpool.Pool,
	sources *source.Registry,
	bindings *bindingsvc.Service,
	bg *background.Manager,
	loadFollow func(context.Context) (config.Follow, error),
	logger *slog.Logger,
) *Service {
	if loadFollow == nil {
		panic("seasonbinding: nil follow config loader")
	}
	return &Service{
		pool:         pool,
		q:            dao.New(pool),
		sources:      sources,
		bindings:     bindings,
		bg:           bg,
		loadFollow:   loadFollow,
		followWake:   make(chan struct{}, 1),
		logger:       logger,
		previewCache: make(map[string]cachedPreview),
	}
}

func (s *Service) getPreviewCache(key string) (source.Collector, []listedCandidate, bool) {
	now := time.Now()
	s.previewMu.Lock()
	entry, ok := s.previewCache[key]
	if ok && now.Sub(entry.cachedAt) > previewCacheTTL {
		delete(s.previewCache, key)
		ok = false
	}
	s.previewMu.Unlock()
	if !ok {
		return nil, nil, false
	}
	return entry.adapter, entry.listed, true
}

func (s *Service) putPreviewCache(key string, adapter source.Collector, listed []listedCandidate) {
	now := time.Now()
	s.previewMu.Lock()
	defer s.previewMu.Unlock()
	for k, v := range s.previewCache {
		if now.Sub(v.cachedAt) > previewCacheTTL {
			delete(s.previewCache, k)
		}
	}
	if _, exists := s.previewCache[key]; !exists && len(s.previewCache) >= previewCacheLimit {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range s.previewCache {
			if oldestKey == "" || v.cachedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.cachedAt
			}
		}
		if oldestKey != "" {
			delete(s.previewCache, oldestKey)
		}
	}
	s.previewCache[key] = cachedPreview{adapter: adapter, listed: listed, cachedAt: now}
}

func (s *Service) deletePreviewCache(keys ...string) {
	s.previewMu.Lock()
	for _, key := range keys {
		delete(s.previewCache, key)
	}
	s.previewMu.Unlock()
}

// getSeasonBinding 读季绑定连同合集子表信息，不存在时返回 gone（管理 API 为 404，补建时为 errSeasonBindingGone）。
func (s *Service) getSeasonBinding(ctx context.Context, id int64, gone error) (dao.GetSeasonBindingRow, error) {
	sb, err := s.q.GetSeasonBinding(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dao.GetSeasonBindingRow{}, gone
	}
	if err != nil {
		return dao.GetSeasonBindingRow{}, fmt.Errorf("get season binding %d: %w", id, err)
	}
	return sb, nil
}

// getCollection 读合集的季绑定：不存在时 404，文件夹的季绑定 400（种类不符）。种类建出后不变，在事务之外判断即可。
func (s *Service) getCollection(ctx context.Context, id int64) (dao.GetSeasonBindingRow, error) {
	return s.getKind(ctx, id, KindCollection, errNotCollection)
}

// getKind 读种类为 kind 的季绑定：不存在时 404，种类不符时返回 mismatch（400）。
func (s *Service) getKind(ctx context.Context, id int64, kind string, mismatch error) (dao.GetSeasonBindingRow, error) {
	sb, err := s.getSeasonBinding(ctx, id, errSeasonBindingNotFound)
	if err == nil && sb.SeasonBinding.Kind != kind {
		return dao.GetSeasonBindingRow{}, mismatch
	}
	return sb, err
}

// ensureTVSeason 确认这一季存在且所属剧为剧集（非电影），返回季号；
// 不存在时返回 gone，所属剧为电影时返回 400（电影不支持季绑定）。事务外或已持结构锁的事务内均可使用。
func ensureTVSeason(ctx context.Context, q *dao.Queries, id int64, gone error) (int, error) {
	meta, err := q.GetSeasonMeta(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, gone
	}
	if err != nil {
		return 0, fmt.Errorf("get season %d: %w", id, err)
	}
	if naming.SeriesType(meta.SeriesType) == naming.TypeMovie {
		return 0, errMovieSeasonUnsupported
	}
	return int(meta.Number), nil
}

// lockSeasonBindingShared 在事务内依次获取结构共享锁与季绑定排他咨询锁，再读取最新季绑定行。
// 适用于不删除槽位、不回收 file_sets 的写入（如批量改偏移）。季绑定已被删除时返回 404"季绑定不存在"。
func lockSeasonBindingShared(ctx context.Context, tx pgx.Tx, q *dao.Queries, id int64) (dao.SeasonBinding, error) {
	if err := database.AdvisoryLock(ctx, tx, database.LockShared, database.NewLockKey(database.LockStructure)); err != nil {
		return dao.SeasonBinding{}, err
	}
	return lockSeasonBindingAfterStructure(ctx, tx, q, id)
}

// lockSeasonBindingExclusive 在事务内依次获取结构排他锁与季绑定排他咨询锁，再读取最新季绑定行。
// 适用于可能删除槽位或级联删绑定/回收 file_sets 的写入（保存表单、删除季绑定、文件夹保存与补建）。
// 季绑定已被删除时返回 404"季绑定不存在"。
func lockSeasonBindingExclusive(ctx context.Context, tx pgx.Tx, q *dao.Queries, id int64) (dao.SeasonBinding, error) {
	if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockStructure)); err != nil {
		return dao.SeasonBinding{}, err
	}
	return lockSeasonBindingAfterStructure(ctx, tx, q, id)
}

func lockSeasonBindingAfterStructure(ctx context.Context, tx pgx.Tx, q *dao.Queries, id int64) (dao.SeasonBinding, error) {
	if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockSeasonBinding, id)); err != nil {
		return dao.SeasonBinding{}, err
	}
	sb, err := q.GetSeasonBindingRow(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dao.SeasonBinding{}, errSeasonBindingNotFound
	}
	if err != nil {
		return dao.SeasonBinding{}, fmt.Errorf("get season binding %d: %w", id, err)
	}
	return sb, nil
}

// emptyIfNull null 读作空串。
func emptyIfNull(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// nullIfEmpty 空串存为 null。
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
