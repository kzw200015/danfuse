package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// Animeko 与弹弹play 共用的端点参数校验面向用户中文提示。
const (
	ErrInvalidBaseURLMessage   = "服务端地址必须为合法的 http 或 https 地址，且不能包含查询参数或片段"
	ErrInvalidRateLimitMessage = "最小请求间隔必须大于 0（至少 1 毫秒）"
)

// UpdateSourceAnimekoParams 更新 Animeko 远端弹幕源设置的参数。
// Proxy 为 nil 表示保持原值不变，指向空串表示显式清空，指向非空串表示覆盖。
type UpdateSourceAnimekoParams struct {
	BaseURL   string
	RateLimit time.Duration
	Proxy     *string
}

// UpdateSourceAnimeko 校验并更新 Animeko 远端弹幕源配置。
func (s *Service) UpdateSourceAnimeko(ctx context.Context, p UpdateSourceAnimekoParams) error {
	baseURL, err := normalizeBaseURL(p.BaseURL)
	if err != nil {
		return err
	}
	if p.RateLimit < time.Millisecond {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidRateLimitMessage)
	}
	proxy, err := normalizeOptionalProxy(p.Proxy)
	if err != nil {
		return err
	}

	return s.updateLocked(func(next *Snapshot) error {
		if err := s.q.UpdateSourceAnimekoSettings(ctx, dao.UpdateSourceAnimekoSettingsParams{
			BaseUrl:     baseURL,
			RateLimitMs: p.RateLimit.Milliseconds(),
			Proxy:       proxy,
			UpdatedAt:   time.Now(),
		}); err != nil {
			return fmt.Errorf("update source_animeko_settings: %w", err)
		}
		updated, err := loadSourceAnimeko(ctx, s.q)
		if err != nil {
			return err
		}
		next.Sources.Animeko = updated
		return nil
	})
}

// normalizeBaseURL 规整并校验远端源服务端基地址（去首尾空白与末尾斜杠，须为无查询串/片段的 http(s) URL）。
func normalizeBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if err := (config.Animeko{
		BaseURL:   trimmed,
		RateLimit: time.Millisecond,
	}).Validate(); err != nil {
		return "", apierr.ErrBadRequest.WithMessage(ErrInvalidBaseURLMessage)
	}
	return trimmed, nil
}
