package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/dandan/dao"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

// SearchQuery 搜索条件。
type SearchQuery struct {
	// Keyword 用户输入的原文，不清洗、不分词；
	// 其中写明了的季号、集号、括号年份按 naming.Parse 认出。
	Keyword    string
	MaxSeasons int
	Episode    *int        // 集号，优先于 Keyword 里写明的集号（协议参数比关键词里推断的更明确）
	TMDBID     *int64      // 可选的正整数 TMDB ID，非空时精确过滤 series.tmdb_id
	Kind       *SeasonKind // 可选作品类型过滤（如 search/anime 的 type 参数）
}

// SearchResult 搜索结果。按集号过滤时（SearchQuery.Episode 或关键词里写明的集号），只返回有这一集的季，
// 每季的 Episodes 恰好是这一集。
type SearchResult struct {
	Seasons []Season
	HasMore bool
}

// queryVariant 一次搜索派生出的规范化查询变体：
// 除原始标题外，若未显式写明季号/年份且末尾带数字（如"星海旅人2"、"星海旅人 2019"），
// 额外派生"剥离末尾数字 + 约束对应季号/年份"的变体，兼顾标题本身带数字的作品（如"Mob Psycho 100"）。
type queryVariant struct {
	norm         catalog.SearchText
	anchor       string // 单段取 Compact，多词取最长词元，供主路径 SQL 走 gin_trgm_ops 预过滤
	requireTVSsn int    // >0 时仅匹配 TV 且季号等于该值的季
	requireYear  int    // >0 时仅匹配年份等于该值的剧
	preferYear   int    // >0 时年份命中加权（不强制过滤）
}

type searchSpec struct {
	titles     []string
	season     *int
	episode    *int
	year       *int
	tmdbID     *int64
	kind       *SeasonKind
	maxSeasons int
}

type seasonFilter struct {
	tmdbID         *int64
	seriesType     *string
	season         *int32
	excludeSpecial bool
	episode        *int32
	maxRows        int32
}

type searchOutput struct {
	result   SearchResult
	variants []queryVariant
}

// Search 关键词按 naming.Parse 拆开，交给 PostgreSQL（规范化文本列 + pg_trgm）完成两阶段查询：
// 主路径执行精确/前缀/子串/多词全命中与排序，0 命中且存在 ≥4 字符查询时退回 pg_trgm 相似度容错。
func (d *Service) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	name := naming.Parse(q.Keyword)
	episode := q.Episode
	if episode == nil {
		episode = name.Episode
	}
	out, err := d.runSearch(ctx, searchSpec{
		titles:     []string{name.Title},
		season:     name.Season,
		episode:    episode,
		year:       name.Year,
		tmdbID:     q.TMDBID,
		kind:       q.Kind,
		maxSeasons: q.MaxSeasons,
	})
	if err != nil {
		return SearchResult{}, err
	}
	return out.result, nil
}

func (d *Service) runSearch(ctx context.Context, spec searchSpec) (searchOutput, error) {
	variants := buildQueryVariants(spec.titles, spec.season, spec.year)
	if len(variants) == 0 && spec.tmdbID == nil {
		return searchOutput{}, nil
	}

	filter, ok := buildSeasonFilter(spec)
	if !ok {
		return searchOutput{}, nil
	}

	var (
		rows []dao.GetSeasonRow
		err  error
	)
	switch {
	case len(variants) == 0:
		rows, err = d.searchByTMDBID(ctx, filter)
	default:
		rows, err = d.searchMain(ctx, variants, filter)
		if err == nil && len(rows) == 0 {
			if fvs := fuzzyVariants(variants); len(fvs) > 0 {
				rows, err = d.searchFuzzy(ctx, fvs, filter)
			}
		}
	}
	if err != nil {
		return searchOutput{}, err
	}
	if len(rows) == 0 {
		return searchOutput{}, nil
	}

	hasMore := len(rows) > spec.maxSeasons
	rows = rows[:min(len(rows), spec.maxSeasons)]

	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	episodes, err := d.listEpisodes(ctx, ids, spec.episode)
	if err != nil {
		return searchOutput{}, err
	}
	seasons := make([]Season, 0, len(rows))
	for _, r := range rows {
		e := episodes[r.ID]
		if spec.episode != nil && len(e.list) == 0 { // 查完季之后这一集被删除了，不返回，保证返回的季都带着这一集
			continue
		}
		seasons = append(seasons, seasonOfRow(r, e))
	}
	return searchOutput{
		result:   SearchResult{Seasons: seasons, HasMore: hasMore},
		variants: variants,
	}, nil
}

