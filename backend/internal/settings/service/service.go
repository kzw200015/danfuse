// Package service 系统设置的业务层：管理全部 12 张强类型系统设置表的启动初始化（Bootstrap）与实时读写。
//
// 文件划分：
//   - service.go：Service 结构、构造与快照类型
//   - settings.go：按组实时读取与全量快照读取
//   - bootstrap.go：服务启动时逐组按行存在判定导入遗留配置或写入默认值，并对残留旧配置输出汇总警告
//   - dandanplay.go：弹弹 API 访问令牌更新
//   - ch_convert.go：简繁转换策略更新
//   - catalog_source.go：目录源（Jellyfin）保存与连接测试
//   - sync.go：定时同步间隔与保留次数更新
//   - scheduled_fetch.go：定时拉取设置更新与本机唤醒通知
//   - follow.go：季绑定追更设置更新与本机唤醒通知
//   - danmaku_file.go：弹幕文件上传上限更新
//   - source_bilibili.go：B 站远端弹幕源配置更新
//   - source_bahamut.go：动画疯远端弹幕源配置更新
//   - source_animeko.go：Animeko 远端弹幕源配置更新
//   - source_dandanplay.go：弹弹play 远端弹幕源配置更新
package service

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// Snapshot 全部 12 组系统设置的完整内存快照（包含凭据明文，仅供内部消费与测试，禁止直接序列化对外输出）。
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

// Service 管理全部系统设置表的初始化与读写。
type Service struct {
	pool                    *pgxpool.Pool
	q                       *dao.Queries
	log                     *slog.Logger
	jellyfinTester          JellyfinTester
	onCatalogSourceChanged  []func()
	onSyncChanged           []func()
	onScheduledFetchUpdated func()
	onFollowUpdated         func()
}

// Option 构造 Service 时的可选装配项（例如注入外部适配器探测接口）。
type Option func(*Service)

// WithJellyfinTester 注入 Jellyfin 连接测试函数（由 internal/app 装配，遵守外部适配器边界）。
func WithJellyfinTester(tester JellyfinTester) Option {
	return func(s *Service) {
		s.jellyfinTester = tester
	}
}

func NewService(pool *pgxpool.Pool, log *slog.Logger, opts ...Option) *Service {
	s := &Service{
		pool: pool,
		q:    dao.New(pool),
		log:  log,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// OnCatalogSourceChanged 注册目录源保存成功后的非阻塞回调（用于通知后台定时同步循环重新计算调度）。
// 仅在应用装配阶段调用。
func (s *Service) OnCatalogSourceChanged(fn func()) {
	if fn != nil {
		s.onCatalogSourceChanged = append(s.onCatalogSourceChanged, fn)
	}
}

// OnSyncChanged 注册定时同步设置保存成功后的非阻塞回调（用于通知后台定时同步循环重新计算调度）。
// 仅在应用装配阶段调用。
func (s *Service) OnSyncChanged(fn func()) {
	if fn != nil {
		s.onSyncChanged = append(s.onSyncChanged, fn)
	}
}

// OnScheduledFetchUpdated 注册定时拉取设置保存落库后的非阻塞唤醒回调（仅在应用装配阶段调用，保持零跨领域反向依赖）。
func (s *Service) OnScheduledFetchUpdated(fn func()) {
	s.onScheduledFetchUpdated = fn
}

// OnFollowUpdated 注册季绑定追更设置保存落库后的非阻塞唤醒回调（仅在应用装配阶段调用，保持零跨领域反向依赖）。
func (s *Service) OnFollowUpdated(fn func()) {
	s.onFollowUpdated = fn
}

func millisToDuration(ms int64) time.Duration {
	return time.Duration(ms) * time.Millisecond
}
