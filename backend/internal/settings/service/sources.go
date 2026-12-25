package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// 远端弹幕源参数校验的面向用户中文提示（绝不含敏感值），供 handler 与 service 共用。
const (
	ErrInvalidBilibiliSessdataMessage  = "SESSDATA 只能包含浏览器 Cookie 值允许的字符，不能含空格、逗号、分号、引号或反斜杠"
	ErrInvalidRequestsPerSecondMessage = "平均请求速率必须为大于 0 的有限数值"
	ErrInvalidBurstMessage             = "突发上限必须为不小于 1 的整数"
	ErrInvalidFetchConcurrencyMessage  = "拉取并发数必须为不小于 1 的整数"
	ErrInvalidRequestTimeoutMessage    = "请求超时必须大于 0（至少 1 毫秒）"
	ErrInvalidProxyMessage             = "代理地址格式无效，仅支持 http、https、socks5 或 socks5h 协议"
	ErrInvalidBaseURLMessage           = "服务端地址必须为合法的 http 或 https 地址，且不能包含查询参数或片段"
	ErrInvalidRateLimitMessage         = "最小请求间隔必须大于 0（至少 1 毫秒）"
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
	var sessdata *string
	if p.Sessdata != nil {
		trimmed := strings.TrimSpace(*p.Sessdata)
		if err := settings.ValidateBilibiliSessdata(trimmed); err != nil {
			return apierr.ErrBadRequest.WithMessage(ErrInvalidBilibiliSessdataMessage)
		}
		sessdata = &trimmed
	}
	if err := validateSourceRateLimit("sources.bilibili", p.RequestsPerSecond, p.Burst, p.RequestTimeout); err != nil {
		return err
	}
	if err := settings.ValidatePositiveInt32("sources.bilibili.fetch_concurrency", p.FetchConcurrency); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidFetchConcurrencyMessage)
	}

	return s.updateLocked(func() (func(*Snapshot), error) {
		row, err := s.q.UpdateSourceBilibiliSettings(ctx, dao.UpdateSourceBilibiliSettingsParams{
			Sessdata:          sessdata,
			RequestsPerSecond: p.RequestsPerSecond,
			Burst:             int32(p.Burst),
			FetchConcurrency:  int32(p.FetchConcurrency),
			RequestTimeoutMs:  p.RequestTimeout.Milliseconds(),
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
	if err := validateSourceRateLimit("sources.bahamut", p.RequestsPerSecond, p.Burst, p.RequestTimeout); err != nil {
		return err
	}
	proxy, err := normalizeOptionalProxy(p.Proxy)
	if err != nil {
		return err
	}

	return s.updateLocked(func() (func(*Snapshot), error) {
		row, err := s.q.UpdateSourceBahamutSettings(ctx, dao.UpdateSourceBahamutSettingsParams{
			RequestsPerSecond: p.RequestsPerSecond,
			Burst:             int32(p.Burst),
			RequestTimeoutMs:  p.RequestTimeout.Milliseconds(),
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
	baseURL, proxy, err := normalizeSourceEndpoint("sources.animeko", p.BaseURL, p.RateLimit, p.Proxy)
	if err != nil {
		return err
	}

	return s.updateLocked(func() (func(*Snapshot), error) {
		row, err := s.q.UpdateSourceAnimekoSettings(ctx, dao.UpdateSourceAnimekoSettingsParams{
			BaseUrl:     baseURL,
			RateLimitMs: p.RateLimit.Milliseconds(),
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
	baseURL, proxy, err := normalizeSourceEndpoint("sources.dandanplay", p.BaseURL, p.RateLimit, p.Proxy)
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

	return s.updateLocked(func() (func(*Snapshot), error) {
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

func validateSourceRateLimit(prefix string, rps float64, burst int, timeout time.Duration) error {
	if err := settings.ValidateRequestsPerSecond(prefix+".requests_per_second", rps); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidRequestsPerSecondMessage)
	}
	if err := settings.ValidatePositiveInt32(prefix+".burst", burst); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidBurstMessage)
	}
	if err := settings.ValidatePositiveDuration(prefix+".request_timeout", timeout); err != nil {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidRequestTimeoutMessage)
	}
	return nil
}

func normalizeSourceEndpoint(prefix, rawBaseURL string, rateLimit time.Duration, rawProxy *string) (string, *string, error) {
	baseURL := settings.NormalizeURL(rawBaseURL)
	if err := settings.ValidateHTTPURL(prefix+".base_url", baseURL); err != nil {
		return "", nil, apierr.ErrBadRequest.WithMessage(ErrInvalidBaseURLMessage)
	}
	if err := settings.ValidatePositiveDuration(prefix+".rate_limit", rateLimit); err != nil {
		return "", nil, apierr.ErrBadRequest.WithMessage(ErrInvalidRateLimitMessage)
	}
	proxy, err := normalizeOptionalProxy(rawProxy)
	if err != nil {
		return "", nil, err
	}
	return baseURL, proxy, nil
}

// normalizeOptionalProxy 校验并规整三态代理字段：nil 保持原值、空串清空、非空串按 config 规则严格校验协议与主机。
// 校验失败时仅返回不含原始代理串的中文提示，避免任何账密进入错误响应或日志。
func normalizeOptionalProxy(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if err := settings.ValidateProxyURL("proxy", trimmed); err != nil {
		return nil, apierr.ErrBadRequest.WithMessage(ErrInvalidProxyMessage)
	}
	return &trimmed, nil
}
