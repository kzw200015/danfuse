package handler

import (
	"net/http"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateSourceBahamutRequest struct {
	RequestsPerSecond *float64 `json:"requestsPerSecond"`
	Burst             *int     `json:"burst"`
	RequestTimeoutMs  *int64   `json:"requestTimeoutMs"`
	Proxy             *string  `json:"proxy"`

	timeout time.Duration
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
	timeout, ok := parseMillisDuration(*r.RequestTimeoutMs, false)
	if !ok {
		return request.InvalidParam(service.ErrInvalidRequestTimeoutMessage)
	}
	r.timeout = timeout
	return nil
}

// UpdateSourceBahamut PUT /api/settings/sources/bahamut
func (h *Handler) UpdateSourceBahamut(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateSourceBahamutRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateSourceBahamut(r.Context(), service.UpdateSourceBahamutParams{
		RequestsPerSecond: *req.RequestsPerSecond,
		Burst:             *req.Burst,
		RequestTimeout:    req.timeout,
		Proxy:             req.Proxy,
	}); err != nil {
		return err
	}
	return h.respondCurrent(w)
}
