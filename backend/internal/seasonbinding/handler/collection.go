package handler

import (
	"net/http"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
)

// collectionForm 合集的表单（和预览）：支持互斥定位（贴链接 + 可选 adapter / 无链接 adapter + workId / 编辑保持无链接），
// 选的候选，加上集号规则与集号对应。
type collectionForm struct {
	Link           string   `json:"link"`
	Adapter        string   `json:"adapter"`        // 可选：指定源适配器（共享链接消歧或无链接搜索定位时传入）
	WorkID         string   `json:"workId"`         // 可选：无链接搜索定位的作品 ID（与 link 互斥，需同时提供 adapter）
	CollectionKind string   `json:"collectionKind"` // 链接只有一个候选时可以不传；预览不看它
	Follow         *bool    `json:"follow"`         // 新建时可选指定是否追更，未传默认 true
	Refresh        bool     `json:"refresh"`        // 编辑预览时为 true 强制刷新远端合集
	DefaultOffset  *float64 `json:"defaultOffset"`  // 新建时可选默认偏移（秒）
	ruleForm

	defaultOffsetMs int32
}

// Validate 校验并整理编辑/通用表单：校验定位互斥、默认偏移、集号规则与集号对应。
func (f *collectionForm) Validate() error {
	f.Link = strings.TrimSpace(f.Link)
	f.Adapter = strings.TrimSpace(f.Adapter)
	f.WorkID = strings.TrimSpace(f.WorkID)
	f.CollectionKind = strings.TrimSpace(f.CollectionKind)

	if f.Link != "" && f.WorkID != "" {
		return request.InvalidParam("不能同时提供链接和作品标识")
	}
	if f.WorkID != "" && f.Adapter == "" {
		return request.InvalidParam("按作品绑定时必须指定弹幕源")
	}
	if f.DefaultOffset != nil {
		ms, ok := danmaku.OffsetToMs(*f.DefaultOffset)
		if !ok {
			return request.InvalidParam("默认偏移必须在正负一天以内")
		}
		f.defaultOffsetMs = ms
	}
	return f.parse()
}

// newCollectionForm 新建合集季绑定表单：除通用校验外，link 与 workId 不能同时为空。
type newCollectionForm struct {
	collectionForm
}

func (f *newCollectionForm) Validate() error {
	f.Link = strings.TrimSpace(f.Link)
	f.Adapter = strings.TrimSpace(f.Adapter)
	f.WorkID = strings.TrimSpace(f.WorkID)
	if f.Link == "" && f.WorkID == "" {
		return request.InvalidParam("请粘贴合集的链接")
	}
	return f.collectionForm.Validate()
}

// form 交给 service 的表单，Validate 之后调用。
func (f *collectionForm) form() service.CollectionForm {
	return service.CollectionForm{
		Link:            f.Link,
		Adapter:         f.Adapter,
		WorkID:          f.WorkID,
		CollectionKind:  f.CollectionKind,
		Mapping:         f.mapping,
		Rule:            f.rule,
		Overrides:       f.overrides,
		Follow:          f.Follow,
		Refresh:         f.Refresh,
		DefaultOffsetMs: f.defaultOffsetMs,
	}
}

// PreviewNewCollection POST /api/seasons/{id}/season-bindings/collection/preview
// 新建的预览：识别链接或按作品展开候选合集（最长约 25 秒），各自按集号规则和集号对应派生，不保存。
func (h *Handler) PreviewNewCollection(w http.ResponseWriter, r *http.Request) error {
	seasonID, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[newCollectionForm](r)
	if err != nil {
		return err
	}
	preview, err := h.svc.PreviewNewCollection(r.Context(), seasonID, req.form())
	if err != nil {
		return err
	}
	return response.OK(w, preview)
}

// PreviewCollectionEdit POST /api/season-bindings/{id}/collection/preview
// 编辑的预览：同新建的预览，另外与季绑定现在的槽位比较（保存后替换、删除哪些），current 标出保存的候选。不保存。
func (h *Handler) PreviewCollectionEdit(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[collectionForm](r)
	if err != nil {
		return err
	}
	preview, err := h.svc.PreviewCollectionEdit(r.Context(), id, req.form())
	if err != nil {
		return err
	}
	return response.OK(w, preview)
}

// SaveCollection PUT /api/season-bindings/{id}/collection
// 保存表单：重新列出合集（最长约 25 秒），删掉没有条目的槽位，返回详情；替换和新建随即在后台补建。
// 正在补建或保存时 409。
func (h *Handler) SaveCollection(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "季绑定 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[collectionForm](r)
	if err != nil {
		return err
	}
	detail, err := h.svc.SaveCollection(r.Context(), id, req.form())
	if err != nil {
		return err
	}
	return response.OK(w, detail)
}

// CreateCollection POST /api/seasons/{id}/season-bindings/collection
// 重新识别链接或按作品列出合集（最长约 25 秒），保存季绑定和这次列出的结果，返回 201 和详情；补建随即在后台进行。
func (h *Handler) CreateCollection(w http.ResponseWriter, r *http.Request) error {
	seasonID, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[newCollectionForm](r)
	if err != nil {
		return err
	}
	detail, err := h.svc.CreateCollection(r.Context(), seasonID, req.form())
	if err != nil {
		return err
	}
	return response.Created(w, detail)
}
