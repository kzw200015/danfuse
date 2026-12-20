package dandanplay

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

type searchAnimeResponse struct {
	apiEnvelope
	Animes []searchAnimeItem `json:"animes"`
}

type searchAnimeItem struct {
	AnimeID         int64  `json:"animeId"`
	AnimeTitle      string `json:"animeTitle"`
	Type            string `json:"type"`
	TypeDescription string `json:"typeDescription"`
	EpisodeCount    int    `json:"episodeCount"`
	StartDate       string `json:"startDate"`
}

// SearchWorks 调用 GET /api/v2/search/anime?keyword=<q>（默认 v2=false 精准模式），仅返回番剧主库条目。
func (a *Adapter) SearchWorks(ctx context.Context, keyword string) ([]source.SearchWork, error) {
	q := strings.TrimSpace(keyword)
	if q == "" {
		return []source.SearchWork{}, nil
	}
	query := url.Values{"keyword": {q}}
	var resp searchAnimeResponse
	if err := a.client.getJSON(ctx, "/api/v2/search/anime", query, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET /api/v2/search/anime: errorCode=%d %s", resp.ErrorCode, resp.ErrorMessage))
	}

	out := make([]source.SearchWork, 0, len(resp.Animes))
	for _, item := range resp.Animes {
		if item.AnimeID <= 0 || isTMDBType(item.Type) {
			continue
		}
		out = append(out, source.SearchWork{
			WorkID:       strconv.FormatInt(item.AnimeID, 10),
			Title:        strings.TrimSpace(item.AnimeTitle),
			Type:         strings.TrimSpace(item.TypeDescription),
			EpisodeCount: item.EpisodeCount,
			StartDate:    formatStartDate(item.StartDate),
		})
	}
	return out, nil
}

// ResolveCollectionByWork 按 SearchWork.WorkID（十进制 animeId）解析该作品的候选合集列表。
func (a *Adapter) ResolveCollectionByWork(ctx context.Context, workID string) ([]source.CollectionCandidate, error) {
	animeID, err := parseWorkID(workID)
	if err != nil {
		return nil, err
	}
	b, err := a.fetchBangumi(ctx, animeID)
	if err != nil {
		return nil, err
	}
	return buildCandidates(b)
}

// ListWorkEpisodes 按 SearchWork.WorkID 列出按 MAIN / SPECIAL 整理的可选分集及不透明单集目标标识。
func (a *Adapter) ListWorkEpisodes(ctx context.Context, workID string) ([]source.WorkEpisode, error) {
	animeID, err := parseWorkID(workID)
	if err != nil {
		return nil, err
	}
	b, err := a.fetchBangumi(ctx, animeID)
	if err != nil {
		return nil, err
	}
	mainEps, specialEps := classifyEpisodes(b.Episodes)
	out := make([]source.WorkEpisode, 0, len(mainEps)+len(specialEps))
	appendGroup := func(group, groupLabel string, eps []classifiedEpisode) {
		for _, ce := range eps {
			out = append(out, source.WorkEpisode{
				Group:         group,
				GroupLabel:    groupLabel,
				EpisodeNumber: strings.TrimSpace(ce.ep.EpisodeNumber),
				Title:         episodeTitle(b, ce.ep),
				Target:        encodeTarget(b.AnimeID, ce.ep.EpisodeID),
			})
		}
	}
	appendGroup(collectionTypeMain, "本篇", mainEps)
	appendGroup(collectionTypeSpecial, "特别篇", specialEps)
	return out, nil
}

// ResolveTarget 校验并还原 ListWorkEpisodes 给出的不透明目标（"<animeId>:<episodeId>"）为规范化单集 Ref。
func (a *Adapter) ResolveTarget(target string) (source.Ref, error) {
	animePart, epPart, ok := strings.Cut(strings.TrimSpace(target), ":")
	if !ok {
		return nil, invalidTargetError(target)
	}
	animeID, err1 := strconv.ParseUint(animePart, 10, 63)
	epID, err2 := strconv.ParseUint(epPart, 10, 63)
	if err1 != nil || err2 != nil || animeID == 0 || epID == 0 {
		return nil, invalidTargetError(target)
	}
	return ref{AnimeID: int64(animeID), EpisodeID: int64(epID)}.encode(), nil
}

func encodeTarget(animeID, episodeID int64) string {
	return strconv.FormatInt(animeID, 10) + ":" + strconv.FormatInt(episodeID, 10)
}

func parseWorkID(workID string) (int64, error) {
	s := strings.TrimSpace(workID)
	id, err := strconv.ParseUint(s, 10, 63)
	if err != nil || id == 0 {
		return 0, &source.Error{
			Kind:    source.InvalidLink,
			Message: "无效的弹弹play 作品编号",
			Err:     fmt.Errorf("invalid dandanplay workId %q", workID),
		}
	}
	return int64(id), nil
}

func invalidTargetError(target string) *source.Error {
	return &source.Error{
		Kind:    source.InvalidLink,
		Message: "无效的弹弹play 分集目标",
		Err:     fmt.Errorf("invalid dandanplay target %q", target),
	}
}

func isTMDBType(t string) bool {
	return strings.EqualFold(t, "tmdbtv") || strings.EqualFold(t, "tmdbmovie")
}

// formatStartDate 弹弹play 返回的 startDate 通常为 "2023-09-29T00:00:00"，仅保留日期部分（YYYY-MM-DD）。
func formatStartDate(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return s
}
