package bahamut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

const (
	apiBaseURL = "https://api.gamer.com.tw"
	// userAgent 与动画疯官方移动端一致，避免触发 Web 端页面规则。
	userAgent = "Anime/2.29.2 (tw.com.gamer.anime; build:916; iOS 17.0.0) Alamofire/5.6.4"

	maxRetries      = 3
	firstRetryDelay = 500 * time.Millisecond
	maxRetryDelay   = 4 * time.Second
	slowLimiterWait = time.Second
	maxBodySize     = 32 << 20
)

var messages = map[source.Kind]string{
	source.NotFound:    "动画疯视频不存在或授权已到期",
	source.RateLimited: "动画疯请求过于频繁，请稍后再试",
	source.Upstream:    "动画疯接口异常",
}

func sourceError(kind source.Kind, err error) *source.Error {
	return &source.Error{Kind: kind, Message: messages[kind], Err: err}
}

func notFoundAs(err error, msg string) error {
	if srcErr, ok := errors.AsType[*source.Error](err); ok && srcErr.Kind == source.NotFound {
		return &source.Error{Kind: source.NotFound, Message: msg, Err: srcErr.Err}
	}
	return err
}

// client 封装动画疯 HTTP 请求：移动端 UA、可选独立代理、全局令牌桶、退避重试与错误归类。
type client struct {
	http       *http.Client
	limiter    *rate.Limiter
	retryDelay time.Duration
	logger     *slog.Logger
}

func newClient(cfg config.Bahamut, logger *slog.Logger) *client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.Proxy != "" {
		// config.Load 已在启动阶段校验 proxy 格式；若测试直接构造非法值，url.Parse 失败时保留默认代理避免静默 panic。
		if proxyURL, err := url.Parse(cfg.Proxy); err == nil {
			tr.Proxy = http.ProxyURL(proxyURL)
		}
	}
	return &client{
		http: &http.Client{
			Timeout:   cfg.RequestTimeout,
			Transport: tr,
		},
		limiter:    rate.NewLimiter(rate.Limit(cfg.RequestsPerSecond), cfg.Burst),
		retryDelay: firstRetryDelay,
		logger:     logger,
	}
}

// apiError 动画疯 API 统一错误体：{"error":{"code":0,"message":"..."}}。
type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// getJSON 请求动画疯 JSON 接口并解包 data 字段。allowNotFound 仅对元数据接口为 true，
// 防止弹幕接口的异常响应误将绑定标为失效。
func (c *client) getJSON(ctx context.Context, target string, allowNotFound bool, out any) error {
	return c.retry(ctx, func() error {
		body, err := c.get(ctx, target)
		if err != nil {
			return err
		}
		var env struct {
			Data  json.RawMessage `json:"data"`
			Error *apiError       `json:"error"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return sourceError(source.Upstream, fmt.Errorf("GET %s: decode response: %w", target, err))
		}
		if env.Error != nil {
			return classifyAPIError(target, env.Error, allowNotFound)
		}
		if len(env.Data) == 0 || string(env.Data) == "null" {
			return sourceError(source.Upstream, fmt.Errorf("GET %s: empty data", target))
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return sourceError(source.Upstream, fmt.Errorf("GET %s: decode data: %w", target, err))
		}
		return nil
	})
}

// classifyAPIError 将动画疯业务错误归类：仅元数据接口明确报告无此动画或授权到期时返回 NotFound；
// 其余（含地区限制、参数异常、临时故障）归为 Upstream，绝不误标失效。
func classifyAPIError(target string, apiErr *apiError, allowNotFound bool) *source.Error {
	wrapped := fmt.Errorf("GET %s: api error %d: %s", target, apiErr.Code, apiErr.Message)
	if allowNotFound && isNotFoundMessage(apiErr.Message) {
		return sourceError(source.NotFound, wrapped)
	}
	if apiErr.Code == http.StatusTooManyRequests {
		return sourceError(source.RateLimited, wrapped)
	}
	return sourceError(source.Upstream, wrapped)
}

func isNotFoundMessage(msg string) bool {
	return strings.Contains(msg, "無此動畫") ||
		strings.Contains(msg, "無此影片") ||
		strings.Contains(msg, "授權已到期") ||
		strings.Contains(msg, "已下架")
}

func (c *client) get(ctx context.Context, target string) ([]byte, error) {
	start := time.Now()
	if err := c.limiter.Wait(ctx); err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %w", target, err))
	}
	if wait := time.Since(start); wait >= slowLimiterWait {
		c.logger.DebugContext(ctx, "bahamut request throttled", "wait", wait)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", target, err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %w", target, err))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		kind := source.Upstream
		if resp.StatusCode == http.StatusTooManyRequests {
			kind = source.RateLimited
		}
		return nil, sourceError(kind, fmt.Errorf("GET %s: %s", target, resp.Status))
	}

	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize+1))
	switch {
	case err != nil:
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: read body: %w", target, err))
	case len(b) > maxBodySize:
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: response too large", target))
	}
	return b, nil
}

func (c *client) retry(ctx context.Context, attempt func() error) error {
	for n := 0; ; n++ {
		err := attempt()
		srcErr, ok := errors.AsType[*source.Error](err)
		if !ok || (srcErr.Kind != source.RateLimited && srcErr.Kind != source.Upstream) || ctx.Err() != nil {
			return err
		}
		level := slog.LevelInfo
		if srcErr.Kind == source.RateLimited {
			level = slog.LevelWarn
		}
		c.logger.Log(ctx, level, "bahamut request failed",
			"kind", srcErr.Kind.String(), "attempt", n+1, "retry", n < maxRetries, "error", srcErr.Err)
		if n == maxRetries {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(c.backoff(n)):
		}
	}
}

func (c *client) backoff(n int) time.Duration {
	d := time.Duration(float64(c.retryDelay<<n) * (0.8 + 0.4*rand.Float64()))
	return min(d, maxRetryDelay)
}
