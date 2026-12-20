package jellyfin

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

// maxMultiEpisodeSpan 多集文件的范围超过这个数视为解析异常，只写起始那一集并记警告。
const maxMultiEpisodeSpan = 10

const ticksPerSecond = 10_000_000

// mapMovie 电影合成为一部 type=movie 的剧，下面一个第 1 季、一个第 1 集：季、集标题都为空，
// 电影的 Bangumi ID 写到唯一第 1 季，集时长取电影的时长、集 Bangumi ID 为空。
func mapMovie(movie item) catalog.Item {
	var warnings []string
	tmdbID, warn := tmdbID(movie)
	if warn != "" {
		warnings = append(warnings, warn)
	}
	bangumiSubjectID, warn := bangumiID(movie, "")
	if warn != "" {
		warnings = append(warnings, warn)
	}
	return catalog.Item{
		Name:     displayName(movie),
		Warnings: warnings,
		Series: &catalog.Series{
			Type:          naming.TypeMovie,
			Title:         strings.TrimSpace(movie.Name),
			OriginalTitle: strings.TrimSpace(movie.OriginalTitle),
			Year:          movie.ProductionYear,
			PremiereDate:  premiereDate(movie),
			TMDBID:        tmdbID,
			SourceID:      movie.ID,
			Seasons: []catalog.Season{{
				Number:           1,
				BangumiSubjectID: bangumiSubjectID,
				Episodes:         []catalog.Episode{{Number: 1, Duration: seconds(movie.RunTimeTicks)}},
			}},
		},
	}
}

// parseProviderID 读取 ProviderIds[key] 中的正整数 ID：缺失返回 (nil, "")；非正整数返回 (nil, 原始非空值)。
func parseProviderID(it item, key string) (id *int64, invalid string) {
	raw := strings.TrimSpace(it.ProviderIDs[key])
	if raw == "" {
		return nil, ""
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return nil, raw
	}
	return &n, ""
}

// tmdbID 剧或电影的 TMDB id：ProviderIds 里键为 Tmdb 的值（电影的 TmdbCollection 是所属系列，不算）。
// 没有时为 nil；有但不是正整数（手写 NFO 可能写错）时也为 nil，并返回一条警告，这部剧退回按标题和年份对应。
func tmdbID(it item) (*int64, string) {
	id, invalid := parseProviderID(it, "Tmdb")
	if invalid != "" {
		return nil, fmt.Sprintf("TMDB ID「%s」无效，按标题和年份对应", invalid)
	}
	return id, ""
}

// bangumiID 条目的 Bangumi ID（Subject ID 或 Episode ID）：ProviderIds 里键为 Bangumi 的正整数值。
// 没有时为 nil；有但不是正整数时置空并返回一条警告，不中断同步。
func bangumiID(it item, prefix string) (*int64, string) {
	id, invalid := parseProviderID(it, "Bangumi")
	if invalid != "" {
		return nil, fmt.Sprintf("%sBangumi ID「%s」无效，已忽略", prefix, invalid)
	}
	return id, ""
}

// premiereDate 剧或电影的首播日期：PremiereDate 开头的年月日，按 UTC 零点表示。
// 不按 time.Time 解析整个值：Jellyfin 的毫秒为 0 时写成 2019-04-06T00:00:00.0000000Z，否则按 .NET 的默认格式，DateTime 没标时区时末尾没有 Z。
// 没有，或开头不是日期时为 nil（Jellyfin 输出的是解析好的 DateTime，不会出现）。
func premiereDate(it item) *time.Time {
	if len(it.PremiereDate) < len(time.DateOnly) {
		return nil
	}
	d, err := time.Parse(time.DateOnly, it.PremiereDate[:len(time.DateOnly)])
	if err != nil {
		return nil
	}
	return &d
}

