// Package service 系统设置的业务层：管理全部 12 张强类型系统设置表的启动初始化（Bootstrap）与实时读写。
//
// 文件划分：
//   - service.go：Service 结构、构造与快照类型
//   - settings.go：按组实时读取与全量快照读取
//   - bootstrap.go：服务启动时逐组按行存在判定导入遗留配置或写入默认值，并对残留旧配置输出汇总警告
//   - dandanplay.go：弹弹 API 访问令牌更新
//   - ch_convert.go：简繁转换策略更新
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
	pool *pgxpool.Pool
	q    *dao.Queries
	log  *slog.Logger
}

func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{
		pool: pool,
		q:    dao.New(pool),
		log:  log,
	}
}

func millisToDuration(ms int64) time.Duration {
	return time.Duration(ms) * time.Millisecond
}
