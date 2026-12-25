package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// readUploadedFiles 单集上传：实时读取最新上传上限并读出字段 files 的全部文件，超出份数或单份上限返回 400，合计超限返回 413。
func (h *Handler) readUploadedFiles(w http.ResponseWriter, r *http.Request) ([]danmakufile.File, error) {
	upload, err := h.uploadLimits(r.Context())
	if err != nil {
		return nil, err
	}
	limits := request.FileLimits{MaxFiles: upload.MaxFiles, MaxFileMB: upload.MaxFileMB, MaxUploadMB: upload.MaxUploadMB}
	read, _, err := request.ReadFiles(w, r, limits)
	if err != nil {
		return nil, err
	}
	files := make([]danmakufile.File, len(read))
	for i, f := range read {
		files[i] = danmakufile.File(f)
	}
	return files, nil
}

// CreateFromFiles POST /api/episodes/{id}/file-bindings（multipart，字段 files 可以有多份）
// 一次上传的几份弹幕文件合起来是一个弹幕源，当场解析、写入，返回 201 和绑定；有一份认不出就不创建（422）。
func (h *Handler) CreateFromFiles(w http.ResponseWriter, r *http.Request) error {
	episodeID, err := request.PathID(r, "id", "集 ID 不合法")
	if err != nil {
		return err
	}
	files, err := h.readUploadedFiles(w, r)
	if err != nil {
		return err
	}
	binding, err := h.svc.CreateFromFiles(r.Context(), episodeID, files)
	if err != nil {
		return err
	}
	return response.Created(w, binding)
}

// AppendFiles POST /api/bindings/{id}/files（multipart，字段 files 可以有多份）
// 追加文件，返回绑定、新加入与跳过的份数和新增条数；有一份认不出就什么都不加（422）。
func (h *Handler) AppendFiles(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	files, err := h.readUploadedFiles(w, r)
	if err != nil {
		return err
	}
	result, err := h.svc.AppendFiles(r.Context(), id, files)
	if err != nil {
		return err
	}
	return response.OK(w, result)
}

// Reparse POST /api/bindings/{id}/reparse
// 按保存的弹幕文件重新解析，替换现有弹幕，返回绑定。
func (h *Handler) Reparse(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	binding, err := h.svc.Reparse(r.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(w, binding)
}

// ListFiles GET /api/bindings/{id}/files
// 绑定里的弹幕文件（文件名、大小、加入时间），不含内容。
func (h *Handler) ListFiles(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	files, err := h.svc.ListFiles(r.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(w, files)
}

// DeleteFile DELETE /api/bindings/{id}/files/{fileId}
// 从独立文件绑定中删除单份弹幕文件并按剩余文件重新解析，返回更新后的绑定；最后一份拒绝删除（409）。
func (h *Handler) DeleteFile(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "绑定 ID 不合法")
	if err != nil {
		return err
	}
	fileID, err := request.PathID(r, "fileId", "文件 ID 不合法")
	if err != nil {
		return err
	}
	binding, err := h.svc.DeleteFile(r.Context(), id, fileID)
	if err != nil {
		return err
	}
	return response.OK(w, binding)
}
