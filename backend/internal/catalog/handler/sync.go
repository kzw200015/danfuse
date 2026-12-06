package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// Trigger POST /api/sync-runs
// 同步开始后立即返回 202 和这次同步的 ID，同步在后台进行；已有同步在跑、未配置目录源时返回 409，服务正在关闭时返回 503。
func (h *SyncHandler) Trigger(w http.ResponseWriter, r *http.Request) error {
	id, err := h.svc.Trigger(r.Context())
	if err != nil {
		return err
	}
	return response.Accepted(w, map[string]int64{"id": id})
}

// List GET /api/sync-runs
// 最近 20 次同步，新的在前，不含警告正文。
func (h *SyncHandler) List(w http.ResponseWriter, r *http.Request) error {
	runs, err := h.svc.ListRuns(r.Context())
	if err != nil {
		return err
	}
	return response.OK(w, runs)
}

// Latest GET /api/sync-runs/latest
// 最近一次同步，不含警告正文；一次都没有同步过时为 null。
func (h *SyncHandler) Latest(w http.ResponseWriter, r *http.Request) error {
	run, err := h.svc.LatestRun(r.Context())
	if err != nil {
		return err
	}
	return response.OK(w, run)
}

// Get GET /api/sync-runs/{id}
// 一次同步的详情，含警告。
func (h *SyncHandler) Get(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "同步记录 ID 不合法")
	if err != nil {
		return err
	}
	run, err := h.svc.GetRun(r.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(w, run)
}
