package seasonbinding

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

func TestMappingEpisode(t *testing.T) {
	tests := []struct {
		name    string
		mapping Mapping
		number  int
		want    int
		wantOK  bool
	}{
		{"同号对应", Mapping{From: 1, To: 1}, 3, 3, true},
		{"起点本身", Mapping{From: 14, To: 1}, 14, 1, true},
		{"起点之后顺延", Mapping{From: 14, To: 1}, 25, 12, true},
		{"在起点之前", Mapping{From: 14, To: 1}, 13, 0, false},
		{"本地从后面接上", Mapping{From: 1, To: 13}, 12, 24, true},
		{"合集序号为 0", Mapping{From: 0, To: 1}, 0, 1, true},
		{"对到第 0 集", Mapping{From: 2, To: 0}, 2, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.mapping.Episode(tt.number)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("%+v.Episode(%d) = (%d, %v), want (%d, %v)", tt.mapping, tt.number, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// numbered 一个有序号的条目；unmatched 一个对不上的条目。
func numbered(label string, n int) source.CollectionItem {
	return source.CollectionItem{Ref: source.Ref(`"` + label + `"`), Number: n, Label: label}
}

func unmatched(label, reason string) source.CollectionItem {
	return source.CollectionItem{Ref: source.Ref(`"` + label + `"`), Unmatched: reason, Label: label}
}

func TestMarkDuplicateNumbers(t *testing.T) {
	tests := []struct {
		name  string
		items []source.CollectionItem
		want  []source.CollectionItem
	}{
		{"没有重复", []source.CollectionItem{numbered("a", 1), numbered("b", 2)}, []source.CollectionItem{numbered("a", 1), numbered("b", 2)}},
		{
			"两条同号：两条都对不上，与位置无关",
			[]source.CollectionItem{numbered("a", 1), numbered("b", 3), numbered("c", 2), numbered("d", 3)},
			[]source.CollectionItem{numbered("a", 1), unmatched("b", "集号重复"), numbered("c", 2), unmatched("d", "集号重复")},
		},
		{
			"已经对不上的条目不参与判定，原因不变",
			[]source.CollectionItem{unmatched("a", "集号「SP」不是整数"), unmatched("b", "集号「SP」不是整数"), numbered("c", 0)},
			[]source.CollectionItem{unmatched("a", "集号「SP」不是整数"), unmatched("b", "集号「SP」不是整数"), numbered("c", 0)},
		},
		{"空列表", nil, []source.CollectionItem{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := append([]source.CollectionItem(nil), tt.items...)
			got := NumberItems(source.Collection{Items: tt.items}, EpisodeRule{})
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("NumberItems() (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(in, tt.items); diff != "" {
				t.Errorf("改动了传入的切片 (-before +after):\n%s", diff)
			}
		})
	}
}

func TestUniqueRefs(t *testing.T) {
	tests := []struct {
		name  string
		items []source.CollectionItem
		want  []source.CollectionItem
	}{
		{"没有重复", []source.CollectionItem{numbered("a", 1), numbered("b", 2)}, []source.CollectionItem{numbered("a", 1), numbered("b", 2)}},
		{
			"ref 重复：只保留第一个",
			[]source.CollectionItem{numbered("a", 1), numbered("b", 2), {Ref: source.Ref(`"a"`), Number: 3, Label: "a 的另一处"}},
			[]source.CollectionItem{numbered("a", 1), numbered("b", 2)},
		},
		{
			"写法不同、规范化之后相同的 ref 也算重复",
			[]source.CollectionItem{{Ref: source.Ref(`{"id":1,"kind":"x"}`), Label: "a"}, {Ref: source.Ref(`{"kind": "x", "id": 1}`), Label: "b"}},
			[]source.CollectionItem{{Ref: source.Ref(`{"id":1,"kind":"x"}`), Label: "a"}},
		},
		{"空列表", nil, []source.CollectionItem{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := append([]source.CollectionItem(nil), tt.items...)
			got := UniqueRefs(tt.items)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("UniqueRefs() (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(in, tt.items); diff != "" {
				t.Errorf("改动了传入的切片 (-before +after):\n%s", diff)
			}
		})
	}
}
