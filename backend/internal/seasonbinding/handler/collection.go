package handler

import (
	"math"
	"net/http"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
)

// collectionForm 合集的表单（和预览）：贴的链接、选的候选，加上集号规则与集号对应。
type collectionForm struct {
	Link           string   `json:"link"`
	CollectionKind string   `json:"collectionKind"` // 链接只有一个候选时可以不传；预览不看它
	Follow         *bool    `json:"follow"`         // 新建时可选指定是否追更，未传默认 true
	Refresh        bool     `json:"refresh"`        // 编辑预览时为 true 强制刷新远端合集
	DefaultOffset  *float64 `json:"defaultOffset"`  // 新建时可选默认偏移（秒）
	ruleForm
}

// Validate 校验并整理表单：链接为空时 400，集号规则与集号对应见 ruleForm.parse。
func (f *collectionForm) Validate() error {
	var err error
	if f.Link, err = parseLink(f.Link); err != nil {
		return err
	}
	f.CollectionKind = strings.TrimSpace(f.CollectionKind)
	if f.DefaultOffset != nil {
		v := *f.DefaultOffset
		if math.IsNaN(v) || math.IsInf(v, 0) || v < -maxOffsetSeconds || v > maxOffsetSeconds {
			return request.InvalidParam("默认偏移必须在正负一天以内")
		}
		rounded := math.Round(v*1000) / 1000
		if rounded == 0 {
			rounded = 0
		}
		f.DefaultOffset = &rounded
	}
	return f.parse()
}

// form 交给 service 的表单，Validate 之后调用。
func (f *collectionForm) form() service.CollectionForm {
	var defaultOffset float64
	if f.DefaultOffset != nil {
		defaultOffset = *f.DefaultOffset
	}
	return service.CollectionForm{
		Link:           f.Link,
		CollectionKind: f.CollectionKind,
		Mapping:        f.mapping,
		Rule:           f.rule,
		Follow:         f.Follow,
		Refresh:        f.Refresh,
		DefaultOffset:  defaultOffset,
	}
}

// PreviewNewCollection POST /api/seasons/{id}/season-bindings/collection/preview {link, episodePatterns, mappingFrom, mappingTo}
// 新建的预览：识别链接、列出每个候选合集（最长约 25 秒），各自按集号规则和集号对应派生，不保存。
func (h *Handler) PreviewNewCollection(w http.ResponseWriter, r *http.Request) error {
	seasonID, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[collectionForm](r)
	if err != nil {
		return err
	}
	preview, err := h.svc.PreviewNewCollection(r.Context(), seasonID, req.form())
	if err != nil {
		return err
	}
	return response.OK(w, preview)
}

// PreviewCollectionEdit POST /api/season-bindings/{id}/collection/preview {link, episodePatterns, mappingFrom, mappingTo}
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

// SaveCollection PUT /api/season-bindings/{id}/collection {link, collectionKind, episodePatterns, mappingFrom, mappingTo}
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

// CreateCollection POST /api/seasons/{id}/season-bindings/collection {link, collectionKind, episodePatterns, mappingFrom, mappingTo}
// 重新识别链接、列出合集（最长约 25 秒），保存季绑定和这次列出的结果，返回 201 和详情；补建随即在后台进行。
func (h *Handler) CreateCollection(w http.ResponseWriter, r *http.Request) error {
	seasonID, err := request.PathID(r, "id", "季 ID 不合法")
	if err != nil {
		return err
	}
	req, err := request.BindJSON[collectionForm](r)
	if err != nil {
		return err
	}
	detail, err := h.svc.CreateCollection(r.Context(), seasonID, req.form())
	if err != nil {
		return err
	}
	return response.Created(w, detail)
}

// parseLink 去掉贴的链接前后的空白，为空时为 400。
func parseLink(link string) (string, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return "", request.InvalidParam("请粘贴合集的链接")
	}
	return link, nil
}
