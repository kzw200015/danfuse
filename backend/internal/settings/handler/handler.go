// Package handler 提供系统设置的读写管理 API（GET /api/settings、各配置组独立 PUT 接口）
// 以及面向远端弹幕源的辅助接口：凭据检测（POST /api/sources/{id}/auth-check）与只读的源作品搜索/分集展开
// （POST /api/sources/resolve-link、GET /api/sources/{id}/search、GET /api/sources/{id}/search/{workId}/episodes）。
//
// 文件划分：
//   - handler.go：Handler 骨架、GET /api/settings、全量设置视图构造与代理脱敏、凭据检测
//   - dandanplay.go：PUT /api/settings/dandanplay
//   - ch_convert.go：PUT /api/settings/ch-convert
//   - catalog_source.go：PUT /api/settings/catalog-source、POST /api/settings/catalog-source/test
//   - sync.go：PUT /api/settings/sync
//   - scheduled_fetch.go：PUT /api/settings/scheduled-fetch
//   - follow.go：PUT /api/settings/follow
//   - danmaku_file.go：PUT /api/settings/danmaku-file
//   - source_bilibili.go：PUT /api/settings/sources/bilibili
//   - source_bahamut.go：PUT /api/settings/sources/bahamut
//   - source_animeko.go：PUT /api/settings/sources/animeko
//   - source_dandanplay.go：PUT /api/settings/sources/dandanplay
//   - sources.go：远端弹幕源链接解析与作品搜索辅助接口
package handler

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// Handler 系统设置与远端弹幕源辅助接口。
type Handler struct {
	svc     *service.Service
	sources *source.Registry
}

func NewHandler(svc *service.Service, sources *source.Registry) *Handler {
	return &Handler{svc: svc, sources: sources}
}

type sourceCapabilitiesSettings struct {
	Link           bool `json:"link"`
	CollectionLink bool `json:"collectionLink"`
	Search         bool `json:"search"`
}

type sourceAuthSettings struct {
	Configured bool       `json:"configured"`
	Detail     string     `json:"detail,omitempty"`
	Health     string     `json:"health,omitempty"`
	CheckedAt  *time.Time `json:"checkedAt,omitempty"`
	Checkable  bool       `json:"checkable,omitempty"`
}

func toSourceAuthSettings(auth *source.AuthStatus) *sourceAuthSettings {
	if auth == nil {
		return nil
	}
	return &sourceAuthSettings{
		Configured: auth.Configured,
		Detail:     auth.Detail,
		Health:     string(auth.Health),
		CheckedAt:  auth.CheckedAt,
		Checkable:  auth.Checkable,
	}
}

type bilibiliSourceSettings struct {
	SessdataConfigured bool    `json:"sessdataConfigured"`
	RequestsPerSecond  float64 `json:"requestsPerSecond"`
	Burst              int     `json:"burst"`
	FetchConcurrency   int     `json:"fetchConcurrency"`
	RequestTimeout     float64 `json:"requestTimeout"`
}

type bahamutSourceSettings struct {
	RequestsPerSecond   float64 `json:"requestsPerSecond"`
	Burst               int     `json:"burst"`
	RequestTimeout      float64 `json:"requestTimeout"`
	Proxy               string  `json:"proxy"`
	ProxyHasCredentials bool    `json:"proxyHasCredentials"`
}

type animekoSourceSettings struct {
	BaseURL             string `json:"baseUrl"`
	RateLimitMs         int64  `json:"rateLimitMs"`
	Proxy               string `json:"proxy"`
	ProxyHasCredentials bool   `json:"proxyHasCredentials"`
}

type dandanplaySourceSettings struct {
	AppIDConfigured     bool   `json:"appIdConfigured"`
	AppSecretConfigured bool   `json:"appSecretConfigured"`
	WithRelated         bool   `json:"withRelated"`
	BaseURL             string `json:"baseUrl"`
	RateLimitMs         int64  `json:"rateLimitMs"`
	Proxy               string `json:"proxy"`
	ProxyHasCredentials bool   `json:"proxyHasCredentials"`
}

type sourceSettings struct {
	ID           string                     `json:"id"`
	Name         string                     `json:"name"`
	Capabilities sourceCapabilitiesSettings `json:"capabilities"`
	Auth         *sourceAuthSettings        `json:"auth"`
	Bilibili     *bilibiliSourceSettings    `json:"bilibili,omitempty"`
	Bahamut      *bahamutSourceSettings     `json:"bahamut,omitempty"`
	Animeko      *animekoSourceSettings     `json:"animeko,omitempty"`
	Dandanplay   *dandanplaySourceSettings  `json:"dandanplay,omitempty"`
}

