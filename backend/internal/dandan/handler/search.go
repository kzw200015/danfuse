package handler

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kzw200015/danfuse/backend/internal/dandan/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/response"
)

// searchEpisodesResponse 官方 Swagger 的 SearchEpisodesResponse。
type searchEpisodesResponse struct {
	responseBase
	HasMore bool    `json:"hasMore"`
	Animes  []anime `json:"animes"` // 插件不判空，任何时候都输出 []
}

// anime 官方的 SearchEpisodesAnime：一个作品，对应一季。
type anime struct {
	AnimeID         int64     `json:"animeId"`
	AnimeTitle      string    `json:"animeTitle"`
	Type            string    `json:"type"`
	TypeDescription string    `json:"typeDescription"`
	Episodes        []episode `json:"episodes"`
}

// episode 官方的 SearchEpisodeDetails。
type episode struct {
	EpisodeID    int64  `json:"episodeId"`
	EpisodeTitle string `json:"episodeTitle"`
}

// SearchEpisodes GET search/episodes?anime=&episode=&tmdbId=
// anime 的规则见 searchKeyword，其中写明的季号、集号只要这一季、这一集（naming.Parse）。episode 为正整数时
// 只保留这一集，优先于 anime 里写明的集号；其他值（包括 C1、S1、O1 这样的格式）忽略。
// tmdbId 为正整数时精确过滤对应剧的季（可与 anime/episode 组合，也可省略 anime 单独按 tmdbId 查询）；其他值忽略。
// 最多返回 50 季，被截断时 hasMore 为 true。插件自动匹配时取 animes[0]，再按数组下标取集。
func (h *Handler) SearchEpisodes(w http.ResponseWriter, r *http.Request) error {
	start := time.Now()
	resp := searchEpisodesResponse{responseBase: succeeded, Animes: []anime{}}
	query := formQuery(r)
	var episode *int
	if n, err := strconv.Atoi(strings.TrimSpace(query.Get("episode"))); err == nil && n > 0 {
		episode = &n
	}
	keyword, tmdbID, ok := parseSearchParams(query, "anime")
	if !ok {
		h.logSearch(r, start, "search/episodes", keyword, episode, 0, false)
		return response.JSON(w, http.StatusOK, resp)
	}

	result, err := h.svc.Search(r.Context(), service.SearchQuery{
		Keyword:    keyword,
		MaxSeasons: maxSeasons,
		Episode:    episode,
		TMDBID:     tmdbID,
	})
	if err != nil {
		return h.serverError(w, r, err, searchEpisodesResponse{responseBase: failed, Animes: []anime{}})
	}
	resp.HasMore = result.HasMore
	resp.Animes = make([]anime, 0, len(result.Seasons))
	for _, s := range result.Seasons {
		resp.Animes = append(resp.Animes, toAnime(s))
	}
	h.logSearch(r, start, "search/episodes", keyword, episode, len(result.Seasons), result.HasMore)
	return response.JSON(w, http.StatusOK, resp)
}

// searchAnimeResponse 官方的 SearchAnimeResponse：没有 hasMore。
type searchAnimeResponse struct {
	responseBase
	Animes []searchAnime `json:"animes"`
}

// searchAnime 官方的 SearchAnimeDetails：一个作品（一季），不带集。目录里没有的信息按 Swagger 的类型输出：
// 海报不经弹弹 API 提供，imageUrl 为 null；作品是一季，目录只有剧的首播日期（第 2 季起不是这一天），startDate 为 null；没有评分和用户，rating 为 0、isFavorited 为 false。
type searchAnime struct {
	AnimeID         int64      `json:"animeId"`
	BangumiID       string     `json:"bangumiId"`
	AnimeTitle      string     `json:"animeTitle"`
	Type            string     `json:"type"`
	TypeDescription string     `json:"typeDescription"`
	ImageURL        *string    `json:"imageUrl"`
	StartDate       *time.Time `json:"startDate"`
	EpisodeCount    int        `json:"episodeCount"`
	Rating          float64    `json:"rating"`
	IsFavorited     bool       `json:"isFavorited"`
}

