package handler

import (
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

func TestCID(t *testing.T) {
	// 算法一经发布不能再改：固定几个已知值，改了实现这里就会失败
	tests := []struct {
		platform danmaku.Platform
		sourceID string
		want     int64
	}{
		{danmaku.PlatformBilibili, "1", 1015479446402330},
		{danmaku.PlatformBilibili, "1983745621937266688", 5958626551780941},
		{danmaku.PlatformNone, "1", 6166801254418204},
		{danmaku.PlatformNone, "1983745621937266688", 4765223508399804},
		{danmaku.PlatformNone, "fp:deadbeef", 1918217834184718},
		{"other", "弹幕_1", 762500012278671},
	}
	for _, tt := range tests {
		if got := cid(tt.platform, tt.sourceID); got != tt.want {
			t.Errorf("cid(%q, %q) = %d, want %d", tt.platform, tt.sourceID, got, tt.want)
		}
	}

	// 同一个 sourceID 在不同平台上算出的 cid 不同
	if a, b, c, d := cid(danmaku.PlatformBilibili, "1"), cid(danmaku.PlatformNone, "1"), cid(danmaku.PlatformDandanplay, "1"), cid("other", "1"); a == b || a == c || a == d || b == c || b == d || c == d {
		t.Errorf("不同平台同 sourceID 碰撞：%d, %d, %d, %d", a, b, c, d)
	}

	// 弹弹play 的 cid 在 JavaScript 里按 number 读，不能超过 2^53−1；也不能为 0
	const maxSafeInteger = 1<<53 - 1
	for _, p := range []danmaku.Platform{danmaku.PlatformBilibili, danmaku.PlatformNone, "other"} {
		for id := range int64(5000) {
			for _, sourceID := range []string{
				strconv.FormatInt(id+1, 10),
				strconv.FormatInt(1<<62+id, 10),
				"fp:" + strconv.FormatInt(id, 16),
				"弹幕_" + strconv.FormatInt(id, 10),
			} {
				if got := cid(p, sourceID); got <= 0 || got > maxSafeInteger {
					t.Fatalf("cid(%q, %q) = %d, want 1～2^53−1", p, sourceID, got)
				}
			}
		}
	}
}

func TestToCommentMultiPlatformAndNonIntegerIDs(t *testing.T) {
	items := []danmaku.Danmaku{
		{Platform: danmaku.PlatformBilibili, SourceID: "1983745621937266688", TimeMs: 0, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "B站"},
		{Platform: danmaku.PlatformBilibili, SourceID: "102", TimeMs: 61000, Mode: danmaku.ModeReverse, Color: 0xE70012, Text: "逆向转滚动"},
		{Platform: danmaku.PlatformAnimeko, SourceID: "07eae9c6-c2a1-458a-b31f-af08f3010d23", TimeMs: 12500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "Animeko弹幕"},
		{Platform: danmaku.PlatformDandanplay, SourceID: "176170001", TimeMs: 8250, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "弹弹play弹幕"},
		{Platform: danmaku.PlatformNone, SourceID: "fp:deadbeef", TimeMs: 5000, Mode: danmaku.ModeBottom, Color: 0, Text: "文件弹幕"},
		{Platform: "other", SourceID: "弹幕_1", TimeMs: 120500, Mode: danmaku.ModeTop, Color: 0xFF, Text: "其他平台"},
	}

	got := make([]comment, len(items))
	for i, it := range items {
		got[i] = toComment(it)
	}

	want := []comment{
		{CID: 5958626551780941, P: "0.00,1,16777215,[BiliBili]", M: "B站"},
		{CID: 5824025486864859, P: "61.00,1,15138834,[BiliBili]", M: "逆向转滚动"},
		{CID: 8285726924729985, P: "12.50,1,16777215,[Animeko]", M: "Animeko弹幕"},
		{CID: 5314540388189421, P: "8.25,1,16777215,", M: "弹弹play弹幕"},
		{CID: 1918217834184718, P: "5.00,4,0,", M: "文件弹幕"},
		{CID: 762500012278671, P: "120.50,5,255,", M: "其他平台"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("toComment() (-want +got):\n%s", diff)
	}
}
