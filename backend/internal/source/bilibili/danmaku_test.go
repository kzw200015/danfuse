package bilibili

import (
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

// TestDecodeSegment 字段映射与未知字段的跳过。每个用例一段，里面是构造的 DanmakuElem。
func TestDecodeSegment(t *testing.T) {
	text := func(s string) elem { return elem{id: 1, progress: 1500, mode: 1, color: 0x123456, content: s} }
	want := func(s string) []danmaku.Danmaku {
		return []danmaku.Danmaku{{Platform: danmaku.PlatformBilibili, SourceID: "1", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0x123456, Text: s}}
	}
	// unknown 实测出现过的 proto 未定义字段（15/20/26 等）和各种类型的未知字段
	var unknown []byte
	unknown = protowire.AppendTag(unknown, 15, protowire.VarintType)
	unknown = protowire.AppendVarint(unknown, 3)
	unknown = protowire.AppendTag(unknown, 20, protowire.BytesType)
	unknown = protowire.AppendString(unknown, "0")
	unknown = protowire.AppendTag(unknown, 26, protowire.VarintType)
	unknown = protowire.AppendVarint(unknown, 279786)
	unknown = protowire.AppendTag(unknown, 99, protowire.Fixed64Type)
	unknown = protowire.AppendFixed64(unknown, 7)
	unknown = protowire.AppendTag(unknown, 98, protowire.Fixed32Type)
	unknown = protowire.AppendFixed32(unknown, 7)
	unknown = protowire.AppendTag(unknown, 97, protowire.StartGroupType)
	unknown = protowire.AppendTag(unknown, 1, protowire.VarintType)
	unknown = protowire.AppendVarint(unknown, 1)
	unknown = protowire.AppendTag(unknown, 97, protowire.EndGroupType)
	// known 已知的其他字段：fontsize、midHash、ctime、weight、pool、idStr、attr
	var known []byte
	for _, f := range []struct {
		num protowire.Number
		v   any
	}{{4, 25}, {6, "abcdef12"}, {8, 1700000000}, {9, 10}, {11, 1}, {12, "1"}, {13, 4}} {
		switch v := f.v.(type) {
		case int:
			known = protowire.AppendTag(known, f.num, protowire.VarintType)
			known = protowire.AppendVarint(known, uint64(v))
		case string:
			known = protowire.AppendTag(known, f.num, protowire.BytesType)
			known = protowire.AppendString(known, v)
		}
	}
	// wrongType 已知字段号却是别的类型，当作未知字段跳过
	var wrongType []byte
	wrongType = protowire.AppendTag(wrongType, elemColor, protowire.BytesType)
	wrongType = protowire.AppendString(wrongType, "red")
	wrongType = protowire.AppendTag(wrongType, elemContent, protowire.VarintType)
	wrongType = protowire.AppendVarint(wrongType, 1)

	tests := []struct {
		name  string
		elems []elem
		want  []danmaku.Danmaku
	}{
		{
			name: "模式 1、2、3 合并为滚动，4、5、6 原样保留",
			elems: []elem{
				{id: 1, mode: 1, content: "a"},
				{id: 2, mode: 2, content: "b"},
				{id: 3, mode: 3, content: "c"},
				{id: 4, mode: 4, content: "d"},
				{id: 5, mode: 5, content: "e"},
				{id: 6, mode: 6, content: "f"},
			},
			want: []danmaku.Danmaku{
				{Platform: danmaku.PlatformBilibili, SourceID: "1", Mode: 1, Text: "a"},
				{Platform: danmaku.PlatformBilibili, SourceID: "2", Mode: 1, Text: "b"},
				{Platform: danmaku.PlatformBilibili, SourceID: "3", Mode: 1, Text: "c"},
				{Platform: danmaku.PlatformBilibili, SourceID: "4", Mode: 4, Text: "d"},
				{Platform: danmaku.PlatformBilibili, SourceID: "5", Mode: 5, Text: "e"},
				{Platform: danmaku.PlatformBilibili, SourceID: "6", Mode: 6, Text: "f"},
			},
		},
		{
			name: "模式 7、8、9 和其他取值丢弃",
			elems: []elem{
				{id: 7, mode: 7, content: "高级"},
				{id: 8, mode: 8, content: "代码"},
				{id: 9, mode: 9, content: "BAS"},
				{id: 10, content: "没有模式"},
				{id: 11, mode: 10, content: "未知模式"},
				{id: 12, mode: -1, content: "负数"},
			},
		},
		{
			name:  "颜色只取低 24 位，缺省为 0",
			elems: []elem{{id: 1, mode: 1, color: 0xFFFFFFFF, content: "a"}, {id: 2, mode: 1, color: 0x12345678, content: "b"}, {id: 3, mode: 1, content: "c"}},
			want:  []danmaku.Danmaku{{Platform: danmaku.PlatformBilibili, SourceID: "1", Mode: 1, Color: 0xFFFFFF, Text: "a"}, {Platform: danmaku.PlatformBilibili, SourceID: "2", Mode: 1, Color: 0x345678, Text: "b"}, {Platform: danmaku.PlatformBilibili, SourceID: "3", Mode: 1, Text: "c"}},
		},
		{
			name:  "时间缺省为 0，原始 ID 超过 2^53 时原样保留",
			elems: []elem{{id: 2213969828606745088, mode: 1, content: "a"}},
			want:  []danmaku.Danmaku{{Platform: danmaku.PlatformBilibili, SourceID: "2213969828606745088", Mode: 1, Text: "a"}},
		},
		{
			name:  "没有 ID 的丢弃",
			elems: []elem{{mode: 1, content: "a"}},
		},
		{
			// 正文的其余清洗规则与 XML 共用 bilifmt.NewDanmaku，在那里测
			name:  "正文是非法的 UTF-8 也不影响整段解码，非法字节被清洗",
			elems: []elem{text("ab\xffc\xe4\xb8d")},
			want:  want("abcd"),
		},
		{
			name:  "没有正文、去掉空白后为空的丢弃",
			elems: []elem{text(" \t\n　"), text("\xff\xfe"), {id: 2, mode: 1}},
		},
		{
			name:  "未知字段与用不到的已知字段被跳过",
			elems: []elem{{id: 1, progress: 1500, mode: 1, color: 0x123456, content: "a", extra: slices.Concat(known, unknown, wrongType)}},
			want:  want("a"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var elems [][]byte
			for _, e := range tt.elems {
				elems = append(elems, e.encode())
			}
			seg := segResponse(elems...)
			// 顶层的未知字段：实测出现的字段 4（bytes）、5（colorfulSrc），以及 state
			seg.body = protowire.AppendTag(seg.body, 4, protowire.BytesType)
			seg.body = protowire.AppendBytes(seg.body, []byte{0x08, 0x01})
			seg.body = protowire.AppendTag(seg.body, 2, protowire.VarintType)
			seg.body = protowire.AppendVarint(seg.body, 0)
			seg.body = protowire.AppendTag(seg.body, 5, protowire.BytesType)
			seg.body = protowire.AppendString(seg.body, "\x08\x01\x12\x02{}")

			fake := newFake(t, map[string][]response{
				testView:    {viewResponse(t, "视频", viewPage{Page: 1, CID: 101, Duration: 10})},
				"seg-101-1": {seg},
				"xml-101":   {emptyXML(t)},
			})
			got, err := fetch(t, fake.adapter(), "av170001")
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got.Danmaku); diff != "" {
				t.Errorf("Danmaku (-want +got):\n%s", diff)
			}
		})
	}
}

