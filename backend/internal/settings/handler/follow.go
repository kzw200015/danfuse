package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateFollowRequest struct {
	ScanIntervalMs  *int64 `json:"scanIntervalMs"`
	CheckIntervalMs *int64 `json:"checkIntervalMs"`

	parsed config.Follow
}

func (r *updateFollowRequest) Validate() error {
	if r.ScanIntervalMs == nil {
		return request.InvalidParam("缺少 scanIntervalMs 参数")
	}
	if r.CheckIntervalMs == nil {
		return request.InvalidParam("缺少 checkIntervalMs 参数")
	}
	scanInterval, ok := parseMillisDuration(*r.ScanIntervalMs, false)
	if !ok {
		return request.InvalidParam(service.ErrInvalidFollowScanIntervalMessage)
	}
	checkInterval, ok := parseMillisDuration(*r.CheckIntervalMs, false)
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
	return h.respondCurrent(w)
}
