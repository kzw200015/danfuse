package bilifmt

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

// doc 一份完整的 XML 弹幕，头部与 B 站返回的相同。
func doc(ds ...string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><i><chatserver>chat.bilibili.com</chatserver><chatid>101</chatid>` +
		`<mission>0</mission><maxlimit>1000</maxlimit><state>0</state><real_name>0</real_name><source>k-v</source>` +
		strings.Join(ds, "") + `</i>`)
}

// TestDecode XML 弹幕的解析与字段映射：p 套用与 protobuf 相同的映射，格式不对的单条丢弃。每个用例一份 XML。
func TestDecode(t *testing.T) {
	// d 一条 <d>：p 的 9 项依次为时间（秒）、模式、字号、颜色、发送时间、弹幕池、发送者哈希、原始 ID、屏蔽等级
	d := func(p, text string) string { return `<d p="` + p + `">` + text + `</d>` }
	want := func(text string) []danmaku.Danmaku {
		return []danmaku.Danmaku{{Platform: danmaku.PlatformBilibili, SourceID: "7", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0x123456, Text: text}}
	}
	text := func(s string) string { return d("1.50000,1,25,1193046,1700000000,0,abcdef12,7,10", s) }
	tests := []struct {
		name string
		ds   []string
		want []danmaku.Danmaku
	}{
		{
			name: "时间从秒换算成毫秒并四舍五入，第 8 项为原始 ID，超过 2^53 时原样保留",
			ds: []string{
				d("0.00000,1,25,16777215,1700000000,0,abcdef12,1,10", "开头"),
				d("95.23400,4,25,0,1700000000,0,abcdef12,38749444289069063,10", "底部"),
				d("12.3456,5,25,65280,1700000000,0,abcdef12,2213969828606745088,5", "顶部"),
			},
			want: []danmaku.Danmaku{
				{Platform: danmaku.PlatformBilibili, SourceID: "1", TimeMs: 0, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "开头"},
				{Platform: danmaku.PlatformBilibili, SourceID: "38749444289069063", TimeMs: 95234, Mode: danmaku.ModeBottom, Color: 0, Text: "底部"},
				{Platform: danmaku.PlatformBilibili, SourceID: "2213969828606745088", TimeMs: 12346, Mode: danmaku.ModeTop, Color: 0x00FF00, Text: "顶部"},
			},
		},
		{
			name: "模式 1、2、3 合并为滚动，6 原样保留，7、8、9 和其他取值丢弃",
			ds: []string{
				d("1,2,25,0,0,0,x,1,10", "a"), d("1,3,25,0,0,0,x,2,10", "b"), d("1,6,25,0,0,0,x,3,10", "c"),
				d("1,7,25,0,0,0,x,4,10", "高级"), d("1,8,25,0,0,0,x,5,10", "代码"), d("1,9,25,0,0,0,x,6,10", "BAS"),
				d("1,0,25,0,0,0,x,7,10", "零"), d("1,-1,25,0,0,0,x,8,10", "负数"),
			},
			want: []danmaku.Danmaku{
				{Platform: danmaku.PlatformBilibili, SourceID: "1", TimeMs: 1000, Mode: danmaku.ModeScroll, Text: "a"},
				{Platform: danmaku.PlatformBilibili, SourceID: "2", TimeMs: 1000, Mode: danmaku.ModeScroll, Text: "b"},
				{Platform: danmaku.PlatformBilibili, SourceID: "3", TimeMs: 1000, Mode: danmaku.ModeReverse, Text: "c"},
			},
		},
		{
			name: "颜色只取低 24 位",
			ds:   []string{d("1.5,1,25,4294967295,0,0,x,7,10", "a")},
			want: []danmaku.Danmaku{{Platform: danmaku.PlatformBilibili, SourceID: "7", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "a"}},
		},
		{
			name: "特殊正文：emoji、实体转义、字符引用、换行",
			ds: []string{
				text("😀🎉"),
				text("&amp;&lt;&gt;&quot;&apos;"),
				text("&#34;&#39;&#x26;"),
				text("第一行\n第二行"),
				text("第一行&#xA;第二行"),
			},
			want: slices.Concat(want("😀🎉"), want(`&<>"'`), want(`"'&`), want("第一行\n第二行"), want("第一行\n第二行")),
		},
		{
			name: "XML 不允许的字符也能解析并被去掉：非法 UTF-8 字节、NUL、控制字符、U+FFFE 与 U+FFFF；制表、换行、回车保留",
			ds: []string{
				text("a\xffb"), text("a&#0;b\x00c"),
				text("a\x01b\x08c\x0Bd\x0Ce\x0Ef\x1Fg"), text("a&#8;b&#x1F;c"), text("a￾b￿c&#xFFFE;d&#xFFFF;e"),
				text("a\tb\nc\rd&#9;e&#xA;f&#xD;g"),
			},
			want: slices.Concat(
				want("ab"), want("a�bc"),
				want("abcdefg"), want("abc"), want("abcde"),
				want("a\tb\nc\rd\te\nf\rg"),
			),
		},
		{
			name: "去掉 XML 不允许的字符后正文为空、或只剩空白的丢弃",
			ds:   []string{text("\x01\x08"), text("&#x1F;&#xFFFF;"), text(" \x0B\t\x0C\n"), text("留下")},
			want: want("留下"),
		},
		{
			name: "格式不对的单条丢弃，不影响其他弹幕",
			ds: []string{
				d("1.5,1,25,1193046,1700000000,0,abcdef12", "少一项"),
				d("abc,1,25,1193046,1700000000,0,abcdef12,7,10", "时间不是数"),
				d("NaN,1,25,1193046,1700000000,0,abcdef12,7,10", "时间是 NaN"),
				d("1e10,1,25,1193046,1700000000,0,abcdef12,7,10", "时间超出 int32"),
				d("1.5,x,25,1193046,1700000000,0,abcdef12,7,10", "模式不是数"),
				d("1.5,1,25,-1,1700000000,0,abcdef12,7,10", "颜色为负"),
				d("1.5,1,25,1193046,1700000000,0,abcdef12,abc,10", "ID 不是数"),
				d("1.5,1,25,1193046,1700000000,0,abcdef12,0,10", "ID 为 0"),
				`<d p="1.5,1,25,1193046,1700000000,0,abcdef12,7,10"/>`,
				`<d p='1.5,1,25,1193046,1700000000,0,abcdef12,7,10'>单引号认不出</d>`,
				`<d data-p="1.5,1,25,1193046,1700000000,0,abcdef12,7,10">不是 p 属性</d>`,
				text(" \t\n　"),
				text("留下"),
			},
			want: want("留下"),
		},
		{
			name: "p 之外还有别的属性，顺序不限；属性值也反转义",
			ds: []string{
				`<d id="1" p="1.50000,1,25,1193046,1700000000,0,abcdef12,7,10" user="x">p 在中间</d>`,
				`<d p="1.50000,1,25,1193046,1700000000,0,abcdef12,7,10"	pos="9">p 在前面</d>`,
				"<d\tid=\"1\"\np=\"1.50000,1,25,1193046,1700000000,0,abcdef12,7,10\">换行分隔</d>",
				`<d p="1.50000,1,25,1193046,1700000000,0,abcdef12,&#55;,10">字符引用</d>`,
			},
			want: slices.Concat(want("p 在中间"), want("p 在前面"), want("换行分隔"), want("字符引用")),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode(doc(tt.ds...), danmaku.PlatformBilibili)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Decode() (-want +got):\n%s", diff)
			}
		})
	}

	t.Run("传入 PlatformNone 时产出无平台弹幕", func(t *testing.T) {
		got, err := Decode(doc(text("上传文件")), danmaku.PlatformNone)
		if err != nil {
			t.Fatal(err)
		}
		wantNone := []danmaku.Danmaku{{Platform: danmaku.PlatformNone, SourceID: "7", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0x123456, Text: "上传文件"}}
		if diff := cmp.Diff(wantNone, got); diff != "" {
			t.Errorf("Decode(PlatformNone) (-want +got):\n%s", diff)
		}
	})
}

