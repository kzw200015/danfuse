package service

import (
	"context"
	"fmt"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// ErrInvalidDandanplayTokenMessage 面向用户的弹弹 API 令牌校验提示，供 handler 与 service 共用。
const ErrInvalidDandanplayTokenMessage = "访问令牌只能包含字母、数字和 - . _ ~，且不能为 . 或 .."

// UpdateDandanplay 校验并更新弹弹 API 访问令牌（空串表示清空令牌）。
func (s *Service) UpdateDandanplay(ctx context.Context, token string) error {
	if err := (config.Dandanplay{Token: token}).Validate(); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidDandanplayTokenMessage)
	}
	if err := s.q.UpdateDandanplaySettings(ctx, dao.UpdateDandanplaySettingsParams{
		Token:     token,
		UpdatedAt: time.Now(),
	}); err != nil {
		return fmt.Errorf("update dandanplay_settings: %w", err)
	}
	return nil
}
