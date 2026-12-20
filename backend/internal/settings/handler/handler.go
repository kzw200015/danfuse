// Package handler 提供只读设置（GET /api/settings）以及面向远端弹幕源的辅助接口：
// 凭据检测（POST /api/sources/{id}/auth-check）与只读的源作品搜索/分集展开
// （GET /api/sources/{id}/search、GET /api/sources/{id}/search/{workId}/episodes）。
// 这些接口只访问配置与源注册表，不读写数据库，不设 service。
package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// Handler 拿整份配置与源注册表：多返回一项配置时只改 Get，不改构造函数；不该返回的（API key、SESSDATA 的值）由 Get 自己挑出去。
type Handler struct {
	cfg     *config.Config
	sources *source.Registry
}

func NewHandler(cfg *config.Config, sources *source.Registry) *Handler {
	return &Handler{cfg: cfg, sources: sources}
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

type sourceSettings struct {
	ID           string                     `json:"id"`
	Name         string                     `json:"name"`
	Capabilities sourceCapabilitiesSettings `json:"capabilities"`
	Auth         *sourceAuthSettings        `json:"auth"`
}

type danmakuFileSettings struct {
	Extensions []string `json:"extensions"`
}

type settingsResponse struct {
	// DandanplayToken 弹弹 API 的 token，nil 表示没有设置。管理界面用它拼出插件地址；
	// 管理 API 只在内网访问，所以可以返回 token。
	DandanplayToken *string                `json:"dandanplayToken"`
	CatalogSource   *catalogSourceSettings `json:"catalogSource"` // nil 表示未配置目录源
	// SyncInterval 定时同步的间隔，单位秒，0 表示关闭。
	// 与管理 API 里其他时长（集的时长、绑定的偏移）一样用秒，前端不用解析 Go 的 Duration 写法。
	SyncInterval float64 `json:"syncInterval"`
	// Sources 已注册的远端弹幕源及其能力、凭据配置状态（不含凭据原值）。
	Sources []sourceSettings `json:"sources"`
	// DanmakuFile 当前支持的弹幕文件扩展名清单（小写、带前导点）。
	DanmakuFile danmakuFileSettings `json:"danmakuFile"`
	// Follow 追更的时间规则，管理界面据此写出追更的说明。
	Follow followSettings `json:"follow"`
	// ScheduledFetch 定时拉取的时间规则，管理界面据此写出定时拉取的说明。
	ScheduledFetch scheduledFetchSettings `json:"scheduledFetch"`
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

// catalogSourceSettings 目录源的配置，不含 API key。
type catalogSourceSettings struct {
	Kind      string   `json:"kind"`
	URL       string   `json:"url"`
	PublicURL string   `json:"publicUrl"` // 浏览器访问的地址；空串表示沿用 URL
	Libraries []string `json:"libraries"`
}

// Get GET /api/settings
func (h *Handler) Get(w http.ResponseWriter, _ *http.Request) error {
	cfg := h.cfg
	descs := h.sources.Descriptors()
	sources := make([]sourceSettings, 0, len(descs))
	for _, desc := range descs {
		sources = append(sources, sourceSettings{
			ID:           desc.ID,
			Name:         desc.Name,
			Capabilities: sourceCapabilitiesSettings(desc.Capabilities),
			Auth:         toSourceAuthSettings(desc.Auth),
		})
	}

	resp := settingsResponse{
		SyncInterval: cfg.Sync.Interval.Seconds(),
		Sources:      sources,
		DanmakuFile:  danmakuFileSettings{Extensions: danmakufile.Extensions()},
		Follow: followSettings{
			ScanInterval:  cfg.Follow.ScanInterval.Seconds(),
			CheckInterval: cfg.Follow.CheckInterval.Seconds(),
		},
		ScheduledFetch: scheduledFetchSettings{
			Interval: cfg.ScheduledFetch.Interval.Seconds(),
			Window:   cfg.ScheduledFetch.Window.Seconds(),
		},
	}
	if cfg.Dandanplay.Token != "" {
		resp.DandanplayToken = &cfg.Dandanplay.Token
	}
	// 只读取选中那一种的设置块；kind 为空表示未配置目录源（config 已校验，只能为空或 jellyfin）
	if cfg.CatalogSource.Kind == config.KindJellyfin {
		jf := cfg.CatalogSource.Jellyfin
		resp.CatalogSource = &catalogSourceSettings{
			Kind: cfg.CatalogSource.Kind, URL: jf.URL, PublicURL: jf.PublicURL, Libraries: jf.Libraries,
		}
	}
	return response.OK(w, resp)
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
