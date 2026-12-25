package handler

import (
	"math"
	"net/http"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateSyncRequest struct {
	Interval *float64 `json:"interval"`
	KeepRuns *int64   `json:"keepRuns"`

	cfg config.Sync
}

func (r *updateSyncRequest) Validate() error {
	if r.Interval == nil {
		return request.InvalidParam("请提供定时同步间隔")
	}
	if r.KeepRuns == nil {
		return request.InvalidParam("请提供同步记录保留次数")
	}
	interval, ok := secondsToNonNegativeDuration(*r.Interval)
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
	return h.respondSettings(w, r)
}

// secondsToNonNegativeDuration 把 JSON 中的秒数转为 0 或至少 1ms 的 time.Duration，拒绝 NaN/Inf/负数/亚毫秒/超范围值。
func secondsToNonNegativeDuration(sec float64) (time.Duration, bool) {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 || sec > maxTimeoutSeconds {
		return 0, false
	}
	if sec == 0 {
		return 0, true
	}
	ms := math.Round(sec * 1000)
	if ms < 1 {
		return 0, false
	}
	return time.Duration(int64(ms)) * time.Millisecond, true
}
