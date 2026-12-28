package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// UpdateSourceBilibiliParams 更新 B 站远端弹幕源设置的参数。
// Sessdata 为 nil 表示保持原值不变，指向空串表示显式清空，指向非空串表示覆盖。
type UpdateSourceBilibiliParams struct {
	Sessdata          *string
	RequestsPerSecond float64
	Burst             int
	FetchConcurrency  int
	RequestTimeout    time.Duration
}

// UpdateSourceBilibili 校验并更新 B 站远端弹幕源配置。
func (s *Service) UpdateSourceBilibili(ctx context.Context, p UpdateSourceBilibiliParams) error {
	candidate := settings.Bilibili{
		Sessdata:          derefString(p.Sessdata),
		RequestsPerSecond: p.RequestsPerSecond,
		Burst:             p.Burst,
		FetchConcurrency:  p.FetchConcurrency,
		RequestTimeout:    p.RequestTimeout,
	}
	candidate.Normalize()
	if err := validationAPIError(candidate.Validate()); err != nil {
		return err
	}
	var sessdata *string
	if p.Sessdata != nil {
		sessdata = &candidate.Sessdata
	}

	return s.updateLocked(func() (func(*Snapshot), error) {
		row, err := s.q.UpdateSourceBilibiliSettings(ctx, dao.UpdateSourceBilibiliSettingsParams{
			Sessdata:          sessdata,
			RequestsPerSecond: candidate.RequestsPerSecond,
			Burst:             int32(candidate.Burst),
			FetchConcurrency:  int32(candidate.FetchConcurrency),
			RequestTimeoutMs:  candidate.RequestTimeout.Milliseconds(),
			UpdatedAt:         time.Now(),
		})
		if err != nil {
			return nil, fmt.Errorf("update source_bilibili_settings: %w", err)
		}
		saved := settings.Bilibili{
			Sessdata:          row.Sessdata,
			RequestsPerSecond: row.RequestsPerSecond,
			Burst:             int(row.Burst),
			FetchConcurrency:  int(row.FetchConcurrency),
			RequestTimeout:    millisToDuration(row.RequestTimeoutMs),
		}
		return func(next *Snapshot) { next.Sources.Bilibili = saved }, nil
	})
}

// UpdateSourceBahamutParams 更新动画疯远端弹幕源设置的参数。
// Proxy 为 nil 表示保持原值不变，指向空串表示显式清空，指向非空串表示覆盖。
type UpdateSourceBahamutParams struct {
	RequestsPerSecond float64
	Burst             int
	RequestTimeout    time.Duration
	Proxy             *string
}

// UpdateSourceBahamut 校验并更新动画疯远端弹幕源配置。
func (s *Service) UpdateSourceBahamut(ctx context.Context, p UpdateSourceBahamutParams) error {
	candidate := settings.Bahamut{
		RequestsPerSecond: p.RequestsPerSecond,
		Burst:             p.Burst,
		RequestTimeout:    p.RequestTimeout,
		Proxy:             derefString(p.Proxy),
	}
	candidate.Normalize()
	if err := validationAPIError(candidate.Validate()); err != nil {
		return err
	}
	var proxy *string
	if p.Proxy != nil {
		proxy = &candidate.Proxy
	}

	return s.updateLocked(func() (func(*Snapshot), error) {
		row, err := s.q.UpdateSourceBahamutSettings(ctx, dao.UpdateSourceBahamutSettingsParams{
			RequestsPerSecond: candidate.RequestsPerSecond,
			Burst:             int32(candidate.Burst),
			RequestTimeoutMs:  candidate.RequestTimeout.Milliseconds(),
			Proxy:             proxy,
			UpdatedAt:         time.Now(),
		})
		if err != nil {
			return nil, fmt.Errorf("update source_bahamut_settings: %w", err)
		}
		saved := settings.Bahamut{
			RequestsPerSecond: row.RequestsPerSecond,
			Burst:             int(row.Burst),
			RequestTimeout:    millisToDuration(row.RequestTimeoutMs),
			Proxy:             row.Proxy,
		}
		return func(next *Snapshot) { next.Sources.Bahamut = saved }, nil
	})
}

// UpdateSourceAnimekoParams 更新 Animeko 远端弹幕源设置的参数。
// Proxy 为 nil 表示保持原值不变，指向空串表示显式清空，指向非空串表示覆盖。
type UpdateSourceAnimekoParams struct {
	BaseURL   string
	RateLimit time.Duration
	Proxy     *string
}

// UpdateSourceAnimeko 校验并更新 Animeko 远端弹幕源配置。
func (s *Service) UpdateSourceAnimeko(ctx context.Context, p UpdateSourceAnimekoParams) error {
	candidate := settings.Animeko{
		BaseURL:   p.BaseURL,
		RateLimit: p.RateLimit,
		Proxy:     derefString(p.Proxy),
	}
	candidate.Normalize()
	if err := validationAPIError(candidate.Validate()); err != nil {
		return err
	}
	var proxy *string
	if p.Proxy != nil {
		proxy = &candidate.Proxy
	}

	return s.updateLocked(func() (func(*Snapshot), error) {
		row, err := s.q.UpdateSourceAnimekoSettings(ctx, dao.UpdateSourceAnimekoSettingsParams{
			BaseUrl:     candidate.BaseURL,
			RateLimitMs: candidate.RateLimit.Milliseconds(),
			Proxy:       proxy,
			UpdatedAt:   time.Now(),
		})
		if err != nil {
			return nil, fmt.Errorf("update source_animeko_settings: %w", err)
		}
		saved := settings.Animeko{
			BaseURL:   row.BaseUrl,
			RateLimit: millisToDuration(row.RateLimitMs),
			Proxy:     row.Proxy,
		}
		return func(next *Snapshot) { next.Sources.Animeko = saved }, nil
	})
}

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
	candidate := settings.DandanplaySource{
		AppID:       derefString(p.AppID),
		AppSecret:   derefString(p.AppSecret),
		WithRelated: p.WithRelated,
		BaseURL:     p.BaseURL,
		RateLimit:   p.RateLimit,
		Proxy:       derefString(p.Proxy),
	}
	candidate.Normalize()
	if err := validationAPIError(candidate.Validate()); err != nil {
		return err
	}
	var appID, appSecret, proxy *string
	if p.AppID != nil {
		appID = &candidate.AppID
	}
	if p.AppSecret != nil {
		appSecret = &candidate.AppSecret
	}
	if p.Proxy != nil {
		proxy = &candidate.Proxy
	}

	return s.updateLocked(func() (func(*Snapshot), error) {
		row, err := s.q.UpdateSourceDandanplaySettings(ctx, dao.UpdateSourceDandanplaySettingsParams{
			AppID:       appID,
			AppSecret:   appSecret,
			WithRelated: candidate.WithRelated,
			BaseUrl:     candidate.BaseURL,
			RateLimitMs: candidate.RateLimit.Milliseconds(),
			Proxy:       proxy,
			UpdatedAt:   time.Now(),
		})
		if err != nil {
			return nil, fmt.Errorf("update source_dandanplay_settings: %w", err)
		}
		saved := settings.DandanplaySource{
			AppID:       row.AppID,
			AppSecret:   row.AppSecret,
			WithRelated: row.WithRelated,
			BaseURL:     row.BaseUrl,
			RateLimit:   millisToDuration(row.RateLimitMs),
			Proxy:       row.Proxy,
		}
		return func(next *Snapshot) { next.Sources.Dandanplay = saved }, nil
	})
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}
