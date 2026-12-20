package danmaku

import (
	"math"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// track 一个绑定的弹幕，未指定平台的条目默认填入 PlatformBilibili。offset 为秒，经 OffsetToMs 换算为毫秒。
func track(bindingID int64, offset float64, items ...Danmaku) Track {
	for i := range items {
		if items[i].Platform == PlatformNone {
			items[i].Platform = PlatformBilibili
		}
	}
	ms, ok := OffsetToMs(offset)
	if !ok {
		panic("invalid offset in test")
	}
	return Track{BindingID: bindingID, OffsetMs: ms, Items: items}
}

func TestOffsetConversion(t *testing.T) {
	for _, tc := range []struct {
		in     float64
		wantMs int32
		wantOK bool
	}{
		{0, 0, true},
		{math.Copysign(0, -1), 0, true},
		{0.0004, 0, true},
		{0.0006, 1, true},
		{-1.5, -1500, true},
		{86400, MaxOffsetMs, true},
		{-86400, -MaxOffsetMs, true},
		{86400.001, 0, false},
		{-86400.001, 0, false},
		{math.NaN(), 0, false},
		{math.Inf(1), 0, false},
		{math.Inf(-1), 0, false},
	} {
		got, ok := OffsetToMs(tc.in)
		if ok != tc.wantOK || got != tc.wantMs {
			t.Errorf("OffsetToMs(%v) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.wantMs, tc.wantOK)
		}
	}
	if got := MsToOffset(-12500); got != -12.5 {
		t.Errorf("MsToOffset(-12500) = %v, want -12.5", got)
	}
}

// dm 一条滚动、黑色的弹幕。
func dm(sourceID int64, timeMs int32, text string) Danmaku {
	return Danmaku{SourceID: strconv.FormatInt(sourceID, 10), TimeMs: timeMs, Mode: ModeScroll, Text: text}
}

// dmFor 构造带平台与字符串原始 ID 的弹幕。
func dmFor(p Platform, sourceID string, timeMs int32, text string) Danmaku {
	return Danmaku{Platform: p, SourceID: sourceID, TimeMs: timeMs, Mode: ModeScroll, Text: text}
}

// out 合并后输出的一条 B 站弹幕：d 的时间换成校正后的 timeMs。
func out(d Danmaku, timeMs int32) Danmaku {
	d.Platform = PlatformBilibili
	d.TimeMs = timeMs
	return d
}

func TestMerge(t *testing.T) {
	const bili = PlatformBilibili
	styled := Danmaku{Platform: bili, SourceID: "9", TimeMs: 2000, Mode: ModeReverse, Color: 0xE70012, Text: "逆向"}

	tests := []struct {
		name   string
		tracks []Track
		want   []Danmaku
	}{
		{"没有绑定", nil, nil},
		{"绑定没有弹幕", []Track{track(1, 0)}, nil},
		{
			"offset 以秒为单位，正数表示弹幕延后；模式、颜色、正文、原始 ID 原样保留",
			[]Track{track(1, 1.5, styled)},
			[]Danmaku{out(styled, 3500)},
		},
		{
			"t + offset，四舍五入到毫秒",
			[]Track{track(1, 0.0004, dm(1, 1000, "a")), track(2, 0.0006, dm(2, 3000, "b"))},
			[]Danmaku{out(dm(1, 1000, "a"), 1000), out(dm(2, 3000, "b"), 3001)},
		},
		{
			"校正后为负的丢弃，为 0 的保留",
			[]Track{track(1, -1.5, dm(1, 1000, "a"), dm(2, 1499, "b"), dm(3, 1500, "c"), dm(4, 1501, "d"))},
			[]Danmaku{out(dm(3, 1500, "c"), 0), out(dm(4, 1501, "d"), 1)},
		},
		{
			"按校正后时间升序，与输入顺序无关",
			[]Track{
				track(1, 0, dm(1, 3000, "a"), dm(2, 1000, "b")),
				track(2, 1.5, dm(3, 2000, "c"), dm(4, 0, "d")),
			},
			[]Danmaku{out(dm(2, 1000, "b"), 1000), out(dm(4, 0, "d"), 1500), out(dm(1, 3000, "a"), 3000), out(dm(3, 2000, "c"), 3500)},
		},
		{
			// 绑定按创建先后取舍，与传入的顺序无关；两条相差 10 秒，不是按文本去掉的
			"不同绑定之间平台与原始 ID 都相同的，保留绑定 id 较小的那条",
			[]Track{
				track(2, 10, dm(7, 1000, "前排"), dm(8, 2000, "b")),
				track(1, 0, dm(7, 1000, "前排")),
			},
			[]Danmaku{out(dm(7, 1000, "前排"), 1000), out(dm(8, 2000, "b"), 12000)},
		},
		{
			"平台不同时原始 ID 相同不算重复",
			[]Track{
				{BindingID: 1, Items: []Danmaku{dmFor(bili, "7", 1000, "a")}},
				{BindingID: 2, Items: []Danmaku{dmFor(PlatformNone, "7", 1000, "b")}},
			},
			[]Danmaku{dmFor(bili, "7", 1000, "a"), dmFor(PlatformNone, "7", 1000, "b")},
		},
		{
			// 绑定 1 的那条校正后为负被丢掉，不再占着这个原始 ID
			"按 ID 去重在丢弃负时间之后",
			[]Track{track(1, -5, dm(7, 1000, "a")), track(2, 0, dm(7, 1000, "a"))},
			[]Danmaku{out(dm(7, 1000, "a"), 1000)},
		},
		{
			"短弹幕（1 字符）相差 2.5 秒以内（含 2.5 秒）跨绑定去重",
			[]Track{track(1, 0, dm(1, 10000, "草")), track(2, 0, dm(2, 12500, "草"))},
			[]Danmaku{out(dm(1, 10000, "草"), 10000)},
		},
		{
			"短弹幕（1 字符）相差超过 2.5 秒都保留",
			[]Track{track(1, 0, dm(1, 10000, "草")), track(2, 0, dm(2, 12501, "草"))},
			[]Danmaku{out(dm(1, 10000, "草"), 10000), out(dm(2, 12501, "草"), 12501)},
		},
		{
			"短弹幕边界（3 字符）相差 2.5 秒以内（含 2.5 秒）跨绑定去重",
			[]Track{track(1, 0, dm(1, 10000, "名场面")), track(2, 0, dm(2, 12500, "名场面"))},
			[]Danmaku{out(dm(1, 10000, "名场面"), 10000)},
		},
		{
			"短弹幕边界（3 字符）相差超过 2.5 秒都保留",
			[]Track{track(1, 0, dm(1, 10000, "名场面")), track(2, 0, dm(2, 12501, "名场面"))},
			[]Danmaku{out(dm(1, 10000, "名场面"), 10000), out(dm(2, 12501, "名场面"), 12501)},
		},
		{
			"带空白后有效字符为 3 仍按短弹幕 2.5 秒窗口（含 2.5 秒命中与 2.501 秒保留）",
			[]Track{
				track(1, 0, dm(1, 10000, "  名 场 面  ")),
				track(2, 0, dm(2, 12500, "名场面"), dm(3, 12501, "名场面")),
			},
			[]Danmaku{out(dm(1, 10000, "  名 场 面  "), 10000), out(dm(3, 12501, "名场面"), 12501)},
		},
		{
			"常规弹幕（>= 4 字符）相差 5 秒以内（含 5 秒）跨绑定去重",
			[]Track{track(1, 0, dm(1, 10000, "前方高能")), track(2, 0, dm(2, 15000, "前方高能"))},
			[]Danmaku{out(dm(1, 10000, "前方高能"), 10000)},
		},
		{
			"常规弹幕（>= 4 字符）相差超过 5 秒都保留",
			[]Track{track(1, 0, dm(1, 10000, "前方高能")), track(2, 0, dm(2, 15001, "前方高能"))},
			[]Danmaku{out(dm(1, 10000, "前方高能"), 10000), out(dm(2, 15001, "前方高能"), 15001)},
		},
		{
			"同优先级绑定在窗口内冲突时，保留绑定 id 较小的（即使略晚，避免抢跑）",
			[]Track{track(1, 0, dm(1, 12000, "草")), track(2, 0, dm(2, 10000, "草"))},
			[]Danmaku{out(dm(1, 12000, "草"), 12000)},
		},
		{
			"时间相同时保留绑定 id 较小的",
			[]Track{track(2, 0, dm(2, 10000, "草")), track(1, 0, dm(1, 10000, "草"))},
			[]Danmaku{out(dm(1, 10000, "草"), 10000)},
		},
		{
			"按文本去重不看平台",
			[]Track{
				{BindingID: 1, Items: []Danmaku{dmFor(bili, "1", 10000, "草")}},
				{BindingID: 2, Items: []Danmaku{dmFor(PlatformNone, "2", 11000, "草")}},
			},
			[]Danmaku{dmFor(bili, "1", 10000, "草")},
		},
		{
			"按校正后的时间比较",
			[]Track{track(1, 0, dm(1, 10000, "草")), track(2, -8, dm(2, 20000, "草"))},
			[]Danmaku{out(dm(1, 10000, "草"), 10000)},
		},
		{
			"同一绑定内的相同正文全部保留",
			[]Track{track(1, 0, dm(1, 0, "哈哈"), dm(2, 1000, "哈哈"), dm(3, 1000, "哈哈")), track(2, 0, dm(4, 500, "哈哈"))},
			[]Danmaku{out(dm(1, 0, "哈哈"), 0), out(dm(2, 1000, "哈哈"), 1000), out(dm(3, 1000, "哈哈"), 1000)},
		},
		{
			"单轨道携带多平台弹幕与任意字符串 ID：同一轨道不同平台同 ID 共存，按 (TimeMs, bindingID, Platform, SourceID) 确定性排序",
			[]Track{
				{
					BindingID: 1,
					Items: []Danmaku{
						dmFor("niconico", "b", 1000, "nico-b"),
						dmFor(bili, "10", 1000, "bili-10"),
						dmFor("niconico", "a", 1000, "nico-a"),
						dmFor("acfun", "10", 1000, "acfun-10"),
						dmFor(PlatformNone, "fp:deadbeef", 1000, "file-fp"),
					},
				},
			},
			[]Danmaku{
				dmFor(PlatformNone, "fp:deadbeef", 1000, "file-fp"),
				dmFor("acfun", "10", 1000, "acfun-10"),
				dmFor(bili, "10", 1000, "bili-10"),
				dmFor("niconico", "a", 1000, "nico-a"),
				dmFor("niconico", "b", 1000, "nico-b"),
			},
		},
		{
			"跨绑定任意字符串 SourceID（含指纹与非数字 ID）按 (Platform, SourceID) 去重",
			[]Track{
				{
					BindingID: 2,
					OffsetMs:  5000,
					Items: []Danmaku{
						dmFor("dandan", "fp:abc", 1000, "旧"),
						dmFor("dandan", "ext_only_2", 1000, "保留2"),
					},
				},
				{
					BindingID: 1,
					Items: []Danmaku{
						dmFor("dandan", "fp:abc", 1000, "新"),
						dmFor("acfun", "fp:abc", 1000, "不同平台同指纹"),
					},
				},
			},
			[]Danmaku{
				dmFor("acfun", "fp:abc", 1000, "不同平台同指纹"),
				dmFor("dandan", "fp:abc", 1000, "新"),
				dmFor("dandan", "ext_only_2", 6000, "保留2"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge(tt.tracks, Blocklist{})
			if diff := cmp.Diff(tt.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("Merge() (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMergeOneToOneDedup 跨源按文本去重采用 1 对 1 窗口配对消重：
// 转运重叠可完全去重，同时避免单条早到或高频续命团灭另一绑定的刷屏密度。
func TestMergeOneToOneDedup(t *testing.T) {
	t.Run("1 条早到撞上另一绑定 30 条刷屏，仅抵消 1 条并保留 30 条", func(t *testing.T) {
		b2Items := make([]Danmaku, 30)
		for i := range b2Items {
			b2Items[i] = dmFor(PlatformBahamut, strconv.Itoa(100+i), 10200+int32(i)*50, "泪目")
		}
		got := Merge([]Track{
			{BindingID: 1, Items: []Danmaku{dmFor(PlatformBilibili, "1", 10000, "泪目")}},
			{BindingID: 2, Items: b2Items},
		}, Blocklist{})
		if len(got) != 30 {
			t.Fatalf("len(Merge()) = %d, want 30", len(got))
		}
		if got[0].Platform != PlatformBilibili || got[0].SourceID != "1" {
			t.Errorf("got[0] = %+v, want B 站那条保留", got[0])
		}
		if got[1].Platform != PlatformBahamut || got[1].SourceID != "101" {
			t.Errorf("got[1] = %+v, want 动画疯第 1 条(100)被抵消、第 2 条(101)保留", got[1])
		}
	})

	t.Run("20 条转运重叠 1 对 1 全部抵消，只保留原生源的 20 条", func(t *testing.T) {
		b1 := make([]Danmaku, 20)
		b2 := make([]Danmaku, 20)
		for i := range 20 {
			tMs := int32(10000 + i*100)
			b1[i] = dmFor(PlatformBilibili, strconv.Itoa(i+1), tMs, "草")
			// 聚合源带 ±300ms 抖动
			jitter := int32(300)
			if i%2 == 0 {
				jitter = -300
			}
			b2[i] = dmFor(PlatformDandanplay, strconv.Itoa(1000+i), tMs+jitter, "草")
		}
		got := Merge([]Track{
			{BindingID: 1, Items: b2},
			{BindingID: 2, Items: b1},
		}, Blocklist{})
		if diff := cmp.Diff(b1, got); diff != "" {
			t.Errorf("Merge() 应全部保留原生 B 站的 20 条 (-want +got):\n%s", diff)
		}
	})

	t.Run("高频源持续续命不会团灭另一绑定多出来的弹幕", func(t *testing.T) {
		got := Merge([]Track{
			{BindingID: 1, Items: []Danmaku{
				dmFor(PlatformBilibili, "1", 0, "草"),
				dmFor(PlatformBilibili, "2", 2000, "草"),
				dmFor(PlatformBilibili, "3", 4000, "草"),
				dmFor(PlatformBilibili, "4", 6000, "草"),
			}},
			{BindingID: 2, Items: []Danmaku{
				dmFor(PlatformBahamut, "11", 500, "草"),
				dmFor(PlatformBahamut, "12", 600, "草"),
				dmFor(PlatformBahamut, "13", 2500, "草"),
				dmFor(PlatformBahamut, "14", 2600, "草"),
				dmFor(PlatformBahamut, "15", 4500, "草"),
				dmFor(PlatformBahamut, "16", 4600, "草"),
			}},
		}, Blocklist{})
		// 绑定 1 的 4 条最多配对抵消绑定 2 的 4 条，总共应保留 6 条
		if len(got) != 6 {
			t.Fatalf("len(Merge()) = %d, want 6; got = %+v", len(got), got)
		}
	})

	t.Run("三绑定逐级合入：两个原生源各自保留的弹幕共同抵消聚合源转运副本", func(t *testing.T) {
		b1 := dmFor(PlatformBilibili, "1", 10000, "神回")
		b2a := dmFor(PlatformBahamut, "2", 10500, "神回")
		b2b := dmFor(PlatformBahamut, "3", 11000, "神回")
		b3a := dmFor(PlatformDandanplay, "4", 10100, "神回")
		b3b := dmFor(PlatformDandanplay, "5", 11100, "神回")
		got := Merge([]Track{
			{BindingID: 1, Items: []Danmaku{b3a, b3b}},
			{BindingID: 2, Items: []Danmaku{b1}},
			{BindingID: 3, Items: []Danmaku{b2a, b2b}},
		}, Blocklist{})
		want := []Danmaku{b1, b2b}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Merge() (-want +got):\n%s", diff)
		}
	})

	t.Run("被丢弃的弹幕不参与后续绑定配对（无链式误杀）", func(t *testing.T) {
		b1 := dmFor(PlatformBilibili, "1", 0, "前方高能")
		b2 := dmFor(PlatformDandanplay, "2", 4000, "前方高能")
		b3 := dmFor(PlatformNone, "fp:3", 8000, "前方高能")
		got := Merge([]Track{
			{BindingID: 1, Items: []Danmaku{b1}},
			{BindingID: 2, Items: []Danmaku{b2}},
			{BindingID: 3, Items: []Danmaku{b3}},
		}, Blocklist{})
		want := []Danmaku{b1, b3}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Merge() (-want +got):\n%s", diff)
		}
	})
}

// TestMergeSourcePriority 跨源文本去重的来源保留优先级：原生平台 > 聚合平台（dandanplay）> 无平台弹幕文件，
// 同级按 BindingID 升序；即使低优先级绑定创建更早或时间轴略早（抢跑），窗口内仍保留高优先级来源。
func TestMergeSourcePriority(t *testing.T) {
	tests := []struct {
		name   string
		tracks []Track
		want   []Danmaku
	}{
		{
			"原生 B 站优先于先建且略早的弹弹play",
			[]Track{
				{BindingID: 1, Items: []Danmaku{dmFor(PlatformDandanplay, "1", 9500, "前方高能")}},
				{BindingID: 2, Items: []Danmaku{dmFor(PlatformBilibili, "2", 10000, "前方高能")}},
			},
			[]Danmaku{dmFor(PlatformBilibili, "2", 10000, "前方高能")},
		},
		{
			"原生动画疯（繁体）优先于先建的弹弹play（转运简体），保留原生字形",
			[]Track{
				{BindingID: 1, Items: []Danmaku{dmFor(PlatformDandanplay, "1", 9800, "这波操作")}},
				{BindingID: 2, Items: []Danmaku{dmFor(PlatformBahamut, "2", 10000, "這波操作")}},
			},
			[]Danmaku{dmFor(PlatformBahamut, "2", 10000, "這波操作")},
		},
		{
			"原生 Animeko 优先于先建的无平台弹幕文件",
			[]Track{
				{BindingID: 1, Items: []Danmaku{dmFor(PlatformNone, "fp:1", 9500, "前方高能")}},
				{BindingID: 2, Items: []Danmaku{dmFor(PlatformAnimeko, "uuid-1", 10000, "前方高能")}},
			},
			[]Danmaku{dmFor(PlatformAnimeko, "uuid-1", 10000, "前方高能")},
		},
		{
			"聚合平台弹弹play 优先于先建且略早的无平台弹幕文件",
			[]Track{
				{BindingID: 1, Items: []Danmaku{dmFor(PlatformNone, "fp:1", 9500, "前方高能")}},
				{BindingID: 2, Items: []Danmaku{dmFor(PlatformDandanplay, "2", 10000, "前方高能")}},
			},
			[]Danmaku{dmFor(PlatformDandanplay, "2", 10000, "前方高能")},
		},
		{
			"两个原生平台冲突按 BindingID 升序保留，与传入顺序无关",
			[]Track{
				{BindingID: 5, Items: []Danmaku{dmFor(PlatformBilibili, "2", 9500, "这波操作")}},
				{BindingID: 2, Items: []Danmaku{dmFor(PlatformBahamut, "1", 10000, "這波操作")}},
			},
			[]Danmaku{dmFor(PlatformBahamut, "1", 10000, "這波操作")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge(tt.tracks, Blocklist{})
			if diff := cmp.Diff(tt.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("Merge() (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMergeModeGroups 按位置分组隔离跨源文本去重：滚动组（滚动、逆向滚动）、顶部、底部三组互不误杀，同组内正常去重。
func TestMergeModeGroups(t *testing.T) {
	dmMode := func(id int64, timeMs int32, mode Mode, text string) Danmaku {
		return Danmaku{Platform: PlatformBilibili, SourceID: strconv.FormatInt(id, 10), TimeMs: timeMs, Mode: mode, Text: text}
	}
	tests := []struct {
		name     string
		mode1    Mode
		mode2    Mode
		wantDups bool
	}{
		{"滚动与顶部互不去重", ModeScroll, ModeTop, false},
		{"滚动与底部互不去重", ModeScroll, ModeBottom, false},
		{"顶部与底部互不去重", ModeTop, ModeBottom, false},
		{"顶部与顶部正常去重", ModeTop, ModeTop, true},
		{"底部与底部正常去重", ModeBottom, ModeBottom, true},
		{"滚动与逆向滚动同组去重", ModeScroll, ModeReverse, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge([]Track{
				{BindingID: 1, Items: []Danmaku{dmMode(1, 10000, tt.mode1, "OP: 光")}},
				{BindingID: 2, Items: []Danmaku{dmMode(2, 11000, tt.mode2, "OP: 光")}},
			}, Blocklist{})
			if dups := len(got) == 1; dups != tt.wantDups {
				t.Errorf("mode %d vs %d：Merge() = %+v，want 算作重复 = %v", tt.mode1, tt.mode2, got, tt.wantDups)
			}
		})
	}
}

// TestMergeNormalizesText 按文本去重前的归一化：两个绑定各一条，相差 1 秒，正文归一化后相同才算重复。
func TestMergeNormalizesText(t *testing.T) {
	tests := []struct {
		name     string
		earlier  string
		later    string
		wantDups bool
	}{
		{"完全相同", "前排", "前排", true},
		{"全角与半角", "ＡＢＣ１２３！", "abc123!", true},
		{"去掉所有空白", " 前 排\t\n　", "前排", true},
		{"英文字母不分大小写", "AWSL", "awsl", true},
		{"NFKC 兼容字符", "㍿ ①", "株式会社1", true},
		{"简繁字形统一", "這樣", "这样", true},
		{"地区用词不统一", "馬鈴薯", "土豆", false},
		{"不压缩重复字符", "哈哈", "哈哈哈", false},
		{"标点不去掉", "前排", "前排！", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge([]Track{
				track(1, 0, dm(1, 10000, tt.earlier)),
				track(2, 0, dm(2, 11000, tt.later)),
			}, Blocklist{})
			if dups := len(got) == 1; dups != tt.wantDups {
				t.Errorf("%q 与 %q：Merge() = %+v，want 算作重复 = %v", tt.earlier, tt.later, got, tt.wantDups)
			}
			if tt.wantDups && len(got) == 1 && got[0].Text != tt.earlier {
				t.Errorf("去重后应保留胜出方原字形 %q, got %q", tt.earlier, got[0].Text)
			}
		})
	}
}
