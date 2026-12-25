// Package service 系统设置的业务层：管理全部 12 张强类型系统设置表的启动初始化（Bootstrap）、
// 进程内中心化只读快照缓存、单一周期刷新（settings:refresh）以及按组变更订阅通知（Subscribe）。
//
// 文件划分：
//   - service.go：Group 枚举、Snapshot、Service 骨架、内存缓存、按组 diff 与订阅通知、定时刷新入口
//   - settings.go：无锁同步读取当前快照、全量刷库同步（Snapshot / Refresh）与按组查库实现
//   - bootstrap.go：服务启动时逐组按行存在判定导入遗留配置或写入默认值，并返回初始完整快照
//   - dandanplay.go：弹弹 API 访问令牌更新
//   - ch_convert.go：简繁转换策略更新
//   - catalog_source.go：目录源（Jellyfin）保存与连接测试
//   - sync.go：定时同步间隔与保留次数更新
//   - scheduled_fetch.go：定时拉取设置更新
//   - follow.go：季绑定追更设置更新
//   - danmaku_file.go：弹幕文件上传上限更新
//   - source_bilibili.go：B 站远端弹幕源配置更新
//   - source_bahamut.go：动画疯远端弹幕源配置更新
//   - source_animeko.go：Animeko 远端弹幕源配置更新
//   - source_dandanplay.go：弹弹play 远端弹幕源配置更新
package service

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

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
	Dandanplay     config.Dandanplay
	CatalogSource  config.CatalogSource
	Sync           config.Sync
	Follow         config.Follow
	ScheduledFetch config.ScheduledFetch
	DanmakuFile    config.DanmakuFile
	Sources        config.Sources
}

// Service 管理全部系统设置表的内存快照缓存、按组订阅通知与数据库持久化。
// 读路径通过 atomic.Pointer 完全无锁；写更新与刷库通过 updateMu 严格串行，防止定时 Refresh 用旧快照覆盖刚写入的新值。
type Service struct {
	pool           *pgxpool.Pool
	q              *dao.Queries
	bg             *background.Manager
	log            *slog.Logger
	jellyfinTester JellyfinTester

	cache    atomic.Pointer[Snapshot]
	updateMu sync.Mutex

	subMu sync.RWMutex
	subs  map[Group][]func(Snapshot)
}

// Option 构造 Service 时的可选装配项（例如注入外部适配器探测接口）。
type Option func(*Service)

// WithJellyfinTester 注入 Jellyfin 连接测试函数（由 internal/app 装配，遵守外部适配器边界）。
func WithJellyfinTester(tester JellyfinTester) Option {
	return func(s *Service) {
		s.jellyfinTester = tester
	}
}

// NewService 使用 Bootstrap 准备好的初始快照构造 Service（构造期零 IO）。
// bg 用于 Start 注册定时刷新任务；不调用 Start 的测试可传 nil。
func NewService(pool *pgxpool.Pool, bg *background.Manager, initial Snapshot, log *slog.Logger, opts ...Option) *Service {
	s := &Service{
		pool: pool,
		q:    dao.New(pool),
		bg:   bg,
		log:  log,
		subs: make(map[Group][]func(Snapshot)),
	}
	stored := cloneSnapshot(initial)
	s.cache.Store(&stored)
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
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

// updateLocked 在串行互斥锁下执行一次写库操作并按组 diff 更新内存快照与同步触发通知。
func (s *Service) updateLocked(fn func(next *Snapshot) error) error {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	next := cloneSnapshot(*s.cache.Load())
	if err := fn(&next); err != nil {
		return err
	}
	s.applySnapshotLocked(next)
	return nil
}

// applySnapshotLocked 对比新旧快照，仅在存在变化组时原子替换缓存并同步触发变化组的全部订阅者。
// 调用方必须持有 s.updateMu。
func (s *Service) applySnapshotLocked(next Snapshot) {
	prev := *s.cache.Load()
	changed := diffGroups(prev, next)
	if len(changed) == 0 {
		return
	}
	stored := cloneSnapshot(next)
	s.cache.Store(&stored)

	for _, group := range changed {
		s.subMu.RLock()
		handlers := slices.Clone(s.subs[group])
		s.subMu.RUnlock()
		for _, fn := range handlers {
			fn(cloneSnapshot(stored))
		}
	}
}

func cloneSnapshot(s Snapshot) Snapshot {
	if s.CatalogSource.Kind == config.KindJellyfin {
		if s.CatalogSource.Jellyfin.Libraries == nil {
			s.CatalogSource.Jellyfin.Libraries = []string{}
		} else {
			s.CatalogSource.Jellyfin.Libraries = slices.Clone(s.CatalogSource.Jellyfin.Libraries)
		}
	} else {
		s.CatalogSource.Jellyfin = config.Jellyfin{}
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

func catalogSourceEqual(a, b config.CatalogSource) bool {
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