func (d *Service) searchByTMDBID(ctx context.Context, f seasonFilter) ([]dao.GetSeasonRow, error) {
	got, err := d.q.SearchSeasonsByTMDBID(ctx, dao.SearchSeasonsByTMDBIDParams{
		TmdbID:         *f.tmdbID,
		SeriesType:     f.seriesType,
		Season:         f.season,
		ExcludeSpecial: f.excludeSpecial,
		Episode:        f.episode,
		MaxRows:        f.maxRows,
	})
	if err != nil {
		return nil, fmt.Errorf("search seasons by tmdb id: %w", err)
	}
	return toSeasonRows(got), nil
}

func (d *Service) searchMain(ctx context.Context, variants []queryVariant, f seasonFilter) ([]dao.GetSeasonRow, error) {
	n := len(variants)
	p := dao.SearchSeasonsMainParams{
		MaxRows:        f.maxRows,
		QWords:         make([]string, n),
		QAnchors:       make([]string, n),
		QHasCjks:       make([]bool, n),
		QReqTvSeasons:  make([]int32, n),
		QReqYears:      make([]int32, n),
		QPreferYears:   make([]int32, n),
		TmdbID:         f.tmdbID,
		SeriesType:     f.seriesType,
		Season:         f.season,
		ExcludeSpecial: f.excludeSpecial,
		Episode:        f.episode,
	}
	for i, v := range variants {
		p.QWords[i] = v.norm.Words
		p.QAnchors[i] = v.anchor
		p.QHasCjks[i] = v.norm.HasCJK
		p.QReqTvSeasons[i] = int32(v.requireTVSsn)
		p.QReqYears[i] = int32(v.requireYear)
		p.QPreferYears[i] = int32(v.preferYear)
	}
	got, err := d.q.SearchSeasonsMain(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("search seasons main: %w", err)
	}
	return toSeasonRows(got), nil
}

func (d *Service) searchFuzzy(ctx context.Context, variants []queryVariant, f seasonFilter) ([]dao.GetSeasonRow, error) {
	n := len(variants)
	p := dao.SearchSeasonsFuzzyParams{
		MaxRows:        f.maxRows,
		QCompacts:      make([]string, n),
		QReqTvSeasons:  make([]int32, n),
		QReqYears:      make([]int32, n),
		QPreferYears:   make([]int32, n),
		TmdbID:         f.tmdbID,
		SeriesType:     f.seriesType,
		Season:         f.season,
		ExcludeSpecial: f.excludeSpecial,
		Episode:        f.episode,
	}
	for i, v := range variants {
		p.QCompacts[i] = v.norm.Compact
		p.QReqTvSeasons[i] = int32(v.requireTVSsn)
		p.QReqYears[i] = int32(v.requireYear)
		p.QPreferYears[i] = int32(v.preferYear)
	}
	got, err := d.q.SearchSeasonsFuzzy(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("search seasons fuzzy: %w", err)
	}
	return toSeasonRows(got), nil
}

func toSeasonRows[R dao.SearchSeasonsByTMDBIDRow | dao.SearchSeasonsMainRow | dao.SearchSeasonsFuzzyRow](got []R) []dao.GetSeasonRow {
	rows := make([]dao.GetSeasonRow, len(got))
	for i, r := range got {
		rows[i] = dao.GetSeasonRow(r)
	}
	return rows
}

