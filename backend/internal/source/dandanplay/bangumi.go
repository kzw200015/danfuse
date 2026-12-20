package dandanplay

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

const (
	collectionTypeMain    = "MAIN"
	collectionTypeSpecial = "SPECIAL"

	errorCodeNotFound = 7
	bangumiNotFound   = "弹弹play 作品不存在"
)

type apiEnvelope struct {
	ErrorCode    int    `json:"errorCode"`
	Success      bool   `json:"success"`
	ErrorMessage string `json:"errorMessage"`
}

type bangumiResponse struct {
	apiEnvelope
	Bangumi *bangumiDetail `json:"bangumi"`
}

type bangumiDetail struct {
	AnimeID    int64            `json:"animeId"`
	AnimeTitle string           `json:"animeTitle"`
	IsOnAir    bool             `json:"isOnAir"`
	Episodes   []bangumiEpisode `json:"episodes"`
}

type bangumiEpisode struct {
	EpisodeID     int64  `json:"episodeId"`
	EpisodeTitle  string `json:"episodeTitle"`
	EpisodeNumber string `json:"episodeNumber"`
}

func (a *Adapter) fetchBangumi(ctx context.Context, animeID int64) (bangumiDetail, error) {
	return a.fetchBangumiAt(ctx, fmt.Sprintf("/api/v2/bangumi/%d", animeID))
}

func (a *Adapter) fetchBangumiByBgmtv(ctx context.Context, subjectID int64) (bangumiDetail, error) {
	return a.fetchBangumiAt(ctx, fmt.Sprintf("/api/v2/bangumi/bgmtv/%d", subjectID))
}

func (a *Adapter) fetchBangumiAt(ctx context.Context, apiPath string) (bangumiDetail, error) {
	var resp bangumiResponse
	if err := a.client.getJSON(ctx, apiPath, nil, &resp); err != nil {
		return bangumiDetail{}, err
	}
	if resp.ErrorCode == errorCodeNotFound || (resp.Success && resp.Bangumi == nil) {
		return bangumiDetail{}, &source.Error{
			Kind:    source.NotFound,
			Message: bangumiNotFound,
			Err:     fmt.Errorf("GET %s: errorCode=%d %s", apiPath, resp.ErrorCode, resp.ErrorMessage),
		}
	}
	if !resp.Success {
		return bangumiDetail{}, sourceError(source.Upstream, fmt.Errorf("GET %s: errorCode=%d %s", apiPath, resp.ErrorCode, resp.ErrorMessage))
	}
	if resp.Bangumi == nil || resp.Bangumi.AnimeID <= 0 {
		return bangumiDetail{}, sourceError(source.Upstream, fmt.Errorf("GET %s: missing bangumi detail", apiPath))
	}
	return *resp.Bangumi, nil
}

func findEpisode(eps []bangumiEpisode, episodeID int64) (bangumiEpisode, bool) {
	for _, ep := range eps {
		if ep.EpisodeID == episodeID {
			return ep, true
		}
	}
	return bangumiEpisode{}, false
}

// classifiedEpisode 归类并解析集号后的分集。
type classifiedEpisode struct {
	ep        bangumiEpisode
	group     string // collectionTypeMain | collectionTypeSpecial
	number    int
	unmatched string
}

// classifyEpisodes 按 episodeNumber 拆分为 MAIN（纯数字/非字母前缀）与 SPECIAL（S/s 开头），
// 忽略 C（OP/ED）、T、P、O 等其他字母前缀条目及 episodeId 非法条目。
func classifyEpisodes(eps []bangumiEpisode) (mainEps, specialEps []classifiedEpisode) {
	for _, ep := range eps {
		if ep.EpisodeID <= 0 {
			continue
		}
		group, num, unmatched, keep := classifyEpisodeNumber(ep.EpisodeNumber)
		if !keep {
			continue
		}
		ce := classifiedEpisode{ep: ep, group: group, number: num, unmatched: unmatched}
		if group == collectionTypeMain {
			mainEps = append(mainEps, ce)
		} else {
			specialEps = append(specialEps, ce)
		}
	}
	return mainEps, specialEps
}

