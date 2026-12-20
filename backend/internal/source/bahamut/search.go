package bahamut

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

var numericEpisodeRe = regexp.MustCompile(`^\d+(?:\.\d+)?$`)

type searchResponse struct {
	AnimeList []searchAnimeItem `json:"animeList"`
}

type searchAnimeItem struct {
	AnimeSN      int64  `json:"animeSn"`
	Title        string `json:"title"`
	DateInfo     string `json:"dateInfo"`
	TotalEpisode int    `json:"totalEpisode"`
}

// SearchWorks 调用 api.gamer.com.tw/anime/v1/search.php 搜索动画疯作品。
// 动画疯服务端不识别简体中文关键词，但支持繁体中文与日文原名（含日文新字体，强行转繁反而搜不到）：
//   - 含非 ASCII 且不含假名、简转繁有变化时先搜繁体（简体标题一次命中），若结果为空再回退原词（兜底纯汉字日文新字体原名如「戦国無双」）；
//   - 纯 ASCII、含假名或简转繁无变化时直接用原词请求一次。
func (a *Adapter) SearchWorks(ctx context.Context, keyword string) ([]source.SearchWork, error) {
	q := strings.TrimSpace(keyword)
	if q == "" {
		return []source.SearchWork{}, nil
	}
	if shouldConvertToTraditional(q) {
		if trad := chconvert.Convert(chconvert.ModeTraditional, q); trad != q {
			works, err := a.searchAnime(ctx, trad)
			if err != nil || len(works) > 0 {
				return works, err
			}
		}
	}
	return a.searchAnime(ctx, q)
}

func (a *Adapter) searchAnime(ctx context.Context, kw string) ([]source.SearchWork, error) {
	target := apiBaseURL + "/anime/v1/search.php?kw=" + url.QueryEscape(kw)
	var resp searchResponse
	if err := a.client.getJSON(ctx, target, false, &resp); err != nil {
		return nil, err
	}
	out := make([]source.SearchWork, 0, len(resp.AnimeList))
	for _, item := range resp.AnimeList {
		if item.AnimeSN <= 0 {
			continue
		}
		out = append(out, source.SearchWork{
			WorkID:       strconv.FormatInt(item.AnimeSN, 10),
			Title:        strings.TrimSpace(item.Title),
			EpisodeCount: max(item.TotalEpisode, 0),
			StartDate:    formatSearchDate(item.DateInfo),
		})
	}
	return out, nil
}

// ResolveCollectionByWork 按 SearchWork.WorkID（十进制 animeSn）解析该作品的候选合集列表。
func (a *Adapter) ResolveCollectionByWork(ctx context.Context, workID string) ([]source.CollectionCandidate, error) {
	animeSN, err := parsePositiveSN(workID, "无效的动画疯作品编号", "workId")
	if err != nil {
		return nil, err
	}
	info, err := a.fetchVideoByAnimeSN(ctx, animeSN)
	if err != nil {
		return nil, err
	}
	return buildCollectionCandidates(info, 0)
}

// ListWorkEpisodes 按 SearchWork.WorkID 列出按分组有序的可选分集及不透明单集目标标识（videoSn）。
func (a *Adapter) ListWorkEpisodes(ctx context.Context, workID string) ([]source.WorkEpisode, error) {
	animeSN, err := parsePositiveSN(workID, "无效的动画疯作品编号", "workId")
	if err != nil {
		return nil, err
	}
	info, err := a.fetchVideoByAnimeSN(ctx, animeSN)
	if err != nil {
		return nil, err
	}
	cats := sortedCategories(info.Anime.Episodes)
	total := 0
	for _, cat := range cats {
		total += len(info.Anime.Episodes[cat])
	}

	title := cleanAnimeTitle(info)
	out := make([]source.WorkEpisode, 0, total)
	for _, cat := range cats {
		group := collectionRef{Category: cat}.candidateKind()
		label := categoryLabel(cat)
		for _, ep := range info.Anime.Episodes[cat] {
			if ep.VideoSN <= 0 {
				continue
			}
			epStr := strings.TrimSpace(string(ep.Episode))
			out = append(out, source.WorkEpisode{
				Group:         group,
				GroupLabel:    label,
				EpisodeNumber: epStr,
				Title:         workEpisodeTitle(title, epStr),
				Target:        strconv.FormatInt(ep.VideoSN, 10),
			})
		}
	}
	if len(out) == 0 {
		return nil, sourceError(source.Upstream, fmt.Errorf("bahamut: anime %d has no valid episodes", animeSN))
	}
	return out, nil
}

// ResolveTarget 校验并还原 ListWorkEpisodes 给出的不透明单集目标（十进制 videoSn）为规范化单集 Ref。
func (a *Adapter) ResolveTarget(target string) (source.Ref, error) {
	sn, err := parsePositiveSN(target, "无效的动画疯分集目标", "target")
	if err != nil {
		return nil, err
	}
	return ref{VideoSN: sn}.encode(), nil
}

func parsePositiveSN(raw, message, field string) (int64, error) {
	sn, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 63)
	if err != nil || sn == 0 {
		return 0, &source.Error{
			Kind:    source.InvalidLink,
			Message: message,
			Err:     fmt.Errorf("invalid bahamut %s %q", field, raw),
		}
	}
	return int64(sn), nil
}

func workEpisodeTitle(animeTitle, epStr string) string {
	if numericEpisodeRe.MatchString(epStr) {
		return "第 " + epStr + " 集"
	}
	return animeTitle
}

// formatSearchDate 动画疯搜索接口返回的 dateInfo 形如 "年份：2023/09"，规范为 "2023-09"。
func formatSearchDate(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "年份：")
	s = strings.TrimPrefix(s, "年份:")
	s = strings.TrimSpace(s)
	return strings.ReplaceAll(s, "/", "-")
}

// shouldConvertToTraditional 判断关键词是否应尝试简转繁：
// 遇平/片假名说明是日文原名，不转繁；纯 ASCII 无需转换（顺带避免无谓初始化 OpenCC s2t 词典）。
func shouldConvertToTraditional(s string) bool {
	hasNonASCII := false
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return false
		}
		if r >= 0x80 {
			hasNonASCII = true
		}
	}
	return hasNonASCII
}
