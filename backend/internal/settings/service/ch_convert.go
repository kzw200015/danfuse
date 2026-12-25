package service

import (
	"context"
	"fmt"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// ErrInvalidChConvertModeMessage 面向用户的简繁转换策略校验提示，供 handler 与 service 共用。
const ErrInvalidChConvertModeMessage = "简繁转换模式必须是 follow、none、simplified 或 traditional"

// UpdateChConvert 校验并更新弹弹 API 默认简繁转换策略，落库后同步更新内存快照并通知订阅者。
func (s *Service) UpdateChConvert(ctx context.Context, policy chconvert.Policy) error {
	if !policy.Valid() {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidChConvertModeMessage)
	}
	return s.updateLocked(func(next *Snapshot) error {
		if err := s.q.UpdateChConvertSettings(ctx, dao.UpdateChConvertSettingsParams{
			Mode:      string(policy),
			UpdatedAt: time.Now(),
		}); err != nil {
			return fmt.Errorf("update ch_convert_settings: %w", err)
		}
		next.ChConvert = policy
		return nil
	})
}
