package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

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
	cfg := config.DanmakuFile{
		MaxFiles:          *r.MaxFiles,
		MaxFileMB:         *r.MaxFileMB,
		MaxUploadMB:       *r.MaxUploadMB,
		SeasonMaxFiles:    *r.SeasonMaxFiles,
		SeasonMaxUploadMB: *r.SeasonMaxUploadMB,
	}
	if err := service.ValidateDanmakuFile(cfg); err != nil {
		return err
	}
	r.cfg = cfg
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
	return h.respondSettings(w, r)
}
