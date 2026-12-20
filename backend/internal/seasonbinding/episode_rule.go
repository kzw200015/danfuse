// Package seasonbinding 季绑定的纯计算领域规则：集号规则（从条目名称认出集号）、集号对应（条目集号落到哪一集）与条目去重。
// 纯计算，不访问数据库、不读配置、不碰 HTTP。
package seasonbinding

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kzw200015/danfuse/backend/internal/naming"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

const (
	maxPatterns      = 10  // 集号规则最多的条数
	maxPatternLength = 200 // 一条正则最多的字符数
)

// notMatchPattern 每一条正则都匹配不上时对不上的原因。
const notMatchPattern = "不符合集号规则"

// EpisodeRule 集号规则：季绑定从条目名称（标签）认出合集序号的规则，用于按规则编号的合集（Collection.NumberedByRule）与文件夹的季绑定。
// 是一组正则：每一条都在条目的标签里找，取集号结束得最靠后的那一处，一样靠后时取排在前面的正则（见 matchLabel）；
// 有名为 episode 的捕获组时取它，否则取第一个捕获组。
// 由 ParseEpisodeRule 或 DefaultEpisodeRule 得到，零值不可用。
type EpisodeRule struct {
	patterns []episodePattern
}

type episodePattern struct {
	re    *regexp.Regexp
	group int // 集号所在捕获组的下标
}

// NumberedLabel 按集号规则认出序号的一条名称（文件夹的季绑定用，没有外部弹幕源 Ref）。
type NumberedLabel struct {
	Label     string
	Number    int
	Unmatched string
}

// lastLevelEpisode 标签结尾、紧跟 source.LabelSeparator 的数字：下级标题只写了集号（"某番 / 05"）。
const lastLevelEpisode = `/ (?P<episode>\d{1,4})$`

// leadingLevelEpisode 紧跟 source.LabelSeparator、后面隔着空白的数字：下级标题以集号开头、接着写标题（"某番 / 1 洗眼睛"）。
// 与 lastLevelEpisode 分成两条，合集里混着"/ 3 预告"这类分 P 时可以只删掉这一条。
const leadingLevelEpisode = `/ (?P<episode>\d{1,4})\s`

// defaultRule 默认规则：naming.EpisodePatterns（与搜索、match 认集号的写法相同），再加上 lastLevelEpisode、leadingLevelEpisode。
var defaultRule = func() EpisodeRule {
	r, err := ParseEpisodeRule(append(naming.EpisodePatterns(), lastLevelEpisode, leadingLevelEpisode))
	if err != nil {
		panic(err)
	}
	return r
}()

// DefaultEpisodeRule 默认规则。季绑定保存的是创建时的副本，之后默认规则变了也不影响已有的季绑定。
func DefaultEpisodeRule() EpisodeRule {
	return defaultRule
}

// ParseEpisodeRule 解析一组正则（排在前面的优先）：每条先去掉前后的空白，至少 1 条、至多 10 条，每条是 RE2 正则，
// 要有捕获组、不超过 200 个字符。错误的内容是给用户看的提示。
func ParseEpisodeRule(patterns []string) (EpisodeRule, error) {
	switch {
	case len(patterns) == 0:
		return EpisodeRule{}, errors.New("至少要有一条集号规则")
	case len(patterns) > maxPatterns:
		return EpisodeRule{}, fmt.Errorf("集号规则最多 %d 条", maxPatterns)
	}
	r := EpisodeRule{patterns: make([]episodePattern, len(patterns))}
	for i, pattern := range patterns {
		p, err := parsePattern(strings.TrimSpace(pattern))
		if err != nil {
			return EpisodeRule{}, fmt.Errorf("第 %d 条集号规则%w", i+1, err)
		}
		r.patterns[i] = p
	}
	return r, nil
}

// parsePattern 解析一条正则，错误的内容接在"第 N 条集号规则"之后。
func parsePattern(pattern string) (episodePattern, error) {
	if pattern == "" {
		return episodePattern{}, errors.New("是空的")
	}
	if utf8.RuneCountInString(pattern) > maxPatternLength {
		return episodePattern{}, fmt.Errorf("不能超过 %d 个字符", maxPatternLength)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		if syntaxErr, ok := errors.AsType[*syntax.Error](err); ok {
			return episodePattern{}, fmt.Errorf("不是合法的正则：%s", syntaxErr.Code)
		}
		return episodePattern{}, errors.New("不是合法的正则")
	}
	if re.NumSubexp() == 0 {
		return episodePattern{}, errors.New(`里要有一个捕获组，例如 第(\d+)集`)
	}
	group := 1
	if i := re.SubexpIndex("episode"); i > 0 {
		group = i
	}
	return episodePattern{re: re, group: group}, nil
}

// Patterns 保存用的各条正则。
func (r EpisodeRule) Patterns() []string {
	patterns := make([]string, len(r.patterns))
	for i, p := range r.patterns {
		patterns[i] = p.re.String()
	}
	return patterns
}

