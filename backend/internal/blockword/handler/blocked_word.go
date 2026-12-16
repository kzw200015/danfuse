package handler

import (
	"fmt"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

const maxBatchBlockedWords = 500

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

type batchBlockedWordsRequest struct {
	Items []struct {
		Kind    string `json:"kind"`
		Pattern string `json:"pattern"`
	} `json:"items"`

	words []danmaku.BlockedWord
}

func (r *batchBlockedWordsRequest) Validate() error {
	if len(r.Items) == 0 {
		return request.InvalidParam("请至少输入一条屏蔽词")
	}
	if len(r.Items) > maxBatchBlockedWords {
		return request.InvalidParam(fmt.Sprintf("单次最多批量添加 %d 条屏蔽词", maxBatchBlockedWords))
	}
	r.words = make([]danmaku.BlockedWord, len(r.Items))
	for i, it := range r.Items {
		w, err := danmaku.ParseBlockedWord(danmaku.BlockedWordKind(it.Kind), it.Pattern)
		if err != nil {
			return request.InvalidParam(fmt.Sprintf("第 %d 条：%s", i+1, err.Error()))
		}
		r.words[i] = w
	}
	return nil
}

// BatchCreate POST /api/blocked-words/batch {items: [{kind, pattern}]}
func (h *Handler) BatchCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[batchBlockedWordsRequest](r)
	if err != nil {
		return err
	}
	res, err := h.svc.BatchCreate(r.Context(), req.words)
	if err != nil {
		return err
	}
	return response.OK(w, res)
}

type testBlockedWordRequest struct {
	Kind      string `json:"kind"`
	Pattern   string `json:"pattern"`
	EpisodeID *int64 `json:"episodeId"`

	word danmaku.BlockedWord
}

func (r *testBlockedWordRequest) Validate() error {
	if r.EpisodeID == nil || *r.EpisodeID <= 0 {
		return request.InvalidParam("集 ID 不合法")
	}
	w, err := danmaku.ParseBlockedWord(danmaku.BlockedWordKind(r.Kind), r.Pattern)
	if err != nil {
		return request.InvalidParam(err.Error())
	}
	r.word = w
	return nil
}

// Test POST /api/blocked-words/test {kind, pattern, episodeId}
func (h *Handler) Test(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[testBlockedWordRequest](r)
	if err != nil {
		return err
	}
	res, err := h.svc.Test(r.Context(), req.word, *req.EpisodeID)
	if err != nil {
		return err
	}
	return response.OK(w, res)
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
