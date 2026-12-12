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
	Mode *string `json:"mode"`

	policy chconvert.Policy
}

func (r *updateChConvertRequest) Validate() error {
	if r.Mode == nil {
		return request.InvalidParam("缺少 mode 参数")
	}
	policy, ok := chconvert.ParsePolicy(*r.Mode)
	if !ok {
		return request.InvalidParam("简繁转换模式必须是 follow、none、simplified 或 traditional")
	}
	r.policy = policy
	return nil
}

// Update PUT /api/ch-convert {mode}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateChConvertRequest](r)
	if err != nil {
		return err
	}
	settings, err := h.svc.SetPolicy(r.Context(), req.policy)
	if err != nil {
		return err
	}
	return response.OK(w, settings)
}
