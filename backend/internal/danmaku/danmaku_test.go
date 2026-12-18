package danmaku

import (
	"math"
	"slices"
	"strconv"
	"testing"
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
			"相差 5 秒以内（含 5 秒）的跨绑定相同正文，保留较早的",
			[]Track{track(1, 0, dm(1, 10000, "草")), track(2, 0, dm(2, 15000, "草"))},
			[]Danmaku{out(dm(1, 10000, "草"), 10000)},
		},
		{
			"相差超过 5 秒的都保留",
			[]Track{track(1, 0, dm(1, 10000, "草")), track(2, 0, dm(2, 15001, "草"))},
			[]Danmaku{out(dm(1, 10000, "草"), 10000), out(dm(2, 15001, "草"), 15001)},
		},
		{
			"较早的那条来自 id 较大的绑定时，保留它",
			[]Track{track(1, 0, dm(1, 12000, "草")), track(2, 0, dm(2, 10000, "草"))},
			[]Danmaku{out(dm(2, 10000, "草"), 10000)},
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
			// 绑定 2 在 4 秒的那条已被去掉，不再让绑定 1 在 8 秒的那条算作重复
			"只和保留下来的比较",
			[]Track{track(1, 0, dm(1, 0, "草"), dm(3, 8000, "草")), track(2, 0, dm(2, 4000, "草"))},
			[]Danmaku{out(dm(1, 0, "草"), 0), out(dm(3, 8000, "草"), 8000)},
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
			if got := Merge(tt.tracks, Blocklist{}); !slices.Equal(got, tt.want) {
				t.Errorf("Merge() = %+v\nwant %+v", got, tt.want)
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
		{"不做简繁统一", "这样", "這樣", false},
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
		})
	}
}
