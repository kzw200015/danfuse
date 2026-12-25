package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/settings/service"
)

type updateDandanplayRequest struct {
	Token string `json:"token"`
}

func (r *updateDandanplayRequest) Validate() error {
	if err := (config.Dandanplay{Token: r.Token}).Validate(); err != nil {
		return request.InvalidParam(service.ErrInvalidDandanplayTokenMessage)
	}
	return nil
}

// UpdateDandanplay PUT /api/settings/dandanplay
func (h *Handler) UpdateDandanplay(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[updateDandanplayRequest](r)
	if err != nil {
		return err
	}
	if err := h.svc.UpdateDandanplay(r.Context(), req.Token); err != nil {
		return err
	}
	return h.respondSettings(w, r)
}
