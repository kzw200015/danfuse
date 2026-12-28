package handler

import (
	"net/http"
	"strings"

	"github.com/kzw200015/gokit/httpx/request"
	"github.com/kzw200015/gokit/httpx/response"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
)

const invalidMapping = "集号对应必须是不小于 0 的整数"

type overrideRequest struct {
	EntryKey string `json:"entryKey"`
	Action   string `json:"action"`
	Episode  *int32 `json:"episode"`
}

// ruleForm 两种季绑定的表单（和预览）共有的部分：集号规则、集号对应与条目覆盖。嵌进各自的请求结构体，在 Validate 里调用 parse。
type ruleForm struct {
	EpisodePatterns []string          `json:"episodePatterns"` // 集号规则，必须传；管理界面先取默认规则
	MappingFrom     *int32            `json:"mappingFrom"`
	MappingTo       *int32            `json:"mappingTo"`
	Overrides       []overrideRequest `json:"overrides"` // 可选条目覆盖

	rule      seasonbinding.EpisodeRule
	mapping   seasonbinding.Mapping
	overrides []service.Override
}

// parse 校验并解析集号规则、集号对应与条目覆盖格式：对应没传或小于 0 时 400，规则或条目覆盖格式不合法时 400；
// 同层 pin 撞车在预览阶段允许通过（由派生标出冲突），在创建/保存阶段由 service 拒绝并返回 400。
func (f *ruleForm) parse() error {
	if !validMapping(f.MappingFrom) || !validMapping(f.MappingTo) {
		return request.InvalidParam(invalidMapping)
	}
	f.mapping = seasonbinding.Mapping{From: int(*f.MappingFrom), To: int(*f.MappingTo)}
	rule, err := seasonbinding.ParseEpisodeRule(f.EpisodePatterns)
	if err != nil {
		return request.InvalidParam(err.Error())
	}
	f.rule = rule
	if len(f.Overrides) > 0 {
		overrides := make([]service.Override, len(f.Overrides))
		for i, ov := range f.Overrides {
			var ep *int
			if ov.Episode != nil {
				ep = new(int(*ov.Episode))
			}
			overrides[i] = service.Override{
				EntryKey: ov.EntryKey,
				Action:   service.OverrideAction(strings.TrimSpace(ov.Action)),
				Episode:  ep,
			}
		}
		if err := service.ValidateOverrides(overrides, true); err != nil {
			return err
		}
		f.overrides = overrides
	}
	return nil
}

// validMapping 集号对应的一端：没传或小于 0 时不合法。
func validMapping(v *int32) bool {
	return v != nil && *v >= 0
}

// Get GET /api/season-bindings/{id}
// 季绑定的详情：季绑定，加上各条目派生的结果（items）和没有条目、绑定还留着的槽位（emptySlots）。不请求平台。
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	detail, err := h.svc.Get(r.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(w, detail)
}

type updateSeasonBindingRequest struct {
	Follow *bool `json:"follow"`
}

func (r *updateSeasonBindingRequest) Validate() error {
	if r.Follow == nil {
		return request.InvalidParam("没有要修改的内容")
	}
	return nil
}

// Update PATCH /api/season-bindings/{id} {follow}
// 开关追更（只有合集的季绑定有，文件夹的 400），返回详情；打开时随即在后台补建（正在补建时不另起一轮）。
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[updateSeasonBindingRequest](r)
	if err != nil {
		return err
	}
	detail, err := h.svc.SetFollow(r.Context(), id, *req.Follow)
	if err != nil {
		return err
	}
	return response.OK(w, detail)
}

type updateSeasonBindingOffsetRequest struct {
	Mode          service.OffsetUpdateMode `json:"mode"`          // "set"（默认）| "delta"
	Value         *float64                 `json:"value"`         // 秒，正负一天以内
	UpdateDefault *bool                    `json:"updateDefault"` // 默认 true
	ApplyToSlots  *bool                    `json:"applyToSlots"`  // 默认 true

	update service.OffsetUpdate
}

func (r *updateSeasonBindingOffsetRequest) Validate() error {
	mode := service.OffsetUpdateMode(strings.TrimSpace(string(r.Mode)))
	if mode == "" {
		mode = service.OffsetModeSet
	}
	if mode != service.OffsetModeSet && mode != service.OffsetModeDelta {
		return request.InvalidParam("mode 只能为 set 或 delta")
	}
	if r.Value == nil {
		return request.InvalidParam("偏移必须在正负一天以内")
	}
	ms, ok := danmaku.OffsetToMs(*r.Value)
	if !ok {
		return request.InvalidParam("偏移必须在正负一天以内")
	}
	updateDefault := r.UpdateDefault == nil || *r.UpdateDefault
	applyToSlots := r.ApplyToSlots == nil || *r.ApplyToSlots
	if !updateDefault && !applyToSlots {
		return request.InvalidParam("请至少选择更新默认偏移或应用到已有绑定")
	}
	r.update = service.OffsetUpdate{
		Mode:          mode,
		ValueMs:       ms,
		UpdateDefault: updateDefault,
		ApplyToSlots:  applyToSlots,
	}
	return nil
}

// UpdateOffset PATCH /api/season-bindings/{id}/offset {mode, value, updateDefault, applyToSlots}
func (h *Handler) UpdateOffset(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[updateSeasonBindingOffsetRequest](r)
	if err != nil {
		return err
	}
	detail, err := h.svc.UpdateOffset(r.Context(), id, req.update)
	if err != nil {
		return err
	}
	return response.OK(w, detail)
}

// Backfill POST /api/season-bindings/{id}/backfill
// 立即补建，都返回详情：合集在后台补建，返回 202，正在补建时 409，服务正在关闭时 503；文件夹当场补建完，返回 200。
func (h *Handler) Backfill(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	detail, err := h.svc.Backfill(r.Context(), id)
	if err != nil {
		return err
	}
	if detail.Kind == service.KindCollection {
		return response.Accepted(w, detail)
	}
	return response.OK(w, detail)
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

// Refetch POST /api/season-bindings/{id}/refetch {scope, clear}
// 按合集的季绑定在后台批量重新拉取其建出的远端绑定；有待处理绑定时返回 202，没有时返回 200，正在重拉时 409。
func (h *Handler) Refetch(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[refetchSeasonBindingRequest](r)
	if err != nil {
		return err
	}
	res, err := h.svc.Refetch(r.Context(), id, req.Scope == "dead", req.Clear)
	if err != nil {
		return err
	}
	if res.Running {
		return response.Accepted(w, res)
	}
	return response.OK(w, res)
}

// Delete DELETE /api/season-bindings/{id}
// 它建出的绑定连同弹幕、文件夹的条目和文件一起删除；进行中的补建随即停下。
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}

type defaultEpisodeRuleResponse struct {
	EpisodePatterns []string `json:"episodePatterns"`
}

// DefaultEpisodeRule GET /api/episode-rules/default
// 默认的集号规则：管理界面预览时作为编辑的起点，"恢复默认"时取它。
func (h *Handler) DefaultEpisodeRule(w http.ResponseWriter, _ *http.Request) error {
	return response.OK(w, defaultEpisodeRuleResponse{EpisodePatterns: seasonbinding.DefaultEpisodeRule().Patterns()})
}
