package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// Get GET /api/ch-convert
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	settings, err := h.svc.Get(r.Context())
	if err != nil {
		return err
	}
	return response.OK(w, settings)
}

type updateChConvertRequest struct {
	Default *int `json:"default"`

	mode chconvert.Mode
}

func (r *updateChConvertRequest) Validate() error {
	if r.Default == nil {
		return request.InvalidParam("缺少 default 参数")
	}
	mode, ok := chconvert.ParseMode(*r.Default)
	if !ok {
		return request.InvalidParam("简繁转换模式必须是 0、1 或 2")
	}
	r.mode = mode
	return nil
}

// Update PUT /api/ch-convert {default}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateChConvertRequest](r)
	if err != nil {
		return err
	}
	settings, err := h.svc.SetDefault(r.Context(), req.mode)
	if err != nil {
		return err
	}
	return response.OK(w, settings)
}