func classifyEpisodeNumber(raw string) (group string, num int, unmatched string, keep bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return collectionTypeMain, 0, source.NotInteger(s), true
	}
	first := s[0]
	if first == 'S' || first == 's' {
		if n, ok := parsePositiveInt(strings.TrimSpace(s[1:])); ok {
			return collectionTypeSpecial, n, "", true
		}
		return collectionTypeSpecial, 0, source.NotInteger(s), true
	}
	if (first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z') {
		return "", 0, "", false
	}
	if n, ok := parsePositiveInt(s); ok {
		return collectionTypeMain, n, "", true
	}
	return collectionTypeMain, 0, source.NotInteger(s), true
}

func parsePositiveInt(s string) (int, bool) {
	n, err := strconv.ParseUint(s, 10, 31)
	return int(n), err == nil && n > 0
}

func bangumiTitle(b bangumiDetail) string {
	if s := strings.TrimSpace(b.AnimeTitle); s != "" {
		return s
	}
	return "anime" + strconv.FormatInt(b.AnimeID, 10)
}

func episodeTitle(b bangumiDetail, ep bangumiEpisode) string {
	if t := strings.TrimSpace(ep.EpisodeTitle); t != "" {
		return t
	}
	if num := strings.TrimSpace(ep.EpisodeNumber); num != "" {
		return fmt.Sprintf("第 %s 集", num)
	}
	return bangumiTitle(b)
}

func collectionItemLabel(animeTitle string, ep bangumiEpisode) string {
	epTitle := strings.TrimSpace(ep.EpisodeTitle)
	num := strings.TrimSpace(ep.EpisodeNumber)
	var suffix string
	switch {
	case epTitle != "":
		suffix = epTitle
	case num != "":
		suffix = "第 " + num + " 集"
	default:
		suffix = strconv.FormatInt(ep.EpisodeID, 10)
	}
	return animeTitle + source.LabelSeparator + suffix
}

func buildCollection(b bangumiDetail, eps []classifiedEpisode) source.Collection {
	title := bangumiTitle(b)
	items := make([]source.CollectionItem, 0, len(eps))
	for _, ce := range eps {
		items = append(items, source.CollectionItem{
			Ref:              ref{AnimeID: b.AnimeID, EpisodeID: ce.ep.EpisodeID}.encode(),
			Number:           ce.number,
			Unmatched:        ce.unmatched,
			Label:            collectionItemLabel(title, ce.ep),
			BangumiEpisodeID: 0,
		})
	}
	return source.Collection{
		Title:          title,
		Finished:       !b.IsOnAir,
		NumberedByRule: false,
		Items:          items,
	}
}

func buildCandidates(b bangumiDetail) ([]source.CollectionCandidate, error) {
	mainEps, specialEps := classifyEpisodes(b.Episodes)
	out := make([]source.CollectionCandidate, 0, 2)
	if len(mainEps) > 0 {
		col := buildCollection(b, mainEps)
		out = append(out, source.CollectionCandidate{
			Kind:       collectionTypeMain,
			Ref:        collectionRef{AnimeID: b.AnimeID, Type: collectionTypeMain}.encode(),
			Collection: &col,
		})
	}
	if len(specialEps) > 0 {
		col := buildCollection(b, specialEps)
		out = append(out, source.CollectionCandidate{
			Kind:       collectionTypeSpecial,
			Ref:        collectionRef{AnimeID: b.AnimeID, Type: collectionTypeSpecial}.encode(),
			Collection: &col,
		})
	}
	if len(out) == 0 {
		return nil, sourceError(source.Upstream, fmt.Errorf("dandanplay: anime %d has no MAIN or SPECIAL episodes", b.AnimeID))
	}
	return out, nil
}
