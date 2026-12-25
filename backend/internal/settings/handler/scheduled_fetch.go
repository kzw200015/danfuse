package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateScheduledFetchRequest struct {
	Interval *float64 `json:"interval"`
	Window   *float64 `json:"window"`

	parsed config.ScheduledFetch
}

func (r *updateScheduledFetchRequest) Validate() error {
	if r.Interval == nil {
		return request.InvalidParam("缺少 interval 参数")
	}
	if r.Window == nil {
		return request.InvalidParam("缺少 window 参数")
	}
	interval, ok := parseSecondsDuration(*r.Interval, false)
	if !ok || interval > service.MaxScheduledFetchInterval {
		return request.InvalidParam(service.ErrInvalidScheduledFetchIntervalMessage)
	}
	window, ok := parseSecondsDuration(*r.Window, true)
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
	return h.respondSettings(w, r)
}
