package source

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"time"

	"golang.org/x/time/rate"
)

const (
	// DefaultRetryDelay 第一次重试前的基准等待，之后指数翻倍。
	DefaultRetryDelay = 500 * time.Millisecond
	// MaxBodySize 远端响应体（解压后）的上限，超过时按 Upstream 处理，不静默截断。
	MaxBodySize = 32 << 20

	maxRetries      = 3
	maxRetryDelay   = 4 * time.Second
	slowLimiterWait = time.Second
)

// ErrResponseTooLarge 远端响应体超过限制。
var ErrResponseTooLarge = errors.New("response too large")

// WaitLimiter 等待全局令牌桶放行；等待超过 slowLimiterWait 时记录一条 debug 日志。
func WaitLimiter(ctx context.Context, limiter *rate.Limiter, logger *slog.Logger, logMsg string) error {
	start := time.Now()
	if err := limiter.Wait(ctx); err != nil {
		return err
	}
	if wait := time.Since(start); wait >= slowLimiterWait {
		logger.DebugContext(ctx, logMsg, "wait", wait)
	}
	return nil
}

// UnwrapURLError 拆掉 *url.Error 外壳，避免日志与上层包装重复打印完整 URL。
func UnwrapURLError(err error) error {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		return urlErr.Err
	}
	return err
}

// ReadBodyLimit 最多读取 limit 字节响应体；超限时返回 ErrResponseTooLarge。
func ReadBodyLimit(r io.Reader, limit int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, ErrResponseTooLarge
	}
	return b, nil
}

// Retry 执行 attempt，遇到 RateLimited、Upstream 时指数退避（±20% 抖动）后重试，最多重试 maxRetries 次。
// ctx 已结束时不再重试也不记失败日志；RateLimited 记 warn、Upstream 记 info。
func Retry(ctx context.Context, logger *slog.Logger, logMsg string, baseDelay time.Duration, attempt func() error) error {
	for n := 0; ; n++ {
		err := attempt()
		srcErr, ok := errors.AsType[*Error](err)
		if !ok || (srcErr.Kind != RateLimited && srcErr.Kind != Upstream) || ctx.Err() != nil {
			return err
		}
		level := slog.LevelInfo
		if srcErr.Kind == RateLimited {
			level = slog.LevelWarn
		}
		logger.Log(ctx, level, logMsg,
			"kind", srcErr.Kind.String(), "attempt", n+1, "retry", n < maxRetries, "error", srcErr.Err)
		if n == maxRetries {
			return err
		}
		delay := min(time.Duration(float64(baseDelay<<n)*(0.8+0.4*rand.Float64())), maxRetryDelay)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
	}
}
