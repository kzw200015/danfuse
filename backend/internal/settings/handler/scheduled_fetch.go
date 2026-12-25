package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateScheduledFetchRequest struct {
	IntervalMs *int64 `json:"intervalMs"`
	WindowMs   *int64 `json:"windowMs"`

	parsed config.ScheduledFetch
}

func (r *updateScheduledFetchRequest) Validate() error {
	if r.IntervalMs == nil {
		return request.InvalidParam("缺少 intervalMs 参数")
	}
	if r.WindowMs == nil {
		return request.InvalidParam("缺少 windowMs 参数")
	}
	interval, ok := parseMillisDuration(*r.IntervalMs, false)
	if !ok || interval > config.MaxScheduledFetchInterval {
		return request.InvalidParam(service.ErrInvalidScheduledFetchIntervalMessage)
	}
	window, ok := parseMillisDuration(*r.WindowMs, true)
	if !ok {
		return request.InvalidParam(service.ErrInvalidScheduledFetchWindowMessage)
	}
	r.parsed = config.ScheduledFetch{
		Interval: interval,
		Window:   window,
	}
	return nil
}

// UpdateScheduledFetch PUT /api/settings/scheduled-fetch
func (h *Handler) UpdateScheduledFetch(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateScheduledFetchRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateScheduledFetch(r.Context(), req.parsed); err != nil {
		return err
	}
	return h.respondCurrent(w)
}
