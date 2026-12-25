package handler

import (
	"math"
	"net/http"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateSourceBilibiliRequest struct {
	Sessdata          *string  `json:"sessdata"`
	RequestsPerSecond *float64 `json:"requestsPerSecond"`
	Burst             *int     `json:"burst"`
	FetchConcurrency  *int     `json:"fetchConcurrency"`
	RequestTimeout    *float64 `json:"requestTimeout"`

	timeout time.Duration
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
	if r.RequestTimeout == nil {
		return request.InvalidParam("缺少 requestTimeout 参数")
	}
	timeout, ok := secondsToDuration(*r.RequestTimeout)
	if !ok {
		return request.InvalidParam(service.ErrInvalidRequestTimeoutMessage)
	}
	r.timeout = timeout
	return nil
}

// secondsToDuration 将面向管理 API 的正秒数换算为毫秒精度的 time.Duration（至少 1ms，防止溢出）。
func secondsToDuration(sec float64) (time.Duration, bool) {
	if !(sec > 0) || math.IsInf(sec, 0) {
		return 0, false
	}
	ms := math.Round(sec * 1000)
	if ms < 1 || ms > float64(math.MaxInt64/int64(time.Millisecond)) {
		return 0, false
	}
	return time.Duration(int64(ms)) * time.Millisecond, true
}

// UpdateSourceBilibili PUT /api/settings/sources/bilibili
func (h *Handler) UpdateSourceBilibili(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateSourceBilibiliRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateSourceBilibili(r.Context(), service.UpdateSourceBilibiliParams{
		Sessdata:          req.Sessdata,
		RequestsPerSecond: *req.RequestsPerSecond,
		Burst:             *req.Burst,
		FetchConcurrency:  *req.FetchConcurrency,
		RequestTimeout:    req.timeout,
	}); err != nil {
		return err
	}
	return h.respondSettings(w, r)
}
