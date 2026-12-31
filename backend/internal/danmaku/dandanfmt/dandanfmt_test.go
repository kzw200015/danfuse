package dandanfmt

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

func TestDecodeComments(t *testing.T) {
	t.Parallel()

	raw := []Comment{
		{P: "1.2345,1,255,user", M: "正常滚动\u0000"},
		{P: "2.0,4,-1", M: "同位连刷"},
		{P: "2.0,4,99999999", M: "同位连刷"},
		{P: "3,6,bad", M: "逆向且非法颜色"},
		{P: "4,5,16777215", M: "  \t\u0000  "}, // 清洗后空白丢弃
		{P: "1.0,1", M: "p段不足"},                // 丢弃
		{P: "-1.0,1,16777215", M: "负时间"},       // 丢弃
		{P: "NaN,1,16777215", M: "NaN时间"},      // 丢弃
		{P: "Inf,1,16777215", M: "Inf时间"},      // 丢弃
		{P: "3000000,1,16777215", M: "超上限"},    // 丢弃
		{P: "5,7,16777215", M: "高级弹幕丢弃"},       // 丢弃
	}

	got := DecodeComments(raw, danmaku.PlatformDandanplay)

	var fp danmaku.Fingerprinter
	want := []danmaku.Danmaku{
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(1235, danmaku.ModeScroll, 255, "正常滚动"), TimeMs: 1235, Mode: danmaku.ModeScroll, Color: 255, Text: "正常滚动"},
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(2000, danmaku.ModeBottom, 0xFFFFFF, "同位连刷"), TimeMs: 2000, Mode: danmaku.ModeBottom, Color: 0xFFFFFF, Text: "同位连刷"},
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(2000, danmaku.ModeBottom, 0xFFFFFF, "同位连刷"), TimeMs: 2000, Mode: danmaku.ModeBottom, Color: 0xFFFFFF, Text: "同位连刷"},
		{Platform: danmaku.PlatformDandanplay, SourceID: fp.Next(3000, danmaku.ModeReverse, 0xFFFFFF, "逆向且非法颜色"), TimeMs: 3000, Mode: danmaku.ModeReverse, Color: 0xFFFFFF, Text: "逆向且非法颜色"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("DecodeComments (-want +got):\n%s", diff)
	}
	if got[1].SourceID == got[2].SourceID {
		t.Errorf("同批同位弹幕应按出现序号生成不同指纹: %q", got[1].SourceID)
	}
}
