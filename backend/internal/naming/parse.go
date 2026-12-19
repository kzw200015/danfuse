// Package naming 剧的类型，以及认名称（搜索关键词、弹弹 API match 的文件名）里写明的季号、集号与年份。
// 纯计算，目录的同步、弹弹 API 的搜索和识别、季绑定集号规则的默认值都用它。
package naming

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// SeriesType 剧的类型，与 series.type 列的取值一致。
type SeriesType string

const (
	TypeTV    SeriesType = "tv"
	TypeMovie SeriesType = "movie"
)

// Parsed 从一段名称（搜索关键词、match 的文件名）里认出的季号、集号、年份和标题。
type Parsed struct {
	Title   string // 去掉季号、集号、括号年份等标注后的标题部分
	Season  *int   // 写明了的季号，特别篇为 0；没有标注的数字（"剧名2"）不算
	Episode *int   // 写明了的集号
	Year    *int   // 写明的年份（1900~2099），如 (2019)、[2019]
}

// namePattern 名称里季号、集号的一种写法：命名捕获组 season、episode 标出季号、集号。
// 有的写法季号是写死的（"特别篇"、"Specials" 为第 0 季），这时正则里没有 season 组，季号为 fixedSeason。
// chineseNum 为 true 时捕获组是中文数字（不放入季绑定默认的阿拉伯数字集号规则）。
type namePattern struct {
	re           *regexp.Regexp
	fixedSeason  *int
	seasonGroup  int // season 组的下标，没有时为 -1
	episodeGroup int // episode 组的下标，没有时为 -1
	chineseNum   bool
}

func newNamePattern(expr string, fixedSeason *int, chineseNum bool) namePattern {
	re := regexp.MustCompile(expr)
	return namePattern{
		re:           re,
		fixedSeason:  fixedSeason,
		seasonGroup:  re.SubexpIndex("season"),
		episodeGroup: re.SubexpIndex("episode"),
		chineseNum:   chineseNum,
	}
}

const chineseNumChars = "一二三四五六七八九十两兩"

// namePatterns 按优先级排列的写法。Parse 依次试：一种写法只在它给出的季号、集号都还没认出时才试。
// 仅匹配复数 Specials（Jellyfin 特别篇标准名），不匹配单数 Special 以免误伤《Special A》等正片剧名。
var namePatterns = []namePattern{
	newNamePattern(`(?i)\bS(?P<season>\d{1,4}) ?E(?P<episode>\d{1,4})\b`, nil, false), // S01E11、s1e11、S01 E11
	newNamePattern(`(?i)\bS(?P<season>\d{1,4})\b`, nil, false),                        // S01
	newNamePattern(`(?i)\bSeason ?(?P<season>\d{1,4})\b`, nil, false),                 // Season 2、Season02
	newNamePattern(`(?i)\b(?P<season>\d{1,2})(?:st|nd|rd|th) ?Season\b`, nil, false),  // 2nd Season
	newNamePattern(`第 ?(?P<season>\d{1,4}) ?季`, nil, false),                           // 第1季
	newNamePattern(`第 ?(?P<season>[`+chineseNumChars+`]+) ?季`, nil, true),             // 第二季、第十二季
	newNamePattern(`特[别別]篇`, new(0), false),                                           // 特别篇为第 0 季
	newNamePattern(`(?i)\bSpecials\b`, new(0), false),                                 // Specials 为第 0 季
	newNamePattern(`第 ?(?P<episode>\d{1,4}) ?[话話集]`, nil, false),                      // 第11话、第11話、第11集
	newNamePattern(`第 ?(?P<episode>[`+chineseNumChars+`]+) ?[话話集]`, nil, true),        // 第一话、第十二集
	newNamePattern(`(?i)\bEP ?(?P<episode>\d{1,4})\b`, nil, false),                    // EP11
}

var (
	// bracketYearPattern 括号里写明的 4 位年份（NFKC 后全角圆括号已变为半角）。
	bracketYearPattern = regexp.MustCompile(`[\(\[【]\s*(19\d{2}|20\d{2})\s*[\)\]】]`)
	chineseDigits      = map[rune]int{
		'一': 1, '二': 2, '两': 2, '兩': 2, '三': 3, '四': 4,
		'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
	}
)

