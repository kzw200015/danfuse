package service

import (
	"context"
	"fmt"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// ValidateSync 校验定时同步配置：interval 为 0（关闭）或 >= 1ms，keepRuns >= 1；不依赖目录源是否启用。
func ValidateSync(cfg config.Sync) error {
	if cfg.Interval < 0 || (cfg.Interval > 0 && cfg.Interval < time.Millisecond) {
		return apierr.ErrBadRequest.WithMessage("定时同步间隔必须为 0 或大于等于 1 毫秒")
	}
	if cfg.KeepRuns < 1 {
		return apierr.ErrBadRequest.WithMessage("同步记录保留次数必须为大于等于 1 的整数")
	}
	if err := cfg.Validate(); err != nil {
		return apierr.ErrBadRequest.WithMessage("定时同步配置不合法")
	}
	return nil
}

// UpdateSync 独立保存定时同步间隔与同步记录保留次数，落库成功后触发已注册的 onSyncChanged 回调。
func (s *Service) UpdateSync(ctx context.Context, cfg config.Sync) error {
	if err := ValidateSync(cfg); err != nil {
		return err
	}
	if err := s.q.UpdateSyncSettings(ctx, dao.UpdateSyncSettingsParams{
		IntervalMs: cfg.Interval.Milliseconds(),
		KeepRuns:   cfg.KeepRuns,
		UpdatedAt:  time.Now(),
	}); err != nil {
		return fmt.Errorf("update sync_settings: %w", err)
	}
	s.notifySyncChanged()
	return nil
}

func (s *Service) notifySyncChanged() {
	for _, fn := range s.onSyncChanged {
		fn()
	}
}
