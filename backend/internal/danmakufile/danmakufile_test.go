package danmakufile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

// xmlFile 一份 B 站导出的 XML 弹幕文件，头部与旧版导出的相同。
func xmlFile(ds ...string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?><i><chatserver>chat.bilibili.com</chatserver><chatid>934042</chatid>` +
		`<mission>0</mission><maxlimit>3000</maxlimit><source>k-v</source>` + strings.Join(ds, "\n") + `</i>`)
}

func TestExtensions(t *testing.T) {
	got := Extensions()
	if diff := cmp.Diff([]string{".xml", ".json"}, got); diff != "" {
		t.Fatalf("Extensions() (-want +got):\n%s", diff)
	}
	// 返回切片副本，修改不影响后续调用
	got[0] = ".mutated"
	if diff := cmp.Diff([]string{".xml", ".json"}, Extensions()); diff != "" {
		t.Errorf("Extensions() mutated internal slice (-want +got):\n%s", diff)
	}
}

func TestDandanJSONFormat(t *testing.T) {
	raw := []byte(`{
		"count": 3,
		"comments": [
			{"cid": 1001, "p": "12.5,1,16777215,[BiliBili]u1", "m": "前排打卡"},
			{"cid": "non-int-cid", "p": "20.25,5,16711680,[Gamer]u2", "m": "高能预警"},
			{"cid": 1002, "p": "20.25,5,16711680,[Gamer]u3", "m": "高能预警"},
			{"cid": 1003, "p": "-1,1,16777215,u4", "m": "负时间忽略"},
			{"cid": 1004, "p": "5,1,16777215,u5", "m": "   "}
		]
	}`)
	items, err := Parse("ep01.json", raw)
	if err != nil {
		t.Fatalf("Parse(ep01.json) err = %v", err)
	}
	var fp danmaku.Fingerprinter
	want := []danmaku.Danmaku{
		{Platform: danmaku.PlatformNone, SourceID: fp.Next(12500, danmaku.ModeScroll, 0xFFFFFF, "前排打卡"), TimeMs: 12500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "前排打卡"},
		{Platform: danmaku.PlatformNone, SourceID: fp.Next(20250, danmaku.ModeTop, 0xFF0000, "高能预警"), TimeMs: 20250, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "高能预警"},
		{Platform: danmaku.PlatformNone, SourceID: fp.Next(20250, danmaku.ModeTop, 0xFF0000, "高能预警"), TimeMs: 20250, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "高能预警"},
	}
	if diff := cmp.Diff(want, items); diff != "" {
		t.Errorf("Parse(ep01.json) (-want +got):\n%s", diff)
	}
	// 错扩展名与无扩展名回退探测仍可识别弹弹play JSON
	for _, name := range []string{"ep01.xml", "renamed.txt", "noext"} {
		got, err := Parse(name, raw)
		if err != nil || len(got) != 3 {
			t.Errorf("Parse(%q) = (%d items, %v), want 3 items", name, len(got), err)
		}
	}
	// 非弹弹play JSON 应明确拒绝
	if _, err := Parse("other.json", []byte(`{"foo":"bar"}`)); err == nil {
		t.Errorf("expected error for non-dandanplay json")
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		data    []byte
		want    []danmaku.Danmaku
		wantErr bool
	}{
		{
			name: "B 站 XML：原始 ID 取 dmid",
			file: "1.xml",
			data: xmlFile(
				`<d p="221.719,1,25,16777215,1373250214,0,d9df08a7,251930361">这声音。。。</d>`,
				`<d p="385.734,5,25,16711680,1373250271,0,3ae9ab45,251930634">噗—</d>`,
			),
			want: []danmaku.Danmaku{
				{Platform: danmaku.PlatformNone, SourceID: "251930361", TimeMs: 221719, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "这声音。。。"},
				{Platform: danmaku.PlatformNone, SourceID: "251930634", TimeMs: 385734, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "噗—"},
			},
		},
		{
			name: "错扩展名 .json 存放 B 站 XML 时回退探测成功",
			file: "wrong.json",
			data: xmlFile(`<d p="1.5,1,25,16777215,0,0,x,7">hi</d>`),
			want: []danmaku.Danmaku{
				{Platform: danmaku.PlatformNone, SourceID: "7", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "hi"},
			},
		},
		// BOM、</i> 之后的注释等文档格式的细节在 bilifmt 测
		{name: "没有弹幕", file: "1.xml", data: xmlFile(), want: nil},
		{name: "少了最后的 >", file: "1.xml", data: bytes.TrimSuffix(xmlFile(`<d p="1.5,1,25,0,0,0,x,7">a</d>`), []byte(">")), wantErr: true},
		{name: "HTML", file: "1.xml", data: []byte("<html><body>来自新世界的B站历史弹幕</body></html>"), wantErr: true},
		{name: "非弹弹play JSON", file: "1.xml", data: []byte(`[{"c":"0,16777215,1,25,4d0568ac,1389087514","m":"QAQ"}]`), wantErr: true},
		{name: "不是 B 站的 XML", file: "1.xml", data: []byte(`<?xml version="1.0"?><root><item>x</item></root>`), wantErr: true},
		{name: "空文件", file: "番剧/02/空.xml", data: nil, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.file, tt.data)
			if tt.wantErr {
				if got != nil {
					t.Errorf("Parse() = %v, want nil on error", got)
				}
				fileErr, ok := errors.AsType[*Error](err)
				if !ok || !strings.Contains(fileErr.Message, "「"+tt.file+"」") || !strings.Contains(fileErr.Message, ".xml、.json") {
					t.Errorf("Parse() err = %v, want *Error 提到文件名和支持扩展名", err)
				}
				if fileErr.Err == nil {
					t.Errorf("Parse() fileErr.Err = nil, want underlying error for logs")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Parse() (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseRealBilibiliSample(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "source", "bilibili", "testdata", "xml-238468651.xml"))
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	for _, name := range []string{"sample.xml", "renamed.txt", "noext"} {
		t.Run(name, func(t *testing.T) {
			got, err := Parse(name, raw)
			if err != nil {
				t.Fatalf("Parse(%q): %v", name, err)
			}
			if len(got) != 36 {
				t.Fatalf("len(got) = %d, want 36", len(got))
			}
			for i, d := range got {
				if d.Platform != danmaku.PlatformNone {
					t.Errorf("got[%d].Platform = %q, want PlatformNone", i, d.Platform)
				}
			}
			if got[0].SourceID != "38749444289069063" || got[0].Text != "😀🎉 emoji" {
				t.Errorf("got[0] = %+v", got[0])
			}
		})
	}
}

func TestParseAll(t *testing.T) {
	rawXML := xmlFile(`<d p="1.5,1,25,16777215,0,0,x,7">hi</d>`)
	rawJSON := []byte(`{"comments":[{"cid":88,"p":"0.5,5,65280,u1","m":"ok"}]}`)
	got, err := ParseAll([]File{
		{Name: "星海旅人/01/a.xml", Data: rawXML},
		{Name: "星海旅人/02/b.json", Data: rawJSON},
	})
	if err != nil {
		t.Fatalf("ParseAll: %v", err)
	}
	want := []ParsedFile{
		{
			Name:    "a.xml",
			Data:    rawXML,
			Sum:     sha256.Sum256(rawXML),
			Danmaku: []danmaku.Danmaku{{Platform: danmaku.PlatformNone, SourceID: "7", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "hi"}},
		},
		{
			Name:    "b.json",
			Data:    rawJSON,
			Sum:     sha256.Sum256(rawJSON),
			Danmaku: []danmaku.Danmaku{{Platform: danmaku.PlatformNone, SourceID: danmaku.Fingerprint(500, danmaku.ModeTop, 0x00FF00, "ok", 0), TimeMs: 500, Mode: danmaku.ModeTop, Color: 0x00FF00, Text: "ok"}},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ParseAll() (-want +got):\n%s", diff)
	}

	_, err = ParseAll([]File{{Name: "星海旅人/02/坏.xml", Data: []byte("<i><d")}})
	fileErr, ok := errors.AsType[*Error](err)
	if !ok || !strings.Contains(fileErr.Message, "「星海旅人/02/坏.xml」") {
		t.Errorf("ParseAll(bad) err = %v, want *Error 保留相对路径", err)
	}
}

func TestTitle(t *testing.T) {
	tests := []struct{ name, want string }{
		{"20130709.xml", "20130709"},
		{"dir/20130709.xml", "20130709"},
		{"1-「最棒的也是最烂的律师，爱和法律都说谎？！」.xml", "1-「最棒的也是最烂的律师，爱和法律都说谎？！」"},
		{"av339145-  01.xml", "av339145-  01"},
		{"没有扩展名", "没有扩展名"},
		{".xml", ".xml"},
		{" .xml", " .xml"},
	}
	for _, tt := range tests {
		if got := Title(tt.name); got != tt.want {
			t.Errorf("Title(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestSupportsExtension(t *testing.T) {
	for _, tt := range []struct {
		name string
		want bool
	}{
		{"a.xml", true},
		{"dir/sub/A.XML", true},
		{"ep01.json", true},
		{"a.txt", false},
		{"noext", false},
		{".xml", false},
		{"dir/.xml", false},
	} {
		if got := SupportsExtension(tt.name); got != tt.want {
			t.Errorf("SupportsExtension(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
