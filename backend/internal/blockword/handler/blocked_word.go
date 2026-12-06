package handler

import (
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// List GET /api/blocked-words
// 全部屏蔽词，新加的在前。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) error {
	words, err := h.svc.List(r.Context())
	if err != nil {
		return err
	}
	return response.OK(w, words)
}

type createBlockedWordRequest struct {
	Kind    string `json:"kind"` // keyword 关键词、regex 正则
	Pattern string `json:"pattern"`

	word danmaku.BlockedWord
}

func (r *createBlockedWordRequest) Validate() error {
	var err error
	r.word, err = danmaku.ParseBlockedWord(danmaku.BlockedWordKind(r.Kind), r.Pattern)
	if err != nil {
		return request.InvalidParam(err.Error())
	}
	return nil
}

// Create POST /api/blocked-words {kind, pattern}
// 新增一条屏蔽词，返回 201 和这条屏蔽词；已有相同的时 409。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[createBlockedWordRequest](r)
	if err != nil {
		return err
	}
	word, err := h.svc.Create(r.Context(), req.word)
	if err != nil {
		return err
	}
	return response.Created(w, word)
}

// Delete DELETE /api/blocked-words/{id}
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) error {
	id, err := request.PathID(r, "id", "屏蔽词 ID 不合法")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(r.Context(), id); err != nil {
		return err
	}
	return response.OK(w, nil)
}
