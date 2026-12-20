package animeko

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
	userAgent      = "danfuse"
	requestTimeout = 10 * time.Second
)

var messages = map[source.Kind]string{
	source.NotFound:    "Animeko 剧集不存在",
	source.RateLimited: "Animeko 请求过于频繁，请稍后再试",
	source.Upstream:    "Animeko 接口异常",
}

func sourceError(kind source.Kind, err error) *source.Error {
	return &source.Error{Kind: kind, Message: messages[kind], Err: err}
}

// client 封装 Animeko HTTP 请求：可配置基地址、全局限流间隔、可选独立代理、退避重试与错误归类。
type client struct {
	baseURL    string
	http       *http.Client
	limiter    *rate.Limiter
	retryDelay time.Duration
	logger     *slog.Logger
}

func newClient(cfg config.Animeko, logger *slog.Logger) *client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.Proxy != "" {
		proxyURL, err := url.Parse(cfg.Proxy)
		if err != nil {
			panic(fmt.Sprintf("animeko: invalid proxy URL: %v", err))
		}
		tr.Proxy = http.ProxyURL(proxyURL)
	}
	return &client{
		baseURL: strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		http: &http.Client{
			Timeout:   requestTimeout,
			Transport: tr,
		},
		limiter:    rate.NewLimiter(rate.Every(cfg.RateLimit), 1),
		retryDelay: source.DefaultRetryDelay,
		logger:     logger,
	}
}

// getJSON 请求 Animeko JSON 接口。allowNotFound 仅对元数据接口（/v2/episodes/{id}、/v2/subjects/{id}）为 true，
// 防止弹幕接口的异常响应误将绑定标为失效。
func (c *client) getJSON(ctx context.Context, path string, allowNotFound bool, out any) error {
	target := c.baseURL + path
	return source.Retry(ctx, c.logger, "animeko request failed", c.retryDelay, func() error {
		body, err := c.get(ctx, target, allowNotFound)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(body, out); err != nil {
			return sourceError(source.Upstream, fmt.Errorf("GET %s: decode response: %w", target, err))
		}
		return nil
	})
}

func (c *client) get(ctx context.Context, target string, allowNotFound bool) ([]byte, error) {
	if err := source.WaitLimiter(ctx, c.limiter, c.logger, "animeko request throttled"); err != nil {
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

	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusNotFound && allowNotFound:
		return nil, sourceError(source.NotFound, fmt.Errorf("GET %s: %s", target, resp.Status))
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, sourceError(source.RateLimited, fmt.Errorf("GET %s: %s", target, resp.Status))
	default:
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %s", target, resp.Status))
	}

	b, err := source.ReadBodyLimit(resp.Body, source.MaxBodySize)
	if err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: read body: %w", target, err))
	}
	return b, nil
}