// mapSeries 把一部剧和按剧递归查到的季、集条目翻译成 catalog.Item：跳过的项写进 Warnings，
// 没有任何有效的集时 Series 为 nil。children 归 mapSeries 所有，会被就地过滤、排序。
//   - 只用 SeriesId 等于这部剧的条目：媒体库开启自动合并剧时（默认开启），按剧查询会带出合并在一起的其他剧文件夹的季和集；
//   - 条目按 Id 排序后处理，同一季同一集号出现多次时（10.11 的多版本、重叠的多集文件）按这个顺序排列；
//   - 季号取集的 ParentIndexNumber，不取季文件夹的 IndexNumber（中文季文件夹解析不出季号）；
//   - 季标题取同一季号的 Season 条目的 Name，有多个时取 Id 最小的，没有就为空；IndexNumber 为空的 Season 条目不用。
func mapSeries(series item, children []item) catalog.Item {
	own := slices.DeleteFunc(children, func(c item) bool { return c.SeriesID != series.ID })
	slices.SortFunc(own, byID)

	result := catalog.Item{Name: displayName(series)}
	seasonItems := map[int]item{}
	episodes := map[int][]catalog.Episode{}
	for _, c := range own {
		switch c.Type {
		case typeSeason:
			if c.IndexNumber == nil {
				continue
			}
			if _, ok := seasonItems[*c.IndexNumber]; !ok {
				seasonItems[*c.IndexNumber] = c
			}
		case typeEpisode:
			season, eps, warning := mapEpisode(c)
			if warning != "" {
				result.Warnings = append(result.Warnings, warning)
			}
			if len(eps) > 0 {
				episodes[season] = append(episodes[season], eps...)
			}
		}
	}
	if len(episodes) == 0 {
		result.Warnings = append(result.Warnings, "没有有效的集，整部跳过")
		return result
	}

	tmdbID, warn := tmdbID(series)
	if warn != "" {
		result.Warnings = append(result.Warnings, warn)
	}
	seriesBangumiID, warn := bangumiID(series, "")
	if warn != "" {
		result.Warnings = append(result.Warnings, warn)
	}
	s := &catalog.Series{
		Type:          naming.TypeTV,
		Title:         strings.TrimSpace(series.Name),
		OriginalTitle: strings.TrimSpace(series.OriginalTitle),
		Year:          series.ProductionYear,
		PremiereDate:  premiereDate(series),
		TMDBID:        tmdbID,
		SourceID:      series.ID,
	}
	for _, number := range slices.Sorted(maps.Keys(episodes)) {
		eps := episodes[number]
		// 稳定排序：同一集号的多个条目保持 Id 顺序
		slices.SortStableFunc(eps, func(a, b catalog.Episode) int { return cmp.Compare(a.Number, b.Number) })
		var title string
		var bangumiSubjectID *int64
		if se, ok := seasonItems[number]; ok {
			title = strings.TrimSpace(se.Name)
			var seWarn string
			bangumiSubjectID, seWarn = bangumiID(se, fmt.Sprintf("第 %d 季的 ", number))
			if seWarn != "" {
				result.Warnings = append(result.Warnings, seWarn)
			}
		}
		// 仅第 1 季缺失时回退取 Series 的 Bangumi ID，第 0 季与其他季不回退
		if number == 1 && bangumiSubjectID == nil {
			bangumiSubjectID = seriesBangumiID
		}
		s.Seasons = append(s.Seasons, catalog.Season{
			Number:           number,
			Title:            title,
			BangumiSubjectID: bangumiSubjectID,
			Episodes:         eps,
		})
	}
	result.Series = s
	return result
}

// mapEpisode 翻译一个集条目，返回季号和展开后的集；季号或集号为空、为负数时跳过并返回警告。
// 多集文件 IndexNumber..IndexNumberEnd 拆成范围内的每一集，除集号外完全相同，标题都取条目的 Name，时长都是整个文件的时长，
// 且不写入 Bangumi Episode ID；范围超过 maxMultiEpisodeSpan 或倒序时视为解析异常，只写起始那一集，同时返回警告。
func mapEpisode(e item) (season int, eps []catalog.Episode, warning string) {
	switch {
	case e.ParentIndexNumber == nil:
		return 0, nil, episodeLabel(e) + "没有季号，已跳过"
	case *e.ParentIndexNumber < 0:
		return 0, nil, episodeLabel(e) + "的季号为负数，已跳过"
	case e.IndexNumber == nil:
		return 0, nil, episodeLabel(e) + "没有集号，已跳过"
	case *e.IndexNumber < 0:
		return 0, nil, episodeLabel(e) + "的集号为负数，已跳过"
	}

	first := *e.IndexNumber
	last := first
	multi := e.IndexNumberEnd != nil && *e.IndexNumberEnd != first
	if multi {
		if *e.IndexNumberEnd > first && *e.IndexNumberEnd-first < maxMultiEpisodeSpan {
			last = *e.IndexNumberEnd
		} else {
			warning = fmt.Sprintf("%s的集号范围 %d-%d 异常，只写入第 %d 集", episodeLabel(e), first, *e.IndexNumberEnd, first)
		}
	}

	ep := catalog.Episode{Title: strings.TrimSpace(e.Name), Duration: seconds(e.RunTimeTicks)}
	if !multi {
		ep.BangumiEpisodeID, warning = bangumiID(e, episodeLabel(e)+"的 ")
	}
	for n := first; n <= last; n++ {
		ep.Number = n
		eps = append(eps, ep)
	}
	return *e.ParentIndexNumber, eps, warning
}

// episodeLabel 警告里指代一个集条目：名称，加上所在季的名称和集号（有的话），方便用户在 Jellyfin 里定位。
// 例如 集「雾港谜案」（第1季，第 2 集）。
func episodeLabel(e item) string {
	name := strings.TrimSpace(e.Name)
	var where []string
	if e.SeasonName != "" {
		where = append(where, e.SeasonName)
	}
	if e.IndexNumber != nil {
		where = append(where, fmt.Sprintf("第 %d 集", *e.IndexNumber))
	}
	if len(where) == 0 {
		return fmt.Sprintf("集「%s」", name)
	}
	return fmt.Sprintf("集「%s」（%s）", name, strings.Join(where, "，"))
}

// displayName 剧在 Jellyfin 里的名称，用于警告和错误信息；名称为空时用条目 Id 代替。
func displayName(it item) string {
	if name := strings.TrimSpace(it.Name); name != "" {
		return name
	}
	return "Jellyfin 条目 " + it.ID
}

// seconds 把 RunTimeTicks 换算成秒，四舍五入；缺失或不到 1 秒时为 nil。
func seconds(ticks *int64) *int {
	if ticks == nil {
		return nil
	}
	s := int((*ticks + ticksPerSecond/2) / ticksPerSecond)
	if s <= 0 {
		return nil
	}
	return &s
}
