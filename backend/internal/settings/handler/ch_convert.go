package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateChConvertRequest struct {
	Mode *chconvert.Policy `json:"mode"`
}

func (r *updateChConvertRequest) Validate() error {
	if r.Mode == nil {
		return request.InvalidParam("缺少 mode 参数")
	}
	if !r.Mode.Valid() {
		return request.InvalidParam(service.ErrInvalidChConvertModeMessage)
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
	return h.respondSettings(w, r)
}