func fuzzyVariants(variants []queryVariant) []queryVariant {
	var out []queryVariant
	for _, v := range variants {
		// 仅对无空格单段且 ≥4 字符的查询启用 pg_trgm 容错，多词查询严格遵循"每词都要命中"
		if !strings.ContainsRune(v.norm.Words, ' ') && utf8.RuneCountInString(v.norm.Compact) >= 4 {
			out = append(out, v)
		}
	}
	return out
}

func buildQueryVariants(titles []string, explicitSeason, explicitYear *int) []queryVariant {
	preferYearVal := 0
	if explicitYear != nil {
		preferYearVal = *explicitYear
	}

	var variants []queryVariant
	add := func(n catalog.SearchText, reqTVSsn, reqYear, prefYear int) {
		dup := slices.ContainsFunc(variants, func(v queryVariant) bool {
			return v.norm.Compact == n.Compact &&
				v.requireTVSsn == reqTVSsn &&
				v.requireYear == reqYear &&
				v.preferYear == prefYear
		})
		if dup {
			return
		}
		variants = append(variants, queryVariant{
			norm:         n,
			anchor:       anchorTerm(n),
			requireTVSsn: reqTVSsn,
			requireYear:  reqYear,
			preferYear:   prefYear,
		})
	}

	for _, raw := range titles {
		n := catalog.NormalizeSearchText(raw)
		if n.Compact == "" {
			continue
		}
		add(n, 0, 0, preferYearVal)

		// 末尾无标注数字可能是季号（1~99）或年份（1900~2099），派生去尾数变体以兼顾标题自身含数字的作品
		idx := strings.LastIndexByte(n.Words, ' ')
		if idx <= 0 {
			continue
		}
		tail := n.Words[idx+1:]
		num, err := strconv.Atoi(tail)
		if err != nil {
			continue
		}
		prefix := catalog.SearchText{
			Words:   n.Words[:idx],
			Compact: n.Compact[:len(n.Compact)-len(tail)],
			HasCJK:  n.HasCJK,
		}
		if explicitSeason == nil && num >= 1 && num <= 99 {
			add(prefix, num, 0, preferYearVal)
		}
		if explicitYear == nil && num >= 1900 && num <= 2099 {
			add(prefix, 0, num, num)
		}
	}
	return variants
}

// anchorTerm 为主路径 SQL 选出可走 gin_trgm_ops 的锚点子串：单词即完整 Compact，多词取最长词元。
func anchorTerm(n catalog.SearchText) string {
	if !strings.ContainsRune(n.Words, ' ') {
		return n.Compact
	}
	best := ""
	bestRunes := 0
	for tok := range strings.SplitSeq(n.Words, " ") {
		if rc := utf8.RuneCountInString(tok); rc > bestRunes {
			best, bestRunes = tok, rc
		}
	}
	return best
}

// buildSeasonFilter 将搜索规约折算成 SQL 季过滤参数；当类型与显式季号冲突时返回 ok=false。
func buildSeasonFilter(spec searchSpec) (seasonFilter, bool) {
	f := seasonFilter{
		tmdbID:  spec.tmdbID,
		season:  int32Ptr(spec.season),
		episode: int32Ptr(spec.episode),
		maxRows: int32(spec.maxSeasons + 1),
	}
	if spec.kind == nil {
		return f, true
	}
	switch *spec.kind {
	case KindMovie:
		if spec.season != nil && *spec.season != 1 {
			return seasonFilter{}, false
		}
		f.seriesType = new(string(naming.TypeMovie))
	case KindSpecial:
		if spec.season != nil && *spec.season != 0 {
			return seasonFilter{}, false
		}
		f.seriesType = new(string(naming.TypeTV))
		f.season = new(int32(0))
	case KindSeries:
		if spec.season != nil && *spec.season == 0 {
			return seasonFilter{}, false
		}
		f.seriesType = new(string(naming.TypeTV))
		f.excludeSpecial = true
	}
	return f, true
}
