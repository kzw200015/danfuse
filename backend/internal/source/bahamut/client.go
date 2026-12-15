package bahamut

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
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
)

var messages = map[source.Kind]string{
	source.NotFound:    "动画疯视频不存在或授权已到期",
	source.RateLimited: "动画疯请求过于频繁，请稍后再试",
	source.Upstream:    "动画疯接口异常",
}

func sourceError(kind source.Kind, err error) *source.Error {
	return &source.Error{Kind: kind, Message: messages[kind], Err: err}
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
		proxyURL, err := url.Parse(cfg.Proxy)
		if err != nil {
			panic(fmt.Sprintf("bahamut: invalid proxy URL: %v", err))
		}
		tr.Proxy = http.ProxyURL(proxyURL)
	}
	return &client{
		http: &http.Client{
			Timeout:   cfg.RequestTimeout,
			Transport: tr,
		},
		limiter:    rate.NewLimiter(rate.Limit(cfg.RequestsPerSecond), cfg.Burst),
		retryDelay: source.DefaultRetryDelay,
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
	return source.Retry(ctx, c.logger, "bahamut request failed", c.retryDelay, func() error {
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
	if err := source.WaitLimiter(ctx, c.limiter, c.logger, "bahamut request throttled"); err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %w", target, err))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", target, err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %w", target, source.UnwrapURLError(err)))
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		kind := source.Upstream
		if resp.StatusCode == http.StatusTooManyRequests {
			kind = source.RateLimited
		}
		return nil, sourceError(kind, fmt.Errorf("GET %s: %s", target, resp.Status))
	}

	b, err := source.ReadBodyLimit(resp.Body, source.MaxBodySize)
	if err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: read body: %w", target, err))
	}
	return b, nil
}
