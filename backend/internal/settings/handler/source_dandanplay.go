package handler

import (
	"net/http"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateSourceDandanplayRequest struct {
	AppID       *string `json:"appId"`
	AppSecret   *string `json:"appSecret"`
	WithRelated *bool   `json:"withRelated"`
	BaseURL     *string `json:"baseUrl"`
	RateLimitMs *int64  `json:"rateLimitMs"`
	Proxy       *string `json:"proxy"`

	rateLimit time.Duration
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
	rateLimit, ok := millisToPositiveDuration(*r.RateLimitMs)
	if !ok {
		return request.InvalidParam(service.ErrInvalidRateLimitMessage)
	}
	r.rateLimit = rateLimit
	return nil
}

// UpdateSourceDandanplay PUT /api/settings/sources/dandanplay
func (h *Handler) UpdateSourceDandanplay(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateSourceDandanplayRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateSourceDandanplay(r.Context(), service.UpdateSourceDandanplayParams{
		AppID:       req.AppID,
		AppSecret:   req.AppSecret,
		WithRelated: *req.WithRelated,
		BaseURL:     *req.BaseURL,
		RateLimit:   req.rateLimit,
		Proxy:       req.Proxy,
	}); err != nil {
		return err
	}
	return h.respondSettings(w, r)
}
