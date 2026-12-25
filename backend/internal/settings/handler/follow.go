package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateFollowRequest struct {
	ScanInterval  *float64 `json:"scanInterval"`
	CheckInterval *float64 `json:"checkInterval"`

	parsed config.Follow
}

func (r *updateFollowRequest) Validate() error {
	if r.ScanInterval == nil {
		return request.InvalidParam("缺少 scanInterval 参数")
	}
	if r.CheckInterval == nil {
		return request.InvalidParam("缺少 checkInterval 参数")
	}
	scanInterval, ok := parseSecondsDuration(*r.ScanInterval, false)
	if !ok {
		return request.InvalidParam(service.ErrInvalidFollowScanIntervalMessage)
	}
	checkInterval, ok := parseSecondsDuration(*r.CheckInterval, false)
	if !ok {
		return request.InvalidParam(service.ErrInvalidFollowCheckIntervalMessage)
	}
	r.parsed = config.Follow{
		ScanInterval:  scanInterval,
		CheckInterval: checkInterval,
	}
	return nil
}

// UpdateFollow PUT /api/settings/follow
func (h *Handler) UpdateFollow(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateFollowRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateFollow(r.Context(), req.parsed); err != nil {
		return err
	}
	return h.respondSettings(w, r)
}