// SearchAnime GET search/anime?keyword=&type=&tmdbId=
// 与 search/episodes 是同一个搜索，keyword 的规则也相同（见 searchKeyword）；空格分开的词都要命中，与协议的说明一致。
// type 支持 tvseries/tv/web（剧集）、tvspecial/ova（特别篇）、movie（电影），其余值忽略；tmdbId 为正整数时精确过滤；v2 忽略。
// 结果是季，不带集，只给总集数，客户端再用 bangumiId 取作品详情。协议的响应没有 hasMore，最多返回 50 季，多出的截掉。
func (h *Handler) SearchAnime(w http.ResponseWriter, r *http.Request) error {
	start := time.Now()
	resp := searchAnimeResponse{responseBase: succeeded, Animes: []searchAnime{}}
	query := formQuery(r)
	keyword, tmdbID, ok := parseSearchParams(query, "keyword")
	if !ok {
		h.logSearch(r, start, "search/anime", keyword, nil, 0, false)
		return response.JSON(w, http.StatusOK, resp)
	}
	kind := parseAnimeType(query.Get("type"))

	result, err := h.svc.Search(r.Context(), service.SearchQuery{
		Keyword:    keyword,
		MaxSeasons: maxSeasons,
		TMDBID:     tmdbID,
		Kind:       kind,
	})
	if err != nil {
		return h.serverError(w, r, err, searchAnimeResponse{responseBase: failed, Animes: []searchAnime{}})
	}
	resp.Animes = make([]searchAnime, 0, len(result.Seasons))
	for _, s := range result.Seasons {
		resp.Animes = append(resp.Animes, toSearchAnime(s))
	}
	h.logSearch(r, start, "search/anime", keyword, nil, len(result.Seasons), result.HasMore)
	return response.JSON(w, http.StatusOK, resp)
}

// parseSearchParams 统一解析关键词（首尾去空白，至少 2 个字符有效）与可选正整数 tmdbId：
// 两者都无效时 ok 为 false；仅 tmdbId 有效时清空无效短关键词。
func parseSearchParams(query url.Values, keywordParam string) (keyword string, tmdbID *int64, ok bool) {
	keyword = strings.TrimSpace(query.Get(keywordParam))
	hasKeyword := utf8.RuneCountInString(keyword) >= minKeywordLen
	if n, err := strconv.ParseInt(strings.TrimSpace(query.Get("tmdbId")), 10, 64); err == nil && n > 0 {
		tmdbID = &n
	}
	if !hasKeyword && tmdbID == nil {
		return keyword, nil, false
	}
	if !hasKeyword {
		keyword = ""
	}
	return keyword, tmdbID, true
}

func parseAnimeType(raw string) *service.SeasonKind {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tvseries", "tv", "web":
		return new(service.KindSeries)
	case "tvspecial", "ova":
		return new(service.KindSpecial)
	case "movie":
		return new(service.KindMovie)
	default:
		return nil
	}
}

// formQuery 按表单编码的规则解析查询串：有的客户端（例如 jellyfin-danmaku 插件）不对关键词做 URL 编码，
// 标题里的 & # + 会把它截断或变形，不做补救。
func formQuery(r *http.Request) url.Values {
	// 表单编码里只有 & 是分隔符，; 是普通字符（例如 Steins;Gate）；Go 的 url.ParseQuery 出于自己的安全取舍
	// 会丢掉含 ; 的整个参数，所以先把它转义。解析出错的参数照样丢掉，与 URL.Query 一致
	query, _ := url.ParseQuery(strings.ReplaceAll(r.URL.RawQuery, ";", "%3B"))
	return query
}

// logSearch 搜索的日志：关键词原文、episode 参数，返回的季数和后面还有没有（search/anime 截掉的部分也算）。
// 关键词不足 2 个字符时照样记，季数为 0。
func (h *Handler) logSearch(r *http.Request, start time.Time, api, keyword string, episode *int, seasons int, hasMore bool) {
	h.logRequest(r, start, "dandanplay search",
		slog.String("api", api), slog.String("keyword", keyword), optionalInt("episode", episode),
		slog.Int("seasons", seasons), slog.Bool("has_more", hasMore))
}

// toAnime 一季转成 search/episodes 里的作品。集按 service 给的顺序（集号升序）输出，不补占位：
// 插件按"集号 − 首集标题里的 N"作为下标取集，目录中间缺集时会错位。
func toAnime(s service.Season) anime {
	typ, description := typeOf(s)
	a := anime{
		AnimeID:         s.ID,
		AnimeTitle:      s.Name,
		Type:            typ,
		TypeDescription: description,
		Episodes:        make([]episode, len(s.Episodes)),
	}
	for i, e := range s.Episodes {
		a.Episodes[i] = episode{EpisodeID: e.ID, EpisodeTitle: episodeTitle(e)}
	}
	return a
}

// toSearchAnime 一季转成 search/anime 里的作品：不带集，只给总集数。bangumiId 是同一个 ID 的字符串。
func toSearchAnime(s service.Season) searchAnime {
	typ, description := typeOf(s)
	return searchAnime{
		AnimeID:         s.ID,
		BangumiID:       strconv.FormatInt(s.ID, 10),
		AnimeTitle:      s.Name,
		Type:            typ,
		TypeDescription: description,
		EpisodeCount:    s.EpisodeCount,
	}
}
