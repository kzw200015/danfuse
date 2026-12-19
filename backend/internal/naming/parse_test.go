package naming

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// describeName 把解析结果写成一行便于比较："标题 | 季号 | 集号 | 年份"，没有的写 -。
func describeName(p Parsed) string {
	number := func(n *int) string {
		if n == nil {
			return "-"
		}
		return fmt.Sprint(*n)
	}
	return fmt.Sprintf("%s | %s | %s | %s", p.Title, number(p.Season), number(p.Episode), number(p.Year))
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"尼古喵喵 S01E11", "尼古喵喵 | 1 | 11 | -"},
		{"Night Watch s2e1", "Night Watch | 2 | 1 | -"},
		{"星海旅人S02 E13", "星海旅人 | 2 | 13 | -"},
		{"星海旅人 Ｓ０２Ｅ１３", "星海旅人 | 2 | 13 | -"}, // 全角先清洗为半角
		{"星海旅人 S00E01", "星海旅人 | 0 | 1 | -"},
		{"星海旅人 S02", "星海旅人 | 2 | - | -"},
		{"星海旅人 Season 2", "星海旅人 | 2 | - | -"},
		{"Overlord 3rd Season", "Overlord | 3 | - | -"},
		{"星海旅人 第2季", "星海旅人 | 2 | - | -"},
		{"星海旅人 第 12 季", "星海旅人 | 12 | - | -"},
		{"星海旅人 第二季", "星海旅人 | 2 | - | -"},
		{"星海旅人 第十二季", "星海旅人 | 12 | - | -"},
		{"星海旅人 特别篇", "星海旅人 | 0 | - | -"},
		{"星海旅人 特別篇", "星海旅人 | 0 | - | -"},
		{"星海旅人 Specials", "星海旅人 | 0 | - | -"},
		{"Special A", "Special A | - | - | -"}, // 单数 Special 不误拆为特别篇
		{"Special Ops: Lioness", "Special Ops: Lioness | - | - | -"},
		{"星海旅人 第13话", "星海旅人 | - | 13 | -"},
		{"星海旅人 第 13 話", "星海旅人 | - | 13 | -"},
		{"星海旅人 第13集", "星海旅人 | - | 13 | -"},
		{"星海旅人 第三话", "星海旅人 | - | 3 | -"},
		{"Night Watch EP01", "Night Watch | - | 1 | -"},
		{"星海旅人 第2季 第13话", "星海旅人 | 2 | 13 | -"},
		{"星海旅人 特别篇 第1话", "星海旅人 | 0 | 1 | -"},
		{"星海旅人 (2019)", "星海旅人 | - | - | 2019"},
		{"星海旅人（2019）第2季", "星海旅人 | 2 | - | 2019"},
		{"(2019)", "(2019) | - | - | -"},             // 切掉年份后标题为空时不提取
		{"星海旅人 S02E13 第1话", "星海旅人 第1话 | 2 | 13 | -"}, // 季号和集号各只取第一个
		// 没有标注的数字不拆
		{"星海旅人2", "星海旅人2 | - | - | -"},
		{"Mob Psycho 100", "Mob Psycho 100 | - | - | -"},
		{"[字幕组] 星海旅人 - 01", "[字幕组] 星海旅人 - 01 | - | - | -"},
		{"Steps1e1", "Steps1e1 | - | - | -"}, // S 前面要隔开
		{"S01E11", " | 1 | 11 | -"},
		{"", " | - | - | -"},
	}
	for _, tt := range tests {
		if got := describeName(Parse(tt.name)); got != tt.want {
			t.Errorf("Parse(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestEpisodePatternsOnlyNumeric(t *testing.T) {
	patterns := EpisodePatterns()
	if len(patterns) == 0 {
		t.Fatalf("EpisodePatterns() should not be empty")
	}
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			t.Fatalf("EpisodePatterns() invalid regexp %q: %v", p, err)
		}
		if re.SubexpIndex("episode") <= 0 {
			t.Errorf("EpisodePatterns() %q missing named capture group 'episode'", p)
		}
		if strings.ContainsAny(p, chineseNumChars) {
			t.Errorf("EpisodePatterns() %q should not contain Chinese numeral pattern", p)
		}
	}
}
