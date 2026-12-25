package handler

import (
	"math"
	"net/http"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateSourceAnimekoRequest struct {
	BaseURL     *string `json:"baseUrl"`
	RateLimitMs *int64  `json:"rateLimitMs"`
	Proxy       *string `json:"proxy"`

	rateLimit time.Duration
}

func (r *updateSourceAnimekoRequest) Validate() error {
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

// millisToPositiveDuration 将正毫秒整数换算为 time.Duration（至少 1ms，防止溢出）。
func millisToPositiveDuration(ms int64) (time.Duration, bool) {
	if ms < 1 || ms > math.MaxInt64/int64(time.Millisecond) {
		return 0, false
	}
	return time.Duration(ms) * time.Millisecond, true
}

// UpdateSourceAnimeko PUT /api/settings/sources/animeko
func (h *Handler) UpdateSourceAnimeko(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateSourceAnimekoRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateSourceAnimeko(r.Context(), service.UpdateSourceAnimekoParams{
		BaseURL:   *req.BaseURL,
		RateLimit: req.rateLimit,
		Proxy:     req.Proxy,
	}); err != nil {
		return err
	}
	return h.respondSettings(w, r)
}