// ParseItems 整理 ListCollection 列出的条目：用 UniqueRefs 去掉重复 ref 并规范化，
// 按规则编号的合集用集号规则从标签认出各条目的序号（认不出的对不上），但不提前标出重复序号
// （供季绑定三层派生在消费掉条目覆盖与外部 ID 精确匹配后，仅对剩余条目判重）。不改动传入的切片。
func ParseItems(c source.Collection, r EpisodeRule) []source.CollectionItem {
	items := UniqueRefs(c.Items)
	if c.NumberedByRule {
		for i, it := range items {
			items[i].Number, items[i].Unmatched = r.matchLabel(it.Label)
		}
	}
	return items
}

// ParseLabels 用集号规则从一组名称认出序号（不按 ref 去重、不提前标出重复序号），与 labels 一一对应。
func ParseLabels(labels []string, r EpisodeRule) []NumberedLabel {
	items := make([]NumberedLabel, len(labels))
	for i, label := range labels {
		n, unmatched := r.matchLabel(label)
		items[i] = NumberedLabel{Label: label, Number: n, Unmatched: unmatched}
	}
	return items
}

// NumberItems 预览、保存之前整理 ListCollection 列出的条目：先经 ParseItems 去重并编号，
// 再标出重复的序号。不改动传入的切片。
func NumberItems(c source.Collection, r EpisodeRule) []source.CollectionItem {
	items := ParseItems(c, r)
	markDuplicates(len(items),
		func(i int) (int, bool) { return items[i].Number, items[i].Unmatched == "" },
		func(i int) { items[i].Number, items[i].Unmatched = 0, DuplicateNumber },
	)
	return items
}

// NumberLabels 用集号规则从一组名称认出序号，与按规则编号的合集同一套匹配和"集号重复"的标注，但不按 ref 去重：
// 结果与 labels 一一对应（名称相同的也各自保留）。给没有外部弹幕源的条目用（文件夹的季绑定的条目）。
func NumberLabels(labels []string, r EpisodeRule) []NumberedLabel {
	items := ParseLabels(labels, r)
	markDuplicates(len(items),
		func(i int) (int, bool) { return items[i].Number, items[i].Unmatched == "" },
		func(i int) { items[i].Number, items[i].Unmatched = 0, DuplicateNumber },
	)
	return items
}

// markDuplicates 标出重复序号：同一组里两个以上的有效条目序号相同时，这些条目都标为 duplicateNumber。
func markDuplicates(n int, get func(int) (int, bool), mark func(int)) {
	counts := make(map[int]int, n)
	for i := range n {
		if num, ok := get(i); ok {
			counts[num]++
		}
	}
	for i := range n {
		if num, ok := get(i); ok && counts[num] > 1 {
			mark(i)
		}
	}
}

// matchLabel 认一个标签的序号：每一条正则都在标签里找，取集号（捕获组）结束得最靠后的那一处，一样靠后时取排在前面的正则。
// 标签越靠后越具体（见 source.CollectionItem.Label），两级都写了集号时以下级的为准。先按标签原文匹配（用户照着看到的标签写），
// 每一条都匹配不上、且清洗为 NFKC 后有变化时，再按清洗后的标签匹配（全角的数字、字母也能认出）；集号的捕获组没有参与匹配时
// 算这一处匹配不上。取到的（清洗为 NFKC 之后）不是不小于 0 的整数时对不上，原因写明捕获到的内容，不退而取别的匹配。
func (r EpisodeRule) matchLabel(label string) (int, string) {
	captured, ok := r.findLast(label)
	if !ok {
		if normalized := norm.NFKC.String(label); normalized != label {
			captured, ok = r.findLast(normalized)
		}
	}
	if !ok {
		return 0, notMatchPattern
	}
	n, err := strconv.ParseUint(norm.NFKC.String(captured), 10, 31)
	if err != nil {
		return 0, source.NotInteger(captured)
	}
	return int(n), ""
}

// findLast 在 s 里用每一条正则匹配，返回结束得最靠后的集号；一样靠后时取排在前面的正则捕获到的。
func (r EpisodeRule) findLast(s string) (string, bool) {
	captured, end := "", -1
	for _, p := range r.patterns {
		if c, e := p.last(s); e > end {
			captured, end = c, e
		}
	}
	return captured, end >= 0
}

// last 在 s 里找这条正则的每一处匹配，返回最后一处集号的捕获组捕获到的内容和结束位置；匹配不上时结束位置为 -1。
func (p episodePattern) last(s string) (string, int) {
	captured, end := "", -1
	for _, m := range p.re.FindAllStringSubmatchIndex(s, -1) {
		if m[2*p.group] >= 0 {
			captured, end = s[m[2*p.group]:m[2*p.group+1]], m[2*p.group+1]
		}
	}
	return captured, end
}
