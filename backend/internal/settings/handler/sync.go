package handler

import (
	"math"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateSyncRequest struct {
	IntervalMs *int64 `json:"intervalMs"`
	KeepRuns   *int64 `json:"keepRuns"`

	cfg config.Sync
}

func (r *updateSyncRequest) Validate() error {
	if r.IntervalMs == nil {
		return request.InvalidParam("请提供定时同步间隔")
	}
	if r.KeepRuns == nil {
		return request.InvalidParam("请提供同步记录保留次数")
	}
	interval, ok := parseMillisDuration(*r.IntervalMs, true)
	if !ok {
		return request.InvalidParam("定时同步间隔必须为 0 或大于等于 1 毫秒")
	}
	if *r.KeepRuns < 1 || *r.KeepRuns > math.MaxInt32 {
		return request.InvalidParam("同步记录保留次数必须为大于等于 1 的整数")
	}
	cfg := config.Sync{
		Interval: interval,
		KeepRuns: int32(*r.KeepRuns),
	}
	if err := service.ValidateSync(cfg); err != nil {
		return err
	}
	r.cfg = cfg
	return nil
}

// UpdateSync PUT /api/settings/sync
func (h *Handler) UpdateSync(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateSyncRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateSync(r.Context(), req.cfg); err != nil {
		return err
	}
	return h.respondCurrent(w)
}
