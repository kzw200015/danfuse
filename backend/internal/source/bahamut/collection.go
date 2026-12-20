package bahamut

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

var taipeiTZ = time.FixedZone("Asia/Taipei", 8*3600)

// collectionRef season_binding_collections.ref 的结构：{"animeSn":N,"category":"0"}。
type collectionRef struct {
	AnimeSN  int64  `json:"animeSn"`
	Category string `json:"category"`
}

func decodeCollectionRef(r source.CollectionRef) (collectionRef, error) {
	var v collectionRef
	if err := json.Unmarshal(r, &v); err != nil {
		return collectionRef{}, fmt.Errorf("bahamut: decode collection ref %s: %w", r, err)
	}
	if v.AnimeSN <= 0 || strings.TrimSpace(v.Category) == "" {
		return collectionRef{}, fmt.Errorf("bahamut: invalid collection ref %s", r)
	}
	return v, nil
}

func (v collectionRef) encode() source.CollectionRef {
	b, _ := json.Marshal(v)
	return b
}

func (v collectionRef) candidateKind() string {
	return "category:" + v.Category
}

var categoryNames = map[string]string{
	"0": "本篇",
	"1": "电影",
	"2": "特别篇",
	"3": "中文配音",
	"4": "中文电影",
}

func categoryLabel(cat string) string {
	if name, ok := categoryNames[cat]; ok {
		return name
	}
	return "分组 " + cat
}

func categoryGroup(cat string) source.CollectionGroup {
	switch cat {
	case "0":
		return source.CollectionGroupMain
	case "2":
		return source.CollectionGroupSpecial
	default:
		return source.CollectionGroupOther
	}
}

// DescribeCollection 生成动画疯合集的展示链接和标签。
func (a *Adapter) DescribeCollection(r source.CollectionRef) (source.Display, error) {
	v, err := decodeCollectionRef(r)
	if err != nil {
		return source.Display{}, err
	}
	return source.Display{
		URL:   "https://ani.gamer.com.tw/animeRef.php?sn=" + strconv.FormatInt(v.AnimeSN, 10),
		Label: "动画疯 " + categoryLabel(v.Category),
	}, nil
}

// ParseCollectionLink 识别季面板粘贴的作品页（animeRef.php）或单集页（animeVideo.php）链接：
// 为该作品下每个非空分组生成一个候选合集；输入为单集链接时，把该单集所在分组排在候选最前。
func (a *Adapter) ParseCollectionLink(ctx context.Context, link string) ([]source.CollectionCandidate, error) {
	t, err := parseLink(link)
	if err != nil {
		return nil, err
	}
	var (
		info             videoResponse
		preferredVideoSN int64
	)
	if t.kind == targetVideo {
		info, err = a.fetchVideoByVideoSN(ctx, t.sn)
		if err != nil {
			return nil, source.NotFoundAs(err, animeNotFound)
		}
		preferredVideoSN = t.sn
	} else {
		info, err = a.fetchVideoByAnimeSN(ctx, t.sn)
		if err != nil {
			return nil, err
		}
	}
	return buildCollectionCandidates(info, preferredVideoSN)
}

func buildCollectionCandidates(info videoResponse, preferredVideoSN int64) ([]source.CollectionCandidate, error) {
	animeSN := info.Anime.AnimeSN
	if animeSN <= 0 {
		animeSN = info.Video.AnimeSN
	}
	if animeSN <= 0 {
		return nil, sourceError(source.Upstream, fmt.Errorf("bahamut: missing animeSn in video response"))
	}

	cats := sortedCategories(info.Anime.Episodes)
	if len(cats) == 0 {
		// 上游返回 200 但未携带分集时归为 Upstream，避免因结构异常误标失效
		return nil, sourceError(source.Upstream, fmt.Errorf("bahamut: anime %d has no episodes", animeSN))
	}
	preferredMatched := false
	if preferredVideoSN > 0 {
		fallback := ""
		if info.Video.VideoSN > 0 {
			fallback = strconv.Itoa(info.Video.Type)
		}
		preferred := findCategoryForVideo(cats, info.Anime.Episodes, preferredVideoSN, fallback)
		if idx := slices.Index(cats, preferred); idx >= 0 {
			preferredMatched = true
			if idx > 0 {
				copy(cats[1:idx+1], cats[:idx])
				cats[0] = preferred
			}
		}
	}

	title := cleanAnimeTitle(info)
	finished := isSeasonFinished(info.Anime.SeasonEnd, time.Now())
	out := make([]source.CollectionCandidate, len(cats))
	for i, cat := range cats {
		cRef := collectionRef{AnimeSN: animeSN, Category: cat}
		col := buildCollection(title, finished, info.Anime.Episodes[cat])
		out[i] = source.CollectionCandidate{
			Kind:       cRef.candidateKind(),
			Ref:        cRef.encode(),
			Group:      categoryGroup(cat),
			Preferred:  preferredMatched && i == 0,
			Collection: &col,
		}
	}
	return out, nil
}

