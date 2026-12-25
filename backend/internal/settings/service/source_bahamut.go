package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/settings/dao"
)

// 远端弹幕源独立代理参数校验的面向用户中文提示（绝不含代理地址或账密），供 handler 与 service 共用。
const ErrInvalidProxyMessage = "代理地址格式无效，仅支持 http、https、socks5 或 socks5h 协议"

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
	if !(p.RequestsPerSecond > 0) || math.IsInf(p.RequestsPerSecond, 0) {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidRequestsPerSecondMessage)
	}
	if p.Burst < 1 || p.Burst > math.MaxInt32 {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidBurstMessage)
	}
	if p.RequestTimeout < time.Millisecond {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidRequestTimeoutMessage)
	}
	proxy, err := normalizeOptionalProxy(p.Proxy)
	if err != nil {
		return err
	}

	return s.updateLocked(func(next *Snapshot) error {
		row, err := s.q.UpdateSourceBahamutSettings(ctx, dao.UpdateSourceBahamutSettingsParams{
			RequestsPerSecond: p.RequestsPerSecond,
			Burst:             int32(p.Burst),
			RequestTimeoutMs:  p.RequestTimeout.Milliseconds(),
			Proxy:             proxy,
			UpdatedAt:         time.Now(),
		})
		if err != nil {
			return fmt.Errorf("update source_bahamut_settings: %w", err)
		}
		next.Sources.Bahamut = config.Bahamut{
			RequestsPerSecond: row.RequestsPerSecond,
			Burst:             int(row.Burst),
			RequestTimeout:    millisToDuration(row.RequestTimeoutMs),
			Proxy:             row.Proxy,
		}
		return nil
	})
}

// normalizeOptionalProxy 校验并规整三态代理字段：nil 保持原值、空串清空、非空串按 config 规则严格校验协议与主机。
// 校验失败时仅返回不含原始代理串的中文提示，避免任何账密进入错误响应或日志。
func normalizeOptionalProxy(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if err := config.ValidateProxyURL("proxy", trimmed); err != nil {
		return nil, apierr.ErrBadRequest.WithMessage(ErrInvalidProxyMessage)
	}
	return &trimmed, nil
}
