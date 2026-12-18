package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// ListSeries GET /api/series
// 全部剧，不分页，每项带海报版本哈希、季数、集数与绑定统计。
func (h *Handler) ListSeries(w http.ResponseWriter, r *http.Request) error {
	series, err := h.svc.ListSeries(r.Context())
	if err != nil {
		return err
	}
	return response.OK(w, series)
}

// GetSeries GET /api/series/{id}
// 一部剧的完整子树：季 → 季绑定、集 → 绑定。
func (h *Handler) GetSeries(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "剧 ID 不合法")
	if err != nil {
		return err
	}
	series, err := h.svc.GetSeries(r.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(w, series)
}

// GetSeriesPoster GET /api/series/{id}/poster[?v=<hash>]
// 统一响应约定的例外：成功时直接返回原始字节和 content-type；出错时照常 return error，由全局 errorHandler 输出统一结构。
// 当查询参数 v 与当前海报版本哈希一致时可永久不可变缓存；否则返回 no-cache 避免误缓存旧版本链接。
func (h *Handler) GetSeriesPoster(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "剧 ID 不合法")
	if err != nil {
		return err
	}
	poster, err := h.svc.GetSeriesPoster(r.Context(), id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", poster.ContentType)
	if r.URL.Query().Get("v") == poster.Hash {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(poster.Data)
	return err
}

// DeleteSeries DELETE /api/series/{id}
// 它的季、集、季绑定、绑定、弹幕和海报一起删除。
func (h *Handler) DeleteSeries(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "剧 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSeries(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}

// DeleteSeason DELETE /api/seasons/{id}
// 它的集、季绑定、绑定和弹幕一起删除。
func (h *Handler) DeleteSeason(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSeason(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}

// DeleteEpisode DELETE /api/episodes/{id}
// 它的绑定和弹幕一起删除。
func (h *Handler) DeleteEpisode(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "集 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteEpisode(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}
