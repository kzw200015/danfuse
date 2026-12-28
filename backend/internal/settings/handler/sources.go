package handler

import (
	"net/http"

	"github.com/kzw200015/gokit/httpx/request"

	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateSourceBilibiliRequest struct {
	Sessdata          *string  `json:"sessdata"`
	RequestsPerSecond *float64 `json:"requestsPerSecond"`
	Burst             *int     `json:"burst"`
	FetchConcurrency  *int     `json:"fetchConcurrency"`
	RequestTimeoutMs  *int64   `json:"requestTimeoutMs"`
}

func (r *updateSourceBilibiliRequest) Validate() error {
	if r.RequestsPerSecond == nil {
		return request.InvalidParam("缺少 requestsPerSecond 参数")
	}
	if r.Burst == nil {
		return request.InvalidParam("缺少 burst 参数")
	}
	if r.FetchConcurrency == nil {
		return request.InvalidParam("缺少 fetchConcurrency 参数")
	}
	if r.RequestTimeoutMs == nil {
		return request.InvalidParam("缺少 requestTimeoutMs 参数")
	}
	return nil
}

// UpdateSourceBilibili PUT /api/settings/sources/bilibili
func (h *Handler) UpdateSourceBilibili(w http.ResponseWriter, r *http.Request) error {
	return handleUpdate[updateSourceBilibiliRequest](h, w, r, func(req *updateSourceBilibiliRequest) error {
		return h.svc.UpdateSourceBilibili(r.Context(), service.UpdateSourceBilibiliParams{
			Sessdata:          req.Sessdata,
			RequestsPerSecond: *req.RequestsPerSecond,
			Burst:             *req.Burst,
			FetchConcurrency:  *req.FetchConcurrency,
			RequestTimeout:    parseMillisDuration(*req.RequestTimeoutMs),
		})
	})
}

type updateSourceBahamutRequest struct {
	RequestsPerSecond *float64 `json:"requestsPerSecond"`
	Burst             *int     `json:"burst"`
	RequestTimeoutMs  *int64   `json:"requestTimeoutMs"`
	Proxy             *string  `json:"proxy"`
}

func (r *updateSourceBahamutRequest) Validate() error {
	if r.RequestsPerSecond == nil {
		return request.InvalidParam("缺少 requestsPerSecond 参数")
	}
	if r.Burst == nil {
		return request.InvalidParam("缺少 burst 参数")
	}
	if r.RequestTimeoutMs == nil {
		return request.InvalidParam("缺少 requestTimeoutMs 参数")
	}
	return nil
}

// UpdateSourceBahamut PUT /api/settings/sources/bahamut
func (h *Handler) UpdateSourceBahamut(w http.ResponseWriter, r *http.Request) error {
	return handleUpdate[updateSourceBahamutRequest](h, w, r, func(req *updateSourceBahamutRequest) error {
		return h.svc.UpdateSourceBahamut(r.Context(), service.UpdateSourceBahamutParams{
			RequestsPerSecond: *req.RequestsPerSecond,
			Burst:             *req.Burst,
			RequestTimeout:    parseMillisDuration(*req.RequestTimeoutMs),
			Proxy:             req.Proxy,
		})
	})
}

type updateSourceAnimekoRequest struct {
	BaseURL     *string `json:"baseUrl"`
	RateLimitMs *int64  `json:"rateLimitMs"`
	Proxy       *string `json:"proxy"`
}

func (r *updateSourceAnimekoRequest) Validate() error {
	if r.BaseURL == nil {
		return request.InvalidParam("缺少 baseUrl 参数")
	}
	if r.RateLimitMs == nil {
		return request.InvalidParam("缺少 rateLimitMs 参数")
	}
	return nil
}

// UpdateSourceAnimeko PUT /api/settings/sources/animeko
func (h *Handler) UpdateSourceAnimeko(w http.ResponseWriter, r *http.Request) error {
	return handleUpdate[updateSourceAnimekoRequest](h, w, r, func(req *updateSourceAnimekoRequest) error {
		return h.svc.UpdateSourceAnimeko(r.Context(), service.UpdateSourceAnimekoParams{
			BaseURL:   *req.BaseURL,
			RateLimit: parseMillisDuration(*req.RateLimitMs),
			Proxy:     req.Proxy,
		})
	})
}

type updateSourceDandanplayRequest struct {
	AppID       *string `json:"appId"`
	AppSecret   *string `json:"appSecret"`
	WithRelated *bool   `json:"withRelated"`
	BaseURL     *string `json:"baseUrl"`
	RateLimitMs *int64  `json:"rateLimitMs"`
	Proxy       *string `json:"proxy"`
}

func (r *updateSourceDandanplayRequest) Validate() error {
	if r.WithRelated == nil {
		return request.InvalidParam("缺少 withRelated 参数")
	}
	if r.BaseURL == nil {
		return request.InvalidParam("缺少 baseUrl 参数")
	}
	if r.RateLimitMs == nil {
		return request.InvalidParam("缺少 rateLimitMs 参数")
	}
	return nil
}

// UpdateSourceDandanplay PUT /api/settings/sources/dandanplay
func (h *Handler) UpdateSourceDandanplay(w http.ResponseWriter, r *http.Request) error {
	return handleUpdate[updateSourceDandanplayRequest](h, w, r, func(req *updateSourceDandanplayRequest) error {
		return h.svc.UpdateSourceDandanplay(r.Context(), service.UpdateSourceDandanplayParams{
			AppID:       req.AppID,
			AppSecret:   req.AppSecret,
			WithRelated: *req.WithRelated,
			BaseURL:     *req.BaseURL,
			RateLimit:   parseMillisDuration(*req.RateLimitMs),
			Proxy:       req.Proxy,
		})
	})
}
