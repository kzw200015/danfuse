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

// UpdateSourceDandanplayParams 更新弹弹play 远端弹幕源设置的参数。
// AppID、AppSecret 与 Proxy 为 nil 表示保持原值不变，指向空串表示显式清空，指向非空串表示覆盖。
type UpdateSourceDandanplayParams struct {
	AppID       *string
	AppSecret   *string
	WithRelated bool
	BaseURL     string
	RateLimit   time.Duration
	Proxy       *string
}

// UpdateSourceDandanplay 校验并更新弹弹play 远端弹幕源配置。
func (s *Service) UpdateSourceDandanplay(ctx context.Context, p UpdateSourceDandanplayParams) error {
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

	var appID, appSecret *string
	if p.AppID != nil {
		trimmed := strings.TrimSpace(*p.AppID)
		appID = &trimmed
	}
	if p.AppSecret != nil {
		trimmed := strings.TrimSpace(*p.AppSecret)
		appSecret = &trimmed
	}

	return s.updateLocked(func(next *Snapshot) error {
		row, err := s.q.UpdateSourceDandanplaySettings(ctx, dao.UpdateSourceDandanplaySettingsParams{
			AppID:       appID,
			AppSecret:   appSecret,
			WithRelated: p.WithRelated,
			BaseUrl:     baseURL,
			RateLimitMs: p.RateLimit.Milliseconds(),
			Proxy:       proxy,
			UpdatedAt:   time.Now(),
		})
		if err != nil {
			return fmt.Errorf("update source_dandanplay_settings: %w", err)
		}
		next.Sources.Dandanplay = config.DandanplaySource{
			AppID:       row.AppID,
			AppSecret:   row.AppSecret,
			WithRelated: row.WithRelated,
			BaseURL:     row.BaseUrl,
			RateLimit:   millisToDuration(row.RateLimitMs),
			Proxy:       row.Proxy,
		}
		return nil
	})
}
