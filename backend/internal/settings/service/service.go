// Package service 系统设置的业务层：管理全部 12 张强类型系统设置表的启动初始化（Bootstrap）、
// 进程内中心化只读快照缓存、单一周期刷新（settings:refresh）以及按组变更订阅通知（Subscribe）。
//
// 文件划分：
//   - service.go：Group 枚举、Snapshot、Service 骨架、内存缓存、按组 diff 与锁外通知、定时刷新入口
//   - settings.go：无锁同步读取当前快照、单查询全量刷库同步（Snapshot / Refresh）与行映射
//   - bootstrap.go：服务启动时逐组按行存在判定导入遗留配置或写入默认值，并返回初始完整快照
//   - general.go：常规与后台调度设置更新（弹弹 API 令牌、简繁转换、定时同步、追更、定时拉取、弹幕文件上限）
//   - sources.go：四个远端弹幕源配置更新（B 站、动画疯、Animeko、弹弹play）
//   - catalog_source.go：目录源（Jellyfin）保存与连接测试
package service

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/gokit/background"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// validationAPIError 将 settings 根包的 *settings.ValidationError 统一转换为 400 apierr.Error。
func validationAPIError(err error) error {
	if err == nil {
		return nil
	}
	if ve, ok := errors.AsType[*settings.ValidationError](err); ok {
		return apierr.ErrBadRequest.WithMessage(ve.UserMessage)
	}
	return err
}

const (
	// RefreshInterval 进程内唯一的系统设置数据库兜底刷新周期（用于多实例收敛）。
	RefreshInterval = time.Minute

	refreshTaskID = "settings:refresh"
)

// Group 标识系统设置的独立配置组（覆盖全部 12 张强类型设置表，目录源主子表归为 GroupCatalogSource）。
type Group uint8

const (
	GroupDandanplay Group = iota
	GroupChConvert
	GroupCatalogSource
	GroupSync
	GroupFollow
	GroupScheduledFetch
	GroupDanmakuFile
	GroupSourceBilibili
	GroupSourceBahamut
	GroupSourceAnimeko
	GroupSourceDandanplay
)

// Snapshot 全部 12 张系统设置表的完整不可变内存快照（包含凭据明文，仅供内部消费与测试，禁止直接序列化对外输出）。
type Snapshot struct {
	ChConvert      chconvert.Policy
	Dandanplay     settings.Dandanplay
	CatalogSource  settings.CatalogSource
	Sync           settings.Sync
	Follow         settings.Follow
	ScheduledFetch settings.ScheduledFetch
	DanmakuFile    settings.DanmakuFile
	Sources        settings.Sources
}

// Service 管理全部系统设置表的内存快照缓存、按组订阅通知与数据库持久化。
//
// 并发与锁分层（严格不嵌套持有 IO 锁与通知锁，避免阻塞读请求或订阅回调重入死锁）：
//   - 内存读路径（Current 及各组 getter）：通过 atomic.Pointer 完全无锁；
//   - 查库读路径（Snapshot / Refresh）：完全在锁外执行单条 SQL，通过 writeGen 乐观校验避免旧读覆盖刚落库的新写；
//   - 写路径（Update*）：writeMu 串行化本机写库，cacheMu 仅做微秒级内存快照替换与 writeGen 递增；
//   - 通知路径：在释放 writeMu / cacheMu 之后，经 notifyMu 串行读取最新快照派发订阅回调，确保单组通知单调不回退。
type Service struct {
	pool           *pgxpool.Pool
	q              *dao.Queries
	bg             *background.Manager
	log            *slog.Logger
	jellyfinTester JellyfinTester

	cache    atomic.Pointer[Snapshot]
	writeGen atomic.Uint64
	writeMu  sync.Mutex
	cacheMu  sync.Mutex
	notifyMu sync.Mutex

	subMu sync.RWMutex
	subs  map[Group][]func(Snapshot)
}

// NewService 使用 Bootstrap 准备好的初始快照构造 Service（构造期零 IO）。
// bg 用于 Start 注册定时刷新任务，jellyfinTester 用于目录源连接测试；不需要对应能力的测试可传 nil。
func NewService(
	pool *pgxpool.Pool,
	bg *background.Manager,
	initial Snapshot,
	jellyfinTester JellyfinTester,
	log *slog.Logger,
) *Service {
	s := &Service{
		pool:           pool,
		q:              dao.New(pool),
		bg:             bg,
		log:            log,
		jellyfinTester: jellyfinTester,
		subs:           make(map[Group][]func(Snapshot)),
	}
	stored := cloneSnapshot(initial)
	s.cache.Store(&stored)
	return s
}

// Start 向中心后台任务管理器注册进程内唯一的系统设置定时刷新任务（settings:refresh，每分钟刷库 diff 并通知变化组）。
func (s *Service) Start() error {
	if s.bg == nil {
		panic("settings: nil background manager")
	}
	return s.bg.Add(refreshTaskID, background.Periodic(RefreshInterval, RefreshInterval, s.refreshTick))
}

func (s *Service) refreshTick(ctx context.Context) {
	if err := s.Refresh(ctx); err != nil && ctx.Err() == nil {
		s.log.ErrorContext(ctx, "refresh settings failed", "error", err)
	}
}

