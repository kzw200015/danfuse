package handler

import (
	"math"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// maxOffset 偏移绝对值的上限，秒（一天）。
const maxOffset = 86400

type updateBindingRequest struct {
	Offset *float64 `json:"offset"` // 没传时为 nil，按不合法处理，不当作 0
}

func (r *updateBindingRequest) Validate() error {
	// JSON 写不出 NaN 和无穷大，超出 float64 范围的数在绑定时就已失败，这里只需检查范围
	if r.Offset == nil || math.Abs(*r.Offset) > maxOffset {
		return request.InvalidParam("偏移必须是 -86400 到 86400 之间的秒数")
	}
	return nil
}

// Update PATCH /api/bindings/{id} {offset}
// 改偏移（秒，正数表示弹幕延后），返回绑定。
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[updateBindingRequest](r)
	if err != nil {
		return err
	}
	binding, err := h.svc.UpdateOffset(r.Context(), id, *req.Offset)
	if err != nil {
		return err
	}
	return response.OK(w, binding)
}

// Delete DELETE /api/bindings/{id}
// 它的弹幕一起删除。
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}
