package service_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
)

// numberedEntry 一个有序号的条目，键、弹幕源与标签同名。
func numberedEntry(src string, n int) service.Entry {
	return service.Entry{Key: src, Source: src, Label: src, Number: n}
}

// boundSlot 第 bindingID 个绑定占着的槽位，弹幕源与标题同名。
func boundSlot(bindingID int64, src string) *service.Slot {
	return &service.Slot{BindingID: bindingID, Source: src, Title: src}
}

func pinOverride(key string, ep int) service.Override {
	return service.Override{EntryKey: key, Action: service.OverridePin, Episode: new(ep)}
}

func ignoreOverride(key string) service.Override {
	return service.Override{EntryKey: key, Action: service.OverrideIgnore}
}

func overrideMap(list ...service.Override) map[string]service.Override {
	m := make(map[string]service.Override, len(list))
	for _, ov := range list {
		m[ov.EntryKey] = ov
	}
	return m
}

func TestDerive(t *testing.T) {
	same := seasonbinding.Mapping{From: 1, To: 1}
	tests := []struct {
		name      string
		entries   []service.Entry
		mapping   seasonbinding.Mapping
		episodes  map[int]service.Episode
		overrides map[string]service.Override
		want      service.Result
	}{
		{
			name:     "槽位为空：新建",
			entries:  []service.Entry{numberedEntry("a", 1)},
			mapping:  same,
			episodes: map[int]service.Episode{1: {ID: 101}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 1), Status: service.StatusCreate, MatchSource: service.MatchSourceAuto, Episode: 1, EpisodeID: 101},
			}},
		},
		{
			name:     "槽位里是同一个弹幕源：保留",
			entries:  []service.Entry{numberedEntry("a", 1)},
			mapping:  same,
			episodes: map[int]service.Episode{1: {ID: 101, Slot: boundSlot(11, "a")}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 1), Status: service.StatusKeep, MatchSource: service.MatchSourceAuto, Episode: 1, EpisodeID: 101},
			}},
		},
		{
			name:     "槽位里是别的弹幕源：替换，指向原来的槽位",
			entries:  []service.Entry{numberedEntry("b", 1)},
			mapping:  same,
			episodes: map[int]service.Episode{1: {ID: 101, Slot: boundSlot(11, "a")}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("b", 1), Status: service.StatusReplace, MatchSource: service.MatchSourceAuto, Episode: 1, EpisodeID: 101, Replaces: boundSlot(11, "a")},
			}},
		},
		{
			name:     "对不上：原因原样输出，即使序号恰好能对到有槽位的集",
			entries:  []service.Entry{{Key: "a", Source: "a", Label: "SP", Unmatched: "集号「SP」不是整数"}},
			mapping:  seasonbinding.Mapping{From: 0, To: 0},
			episodes: map[int]service.Episode{0: {ID: 100}},
			want: service.Result{Items: []service.Item{
				{Entry: service.Entry{Key: "a", Source: "a", Label: "SP", Unmatched: "集号「SP」不是整数"}, Status: service.StatusUnmatched, Reason: "集号「SP」不是整数"},
			}},
		},
		{
			name:     "序号在起点之前",
			entries:  []service.Entry{numberedEntry("a", 13), numberedEntry("b", 14)},
			mapping:  seasonbinding.Mapping{From: 14, To: 1},
			episodes: map[int]service.Episode{1: {ID: 101}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 13), Status: service.StatusBeforeStart},
				{Entry: numberedEntry("b", 14), Status: service.StatusCreate, MatchSource: service.MatchSourceAuto, Episode: 1, EpisodeID: 101},
			}},
		},
		{
			name:     "目录里没有对到的集：带上对到的集号",
			entries:  []service.Entry{numberedEntry("a", 2)},
			mapping:  seasonbinding.Mapping{From: 1, To: 12},
			episodes: map[int]service.Episode{12: {ID: 112}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 2), Status: service.StatusNoEpisode, MatchSource: service.MatchSourceAuto, Episode: 13},
			}},
		},
		{
			name:     "别的绑定占着同一个弹幕源：已有同源绑定",
			entries:  []service.Entry{numberedEntry("a", 1)},
			mapping:  same,
			episodes: map[int]service.Episode{1: {ID: 101, Occupied: map[string]bool{"a": true}}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 1), Status: service.StatusAlreadyBound, MatchSource: service.MatchSourceAuto, Episode: 1, EpisodeID: 101},
			}},
		},
		{
			name:     "已有同源绑定时，槽位里别的弹幕源不替换，也不算空",
			entries:  []service.Entry{numberedEntry("a", 1)},
			mapping:  same,
			episodes: map[int]service.Episode{1: {ID: 101, Slot: boundSlot(11, "b"), Occupied: map[string]bool{"a": true}}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 1), Status: service.StatusAlreadyBound, MatchSource: service.MatchSourceAuto, Episode: 1, EpisodeID: 101},
			}},
		},
		{
			name:    "没有条目对到的槽位列为空槽位，按集号排列",
			entries: []service.Entry{numberedEntry("a", 2), {Key: "b", Source: "b", Label: "b", Unmatched: "集号重复"}},
			mapping: same,
			episodes: map[int]service.Episode{
				1: {ID: 101},
				2: {ID: 102, Slot: boundSlot(12, "a")},
				3: {ID: 103, Slot: &service.Slot{BindingID: 13, Source: "c", Title: "c", Dead: true}},
				4: {ID: 104, Slot: boundSlot(14, "b")},
			},
			want: service.Result{
				Items: []service.Item{
					{Entry: numberedEntry("a", 2), Status: service.StatusKeep, MatchSource: service.MatchSourceAuto, Episode: 2, EpisodeID: 102},
					{Entry: service.Entry{Key: "b", Source: "b", Label: "b", Unmatched: "集号重复"}, Status: service.StatusUnmatched, Reason: "集号重复"},
				},
				Empty: []service.EmptySlot{
					{Episode: 3, EpisodeID: 103, Slot: service.Slot{BindingID: 13, Source: "c", Title: "c", Dead: true}},
					{Episode: 4, EpisodeID: 104, Slot: *boundSlot(14, "b")},
				},
			},
		},
		{
			name:     "条目改对到另一集：那一集新建，原来那一集变成空槽位",
			entries:  []service.Entry{numberedEntry("a", 1)},
			mapping:  seasonbinding.Mapping{From: 1, To: 2},
			episodes: map[int]service.Episode{1: {ID: 101, Slot: boundSlot(11, "a")}, 2: {ID: 102}},
			want: service.Result{
				Items: []service.Item{{Entry: numberedEntry("a", 1), Status: service.StatusCreate, MatchSource: service.MatchSourceAuto, Episode: 2, EpisodeID: 102}},
				Empty: []service.EmptySlot{{Episode: 1, EpisodeID: 101, Slot: *boundSlot(11, "a")}},
			},
		},
		{
			name:     "稿件下架：槽位空着，绑定留在空槽位里",
			entries:  []service.Entry{numberedEntry("a", 4)},
			mapping:  same,
			episodes: map[int]service.Episode{4: {ID: 104, Slot: boundSlot(14, "a")}, 5: {ID: 105, Slot: boundSlot(15, "x")}},
			want: service.Result{
				Items: []service.Item{{Entry: numberedEntry("a", 4), Status: service.StatusKeep, MatchSource: service.MatchSourceAuto, Episode: 4, EpisodeID: 104}},
				Empty: []service.EmptySlot{{Episode: 5, EpisodeID: 105, Slot: *boundSlot(15, "x")}},
			},
		},
		{
			name:     "下架后重新投稿为同一集：替换下架的那个",
			entries:  []service.Entry{numberedEntry("a", 4), numberedEntry("y", 5)},
			mapping:  same,
			episodes: map[int]service.Episode{4: {ID: 104, Slot: boundSlot(14, "a")}, 5: {ID: 105, Slot: boundSlot(15, "x")}},
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 4), Status: service.StatusKeep, MatchSource: service.MatchSourceAuto, Episode: 4, EpisodeID: 104},
				{Entry: numberedEntry("y", 5), Status: service.StatusReplace, MatchSource: service.MatchSourceAuto, Episode: 5, EpisodeID: 105, Replaces: boundSlot(15, "x")},
			}},
		},
		{
			name:     "没有条目",
			entries:  nil,
			mapping:  same,
			episodes: map[int]service.Episode{1: {ID: 101}},
			want:     service.Result{Items: []service.Item{}},
		},
		// --- 三层匹配：第 1 层（条目覆盖）---
		{
			name:      "第 1 层 ignore：输出 ignored 且不占集，已有槽位变空",
			entries:   []service.Entry{numberedEntry("a", 1)},
			mapping:   same,
			episodes:  map[int]service.Episode{1: {ID: 101, Slot: boundSlot(11, "a")}},
			overrides: overrideMap(ignoreOverride("a")),
			want: service.Result{
				Items: []service.Item{{Entry: numberedEntry("a", 1), Status: service.StatusIgnored, MatchSource: service.MatchSourceOverride}},
				Empty: []service.EmptySlot{{Episode: 1, EpisodeID: 101, Slot: *boundSlot(11, "a")}},
			},
		},
		{
			name: "第 1 层 pin：非整数条目可手动指定到第 0 集或尚未同步的新集号",
			entries: []service.Entry{
				{Key: "sp", Source: "sp", Label: "SP", Unmatched: "集号「SP」不是整数"},
				{Key: "ova", Source: "ova", Label: "OVA", Unmatched: "不符合集号规则"},
			},
			mapping:   same,
			episodes:  map[int]service.Episode{0: {ID: 100}},
			overrides: overrideMap(pinOverride("sp", 0), pinOverride("ova", 99)),
			want: service.Result{Items: []service.Item{
				{Entry: service.Entry{Key: "sp", Source: "sp", Label: "SP", Unmatched: "集号「SP」不是整数"}, Status: service.StatusCreate, MatchSource: service.MatchSourceOverride, Episode: 0, EpisodeID: 100},
				{Entry: service.Entry{Key: "ova", Source: "ova", Label: "OVA", Unmatched: "不符合集号规则"}, Status: service.StatusNoEpisode, MatchSource: service.MatchSourceOverride, Episode: 99},
			}},
		},
		{
			name:      "第 1 层同层 pin 撞车：撞车条目均标冲突并置 HasPinConflict",
			entries:   []service.Entry{numberedEntry("a", 1), numberedEntry("b", 2)},
			mapping:   same,
			episodes:  map[int]service.Episode{1: {ID: 101}, 2: {ID: 102}},
			overrides: overrideMap(pinOverride("a", 1), pinOverride("b", 1)),
			want: service.Result{
				HasPinConflict: true,
				Items: []service.Item{
					{Entry: numberedEntry("a", 1), Status: service.StatusUnmatched, MatchSource: service.MatchSourceOverride, Reason: "手动指定的集号重复"},
					{Entry: numberedEntry("b", 2), Status: service.StatusUnmatched, MatchSource: service.MatchSourceOverride, Reason: "手动指定的集号重复"},
				},
			},
		},
		{
			name:      "过期覆盖（entryKey 不在当前条目中）不参与判重也不占集",
			entries:   []service.Entry{numberedEntry("a", 1)},
			mapping:   same,
			episodes:  map[int]service.Episode{1: {ID: 101}},
			overrides: overrideMap(pinOverride("gone", 1), pinOverride("a", 1)),
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("a", 1), Status: service.StatusCreate, MatchSource: service.MatchSourceOverride, Episode: 1, EpisodeID: 101},
			}},
		},
		// --- 三层匹配：第 2 层（外部 ID 精确匹配）---
		{
			name: "第 2 层 Bangumi ID 精确匹配：小数/乱序条目精准落位，本季未命中 ID 的条目回退第 3 层",
			entries: []service.Entry{
				{Key: "sp1", Source: "sp1", Label: "29.1", Unmatched: "集号「29.1」不是整数", BangumiEpisodeID: 9001},
				{Key: "ep2", Source: "ep2", Label: "第2话", Number: 2, BangumiEpisodeID: 9002},
			},
			mapping: same,
			episodes: map[int]service.Episode{
				1: {ID: 101, BangumiEpisodeID: 9001},
				2: {ID: 102}, // 未刮削 Bangumi ID，ep2 应回退第 3 层自动匹配
			},
			want: service.Result{Items: []service.Item{
				{Entry: service.Entry{Key: "sp1", Source: "sp1", Label: "29.1", Unmatched: "集号「29.1」不是整数", BangumiEpisodeID: 9001}, Status: service.StatusCreate, MatchSource: service.MatchSourceBangumiID, Episode: 1, EpisodeID: 101},
				{Entry: service.Entry{Key: "ep2", Source: "ep2", Label: "第2话", Number: 2, BangumiEpisodeID: 9002}, Status: service.StatusCreate, MatchSource: service.MatchSourceAuto, Episode: 2, EpisodeID: 102},
			}},
		},
		{
			name: "第 2 层冲突：目录多集同 Bangumi ID 不回退第 3 层；可用第 1 层覆盖接管",
			entries: []service.Entry{
				{Key: "a", Source: "a", Label: "第1话", Number: 1, BangumiEpisodeID: 9001},
				{Key: "b", Source: "b", Label: "第2话", Number: 2, BangumiEpisodeID: 9002},
			},
			mapping: same,
			episodes: map[int]service.Episode{
				1: {ID: 101, BangumiEpisodeID: 9001},
				2: {ID: 102, BangumiEpisodeID: 9001},
				3: {ID: 103, BangumiEpisodeID: 9002},
			},
			overrides: overrideMap(pinOverride("b", 2)),
			want: service.Result{Items: []service.Item{
				{Entry: service.Entry{Key: "a", Source: "a", Label: "第1话", Number: 1, BangumiEpisodeID: 9001}, Status: service.StatusUnmatched, Reason: "目录中有多集使用相同的 Bangumi ID"},
				{Entry: service.Entry{Key: "b", Source: "b", Label: "第2话", Number: 2, BangumiEpisodeID: 9002}, Status: service.StatusCreate, MatchSource: service.MatchSourceOverride, Episode: 2, EpisodeID: 102},
			}},
		},
		{
			name: "第 2 层同层冲突：合集多条带相同 Bangumi ID 标冲突；忽略一条后另一条可精确匹配",
			entries: []service.Entry{
				{Key: "a1", Source: "a1", Label: "a1", Number: 1, BangumiEpisodeID: 9001},
				{Key: "a2", Source: "a2", Label: "a2", Number: 2, BangumiEpisodeID: 9001},
				{Key: "b1", Source: "b1", Label: "b1", Number: 3, BangumiEpisodeID: 9002},
				{Key: "b2", Source: "b2", Label: "b2", Number: 4, BangumiEpisodeID: 9002},
			},
			mapping: same,
			episodes: map[int]service.Episode{
				1: {ID: 101, BangumiEpisodeID: 9001},
				2: {ID: 102, BangumiEpisodeID: 9002},
			},
			overrides: overrideMap(ignoreOverride("b1")),
			want: service.Result{Items: []service.Item{
				{Entry: service.Entry{Key: "a1", Source: "a1", Label: "a1", Number: 1, BangumiEpisodeID: 9001}, Status: service.StatusUnmatched, Reason: "Bangumi ID 重复"},
				{Entry: service.Entry{Key: "a2", Source: "a2", Label: "a2", Number: 2, BangumiEpisodeID: 9001}, Status: service.StatusUnmatched, Reason: "Bangumi ID 重复"},
				{Entry: service.Entry{Key: "b1", Source: "b1", Label: "b1", Number: 3, BangumiEpisodeID: 9002}, Status: service.StatusIgnored, MatchSource: service.MatchSourceOverride},
				{Entry: service.Entry{Key: "b2", Source: "b2", Label: "b2", Number: 4, BangumiEpisodeID: 9002}, Status: service.StatusCreate, MatchSource: service.MatchSourceBangumiID, Episode: 2, EpisodeID: 102},
			}},
		},
		// --- 三层匹配：跨层让位与释放第 3 层自动重号 ---
		{
			name: "跨层让位：第 1 层覆盖胜过第 2 层和第 3 层，第 2 层胜过第 3 层",
			entries: []service.Entry{
				{Key: "pin1", Source: "pin1", Label: "SP", Unmatched: "不符合集号规则"},
				{Key: "bgm1", Source: "bgm1", Label: "第10话", Number: 10, BangumiEpisodeID: 9001},
				{Key: "auto1", Source: "auto1", Label: "第1话", Number: 1},
				{Key: "bgm2", Source: "bgm2", Label: "第20话", Number: 20, BangumiEpisodeID: 9002},
				{Key: "auto2", Source: "auto2", Label: "第2话", Number: 2},
			},
			mapping: same,
			episodes: map[int]service.Episode{
				1: {ID: 101, BangumiEpisodeID: 9001},
				2: {ID: 102, BangumiEpisodeID: 9002},
			},
			overrides: overrideMap(pinOverride("pin1", 1)),
			want: service.Result{Items: []service.Item{
				{Entry: service.Entry{Key: "pin1", Source: "pin1", Label: "SP", Unmatched: "不符合集号规则"}, Status: service.StatusCreate, MatchSource: service.MatchSourceOverride, Episode: 1, EpisodeID: 101},
				{Entry: service.Entry{Key: "bgm1", Source: "bgm1", Label: "第10话", Number: 10, BangumiEpisodeID: 9001}, Status: service.StatusUnmatched, Reason: "第 1 集已被手动指定"},
				{Entry: service.Entry{Key: "auto1", Source: "auto1", Label: "第1话", Number: 1}, Status: service.StatusUnmatched, Reason: "第 1 集已被手动指定"},
				{Entry: service.Entry{Key: "bgm2", Source: "bgm2", Label: "第20话", Number: 20, BangumiEpisodeID: 9002}, Status: service.StatusCreate, MatchSource: service.MatchSourceBangumiID, Episode: 2, EpisodeID: 102},
				{Entry: service.Entry{Key: "auto2", Source: "auto2", Label: "第2话", Number: 2}, Status: service.StatusUnmatched, Reason: "第 2 集已被 Bangumi 匹配"},
			}},
		},
		{
			name: "第 3 层自动判重：未覆盖重号双双失败；被第 1 层（ignore/pin）或第 2 层消费后释放另一条",
			entries: []service.Entry{
				numberedEntry("dup1", 1),
				numberedEntry("dup2", 1),
				numberedEntry("ign1", 2),
				numberedEntry("ign2", 2),
				numberedEntry("pinSrc", 3),
				numberedEntry("pinFree", 3),
				{Key: "bgmSrc", Source: "bgmSrc", Label: "bgmSrc", Number: 4, BangumiEpisodeID: 9009},
				numberedEntry("bgmFree", 4),
			},
			mapping: same,
			episodes: map[int]service.Episode{
				1: {ID: 101},
				2: {ID: 102},
				3: {ID: 103},
				4: {ID: 104},
				5: {ID: 105},
				9: {ID: 109, BangumiEpisodeID: 9009},
			},
			overrides: overrideMap(ignoreOverride("ign1"), pinOverride("pinSrc", 5)),
			want: service.Result{Items: []service.Item{
				{Entry: numberedEntry("dup1", 1), Status: service.StatusUnmatched, Reason: "集号重复"},
				{Entry: numberedEntry("dup2", 1), Status: service.StatusUnmatched, Reason: "集号重复"},
				{Entry: numberedEntry("ign1", 2), Status: service.StatusIgnored, MatchSource: service.MatchSourceOverride},
				{Entry: numberedEntry("ign2", 2), Status: service.StatusCreate, MatchSource: service.MatchSourceAuto, Episode: 2, EpisodeID: 102},
				{Entry: numberedEntry("pinSrc", 3), Status: service.StatusCreate, MatchSource: service.MatchSourceOverride, Episode: 5, EpisodeID: 105},
				{Entry: numberedEntry("pinFree", 3), Status: service.StatusCreate, MatchSource: service.MatchSourceAuto, Episode: 3, EpisodeID: 103},
				{Entry: service.Entry{Key: "bgmSrc", Source: "bgmSrc", Label: "bgmSrc", Number: 4, BangumiEpisodeID: 9009}, Status: service.StatusCreate, MatchSource: service.MatchSourceBangumiID, Episode: 9, EpisodeID: 109},
				{Entry: numberedEntry("bgmFree", 4), Status: service.StatusCreate, MatchSource: service.MatchSourceAuto, Episode: 4, EpisodeID: 104},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := service.Derive(tt.entries, tt.mapping, tt.episodes, tt.overrides)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Derive() (-want +got):\n%s", diff)
			}
		})
	}
}