// TestDecodeErrors 文档不完整、或有 <d> 却一条都认不出时整份报错；没有弹幕的文档解出 0 条。
func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name    string
		doc     []byte
		wantErr bool
	}{
		{"没有弹幕", doc(), false},
		{"带 BOM、结尾有空白", append([]byte("\ufeff"), append(doc(`<d p="1,1,25,0,0,0,x,7,10">a</d>`), "\r\n"...)...), false},
		{"</i> 之后附了注释", append(doc(`<d p="1,1,25,0,0,0,x,7,10">a</d>`), "\n<!--凑够1KB-->\n\n<!--好像还不够啊-->\n"...), false},
		{"没有以 </i> 结尾：被截断", doc(`<d p="1,1,25,0,0,0,x,7,10">a</d>`)[:80], true},
		{"有 <d> 却一条都认不出", doc(`<d p='1,1,25,0,0,0,x,7,10'>单引号</d>`), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Decode(tt.doc, danmaku.PlatformBilibili); (err != nil) != tt.wantErr {
				t.Errorf("Decode() err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestEncode 编码再解码得到同样的弹幕：各模式、颜色、毫秒时间、原始 ID，正文里要转义的字符。
func TestEncode(t *testing.T) {
	tests := []struct {
		name  string
		items []danmaku.Danmaku
	}{
		{"没有弹幕", nil},
		{
			"各模式、颜色、毫秒时间、超过 2^53 与最大 int64 原始 ID",
			[]danmaku.Danmaku{
				{Platform: danmaku.PlatformBilibili, SourceID: "1", TimeMs: 0, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "开头"},
				{Platform: danmaku.PlatformBilibili, SourceID: "2", TimeMs: 1, Mode: danmaku.ModeBottom, Color: 0, Text: "底部"},
				{Platform: danmaku.PlatformBilibili, SourceID: "3", TimeMs: 95234, Mode: danmaku.ModeTop, Color: 0x00FF00, Text: "顶部"},
				{Platform: danmaku.PlatformBilibili, SourceID: "2213969828606745088", TimeMs: 1500999, Mode: danmaku.ModeReverse, Color: 0x123456, Text: "逆向"},
				{Platform: danmaku.PlatformBilibili, SourceID: strconv.FormatInt(math.MaxInt64, 10), TimeMs: 2000, Mode: danmaku.ModeScroll, Text: "max"},
			},
		},
		{
			"正文里要转义的字符、emoji、换行",
			[]danmaku.Danmaku{
				{Platform: danmaku.PlatformBilibili, SourceID: "7", TimeMs: 1500, Mode: danmaku.ModeScroll, Text: `&amp; <d p="1"> '单引号' & < > "`},
				{Platform: danmaku.PlatformBilibili, SourceID: "8", TimeMs: 1500, Mode: danmaku.ModeScroll, Text: "😀🎉"},
				{Platform: danmaku.PlatformBilibili, SourceID: "9", TimeMs: 1500, Mode: danmaku.ModeScroll, Text: "第一行\n第二行"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			if err := Encode(&b, tt.items); err != nil {
				t.Fatal(err)
			}
			got, err := Decode([]byte(b.String()), danmaku.PlatformBilibili)
			if err != nil {
				t.Fatalf("Decode(%s): %v", b.String(), err)
			}
			if diff := cmp.Diff(tt.items, got); diff != "" {
				t.Errorf("Decode(Encode()) (-want +got):\n%s\nXML: %s", diff, b.String())
			}
		})
	}
}

func TestEncodeSourceIDHash(t *testing.T) {
	expectedHash := func(p danmaku.Platform, sourceID string) string {
		h := sha256.New()
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write([]byte(sourceID))
		sum := h.Sum(nil)
		v := binary.BigEndian.Uint64(sum[:8]) & ((1 << 63) - 1)
		if v == 0 {
			v = 1
		}
		return strconv.FormatUint(v, 10)
	}

	t.Run("规范正 int64 原样写出，非规范或非正整数按平台加内容哈希写出", func(t *testing.T) {
		cases := []struct {
			name     string
			platform danmaku.Platform
			sourceID string
			wantRaw  bool
		}{
			{"正整数", danmaku.PlatformBilibili, "12345", true},
			{"无平台正整数", danmaku.PlatformNone, "12345", true},
			{"最大 int64", danmaku.PlatformNone, "9223372036854775807", true},
			{"前导零", danmaku.PlatformBilibili, "0123", false},
			{"正号前缀", danmaku.PlatformBilibili, "+123", false},
			{"零", danmaku.PlatformBilibili, "0", false},
			{"负数", danmaku.PlatformBilibili, "-42", false},
			{"溢出 int64", danmaku.PlatformBilibili, "9223372036854775808", false},
			{"指纹字符串", danmaku.PlatformNone, "fp:deadbeef", false},
			{"任意字符串", "acfun", "abc-123", false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				item := danmaku.Danmaku{Platform: tc.platform, SourceID: tc.sourceID, TimeMs: 1000, Mode: danmaku.ModeScroll, Text: "hi"}
				var b strings.Builder
				if err := Encode(&b, []danmaku.Danmaku{item}); err != nil {
					t.Fatal(err)
				}
				decoded, err := Decode([]byte(b.String()), tc.platform)
				if err != nil {
					t.Fatalf("Decode() err = %v\nXML: %s", err, b.String())
				}
				if len(decoded) != 1 {
					t.Fatalf("len(decoded) = %d, want 1", len(decoded))
				}
				wantID := tc.sourceID
				if !tc.wantRaw {
					wantID = expectedHash(tc.platform, tc.sourceID)
				}
				if decoded[0].SourceID != wantID {
					t.Errorf("encoded dmid = %q, want %q", decoded[0].SourceID, wantID)
				}
				v, err := strconv.ParseInt(decoded[0].SourceID, 10, 64)
				if err != nil || v <= 0 {
					t.Errorf("encoded dmid %q is not a positive int64", decoded[0].SourceID)
				}
			})
		}
	})

	t.Run("跨平台同非整数 SourceID 哈希不同", func(t *testing.T) {
		id1 := exportDMID(danmaku.PlatformNone, "fp:same")
		id2 := exportDMID(danmaku.PlatformBilibili, "fp:same")
		id3 := exportDMID("niconico", "fp:same")
		if id1 == id2 || id1 == id3 || id2 == id3 {
			t.Errorf("expected distinct hashes across platforms, got %q, %q, %q", id1, id2, id3)
		}
	})
}
