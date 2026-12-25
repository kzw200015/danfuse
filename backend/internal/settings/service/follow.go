package service

import (
	"context"
	"fmt"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// 面向用户的季绑定追更设置校验提示，供 handler 与 service 共用。
const (
	ErrInvalidFollowScanIntervalMessage  = "后台扫描间隔必须大于 0（至少 1 毫秒）"
	ErrInvalidFollowCheckIntervalMessage = "合集检查周期必须大于 0（至少 1 毫秒）"
)

// UpdateFollow 校验并更新季绑定追更设置，落库成功后同步更新内存快照并按 GroupFollow 触发订阅通知。
func (s *Service) UpdateFollow(ctx context.Context, cfg config.Follow) error {
	if cfg.ScanInterval < time.Millisecond {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidFollowScanIntervalMessage)
	}
	if cfg.CheckInterval < time.Millisecond {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidFollowCheckIntervalMessage)
	}
	return s.updateLocked(func(next *Snapshot) error {
		if err := s.q.UpdateFollowSettings(ctx, dao.UpdateFollowSettingsParams{
			ScanIntervalMs:  cfg.ScanInterval.Milliseconds(),
			CheckIntervalMs: cfg.CheckInterval.Milliseconds(),
			UpdatedAt:       time.Now(),
		}); err != nil {
			return fmt.Errorf("update follow_settings: %w", err)
		}
		next.Follow = cfg
		return nil
	})
}
