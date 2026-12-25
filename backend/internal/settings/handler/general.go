package handler

import (
	"math"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateDandanplayRequest struct {
	Token string `json:"token"`
}

func (*updateDandanplayRequest) Validate() error { return nil }

// UpdateDandanplay PUT /api/settings/dandanplay
func (h *Handler) UpdateDandanplay(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateDandanplayRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateDandanplay(r.Context(), req.Token); err != nil {
		return err
	}
	return h.respondCurrent(w)
}

type updateChConvertRequest struct {
	Mode *chconvert.Policy `json:"mode"`
}

func (r *updateChConvertRequest) Validate() error {
	if r.Mode == nil {
		return request.InvalidParam("缺少 mode 参数")
	}
	return nil
}

// UpdateChConvert PUT /api/settings/ch-convert
func (h *Handler) UpdateChConvert(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateChConvertRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateChConvert(r.Context(), *req.Mode); err != nil {
		return err
	}
	return h.respondCurrent(w)
}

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
		return request.InvalidParam(service.ErrInvalidSyncIntervalMessage)
	}
	if *r.KeepRuns < 1 || *r.KeepRuns > math.MaxInt32 {
		return request.InvalidParam(service.ErrInvalidSyncKeepRunsMessage)
	}
	r.cfg = config.Sync{
		Interval: interval,
		KeepRuns: int32(*r.KeepRuns),
	}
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
	if !ok {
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

type updateDanmakuFileRequest struct {
	MaxFiles          *int   `json:"maxFiles"`
	MaxFileMB         *int64 `json:"maxFileMb"`
	MaxUploadMB       *int64 `json:"maxUploadMb"`
	SeasonMaxFiles    *int   `json:"seasonMaxFiles"`
	SeasonMaxUploadMB *int64 `json:"seasonMaxUploadMb"`

	cfg config.DanmakuFile
}

func (r *updateDanmakuFileRequest) Validate() error {
	if r.MaxFiles == nil || r.MaxFileMB == nil || r.MaxUploadMB == nil ||
		r.SeasonMaxFiles == nil || r.SeasonMaxUploadMB == nil {
		return request.InvalidParam(service.ErrInvalidDanmakuFileMessage)
	}
	r.cfg = config.DanmakuFile{
		MaxFiles:          *r.MaxFiles,
		MaxFileMB:         *r.MaxFileMB,
		MaxUploadMB:       *r.MaxUploadMB,
		SeasonMaxFiles:    *r.SeasonMaxFiles,
		SeasonMaxUploadMB: *r.SeasonMaxUploadMB,
	}
	return nil
}

// UpdateDanmakuFile PUT /api/settings/danmaku-file
func (h *Handler) UpdateDanmakuFile(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateDanmakuFileRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateDanmakuFile(r.Context(), req.cfg); err != nil {
		return err
	}
	return h.respondCurrent(w)
}
