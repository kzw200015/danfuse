package dandanfmt

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

func TestDecodeComments(t *testing.T) {
	t.Parallel()

	raw := []Comment{
		{CID: 100, P: "1.2345,1,255,user", M: "正常滚动"},
		{CID: 0, P: "2.0,4,-1", M: "负颜色回退白色"},
		{CID: 0, P: "2.0,4,99999999", M: "越界颜色回退白色"},
		{CID: 101, P: "3,6,bad", M: "逆向且非法颜色"},
		{CID: 102, P: "4,5,16777215", M: "  \t  "},          // 空白正文丢弃
		{CID: 103, P: "1.0,1", M: "p段不足"},                   // 丢弃
		{CID: 104, P: "-1.0,1,16777215", M: "负时间"},          // 丢弃
		{CID: 105, P: "NaN,1,16777215", M: "NaN时间"},         // 丢弃
		{CID: 106, P: "Inf,1,16777215", M: "Inf时间"},         // 丢弃
		{CID: 107, P: "3000000,1,16777215", M: "超MaxInt32"}, // 丢弃
		{CID: 108, P: "5,7,16777215", M: "高级弹幕丢弃"},          // 丢弃
	}

	got, nativeCount, fpCount := DecodeComments(raw, danmaku.PlatformDandanplay)

	var fp danmaku.Fingerprinter
	want := []danmaku.Danmaku{
		{Platform: danmaku.PlatformDandanplay, SourceID: "100", TimeMs: 1235, Mode: danmaku.ModeScroll, Color: 255, Text: "正常滚动"},
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(2000, danmaku.ModeBottom, 0xFFFFFF, "负颜色回退白色"), TimeMs: 2000, Mode: danmaku.ModeBottom, Color: 0xFFFFFF, Text: "负颜色回退白色"},
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(2000, danmaku.ModeBottom, 0xFFFFFF, "越界颜色回退白色"), TimeMs: 2000, Mode: danmaku.ModeBottom, Color: 0xFFFFFF, Text: "越界颜色回退白色"},
		{Platform: danmaku.PlatformDandanplay, SourceID: "101", TimeMs: 3000, Mode: danmaku.ModeReverse, Color: 0xFFFFFF, Text: "逆向且非法颜色"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("DecodeComments (-want +got):\n%s", diff)
	}
	if nativeCount != 2 || fpCount != 2 {
		t.Errorf("counts = (%d, %d), want (2, 2)", nativeCount, fpCount)
	}
}