// TestDecodeXMLUncompressed 响应没有压缩时照样解析。
func TestDecodeXMLUncompressed(t *testing.T) {
	plain := xmlResponse(t, nil)
	plain.contentEncoding, plain.body = "", xmlDoc(`<d p="1.5,1,25,0,0,0,x,7,10">a</d>`)
	fake := newFake(t, map[string][]response{
		testView:    {viewResponse(t, "视频", viewPage{Page: 1, CID: 101, Duration: 10})},
		"seg-101-1": {segResponse()},
		"xml-101":   {plain},
	})

	got, err := fetch(t, fake.adapter(), "av170001")

	if err != nil || len(got.Danmaku) != 1 {
		t.Errorf("Fetch() = (%+v, %v), want 1 条", got.Danmaku, err)
	}
}

// TestFetchMergesXML protobuf 与 XML 按原始 ID 合并：两边都有的保留 protobuf 那条，XML 独有的接在后面；
// LogAttrs 记下 protobuf 条数、XML 条数和两者的交集。
func TestFetchMergesXML(t *testing.T) {
	fake := newFake(t, map[string][]response{
		testView: {viewResponse(t, "视频", viewPage{Page: 1, CID: 101, Duration: 400})},
		"seg-101-1": {segResponse(
			elem{id: 1, progress: 1000, mode: 1, content: "只在 protobuf"}.encode(),
			elem{id: 2, progress: 2000, mode: 4, color: 0xFF0000, content: "两边都有"}.encode(),
		)},
		"seg-101-2": {segResponse(elem{id: 3, progress: 361000, mode: 1, content: "第二段"}.encode())},
		"xml-101": {xmlResponse(t, xmlDoc(
			`<d p="5.00000,1,25,16777215,1700000000,0,x,4,10">只在 XML</d>`,
			`<d p="2.00000,4,25,16711680,1700000000,0,x,2,10">两边都有（XML）</d>`,
			`<d p="361.00000,1,25,16777215,1700000000,0,x,3,10">第二段（XML）</d>`,
			`<d p="1.00000,7,25,16777215,1700000000,0,x,1,10">高级弹幕不算</d>`,
			`<d p="6.00000,5,25,255,1700000000,0,x,5,10">也只在 XML</d>`,
		))},
	})

	got, err := fetch(t, fake.adapter(), "av170001")
	if err != nil {
		t.Fatal(err)
	}
	want := []danmaku.Danmaku{
		{Platform: danmaku.PlatformBilibili, SourceID: "1", TimeMs: 1000, Mode: danmaku.ModeScroll, Text: "只在 protobuf"},
		{Platform: danmaku.PlatformBilibili, SourceID: "2", TimeMs: 2000, Mode: danmaku.ModeBottom, Color: 0xFF0000, Text: "两边都有"},
		{Platform: danmaku.PlatformBilibili, SourceID: "3", TimeMs: 361000, Mode: danmaku.ModeScroll, Text: "第二段"},
		{Platform: danmaku.PlatformBilibili, SourceID: "4", TimeMs: 5000, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "只在 XML"},
		{Platform: danmaku.PlatformBilibili, SourceID: "5", TimeMs: 6000, Mode: danmaku.ModeTop, Color: 0x0000FF, Text: "也只在 XML"},
	}
	if diff := cmp.Diff(want, got.Danmaku); diff != "" {
		t.Errorf("Danmaku (-want +got):\n%s", diff)
	}
	wantAttrs := []slog.Attr{slog.Int64("cid", 101), slog.Int("protobuf", 3), slog.Int("xml", 4), slog.Int("overlap", 2)}
	if diff := cmp.Diff(wantAttrs, got.LogAttrs, cmp.Comparer(slog.Attr.Equal)); diff != "" {
		t.Errorf("LogAttrs (-want +got):\n%s", diff)
	}
}

// TestFetchXMLOnly 弹幕只在 XML 里时（例如池还没满的新视频，未登录时 protobuf 只给一部分）照样拉到。
func TestFetchXMLOnly(t *testing.T) {
	fake := newFake(t, map[string][]response{
		testView:    {viewResponse(t, "视频", viewPage{Page: 1, CID: 101, Duration: 10})},
		"seg-101-1": {{status: http.StatusNotModified}},
		"xml-101":   {xmlResponse(t, xmlDoc(`<d p="1.5,1,25,0,0,0,x,7,10">a</d>`))},
	})

	got, err := fetch(t, fake.adapter(), "av170001")

	if err != nil || len(got.Danmaku) != 1 {
		t.Errorf("Fetch() = (%+v, %v), want 1 条", got.Danmaku, err)
	}
}
