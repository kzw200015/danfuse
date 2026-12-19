package service

import (
	"context"
	"slices"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

// MatchResult 识别的结果。Candidates 按可能性排序，每个是一季，Episodes 恰好是认出的那一集；
// Exact 为 true 时恰好一个候选，而且名称里的标题就是这部剧的标题或原名，可以直接采用。
// Parsed 是名称按 parseFileName 认出的标题、季号、集号与年份。
type MatchResult struct {
	Candidates []Season
	Exact      bool
	Parsed     naming.Parsed
}

// Match 按文件名识别一集：先用 parseFileName 按 Token 流剥离扩展名、字幕组标签与发布参数并认出季号、集号和年份；
//   - 认出集号时按搜索找包含这一集的季；
//   - 未认出集号且未指定季号时，尝试匹配电影（目录中电影固定为第 1 季第 1 集）；
//   - 若文件名中写明了年份且候选里存在该年份的剧，优先收窄到同年份候选，便于同名不同年份的剧直接确定。
//
// 候选唯一不算确定：标题（含去末尾季号/年份后的有效查询变体）与剧名或原名规范化后完全相同才是 Exact。
func (d *Service) Match(ctx context.Context, name string, maxCandidates int) (MatchResult, error) {
	parsed := parseFileName(name)
	titles := splitMatchTitles(parsed.Title)
	if len(titles) == 0 {
		return MatchResult{Parsed: parsed}, nil
	}

	var (
		episode *int
		kind    *SeasonKind
	)
	switch {
	case parsed.Episode != nil:
		episode = parsed.Episode
	case parsed.Season == nil:
		episode = new(1)
		kind = new(KindMovie)
	default:
		// 仅写明了季号而无集号（如 "剧名 S01.mkv"），无法确定具体哪一集
		return MatchResult{Parsed: parsed}, nil
	}

	out, err := d.runSearch(ctx, searchSpec{
		titles:     titles,
		season:     parsed.Season,
		episode:    episode,
		year:       parsed.Year,
		kind:       kind,
		maxSeasons: maxCandidates,
	})
	if err != nil {
		return MatchResult{}, err
	}

	seasons := out.result.Seasons
	if parsed.Year != nil && len(seasons) > 1 {
		var yearHits []Season
		for _, s := range seasons {
			if s.Year != nil && int(*s.Year) == *parsed.Year {
				yearHits = append(yearHits, s)
			}
		}
		if len(yearHits) > 0 {
			seasons = yearHits
		}
	}

	exact := len(seasons) == 1 && isExactSeason(seasons[0], out.variants)
	return MatchResult{Candidates: seasons, Exact: exact, Parsed: parsed}, nil
}

func isExactSeason(s Season, variants []queryVariant) bool {
	compacts := make([]string, len(s.Titles))
	for i, t := range s.Titles {
		compacts[i] = catalog.NormalizeSearchText(t).Compact
	}
	return slices.ContainsFunc(variants, func(v queryVariant) bool {
		if v.requireTVSsn > 0 && (s.Kind == KindMovie || s.number != v.requireTVSsn) {
			return false
		}
		if v.requireYear > 0 && (s.Year == nil || int(*s.Year) != v.requireYear) {
			return false
		}
		return slices.Contains(compacts, v.norm.Compact)
	})
}

// splitMatchTitles 拆分字幕组常见的双语斜杠标题（"中文名 / English Name"），
// 保留完整标题作为第一项，同时追加各非空段，兼顾含斜杠的原剧名（如 "Fate/stay night"）。
func splitMatchTitles(title string) []string {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	titles := []string{title}
	if strings.Contains(title, " / ") {
		for part := range strings.SplitSeq(title, " / ") {
			if p := strings.TrimSpace(part); p != "" {
				titles = append(titles, p)
			}
		}
	}
	return titles
}
