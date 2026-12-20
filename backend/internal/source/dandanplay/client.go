package dandanplay

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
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
	source.NotFound:     "弹弹play 剧集不存在",
	source.AuthRequired: "弹弹play 凭据无效或未配置，请检查 AppId 和 AppSecret",
	source.RateLimited:  "弹弹play 请求过于频繁，请稍后再试",
	source.Upstream:     "弹弹play 接口异常",
}

func sourceError(kind source.Kind, err error) *source.Error {
	return &source.Error{Kind: kind, Message: messages[kind], Err: err}
}

// client 封装弹弹play Open API HTTP 请求：签名模式鉴权、全局限流、独立代理、退避重试与 403 凭据失效感知。
type client struct {
	baseURL        string
	appID          string
	appSecret      string
	http           *http.Client
	limiter        *rate.Limiter
	retryDelay     time.Duration
	logger         *slog.Logger
	now            func() time.Time
	authSeq        atomic.Uint64
	onAuthRequired func(seq uint64)
}

func newClient(cfg config.DandanplaySource, logger *slog.Logger) *client {
	return &client{
		baseURL:   strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		appID:     strings.TrimSpace(cfg.AppID),
		appSecret: strings.TrimSpace(cfg.AppSecret),
		http: &http.Client{
			Timeout:   requestTimeout,
			Transport: source.NewTransport(cfg.Proxy),
		},
		limiter:    rate.NewLimiter(rate.Every(cfg.RateLimit), 1),
		retryDelay: source.DefaultRetryDelay,
		logger:     logger,
		now:        time.Now,
	}
}

func (c *client) configured() bool {
	return c.appID != "" && c.appSecret != ""
}

func (c *client) nextAuthSeq() uint64 {
	return c.authSeq.Add(1)
}

// sign 按弹弹play 开放平台签名模式计算 X-Timestamp 与 X-Signature：
// Signature = Base64(SHA256(AppId + Timestamp + Path + AppSecret))，Path 不含域名与 query。
func (c *client) sign(apiPath string) (timestamp, signature string) {
	timestamp = strconv.FormatInt(c.now().UTC().Unix(), 10)
	sum := sha256.Sum256([]byte(c.appID + timestamp + apiPath + c.appSecret))
	signature = base64.StdEncoding.EncodeToString(sum[:])
	return timestamp, signature
}

// getJSON 请求业务 JSON 接口：遇 403 时通过 onAuthRequired 自动标记内存态凭据疑似失效。
func (c *client) getJSON(ctx context.Context, apiPath string, query url.Values, out any) error {
	return c.fetchJSON(ctx, apiPath, query, out, true)
}

// getJSONDirect 请求 JSON 接口但不触发运行期 onAuthRequired 回调，供 CheckAuth 主动探活使用。
func (c *client) getJSONDirect(ctx context.Context, apiPath string, query url.Values, out any) error {
	return c.fetchJSON(ctx, apiPath, query, out, false)
}

func (c *client) fetchJSON(ctx context.Context, apiPath string, query url.Values, out any, notifyAuth bool) error {
	if !c.configured() {
		return &source.Error{
			Kind:    source.AuthRequired,
			Message: "弹弹play 未配置 AppId 和 AppSecret",
			Err:     errors.New("dandanplay credentials not configured"),
		}
	}

	var seq uint64
	if notifyAuth && c.onAuthRequired != nil {
		seq = c.nextAuthSeq()
	}

	err := source.Retry(ctx, c.logger, "dandanplay request failed", c.retryDelay, func() error {
		body, err := c.get(ctx, apiPath, query)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(body, out); err != nil {
			return sourceError(source.Upstream, fmt.Errorf("GET %s: decode response: %w", apiPath, err))
		}
		return nil
	})
	if seq != 0 {
		if srcErr, ok := errors.AsType[*source.Error](err); ok && srcErr.Kind == source.AuthRequired {
			c.onAuthRequired(seq)
		}
	}
	return err
}

func (c *client) get(ctx context.Context, apiPath string, query url.Values) ([]byte, error) {
	if err := source.WaitLimiter(ctx, c.limiter, c.logger, "dandanplay request throttled"); err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %w", apiPath, err))
	}

	target := c.baseURL + apiPath
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", apiPath, err)
	}

	timestamp, signature := c.sign(apiPath)
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-AppId", c.appID)
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Signature", signature)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %w", apiPath, source.UnwrapURLError(err)))
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return nil, sourceError(source.AuthRequired, fmt.Errorf("GET %s: %s", apiPath, resp.Status))
	case http.StatusTooManyRequests:
		return nil, sourceError(source.RateLimited, fmt.Errorf("GET %s: %s", apiPath, resp.Status))
	default:
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: %s", apiPath, resp.Status))
	}

	b, err := source.ReadBodyLimit(resp.Body, source.MaxBodySize)
	if err != nil {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET %s: read body: %w", apiPath, err))
	}
	return b, nil
}