// ListCollection 按合集 ref 列出该作品指定分组的全部条目，集号由平台直接给出（NumberedByRule: false）。
func (a *Adapter) ListCollection(ctx context.Context, r source.CollectionRef) (source.Collection, error) {
	v, err := decodeCollectionRef(r)
	if err != nil {
		return source.Collection{}, err
	}
	info, err := a.fetchVideoByAnimeSN(ctx, v.AnimeSN)
	if err != nil {
		return source.Collection{}, err
	}
	eps := info.Anime.Episodes[v.Category]
	col := buildCollection(cleanAnimeTitle(info), isSeasonFinished(info.Anime.SeasonEnd, time.Now()), eps)
	if len(col.Items) == 0 {
		// 仅元数据接口明确报告无此动画或授权到期时才返回 NotFound；缺少目标分组或无有效分集归为 Upstream 防误标失效
		return source.Collection{}, sourceError(source.Upstream, fmt.Errorf("bahamut: anime %d category %q empty", v.AnimeSN, v.Category))
	}
	return col, nil
}

func buildCollection(title string, finished bool, eps []episodeRecord) source.Collection {
	items := make([]source.CollectionItem, 0, len(eps))
	for _, ep := range eps {
		if ep.VideoSN <= 0 {
			continue
		}
		epStr := strings.TrimSpace(string(ep.Episode))
		item := source.CollectionItem{
			Ref:   ref{VideoSN: ep.VideoSN}.encode(),
			Label: title + source.LabelSeparator + "[" + epStr + "]",
		}
		if n, ok := parsePositiveEpisodeInt(epStr); ok {
			item.Number = n
		} else {
			item.Unmatched = source.NotInteger(epStr)
		}
		items = append(items, item)
	}
	return source.Collection{
		Title:          title,
		Finished:       finished,
		NumberedByRule: false,
		Items:          items,
	}
}

// isSeasonFinished 按动画疯的 seasonEnd（YYYY/MM/DD 播出完结日，台湾时间 UTC+8）判断是否已完结：
// 连载中作品可能返回 ""、"0000/00/00" 或未来占位日期（如 "2100/12/31"）；只有格式合法且已过完结日当天（次日零点起）才判为已完结。
func isSeasonFinished(seasonEnd string, now time.Time) bool {
	end, err := time.ParseInLocation("2006/01/02", strings.TrimSpace(seasonEnd), taipeiTZ)
	if err != nil {
		return false
	}
	return !now.Before(end.AddDate(0, 0, 1))
}

func sortedCategories(episodes map[string][]episodeRecord) []string {
	cats := make([]string, 0, len(episodes))
	for k, eps := range episodes {
		if strings.TrimSpace(k) == "" {
			continue
		}
		if slices.ContainsFunc(eps, func(ep episodeRecord) bool { return ep.VideoSN > 0 }) {
			cats = append(cats, k)
		}
	}
	slices.SortFunc(cats, func(a, b string) int {
		na, errA := strconv.Atoi(a)
		nb, errB := strconv.Atoi(b)
		if errA == nil && errB == nil {
			return na - nb
		}
		return strings.Compare(a, b)
	})
	return cats
}

func findCategoryForVideo(cats []string, episodes map[string][]episodeRecord, videoSN int64, fallback string) string {
	for _, cat := range cats {
		for _, ep := range episodes[cat] {
			if ep.VideoSN == videoSN {
				return cat
			}
		}
	}
	return fallback
}

// cleanAnimeTitle 动画疯 video.php 的 anime.title 会附带当前选中分集的 [N]（以及中文配音标记），
// 去掉这些后缀得到干净的作品标题。
func cleanAnimeTitle(info videoResponse) string {
	title := strings.TrimSpace(info.Anime.Title)
	if title == "" {
		title = strings.TrimSpace(info.Video.Title)
	}
	title = strings.TrimSuffix(title, " [中文配音]")
	if info.Video.VideoSN > 0 {
		for _, eps := range info.Anime.Episodes {
			for _, ep := range eps {
				if ep.VideoSN == info.Video.VideoSN {
					if epStr := strings.TrimSpace(string(ep.Episode)); epStr != "" {
						title = strings.TrimSuffix(title, " ["+epStr+"]")
					}
					return strings.TrimSpace(title)
				}
			}
		}
	}
	return strings.TrimSpace(title)
}

func parsePositiveEpisodeInt(s string) (int, bool) {
	// ParseUint(..., 10, 31) 不接受正负号且避免超过 int32 上限后向下游转换截断。
	n, err := strconv.ParseUint(s, 10, 31)
	return int(n), err == nil && n > 0
}