type danmakuFileSettings struct {
	Extensions        []string `json:"extensions"`
	MaxFiles          int      `json:"maxFiles"`
	MaxFileMB         int64    `json:"maxFileMb"`
	MaxUploadMB       int64    `json:"maxUploadMb"`
	SeasonMaxFiles    int      `json:"seasonMaxFiles"`
	SeasonMaxUploadMB int64    `json:"seasonMaxUploadMb"`
}

// syncSettings 定时同步设置，interval 单位为秒（0 表示关闭）。
type syncSettings struct {
	Interval float64 `json:"interval"`
	KeepRuns int32   `json:"keepRuns"`
}

// followSettings 追更的时间规则，单位秒。
type followSettings struct {
	ScanInterval  float64 `json:"scanInterval"`
	CheckInterval float64 `json:"checkInterval"`
}

// scheduledFetchSettings 定时拉取的时间规则，单位秒。
type scheduledFetchSettings struct {
	Interval float64 `json:"interval"`
	Window   float64 `json:"window"` // 0 表示关闭定时拉取
}

// catalogSourceSettings 目录源的非敏感配置，不含 API key 明文。
type catalogSourceSettings struct {
	Kind             string   `json:"kind"`
	URL              string   `json:"url"`
	PublicURL        string   `json:"publicUrl"` // 浏览器访问的地址；空串表示沿用 URL
	Libraries        []string `json:"libraries"`
	ListTimeout      float64  `json:"listTimeout"`
	PosterTimeout    float64  `json:"posterTimeout"`
	APIKeyConfigured bool     `json:"apiKeyConfigured"`
}

type settingsResponse struct {
	// DandanplayToken 弹弹 API 的 token，nil 表示没有设置。管理界面用它拼出插件地址；
	// 管理 API 只在内网访问，所以可以返回 token。
	DandanplayToken *string `json:"dandanplayToken"`
	// ChConvert 弹弹 API 默认简繁转换策略：follow | none | simplified | traditional。
	ChConvert string `json:"chConvert"`
	// CatalogSource 目录源配置；nil 表示未配置目录源。
	CatalogSource *catalogSourceSettings `json:"catalogSource"`
	// Sync 定时同步配置（interval 单位秒，0 表示关闭）。
	Sync syncSettings `json:"sync"`
	// Follow 追更的时间规则，单位秒。
	Follow followSettings `json:"follow"`
	// ScheduledFetch 定时拉取的时间规则，单位秒。
	ScheduledFetch scheduledFetchSettings `json:"scheduledFetch"`
	// DanmakuFile 弹幕文件扩展名清单及上传上限。
	DanmakuFile danmakuFileSettings `json:"danmakuFile"`
	// Sources 已注册的远端弹幕源及其能力、凭据健康状态与非敏感配置（绝不含凭据明文与代理账密）。
	Sources []sourceSettings `json:"sources"`
}

// Get GET /api/settings
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	return h.respondSettings(w, r)
}

func (h *Handler) respondSettings(w http.ResponseWriter, r *http.Request) error {
	snap, err := h.svc.Snapshot(r.Context())
	if err != nil {
		return err
	}

	var descs []source.Descriptor
	if h.sources != nil {
		descs, err = h.sources.Descriptors(r.Context())
		if err != nil {
			return err
		}
	}
	sources := make([]sourceSettings, 0, len(descs))
	for _, desc := range descs {
		item := sourceSettings{
			ID:           desc.ID,
			Name:         desc.Name,
			Capabilities: sourceCapabilitiesSettings(desc.Capabilities),
			Auth:         toSourceAuthSettings(desc.Auth),
		}
		attachSourceConfig(&item, snap.Sources)
		sources = append(sources, item)
	}

	resp := settingsResponse{
		ChConvert: string(snap.ChConvert),
		Sync: syncSettings{
			Interval: snap.Sync.Interval.Seconds(),
			KeepRuns: snap.Sync.KeepRuns,
		},
		Follow: followSettings{
			ScanInterval:  snap.Follow.ScanInterval.Seconds(),
			CheckInterval: snap.Follow.CheckInterval.Seconds(),
		},
		ScheduledFetch: scheduledFetchSettings{
			Interval: snap.ScheduledFetch.Interval.Seconds(),
			Window:   snap.ScheduledFetch.Window.Seconds(),
		},
		DanmakuFile: danmakuFileSettings{
			Extensions:        danmakufile.Extensions(),
			MaxFiles:          snap.DanmakuFile.MaxFiles,
			MaxFileMB:         snap.DanmakuFile.MaxFileMB,
			MaxUploadMB:       snap.DanmakuFile.MaxUploadMB,
			SeasonMaxFiles:    snap.DanmakuFile.SeasonMaxFiles,
			SeasonMaxUploadMB: snap.DanmakuFile.SeasonMaxUploadMB,
		},
		Sources: sources,
	}
	if snap.Dandanplay.Token != "" {
		token := snap.Dandanplay.Token
		resp.DandanplayToken = &token
	}
	if snap.CatalogSource.Kind == config.KindJellyfin {
		jf := snap.CatalogSource.Jellyfin
		libs := jf.Libraries
		if libs == nil {
			libs = []string{}
		}
		resp.CatalogSource = &catalogSourceSettings{
			Kind:             snap.CatalogSource.Kind,
			URL:              jf.URL,
			PublicURL:        jf.PublicURL,
			Libraries:        libs,
			ListTimeout:      jf.ListTimeout.Seconds(),
			PosterTimeout:    jf.PosterTimeout.Seconds(),
			APIKeyConfigured: jf.APIKey != "",
		}
	}
	return response.OK(w, resp)
}

