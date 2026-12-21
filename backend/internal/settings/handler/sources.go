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

type resolveLinkRequest struct {
	Link    string `json:"link"`
	Adapter string `json:"adapter"`
}

func (req *resolveLinkRequest) Validate() error {
	req.Link = strings.TrimSpace(req.Link)
	req.Adapter = strings.TrimSpace(req.Adapter)
	if req.Link == "" {
		return request.InvalidParam("请粘贴链接")
	}
	return nil
}

type resolveLinkAdapterItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type resolveLinkEpisodeItem struct {
	EpisodeNumber string `json:"episodeNumber"`
	Title         string `json:"title"`
	Target        string `json:"target"`
}

type resolveLinkGroupItem struct {
	Group      string                   `json:"group"`
	GroupLabel string                   `json:"groupLabel"`
	Items      []resolveLinkEpisodeItem `json:"items"`
}

type resolveEpisodeResponse struct {
	Kind    string `json:"kind"`
	Adapter string `json:"adapter"`
	Target  string `json:"target"`
}

type resolveAdaptersResponse struct {
	Kind     string                   `json:"kind"`
	Adapters []resolveLinkAdapterItem `json:"adapters"`
}

type resolveCollectionResponse struct {
	Kind        string                 `json:"kind"`
	Adapter     string                 `json:"adapter"`
	AdapterName string                 `json:"adapterName"`
	Title       string                 `json:"title"`
	Groups      []resolveLinkGroupItem `json:"groups"`
}

// ResolveSourceLink POST /api/sources/resolve-link
// 集面板统一只读链接解析：单集链接返回 episode、多源共享作品链接返回 adapters、单源作品/合集链接展开分集列表返回 collection。
func (h *Handler) ResolveSourceLink(w http.ResponseWriter, r *http.Request) error {
	req, err := request.BindJSON[resolveLinkRequest](r)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(r.Context(), source.FetchTimeout)
	defer cancel()

	res, err := h.sources.ResolveLink(ctx, req.Link, req.Adapter)
	if err != nil {
		switch {
		case errors.Is(err, source.ErrAdapterNotFound):
			return apierr.ErrNotFound.WithMessage("找不到这个弹幕源")
		case errors.Is(err, source.ErrCollectionUnsupported):
			return apierr.ErrBadRequest.WithMessage("该弹幕源不支持合集链接解析")
		}
		return mapSourceError(err)
	}

	switch res.Kind {
	case source.ResolveLinkEpisode:
		return response.OK(w, resolveEpisodeResponse{
			Kind:    string(res.Kind),
			Adapter: res.Adapter,
			Target:  res.Target,
		})
	case source.ResolveLinkAdapters:
		adapters := make([]resolveLinkAdapterItem, len(res.Adapters))
		for i, a := range res.Adapters {
			adapters[i] = resolveLinkAdapterItem(a)
		}
		return response.OK(w, resolveAdaptersResponse{
			Kind:     string(res.Kind),
			Adapters: adapters,
		})
	default:
		groups := make([]resolveLinkGroupItem, len(res.Groups))
		for i, g := range res.Groups {
			items := make([]resolveLinkEpisodeItem, len(g.Items))
			for j, it := range g.Items {
				items[j] = resolveLinkEpisodeItem(it)
			}
			groups[i] = resolveLinkGroupItem{
				Group:      g.Group,
				GroupLabel: g.GroupLabel,
				Items:      items,
			}
		}
		return response.OK(w, resolveCollectionResponse{
			Kind:        string(res.Kind),
			Adapter:     res.Adapter,
			AdapterName: res.AdapterName,
			Title:       res.Title,
			Groups:      groups,
		})
	}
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
	items := make([]searchWorkItem, len(works))
	for i, wk := range works {
		items[i] = searchWorkItem(wk)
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
	items := make([]searchWorkEpisodeItem, len(eps))
	for i, ep := range eps {
		items[i] = searchWorkEpisodeItem(ep)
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
