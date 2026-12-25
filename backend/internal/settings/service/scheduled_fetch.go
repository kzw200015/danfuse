package service

import (
	"context"
	"fmt"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// MaxScheduledFetchInterval 定时拉取基础间隔上限（与 config.MaxScheduledFetchInterval 一致）。
const MaxScheduledFetchInterval = config.MaxScheduledFetchInterval

// 面向用户的定时拉取设置校验提示，供 handler 与 service 共用。
const (
	ErrInvalidScheduledFetchIntervalMessage = "定时拉取间隔必须大于 0（至少 1 毫秒）"
	ErrInvalidScheduledFetchWindowMessage   = "定时拉取有效窗口不能为负数（设为 0 关闭，否则至少 1 毫秒）"
)

// UpdateScheduledFetch 校验并更新定时拉取设置，落库成功后同步更新内存快照并按 GroupScheduledFetch 触发订阅通知。
func (s *Service) UpdateScheduledFetch(ctx context.Context, cfg config.ScheduledFetch) error {
	if cfg.Interval < time.Millisecond || cfg.Interval > config.MaxScheduledFetchInterval {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidScheduledFetchIntervalMessage)
	}
	if cfg.Window < 0 || (cfg.Window > 0 && cfg.Window < time.Millisecond) {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidScheduledFetchWindowMessage)
	}
	return s.updateLocked(func(next *Snapshot) error {
		if err := s.q.UpdateScheduledFetchSettings(ctx, dao.UpdateScheduledFetchSettingsParams{
			IntervalMs: cfg.Interval.Milliseconds(),
			WindowMs:   cfg.Window.Milliseconds(),
			UpdatedAt:  time.Now(),
		}); err != nil {
			return fmt.Errorf("update scheduled_fetch_settings: %w", err)
		}
		next.ScheduledFetch = cfg
		return nil
	})
}