func attachSourceConfig(item *sourceSettings, cfg config.Sources) {
	switch item.ID {
	case "bilibili":
		b := cfg.Bilibili
		item.Bilibili = &bilibiliSourceSettings{
			SessdataConfigured: b.Sessdata != "",
			RequestsPerSecond:  b.RequestsPerSecond,
			Burst:              b.Burst,
			FetchConcurrency:   b.FetchConcurrency,
			RequestTimeout:     b.RequestTimeout.Seconds(),
		}
	case "bahamut":
		b := cfg.Bahamut
		proxy, hasCreds := redactProxy(b.Proxy)
		item.Bahamut = &bahamutSourceSettings{
			RequestsPerSecond:   b.RequestsPerSecond,
			Burst:               b.Burst,
			RequestTimeout:      b.RequestTimeout.Seconds(),
			Proxy:               proxy,
			ProxyHasCredentials: hasCreds,
		}
	case "animeko":
		a := cfg.Animeko
		proxy, hasCreds := redactProxy(a.Proxy)
		item.Animeko = &animekoSourceSettings{
			BaseURL:             a.BaseURL,
			RateLimitMs:         a.RateLimit.Milliseconds(),
			Proxy:               proxy,
			ProxyHasCredentials: hasCreds,
		}
	case "dandanplay":
		d := cfg.Dandanplay
		proxy, hasCreds := redactProxy(d.Proxy)
		item.Dandanplay = &dandanplaySourceSettings{
			AppIDConfigured:     d.AppID != "",
			AppSecretConfigured: d.AppSecret != "",
			WithRelated:         d.WithRelated,
			BaseURL:             d.BaseURL,
			RateLimitMs:         d.RateLimit.Milliseconds(),
			Proxy:               proxy,
			ProxyHasCredentials: hasCreds,
		}
	}
}

// redactProxy 脱敏代理地址中的 userinfo：不含账密时原样返回，含账密时将 userinfo 替换为 ***。
func redactProxy(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		// 库内意外出现非法代理串时按保守策略隐藏全文，避免泄露潜在账密
		return "***", true
	}
	if u.User == nil {
		return raw, false
	}
	redacted := *u
	redacted.User = nil
	// url.User("***").String() 会将 * 编码为 %2A，手动插入明文 *** 占位符保持可读性。
	return strings.Replace(redacted.String(), "://", "://***@", 1), true
}

// maxDurationSeconds 允许从 JSON 秒数转换到 time.Duration 的安全上限，避免乘以纳秒时溢出 int64。
const maxDurationSeconds = float64((math.MaxInt64 / int64(time.Second)) - 1024)

// parseSecondsDuration 将 JSON 传入的秒数安全转为毫秒精度的 time.Duration。
// allowZero 为 true 时接受 0（表示关闭）；非零值必须 >= 1ms 且不超过 time.Duration 安全上限。
func parseSecondsDuration(sec float64, allowZero bool) (time.Duration, bool) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec > maxDurationSeconds {
		return 0, false
	}
	if sec == 0 {
		return 0, allowZero
	}
	if sec < 0 || sec < 0.001 {
		return 0, false
	}
	return time.Duration(math.Round(sec*1000)) * time.Millisecond, true
}

// CheckSourceAuth POST /api/sources/{id}/auth-check
// 按需检测指定源适配器的登录凭据是否有效（纯内存状态更新，不访问数据库）。
func (h *Handler) CheckSourceAuth(w http.ResponseWriter, r *http.Request) error {
	id := request.PathParam(r, "id")
	ctx, cancel := context.WithTimeout(r.Context(), source.FetchTimeout)
	defer cancel()

	status, err := h.sources.CheckAuth(ctx, id)
	if err != nil {
		switch {
		case errors.Is(err, source.ErrAdapterNotFound):
			return apierr.ErrNotFound.WithMessage("找不到这个弹幕源")
		case errors.Is(err, source.ErrAuthCheckUnsupported):
			return apierr.ErrBadRequest.WithMessage("该弹幕源不支持凭据检测")
		}
		if srcErr, ok := errors.AsType[*source.Error](err); ok {
			return apierr.ErrBadGateway.WithMessage(srcErr.Message).Wrap(srcErr.Err)
		}
		return err
	}
	return response.OK(w, toSourceAuthSettings(status))
}