// Subscribe 注册指定配置组的变更订阅函数。
// 当该组配置在本机保存、定时刷新或 GET /api/settings 刷库中实际发生变化时，按注册顺序同步调用 fn（入参为已生效的新快照）。
func (s *Service) Subscribe(group Group, fn func(Snapshot)) {
	if fn == nil {
		return
	}
	s.subMu.Lock()
	s.subs[group] = append(s.subs[group], fn)
	s.subMu.Unlock()
}

// Current 无锁同步读取当前内存快照的副本（对包含的切片做防御性拷贝，调用方可安全使用）。
func (s *Service) Current() Snapshot {
	return cloneSnapshot(*s.cache.Load())
}

// updateLocked 在 writeMu 下串行写库，成功后在微秒级 cacheMu 内基于最新内存快照应用增量变更并递增 writeGen，
// 防止写库期间并发 Refresh/Snapshot 刷入的其他配置组新值被旧快照覆盖回退，随后在锁外同步派发变化组通知。
func (s *Service) updateLocked(write func() (func(*Snapshot), error)) error {
	var changed []Group

	s.writeMu.Lock()
	apply, err := write()
	if err != nil {
		s.writeMu.Unlock()
		return err
	}
	s.cacheMu.Lock()
	next := *s.cache.Load()
	apply(&next)
	s.writeGen.Add(1)
	changed = s.storeSnapshotLocked(next)
	s.cacheMu.Unlock()
	s.writeMu.Unlock()

	s.notifyGroups(changed)
	return nil
}

// storeSnapshotLocked 对比新旧快照，仅在存在变化组时原子替换内存缓存并返回变化组清单。
// 调用方必须持有 s.cacheMu。
func (s *Service) storeSnapshotLocked(next Snapshot) []Group {
	prev := *s.cache.Load()
	changed := diffGroups(prev, next)
	if len(changed) == 0 {
		return nil
	}
	stored := cloneSnapshot(next)
	s.cache.Store(&stored)
	return changed
}

// notifyGroups 在不持有 writeMu / cacheMu 的前提下，按 notifyMu 串行读取当前最新快照并派发变化组订阅者，
// 保证同一配置组不会因并发通知乱序而用旧快照覆盖新快照，同时避免订阅回调重入读路径发生死锁。
func (s *Service) notifyGroups(changed []Group) {
	if len(changed) == 0 {
		return
	}
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()

	latest := *s.cache.Load()
	for _, group := range changed {
		s.subMu.RLock()
		handlers := slices.Clone(s.subs[group])
		s.subMu.RUnlock()
		for _, fn := range handlers {
			fn(cloneSnapshot(latest))
		}
	}
}

func cloneSnapshot(s Snapshot) Snapshot {
	if s.CatalogSource.Kind == settings.KindJellyfin {
		if s.CatalogSource.Jellyfin.Libraries == nil {
			s.CatalogSource.Jellyfin.Libraries = []string{}
		} else {
			s.CatalogSource.Jellyfin.Libraries = slices.Clone(s.CatalogSource.Jellyfin.Libraries)
		}
	} else {
		s.CatalogSource.Jellyfin = settings.Jellyfin{}
	}
	return s
}

func diffGroups(prev, next Snapshot) []Group {
	var changed []Group
	if prev.Dandanplay != next.Dandanplay {
		changed = append(changed, GroupDandanplay)
	}
	if prev.ChConvert != next.ChConvert {
		changed = append(changed, GroupChConvert)
	}
	if !catalogSourceEqual(prev.CatalogSource, next.CatalogSource) {
		changed = append(changed, GroupCatalogSource)
	}
	if prev.Sync != next.Sync {
		changed = append(changed, GroupSync)
	}
	if prev.Follow != next.Follow {
		changed = append(changed, GroupFollow)
	}
	if prev.ScheduledFetch != next.ScheduledFetch {
		changed = append(changed, GroupScheduledFetch)
	}
	if prev.DanmakuFile != next.DanmakuFile {
		changed = append(changed, GroupDanmakuFile)
	}
	if prev.Sources.Bilibili != next.Sources.Bilibili {
		changed = append(changed, GroupSourceBilibili)
	}
	if prev.Sources.Bahamut != next.Sources.Bahamut {
		changed = append(changed, GroupSourceBahamut)
	}
	if prev.Sources.Animeko != next.Sources.Animeko {
		changed = append(changed, GroupSourceAnimeko)
	}
	if prev.Sources.Dandanplay != next.Sources.Dandanplay {
		changed = append(changed, GroupSourceDandanplay)
	}
	return changed
}

func catalogSourceEqual(a, b settings.CatalogSource) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == "" {
		return true
	}
	return a.Jellyfin.URL == b.Jellyfin.URL &&
		a.Jellyfin.PublicURL == b.Jellyfin.PublicURL &&
		a.Jellyfin.APIKey == b.Jellyfin.APIKey &&
		slices.Equal(a.Jellyfin.Libraries, b.Jellyfin.Libraries) &&
		a.Jellyfin.ListTimeout == b.Jellyfin.ListTimeout &&
		a.Jellyfin.PosterTimeout == b.Jellyfin.PosterTimeout
}

func millisToDuration(ms int64) time.Duration {
	return time.Duration(ms) * time.Millisecond
}
