package seasonbinding

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

// named 一个还没认集号的条目，ref 与名称相同。
func named(label string) source.CollectionItem {
	return source.CollectionItem{Ref: source.Ref(`"` + label + `"`), Label: label}
}

func TestParseEpisodeRule(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		want     []string // 解析出的各条正则，nil 时与 patterns 相同
		wantErr  string
	}{
		{name: "带捕获组的正则", patterns: []string{`第(\d+)集`, `EP(?P<episode>\d+)`}},
		{name: "去掉前后的空白", patterns: []string{" 第(\\d+)集\t"}, want: []string{`第(\d+)集`}},
		{name: "只有空白", patterns: []string{`(\d+)`, " "}, wantErr: "第 2 条集号规则是空的"},
		{name: "空列表", patterns: []string{}, wantErr: "至少要有一条集号规则"},
		{name: "太多", patterns: slices.Repeat([]string{`(\d+)`}, 11), wantErr: "集号规则最多 10 条"},
		{name: "空的", patterns: []string{`(\d+)`, ""}, wantErr: "第 2 条集号规则是空的"},
		{name: "不是合法的正则", patterns: []string{`第(\d+集`}, wantErr: "第 1 条集号规则不是合法的正则：missing closing )"},
		{name: "没有捕获组", patterns: []string{`第\d+集`}, wantErr: `第 1 条集号规则里要有一个捕获组，例如 第(\d+)集`},
		{name: "太长", patterns: []string{"(" + strings.Repeat("a", 199) + ")"}, wantErr: "第 1 条集号规则不能超过 200 个字符"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := ParseEpisodeRule(tt.patterns)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("ParseEpisodeRule(%q) error = %v, want %q", tt.patterns, err, tt.wantErr)
				}
				return
			}
			want := tt.want
			if want == nil {
				want = tt.patterns
			}
			if err != nil || !slices.Equal(r.Patterns(), want) {
				t.Fatalf("ParseEpisodeRule(%q) = (%q, %v), want (%q, nil)", tt.patterns, r.Patterns(), err, want)
			}
		})
	}
}

func TestNumberItems(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string // nil 为默认规则
		col      source.Collection
		want     []source.CollectionItem
	}{
		{
			name: "不按规则编号的合集：序号照旧，只整理",
			col: source.Collection{Items: []source.CollectionItem{
				numbered("第1话", 1), numbered("第1话 另一个", 1), unmatched("SP", "集号「SP」不是整数"),
			}},
			want: []source.CollectionItem{
				unmatched("第1话", "集号重复"), unmatched("第1话 另一个", "集号重复"), unmatched("SP", "集号「SP」不是整数"),
			},
		},
		{
			name: "先去掉重复的 ref，再判定重复的序号",
			col:  source.Collection{Items: []source.CollectionItem{numbered("a", 1), numbered("a", 1), numbered("b", 2)}},
			want: []source.CollectionItem{numbered("a", 1), numbered("b", 2)},
		},
		{
			name: "按规则编号：ref 重复的只认第一个",
			col: source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
				named("第1集"), {Ref: source.Ref(`"第1集"`), Label: "第2集"},
			}},
			want: []source.CollectionItem{numbered("第1集", 1)},
		},
		{
			name: "默认规则：认写明的集号，不认没有标注的数字",
			col: source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
				named("正式版【某番】第1集 中文字幕 / 01"), named("某番 EP02"), named("某番 S01E03"), named("某番 ＥＰ０４"),
				named("某番 PV"), named("【合辑】全12集 周更 / 05"), named("12"),
			}},
			want: []source.CollectionItem{
				numbered("正式版【某番】第1集 中文字幕 / 01", 1), numbered("某番 EP02", 2), numbered("某番 S01E03", 3),
				numbered("某番 ＥＰ０４", 4), unmatched("某番 PV", "不符合集号规则"),
				numbered("【合辑】全12集 周更 / 05", 5), unmatched("12", "不符合集号规则"),
			},
		},
		{
			name: "默认规则：下级标题以集号开头、隔着空白接标题时认它，上级标题里的集号不算；紧跟别的字符的不认",
			col: source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
				named("【某番】全13话（更至第2话） / 1 洗眼睛"), named("【某番】全13话（更至第2话） / 2 洗眼睛"),
				named("某番 / 3-「标题」"), named("某番 / 4K 修复版"),
			}},
			want: []source.CollectionItem{
				numbered("【某番】全13话（更至第2话） / 1 洗眼睛", 1), numbered("【某番】全13话（更至第2话） / 2 洗眼睛", 2),
				unmatched("某番 / 3-「标题」", "不符合集号规则"), unmatched("某番 / 4K 修复版", "不符合集号规则"),
			},
		},
		{
			name: "取结束得最靠后的集号：同一条正则取最后一处，不同的正则之间也比位置",
			col: source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
				named("某番 第1集 / 第3集"), named("某番 S01E03 / 第5话"), named("某番 S01E06 / 中文字幕"),
			}},
			want: []source.CollectionItem{
				numbered("某番 第1集 / 第3集", 3), numbered("某番 S01E03 / 第5话", 5), numbered("某番 S01E06 / 中文字幕", 6),
			},
		},
		{
			name:     "最靠后的不是整数时对不上，不退而取前面的",
			patterns: []string{`第(\d+)集`, `/ (.+)$`},
			col:      source.Collection{NumberedByRule: true, Items: []source.CollectionItem{named("某番 第2集 / 上")}},
			want:     []source.CollectionItem{unmatched("某番 第2集 / 上", "集号「上」不是整数")},
		},
		{
			name:     "正则：第一个捕获组为集号",
			patterns: []string{`第(\d+)话|EP(\d+)`},
			col: source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
				named("某番（中字）第03话"), named("某番 EP4"), named("某番 PV"),
			}},
			want: []source.CollectionItem{
				numbered("某番（中字）第03话", 3),
				unmatched("某番 EP4", "不符合集号规则"), unmatched("某番 PV", "不符合集号规则"),
			},
		},
		{
			name:     "正则：捕获到的清洗为 NFKC 之后不是整数时对不上；结束位置一样时取排在前面的正则",
			patterns: []string{`第(.+?)话`, `(\d+)`},
			col: source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
				named("第１２话"), named("第一话"), named("第99999999999话"), named("第-1话"),
			}},
			want: []source.CollectionItem{
				numbered("第１２话", 12),
				unmatched("第一话", "集号「一」不是整数"), unmatched("第99999999999话", "集号「99999999999」不是整数"),
				unmatched("第-1话", "集号「-1」不是整数"),
			},
		},
		{
			name:     "正则：有 episode 组时取它；先按原文匹配，匹配不上再按清洗为 NFKC 的标签匹配",
			patterns: []string{`S(\d+)E(?P<episode>\d+)`, `（第(\d+)话）`, `EP(\d+)`},
			col: source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
				named("某番 S02E07"), named("某番（第3话）"), named("某番 ＥＰ０５"),
			}},
			want: []source.CollectionItem{numbered("某番 S02E07", 7), numbered("某番（第3话）", 3), numbered("某番 ＥＰ０５", 5)},
		},
		{
			name:     "认出的集号重复时两条都对不上",
			patterns: []string{`(\d+)`},
			col:      source.Collection{NumberedByRule: true, Items: []source.CollectionItem{named("1 上"), named("1 下"), named("2")}},
			want:     []source.CollectionItem{unmatched("1 上", "集号重复"), unmatched("1 下", "集号重复"), numbered("2", 2)},
		},
		{
			name: "按规则编号时适配器给的序号不算数",
			col:  source.Collection{NumberedByRule: true, Items: []source.CollectionItem{numbered("第2集", 7)}},
			want: []source.CollectionItem{numbered("第2集", 2)},
		},
		{name: "空列表", col: source.Collection{NumberedByRule: true}, want: []source.CollectionItem{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := DefaultEpisodeRule()
			if tt.patterns != nil {
				var err error
				if r, err = ParseEpisodeRule(tt.patterns); err != nil {
					t.Fatal(err)
				}
			}
			in := append([]source.CollectionItem(nil), tt.col.Items...)
			got := NumberItems(tt.col, r)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("NumberItems() (-want +got):\n%s", diff)
			}
			if len(in) > 0 {
				if diff := cmp.Diff(in, tt.col.Items); diff != "" {
					t.Errorf("改动了传入的切片 (-before +after):\n%s", diff)
				}
			}
		})
	}
}

