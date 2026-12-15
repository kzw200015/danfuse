// Package handler 弹弹 API 默认简繁转换的管理 API：只解析与校验参数、调用 service、输出响应。
package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/chconvert/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// Handler 简繁转换的管理 API。
type Handler struct {
	svc *service.Service
}

func NewHandler(svc *service.Service) *Handler {
	return &Handler{svc: svc}
}

// Get GET /api/ch-convert
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	settings, err := h.svc.Get(r.Context())
	if err != nil {
		return err
	}
	return response.OK(w, settings)
}

type updateChConvertRequest struct {
	Mode *chconvert.Policy `json:"mode"`
}

func (r *updateChConvertRequest) Validate() error {
	if r.Mode == nil {
		return request.InvalidParam("缺少 mode 参数")
	}
	if !r.Mode.Valid() {
		return request.InvalidParam("简繁转换模式必须是 follow、none、simplified 或 traditional")
	}
	return nil
}

// Update PUT /api/ch-convert {mode}
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateChConvertRequest](r)
	if err != nil {
		return err
	}
	settings, err := h.svc.SetPolicy(r.Context(), *req.Mode)
	if err != nil {
		return err
	}
	return response.OK(w, settings)
}
