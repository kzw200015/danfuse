package handler

import (
	"net/http"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

type createBindingRequest struct {
	URL string `json:"url"`
}

func (r *createBindingRequest) Validate() error {
	r.URL = strings.TrimSpace(r.URL)
	if r.URL == "" {
		return request.InvalidParam("请粘贴弹幕源的链接")
	}
	return nil
}

// Create POST /api/episodes/{id}/bindings {url}
// 当场拉取这个弹幕源的全部弹幕（最长约 25 秒），成功后返回 201 和绑定；拉取失败时不创建。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) error {
	episodeID, err := request.PathID(r, "id", "集 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[createBindingRequest](r)
	if err != nil {
		return err
	}
	binding, err := h.svc.Create(r.Context(), episodeID, req.URL)
	if err != nil {
		return err
	}
	return response.Created(w, binding)
}

type refetchBindingRequest struct {
	Clear bool `json:"clear"` // true 为清空后重新拉取，没传时为重新拉取
}

func (*refetchBindingRequest) Validate() error { return nil }

type refetchResponse struct {
	Binding service.View `json:"binding"`
	Added   int64        `json:"added"` // 新增条数；清空后重新拉取时为这次的总条数
}

// Refetch POST /api/bindings/{id}/refetch {clear}
// 当场重新拉取这个弹幕源的全部弹幕（最长约 25 秒），返回绑定和新增条数。
// clear 为 false 时只插入新弹幕；为 true 时拉取成功后替换全部弹幕。拉取失败时不改动弹幕。
func (h *Handler) Refetch(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[refetchBindingRequest](r)
	if err != nil {
		return err
	}
	binding, added, err := h.svc.Refetch(r.Context(), id, req.Clear)
	if err != nil {
		return err
	}
	return response.OK(w, refetchResponse{Binding: binding, Added: added})
}

type refetchSeasonRequest struct {
	Scope string `json:"scope"` // "all"（默认）| "dead"
}

func (r *refetchSeasonRequest) Validate() error {
	r.Scope = strings.TrimSpace(r.Scope)
	if r.Scope == "" {
		r.Scope = "all"
	}
	if r.Scope != "all" && r.Scope != "dead" {
		return request.InvalidParam("scope 只能为 all 或 dead")
	}
	return nil
}

// RefetchSeason POST /api/seasons/{id}/refetch {scope}
// 按季在后台批量重新拉取远端绑定；有待处理绑定时返回 202，没有时返回 200，正在重拉时 409。
func (h *Handler) RefetchSeason(w http.ResponseWriter, r *http.Request) error {
	seasonID, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[refetchSeasonRequest](r)
	if err != nil {
		return err
	}
	res, err := h.svc.RefetchSeason(r.Context(), seasonID, req.Scope == "dead")
	if err != nil {
		return err
	}
	if res.Running {
		return response.Accepted(w, res)
	}
	return response.OK(w, res)
}