// TestNumberLabels 与 NumberItems 同一套匹配（规则本身见 TestNumberItems），但不去重：结果与名称一一对应，名称相同的也各自保留。
func TestNumberLabels(t *testing.T) {
	labels := []string{"某番 / 01", "某番 / 02", "某番 / 02", "某番 / SP"}
	got := NumberLabels(labels, DefaultEpisodeRule())
	want := []NumberedLabel{
		{Label: "某番 / 01", Number: 1},
		{Label: "某番 / 02", Unmatched: "集号重复"},
		{Label: "某番 / 02", Unmatched: "集号重复"},
		{Label: "某番 / SP", Unmatched: "不符合集号规则"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("NumberLabels() (-want +got):\n%s", diff)
	}
}

// TestParseItemsAndLabels 仅去重与编号、不提前标重号，让派生阶段在第 3 层按剩余未消费条目判重。
func TestParseItemsAndLabels(t *testing.T) {
	col := source.Collection{NumberedByRule: true, Items: []source.CollectionItem{
		named("某番 / 01 上"), named("某番 / 01 下"), named("某番 / SP"),
	}}
	gotItems := ParseItems(col, DefaultEpisodeRule())
	wantItems := []source.CollectionItem{
		numbered("某番 / 01 上", 1),
		numbered("某番 / 01 下", 1),
		unmatched("某番 / SP", "不符合集号规则"),
	}
	if diff := cmp.Diff(wantItems, gotItems); diff != "" {
		t.Errorf("ParseItems() (-want +got):\n%s", diff)
	}

	gotLabels := ParseLabels([]string{"某番 / 02", "某番 / 02", "某番 / SP"}, DefaultEpisodeRule())
	wantLabels := []NumberedLabel{
		{Label: "某番 / 02", Number: 2},
		{Label: "某番 / 02", Number: 2},
		{Label: "某番 / SP", Unmatched: "不符合集号规则"},
	}
	if diff := cmp.Diff(wantLabels, gotLabels); diff != "" {
		t.Errorf("ParseLabels() (-want +got):\n%s", diff)
	}
}
