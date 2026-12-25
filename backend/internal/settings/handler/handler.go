// Package handler 提供系统设置的读写管理 API（GET /api/settings、各配置组独立 PUT 接口与目录源连接测试）。
//
// 文件划分：
//   - handler.go：Handler 骨架、GET /api/settings、全量设置视图构造、毫秒时长解析与代理脱敏
//   - general.go：常规与后台调度设置 PUT 接口（dandanplay、ch-convert、sync、follow、scheduled-fetch、danmaku-file）
//   - sources.go：四个远端弹幕源 PUT 接口（bilibili、bahamut、animeko、dandanplay）
//   - catalog_source.go：PUT /api/settings/catalog-source、POST /api/settings/catalog-source/test
package handler

import (
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

type validatable[T any] interface {
	*T
	Validate() error
}

// handleUpdate 收口各配置组 PUT 接口的公共骨架：解码校验请求体 → 调用 service 更新 → 返回当前最新内存快照。
func handleUpdate[Req any, P validatable[Req]](h *Handler, w http.ResponseWriter, r *http.Request, update func(*Req) error) error {
	req, err := request.BindJSON[Req, P](r)
	if err != nil {
		return err
	}
	if err := update(req); err != nil {
		return err
	}
	return h.respondCurrent(w)
}

// Handler 系统设置管理 API。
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
	RequestTimeoutMs   int64   `json:"requestTimeoutMs"`
}

type bahamutSourceSettings struct {
	RequestsPerSecond   float64 `json:"requestsPerSecond"`
	Burst               int     `json:"burst"`
	RequestTimeoutMs    int64   `json:"requestTimeoutMs"`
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

// syncSettings 定时同步设置，intervalMs 单位为毫秒（0 表示关闭）。
type syncSettings struct {
	IntervalMs int64 `json:"intervalMs"`
	KeepRuns   int32 `json:"keepRuns"`
}

// followSettings 追更的时间规则，单位毫秒。
type followSettings struct {
	ScanIntervalMs  int64 `json:"scanIntervalMs"`
	CheckIntervalMs int64 `json:"checkIntervalMs"`
}

// scheduledFetchSettings 定时拉取的时间规则，单位毫秒。
type scheduledFetchSettings struct {
	IntervalMs int64 `json:"intervalMs"`
	WindowMs   int64 `json:"windowMs"` // 0 表示关闭定时拉取
}

// catalogSourceSettings 目录源的非敏感配置，不含 API key 明文；超时单位毫秒。
type catalogSourceSettings struct {
	Kind             string   `json:"kind"`
	URL              string   `json:"url"`
	PublicURL        string   `json:"publicUrl"` // 浏览器访问的地址；空串表示沿用 URL
	Libraries        []string `json:"libraries"`
	ListTimeoutMs    int64    `json:"listTimeoutMs"`
	PosterTimeoutMs  int64    `json:"posterTimeoutMs"`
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
	// Sync 定时同步配置（intervalMs 单位毫秒，0 表示关闭）。
	Sync syncSettings `json:"sync"`
	// Follow 追更的时间规则，单位毫秒。
	Follow followSettings `json:"follow"`
	// ScheduledFetch 定时拉取的时间规则，单位毫秒。
	ScheduledFetch scheduledFetchSettings `json:"scheduledFetch"`
	// DanmakuFile 弹幕文件扩展名清单及上传上限。
	DanmakuFile danmakuFileSettings `json:"danmakuFile"`
	// Sources 已注册的远端弹幕源及其能力、凭据健康状态与非敏感配置（绝不含凭据明文与代理账密）。
	Sources []sourceSettings `json:"sources"`
}

// Get GET /api/settings（直接查库返回最新真值并同步本机缓存）。
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	snap, err := h.svc.Snapshot(r.Context())
	if err != nil {
		return err
	}
	return h.respondSnapshot(w, snap)
}

// respondCurrent 供各 PUT 接口在落库并完成本机同步通知后直接响应最新内存快照，避免重复全库查询。
func (h *Handler) respondCurrent(w http.ResponseWriter) error {
	return h.respondSnapshot(w, h.svc.Current())
}

func (h *Handler) respondSnapshot(w http.ResponseWriter, snap service.Snapshot) error {
	var descs []source.Descriptor
	if h.sources != nil {
		descs = h.sources.Descriptors()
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
			IntervalMs: snap.Sync.Interval.Milliseconds(),
			KeepRuns:   snap.Sync.KeepRuns,
		},
		Follow: followSettings{
			ScanIntervalMs:  snap.Follow.ScanInterval.Milliseconds(),
			CheckIntervalMs: snap.Follow.CheckInterval.Milliseconds(),
		},
		ScheduledFetch: scheduledFetchSettings{
			IntervalMs: snap.ScheduledFetch.Interval.Milliseconds(),
			WindowMs:   snap.ScheduledFetch.Window.Milliseconds(),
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
			ListTimeoutMs:    jf.ListTimeout.Milliseconds(),
			PosterTimeoutMs:  jf.PosterTimeout.Milliseconds(),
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
			RequestTimeoutMs:   b.RequestTimeout.Milliseconds(),
		}
	case "bahamut":
		b := cfg.Bahamut
		proxy, hasCreds := redactProxy(b.Proxy)
		item.Bahamut = &bahamutSourceSettings{
			RequestsPerSecond:   b.RequestsPerSecond,
			Burst:               b.Burst,
			RequestTimeoutMs:    b.RequestTimeout.Milliseconds(),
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

const maxDurationMillis = math.MaxInt64 / int64(time.Millisecond)

// parseMillisDuration 将 JSON 传入的整数毫秒安全换算为 time.Duration。
// allowZero 为 true 时接受 0（表示关闭）；非零值必须 >= 1ms 且不超过 time.Duration 上限。
func parseMillisDuration(ms int64, allowZero bool) (time.Duration, bool) {
	if ms < 0 || ms > maxDurationMillis {
		return 0, false
	}
	if ms == 0 {
		return 0, allowZero
	}
	return time.Duration(ms) * time.Millisecond, true
}