// EpisodePatterns 写明阿拉伯数字集号的写法（namePatterns 里带数字 episode 组的），按优先级排列。
// 季绑定集号规则的默认值取自这里。
func EpisodePatterns() []string {
	var patterns []string
	for _, np := range namePatterns {
		if np.episodeGroup > 0 && !np.chineseNum {
			patterns = append(patterns, np.re.String())
		}
	}
	return patterns
}

// Parse 认出名称里写明了的季号、集号和括号年份，其余部分作为标题。用于搜索关键词解析：
//   - 季号和集号：S01E11；
//   - 季号：S01、Season 2、2nd Season、第1季、第二季，"特别篇"/"Specials" 为第 0 季；
//   - 集号：第11话（第11話、第11集）、第十二话、EP11；
//   - 年份：括号里的 1900~2099，如 (2019)、[2019]（切掉后标题为空时不提取）。
//
// 按 namePatterns 的顺序认，季号、集号各取第一个认出的，认出的部分从标题里去掉。先清洗为 NFKC，全角的数字、字母也能认出。
// 没有标注的数字（"剧名2"、"Mob Psycho 100"）不拆，由搜索层在匹配阶段判断。
func Parse(name string) Parsed {
	if name == "" {
		return Parsed{}
	}
	name = norm.NFKC.String(name)
	var p Parsed
	name = extractPatterns(name, &p)
	name = extractBracketYear(name, &p)
	p.Title = normalizeSpaces(name)
	return p
}

func extractPatterns(name string, p *Parsed) string {
	for _, np := range namePatterns {
		if p.Season != nil && p.Episode != nil {
			break
		}
		givesSeason, givesEpisode := np.seasonGroup > 0 || np.fixedSeason != nil, np.episodeGroup > 0
		if givesSeason && p.Season != nil || givesEpisode && p.Episode != nil {
			continue
		}
		m := np.re.FindStringSubmatchIndex(name)
		if m == nil {
			continue
		}
		var seasonVal, episodeVal *int
		switch {
		case np.fixedSeason != nil:
			seasonVal = new(*np.fixedSeason)
		case givesSeason:
			v, ok := parseNumber(name[m[2*np.seasonGroup]:m[2*np.seasonGroup+1]])
			if !ok {
				continue
			}
			seasonVal = &v
		}
		if givesEpisode {
			v, ok := parseNumber(name[m[2*np.episodeGroup]:m[2*np.episodeGroup+1]])
			if !ok {
				continue
			}
			episodeVal = &v
		}
		if seasonVal != nil {
			p.Season = seasonVal
		}
		if episodeVal != nil {
			p.Episode = episodeVal
		}
		name = cut(name, m)
	}
	return name
}

func extractBracketYear(name string, p *Parsed) string {
	m := bracketYearPattern.FindStringSubmatchIndex(name)
	if m == nil {
		return name
	}
	rest := cut(name, m)
	if strings.TrimSpace(rest) == "" {
		return name
	}
	y, _ := strconv.Atoi(name[m[2]:m[3]])
	p.Year = &y
	return rest
}

func parseNumber(s string) (int, bool) {
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	return parseChineseNumber(s)
}

// parseChineseNumber 解析 1~99 的中文数字（一~九十九，兼容两/兩）。
func parseChineseNumber(s string) (int, bool) {
	rs := []rune(s)
	switch len(rs) {
	case 0:
		return 0, false
	case 1:
		if rs[0] == '十' {
			return 10, true
		}
		v, ok := chineseDigits[rs[0]]
		return v, ok
	case 2:
		if rs[0] == '十' {
			ones, ok := chineseDigits[rs[1]]
			if !ok {
				return 0, false
			}
			return 10 + ones, true
		}
		if rs[1] == '十' {
			tens, ok := chineseDigits[rs[0]]
			if !ok {
				return 0, false
			}
			return tens * 10, true
		}
		return 0, false
	case 3:
		if rs[1] != '十' {
			return 0, false
		}
		tens, ok1 := chineseDigits[rs[0]]
		ones, ok2 := chineseDigits[rs[2]]
		if !ok1 || !ok2 {
			return 0, false
		}
		return tens*10 + ones, true
	default:
		return 0, false
	}
}

// cut 去掉 s 里 m[0]:m[1] 这一段，换成空格，免得两边的字连成一个词。
func cut(s string, m []int) string {
	return s[:m[0]] + " " + s[m[1]:]
}

func normalizeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
