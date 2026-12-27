package handler

import (
	"net/http"
	"strings"

	"github.com/kzw200015/gokit/httpx/request"
	"github.com/kzw200015/gokit/httpx/response"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
)

type createBindingRequest struct {
	URL     string `json:"url"`
	Adapter string `json:"adapter"`
	Target  string `json:"target"`
}

func (r *createBindingRequest) Validate() error {
	r.URL = strings.TrimSpace(r.URL)
	r.Adapter = strings.TrimSpace(r.Adapter)
	r.Target = strings.TrimSpace(r.Target)

	hasURL := r.URL != ""
	hasTarget := r.Adapter != "" || r.Target != ""
	switch {
	case hasURL && hasTarget:
		return request.InvalidParam("不能同时提供链接和目标弹幕源")
	case !hasURL && !hasTarget:
		return request.InvalidParam("请粘贴弹幕源的链接")
	case hasTarget && (r.Adapter == "" || r.Target == ""):
		return request.InvalidParam("请同时指定弹幕源和分集目标")
	}
	return nil
}

// Create POST /api/episodes/{id}/bindings/remote {url} 或 {adapter, target}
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
	var binding service.View
	if req.URL != "" {
		binding, err = h.svc.Create(r.Context(), episodeID, req.URL)
	} else {
		binding, err = h.svc.CreateFromTarget(r.Context(), episodeID, req.Adapter, req.Target)
	}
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

type refetchSeasonBindingRequest struct {
	Scope string `json:"scope"` // "all"（默认）| "dead"
	Clear bool   `json:"clear"` // true 为清空后重新拉取，默认 false
}

func (r *refetchSeasonBindingRequest) Validate() error {
	r.Scope = strings.TrimSpace(r.Scope)
	if r.Scope == "" {
		r.Scope = "all"
	}
	if r.Scope != "all" && r.Scope != "dead" {
		return request.InvalidParam("scope 只能为 all 或 dead")
	}
	return nil
}

// RefetchSeasonBinding POST /api/season-bindings/{id}/refetch {scope, clear}
// 按合集的季绑定在后台批量重新拉取其建出的远端绑定；有待处理绑定时返回 202，没有时返回 200，正在重拉时 409。
func (h *Handler) RefetchSeasonBinding(w http.ResponseWriter, r *http.Request) error {
	seasonBindingID, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[refetchSeasonBindingRequest](r)
	if err != nil {
		return err
	}
	res, err := h.svc.RefetchSeasonBinding(r.Context(), seasonBindingID, req.Scope == "dead", req.Clear)
	if err != nil {
		return err
	}
	if res.Running {
		return response.Accepted(w, res)
	}
	return response.OK(w, res)
}
