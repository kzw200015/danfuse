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

// B 站远端弹幕源参数校验的面向用户中文提示（绝不含敏感值），供 handler 与 service 共用。
const (
	ErrInvalidBilibiliSessdataMessage  = "SESSDATA 只能包含浏览器 Cookie 值允许的字符，不能含空格、逗号、分号、引号或反斜杠"
	ErrInvalidRequestsPerSecondMessage = "平均请求速率必须为大于 0 的有限数值"
	ErrInvalidBurstMessage             = "突发上限必须为不小于 1 的整数"
	ErrInvalidFetchConcurrencyMessage  = "拉取并发数必须为不小于 1 的整数"
	ErrInvalidRequestTimeoutMessage    = "请求超时必须大于 0（至少 1 毫秒）"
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
		if err := config.ValidateBilibiliSessdata(trimmed); err != nil {
			return apierr.ErrBadRequest.WithMessage(ErrInvalidBilibiliSessdataMessage)
		}
		sessdata = &trimmed
	}
	if !(p.RequestsPerSecond > 0) || math.IsInf(p.RequestsPerSecond, 0) {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidRequestsPerSecondMessage)
	}
	if p.Burst < 1 || p.Burst > math.MaxInt32 {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidBurstMessage)
	}
	if p.FetchConcurrency < 1 || p.FetchConcurrency > math.MaxInt32 {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidFetchConcurrencyMessage)
	}
	if p.RequestTimeout < time.Millisecond {
		return apierr.ErrBadRequest.WithMessage(ErrInvalidRequestTimeoutMessage)
	}

	return s.updateLocked(func(next *Snapshot) error {
		row, err := s.q.UpdateSourceBilibiliSettings(ctx, dao.UpdateSourceBilibiliSettingsParams{
			Sessdata:          sessdata,
			RequestsPerSecond: p.RequestsPerSecond,
			Burst:             int32(p.Burst),
			FetchConcurrency:  int32(p.FetchConcurrency),
			RequestTimeoutMs:  p.RequestTimeout.Milliseconds(),
			UpdatedAt:         time.Now(),
		})
		if err != nil {
			return fmt.Errorf("update source_bilibili_settings: %w", err)
		}
		next.Sources.Bilibili = config.Bilibili{
			Sessdata:          row.Sessdata,
			RequestsPerSecond: row.RequestsPerSecond,
			Burst:             int(row.Burst),
			FetchConcurrency:  int(row.FetchConcurrency),
			RequestTimeout:    millisToDuration(row.RequestTimeoutMs),
		}
		return nil
	})
}
