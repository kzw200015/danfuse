package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// ListDanmaku GET /api/bindings/{id}/danmaku?fromMs=&after=
// 绑定保存的弹幕，时间未校正，按时间升序分页；返回 {items, next}，next 为下一页的游标，没有下一页时为 null。
// fromMs 用于跳转，翻页时与 after 一起照传。
func (h *Handler) ListDanmaku(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	q := r.URL.Query()
	var fromMs *int32
	if raw := strings.TrimSpace(q.Get("fromMs")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return request.InvalidParam("请求参数错误")
		}
		ms := int32(v)
		fromMs = &ms
	}
	page, err := h.svc.ListDanmaku(r.Context(), id, fromMs, q.Get("after"), q.Get("q"))
	if err != nil {
		return err
	}
	return response.OK(w, page)
}
