package handler

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// maxBindingTitleLen 独立文件绑定标题的字符上限。
const maxBindingTitleLen = 200

type updateBindingRequest struct {
	Offset *float64 `json:"offset"`
	Title  *string  `json:"title"`

	offsetMs *int32
}

func (r *updateBindingRequest) Validate() error {
	if r.Offset == nil && r.Title == nil {
		return request.InvalidParam("没有要修改的内容")
	}
	if r.Offset != nil {
		ms, ok := danmaku.OffsetToMs(*r.Offset)
		if !ok {
			return request.InvalidParam("偏移必须是 -86400 到 86400 之间的秒数")
		}
		r.offsetMs = &ms
	}
	if r.Title != nil {
		trimmed := strings.TrimSpace(*r.Title)
		if trimmed == "" {
			return request.InvalidParam("标题不能为空")
		}
		if utf8.RuneCountInString(trimmed) > maxBindingTitleLen {
			return request.InvalidParam("标题不能超过 200 个字符")
		}
		r.Title = &trimmed
	}
	return nil
}

// Update PATCH /api/bindings/{id} {offset?, title?}
// 修改偏移（任意绑定）和/或标题（仅独立文件绑定），返回绑定。
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[updateBindingRequest](r)
	if err != nil {
		return err
	}
	binding, err := h.svc.Update(r.Context(), id, req.offsetMs, req.Title)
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
