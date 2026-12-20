package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

type searchWorkItem struct {
	WorkID       string `json:"workId"`
	Title        string `json:"title"`
	Type         string `json:"type,omitempty"`
	EpisodeCount int    `json:"episodeCount,omitempty"`
	StartDate    string `json:"startDate,omitempty"`
}

type searchWorksResponse struct {
	Items []searchWorkItem `json:"items"`
}

type searchWorkEpisodeItem struct {
	Group         string `json:"group"`
	GroupLabel    string `json:"groupLabel"`
	EpisodeNumber string `json:"episodeNumber"`
	Title         string `json:"title"`
	Target        string `json:"target"`
}

type searchWorkEpisodesResponse struct {
	Items []searchWorkEpisodeItem `json:"items"`
}

// SearchSources GET /api/sources/{id}/search?q=<keyword>
// 调用指定源适配器的 Searcher 按关键词搜索可绑定的作品列表（只读，不访问数据库）。
func (h *Handler) SearchSources(w http.ResponseWriter, r *http.Request) error {
	id := request.PathParam(r, "id")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		return request.InvalidParam("请输入搜索关键词")
	}

	searcher, err := h.getSearcher(id)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(r.Context(), source.FetchTimeout)
	defer cancel()

	works, err := searcher.SearchWorks(ctx, q)
	if err != nil {
		return mapSourceError(err)
	}
	items := make([]searchWorkItem, 0, len(works))
	for _, wk := range works {
		items = append(items, searchWorkItem{
			WorkID:       wk.WorkID,
			Title:        wk.Title,
			Type:         wk.Type,
			EpisodeCount: wk.EpisodeCount,
			StartDate:    wk.StartDate,
		})
	}
	return response.OK(w, searchWorksResponse{Items: items})
}

// ListSourceWorkEpisodes GET /api/sources/{id}/search/{workId}/episodes
// 按作品标识展开指定源适配器的可选分集列表，供单集绑定点选目标（只读，不访问数据库）。
func (h *Handler) ListSourceWorkEpisodes(w http.ResponseWriter, r *http.Request) error {
	id := request.PathParam(r, "id")
	workID := strings.TrimSpace(request.PathParam(r, "workId"))
	if workID == "" {
		return request.InvalidParam("作品标识不能为空")
	}

	searcher, err := h.getSearcher(id)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(r.Context(), source.FetchTimeout)
	defer cancel()

	eps, err := searcher.ListWorkEpisodes(ctx, workID)
	if err != nil {
		return mapSourceError(err)
	}
	items := make([]searchWorkEpisodeItem, 0, len(eps))
	for _, ep := range eps {
		items = append(items, searchWorkEpisodeItem{
			Group:         ep.Group,
			GroupLabel:    ep.GroupLabel,
			EpisodeNumber: ep.EpisodeNumber,
			Title:         ep.Title,
			Target:        ep.Target,
		})
	}
	return response.OK(w, searchWorkEpisodesResponse{Items: items})
}

func (h *Handler) getSearcher(id string) (source.Searcher, error) {
	searcher, err := h.sources.GetSearcher(id)
	if err != nil {
		switch {
		case errors.Is(err, source.ErrAdapterNotFound):
			return nil, apierr.ErrNotFound.WithMessage("找不到这个弹幕源")
		case errors.Is(err, source.ErrSearchUnsupported):
			return nil, apierr.ErrBadRequest.WithMessage("该弹幕源不支持搜索")
		}
		return nil, err
	}
	return searcher, nil
}

func mapSourceError(err error) error {
	srcErr, ok := errors.AsType[*source.Error](err)
	if !ok {
		return err
	}
	base := apierr.ErrBadGateway
	switch srcErr.Kind {
	case source.InvalidLink:
		base = apierr.ErrBadRequest
	case source.NotFound:
		base = apierr.ErrUnprocessable
	}
	return base.WithMessage(srcErr.Message).Wrap(srcErr.Err)
}
