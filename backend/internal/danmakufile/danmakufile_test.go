package danmakufile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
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

type fakeFormat struct {
	name       string
	extensions []string
	parse      func(data []byte) ([]danmaku.Danmaku, error)
}

var _ Format = (*fakeFormat)(nil)

func (f *fakeFormat) Name() string         { return f.name }
func (f *fakeFormat) Extensions() []string { return f.extensions }
func (f *fakeFormat) Parse(data []byte) ([]danmaku.Danmaku, error) {
	return f.parse(data)
}

func TestExtensions(t *testing.T) {
	got := Extensions()
	if diff := cmp.Diff([]string{".xml", ".json"}, got); diff != "" {
		t.Fatalf("Extensions() (-want +got):\n%s", diff)
	}
	// 返回切片副本，修改不影响默认注册表
	got[0] = ".mutated"
	if diff := cmp.Diff([]string{".xml", ".json"}, Extensions()); diff != "" {
		t.Errorf("Extensions() mutated default registry (-want +got):\n%s", diff)
	}
}

func TestDandanJSONFormat(t *testing.T) {
	raw := []byte(`{
		"count": 3,
		"comments": [
			{"cid": 1001, "p": "12.5,1,16777215,[BiliBili]u1", "m": "前排打卡"},
			{"cid": 0, "p": "20.25,5,16711680,[Gamer]u2", "m": "高能预警"},
			{"cid": 0, "p": "20.25,5,16711680,[Gamer]u3", "m": "高能预警"},
			{"cid": 1002, "p": "-1,1,16777215,u4", "m": "负时间忽略"},
			{"cid": 1003, "p": "5,1,16777215,u5", "m": "   "}
		]
	}`)
	items, err := Parse("ep01.json", raw)
	if err != nil {
		t.Fatalf("Parse(ep01.json) err = %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("len(items) = %d, want 3: %+v", len(items), items)
	}
	for i, it := range items {
		if it.Platform != danmaku.PlatformNone {
			t.Errorf("items[%d].Platform = %q, want PlatformNone", i, it.Platform)
		}
	}
	if items[0].SourceID != "1001" || items[0].TimeMs != 12500 || items[0].Mode != danmaku.ModeScroll || items[0].Color != 0xFFFFFF {
		t.Errorf("items[0] = %+v", items[0])
	}
	if !strings.HasPrefix(items[1].SourceID, "fp:") || !strings.HasPrefix(items[2].SourceID, "fp:") || items[1].SourceID == items[2].SourceID {
		t.Errorf("无 cid 同批同位弹幕应生成不同确定性指纹：%q vs %q", items[1].SourceID, items[2].SourceID)
	}
	// 非弹弹play JSON 应明确拒绝
	if _, err := Parse("other.json", []byte(`{"foo":"bar"}`)); err == nil {
		t.Errorf("expected error for non-dandanplay json")
	}
}

func TestRegistryExtensions(t *testing.T) {
	t.Run("规范化、去重并保持首次出现顺序，返回切片副本", func(t *testing.T) {
		r := NewRegistry(
			&fakeFormat{
				name:       "f1",
				extensions: []string{"", "   ", " XML ", ".xml", "ass", " .ASS "},
			},
			&fakeFormat{
				name:       "f2",
				extensions: []string{".Ass", "json", "txt", ".JSON", "\t"},
			},
		)
		want := []string{".xml", ".ass", ".json", ".txt"}
		got := r.Extensions()
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("r.Extensions() (-want +got):\n%s", diff)
		}
		got[0] = ".broken"
		if diff := cmp.Diff(want, r.Extensions()); diff != "" {
			t.Errorf("r.Extensions() mutated internal slice (-want +got):\n%s", diff)
		}
	})

	t.Run("空注册表优雅返回非 nil 空切片与 *Error", func(t *testing.T) {
		r := NewRegistry()
		exts := r.Extensions()
		if exts == nil || len(exts) != 0 {
			t.Fatalf("r.Extensions() = %#v, want non-nil empty slice", exts)
		}
		got, err := r.Parse("dir/1.xml", xmlFile())
		if got != nil {
			t.Errorf("r.Parse() = %v, want nil", got)
		}
		fileErr, ok := errors.AsType[*Error](err)
		if !ok || !strings.Contains(fileErr.Message, "「dir/1.xml」") {
			t.Fatalf("r.Parse() err = %v, want *Error mentioning relative path", err)
		}
		if strings.Contains(fileErr.Message, "B 站的 XML") {
			t.Errorf("r.Parse() message = %q, should not hardcode Bilibili XML", fileErr.Message)
		}
	})
}

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		want    []danmaku.Danmaku
		wantErr bool
	}{
		{
			name: "B 站 XML：原始 ID 取 dmid",
			data: xmlFile(
				`<d p="221.719,1,25,16777215,1373250214,0,d9df08a7,251930361">这声音。。。</d>`,
				`<d p="385.734,5,25,16711680,1373250271,0,3ae9ab45,251930634">噗—</d>`,
			),
			want: []danmaku.Danmaku{
				{Platform: danmaku.PlatformNone, SourceID: "251930361", TimeMs: 221719, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "这声音。。。"},
				{Platform: danmaku.PlatformNone, SourceID: "251930634", TimeMs: 385734, Mode: danmaku.ModeTop, Color: 0xFF0000, Text: "噗—"},
			},
		},
		// BOM、</i> 之后的注释等文档格式的细节在 bilifmt 测
		{name: "没有弹幕", data: xmlFile(), want: nil},
		{name: "少了最后的 >", data: bytes.TrimSuffix(xmlFile(`<d p="1.5,1,25,0,0,0,x,7">a</d>`), []byte(">")), wantErr: true},
		{name: "HTML", data: []byte("<html><body>来自新世界的B站历史弹幕</body></html>"), wantErr: true},
		{name: "JSON", data: []byte(`[{"c":"0,16777215,1,25,4d0568ac,1389087514","m":"QAQ"}]`), wantErr: true},
		{name: "不是 B 站的 XML", data: []byte(`<?xml version="1.0"?><root><item>x</item></root>`), wantErr: true},
		{name: "空文件", data: nil, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse("1.xml", tt.data)
			if tt.wantErr {
				if got != nil {
					t.Errorf("Parse() = %v, want nil on error", got)
				}
				fileErr, ok := errors.AsType[*Error](err)
				if !ok || !strings.Contains(fileErr.Message, "「1.xml」") || !strings.Contains(fileErr.Message, ".xml") {
					t.Errorf("Parse() err = %v, want *Error 提到文件名和支持扩展名", err)
				}
				if strings.Contains(fileErr.Message, "B 站的 XML") {
					t.Errorf("Parse() message = %q, 不应硬编码 B 站的 XML", fileErr.Message)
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

func TestRegistryParseWithFakeFormat(t *testing.T) {
	fakeItem := danmaku.Danmaku{Platform: danmaku.PlatformNone, SourceID: "99", TimeMs: 1200, Mode: danmaku.ModeScroll, Color: 0x123456, Text: "fake"}

	t.Run("扩展名匹配优先于注册顺序，且按注册顺序试探", func(t *testing.T) {
		var calls []string
		xmlFmt := &fakeFormat{
			name:       "xml-like",
			extensions: []string{".xml"},
			parse: func(_ []byte) ([]danmaku.Danmaku, error) {
				calls = append(calls, "xml-like")
				return []danmaku.Danmaku{{SourceID: "1", Text: "from-xml"}}, nil
			},
		}
		fakeFmt := &fakeFormat{
			name:       "fake-fmt",
			extensions: []string{"FAKE", ".alt"},
			parse: func(_ []byte) ([]danmaku.Danmaku, error) {
				calls = append(calls, "fake-fmt")
				return []danmaku.Danmaku{fakeItem}, nil
			},
		}
		r := NewRegistry(xmlFmt, fakeFmt)

		got, err := r.Parse("dir/ep01.Fake", []byte("payload"))
		if err != nil {
			t.Fatalf("r.Parse: %v", err)
		}
		if diff := cmp.Diff([]string{"fake-fmt"}, calls); diff != "" {
			t.Errorf("probe order (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]danmaku.Danmaku{fakeItem}, got); diff != "" {
			t.Errorf("got (-want +got):\n%s", diff)
		}
	})

	t.Run("扩展名匹配失败后回退探测其余格式，错扩展名与无扩展名也按注册顺序回退", func(t *testing.T) {
		var calls []string
		xmlFmt := &fakeFormat{
			name:       "bilibili-xml",
			extensions: []string{".xml"},
			parse: func(data []byte) ([]danmaku.Danmaku, error) {
				calls = append(calls, "bilibili-xml")
				return biliXMLFormat{}.Parse(data)
			},
		}
		fakeFmt := &fakeFormat{
			name:       "fake-json",
			extensions: []string{".json"},
			parse: func(data []byte) ([]danmaku.Danmaku, error) {
				calls = append(calls, "fake-json")
				if bytes.HasPrefix(data, []byte("FAKE:")) {
					return []danmaku.Danmaku{fakeItem}, nil
				}
				return nil, errors.New("not fake-json")
			},
		}
		r := NewRegistry(xmlFmt, fakeFmt)

		// 1) 挂着 .xml 扩展名但实际是 fake-json 内容：先试 .xml 失败，再回退到 fake-json 成功
		calls = nil
		got, err := r.Parse("ep01.xml", []byte("FAKE:ok"))
		if err != nil {
			t.Fatalf("r.Parse(wrong ext): %v", err)
		}
		if diff := cmp.Diff([]string{"bilibili-xml", "fake-json"}, calls); diff != "" {
			t.Errorf("probe order on wrong ext (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]danmaku.Danmaku{fakeItem}, got); diff != "" {
			t.Errorf("got (-want +got):\n%s", diff)
		}

		// 2) 无扩展名的真实 XML：按注册顺序先试 bilibili-xml 命中
		calls = nil
		xmlData := xmlFile(`<d p="1.5,1,25,16777215,0,0,x,7">hi</d>`)
		got, err = r.Parse("noext", xmlData)
		if err != nil {
			t.Fatalf("r.Parse(noext xml): %v", err)
		}
		if diff := cmp.Diff([]string{"bilibili-xml"}, calls); diff != "" {
			t.Errorf("probe order on noext xml (-want +got):\n%s", diff)
		}
		if len(got) != 1 || got[0].Platform != danmaku.PlatformNone || got[0].SourceID != "7" {
			t.Errorf("got = %+v", got)
		}

		// 3) 未知扩展名 .txt 的 fake-json：按注册顺序逐个回退探测
		calls = nil
		got, err = r.Parse("renamed.txt", []byte("FAKE:ok"))
		if err != nil {
			t.Fatalf("r.Parse(.txt fake): %v", err)
		}
		if diff := cmp.Diff([]string{"bilibili-xml", "fake-json"}, calls); diff != "" {
			t.Errorf("probe order on .txt (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]danmaku.Danmaku{fakeItem}, got); diff != "" {
			t.Errorf("got (-want +got):\n%s", diff)
		}
	})

	t.Run("全部格式失败时不返回部分弹幕，报错保留相对路径并列出支持的扩展名", func(t *testing.T) {
		r := NewRegistry(
			biliXMLFormat{},
			&fakeFormat{
				name:       "partial-fail",
				extensions: []string{".ass"},
				parse: func(_ []byte) ([]danmaku.Danmaku, error) {
					return []danmaku.Danmaku{fakeItem}, errors.New("truncated")
				},
			},
		)
		got, err := r.Parse("番剧/02/坏.ass", []byte("corrupt"))
		if got != nil {
			t.Fatalf("Parse() returned partial danmaku %+v, want nil", got)
		}
		fileErr, ok := errors.AsType[*Error](err)
		if !ok {
			t.Fatalf("err = %T (%v), want *Error", err, err)
		}
		if !strings.Contains(fileErr.Message, "「番剧/02/坏.ass」") {
			t.Errorf("Message = %q, want relative path", fileErr.Message)
		}
		if !strings.Contains(fileErr.Message, ".xml、.ass") {
			t.Errorf("Message = %q, want supported extensions .xml、.ass", fileErr.Message)
		}
		if strings.Contains(fileErr.Message, "B 站的 XML") {
			t.Errorf("Message = %q, should not hardcode Bilibili XML", fileErr.Message)
		}
		if fileErr.Err == nil {
			t.Errorf("Err is nil, want underlying error for logs")
		}
	})
}

func TestParseAll(t *testing.T) {
	raw := xmlFile(`<d p="1.5,1,25,16777215,0,0,x,7">hi</d>`)
	got, err := ParseAll([]File{{Name: "星海旅人/01/a.xml", Data: raw}})
	if err != nil {
		t.Fatalf("ParseAll: %v", err)
	}
	want := []ParsedFile{{
		Name:    "a.xml",
		Data:    raw,
		Sum:     sha256.Sum256(raw),
		Danmaku: []danmaku.Danmaku{{Platform: danmaku.PlatformNone, SourceID: "7", TimeMs: 1500, Mode: danmaku.ModeScroll, Color: 0xFFFFFF, Text: "hi"}},
	}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ParseAll() (-want +got):\n%s", diff)
	}

	_, err = ParseAll([]File{{Name: "星海旅人/02/坏.xml", Data: []byte("<i><d")}})
	fileErr, ok := errors.AsType[*Error](err)
	if !ok || !strings.Contains(fileErr.Message, "「星海旅人/02/坏.xml」") {
		t.Errorf("ParseAll(bad) err = %v, want *Error 保留相对路径", err)
	}

	// 自定义注册表的 ParseAll：支持多格式混合且出错保留相对路径
	fakeItem := danmaku.Danmaku{Platform: danmaku.PlatformNone, SourceID: "88", TimeMs: 500, Mode: danmaku.ModeTop, Color: 0x00FF00, Text: "ok"}
	r := NewRegistry(biliXMLFormat{}, &fakeFormat{
		name:       "fake",
		extensions: []string{".fake"},
		parse: func(data []byte) ([]danmaku.Danmaku, error) {
			if string(data) == "good" {
				return []danmaku.Danmaku{fakeItem}, nil
			}
			return nil, errors.New("bad fake")
		},
	})
	if !slices.Equal(r.Extensions(), []string{".xml", ".fake"}) {
		t.Fatalf("r.Extensions() = %v", r.Extensions())
	}
	got, err = r.ParseAll([]File{
		{Name: "剧/01/a.xml", Data: raw},
		{Name: "剧/02/b.fake", Data: []byte("good")},
	})
	if err != nil {
		t.Fatalf("r.ParseAll: %v", err)
	}
	if len(got) != 2 || got[0].Name != "a.xml" || got[1].Name != "b.fake" || got[1].Danmaku[0] != fakeItem {
		t.Errorf("r.ParseAll() = %+v", got)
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

func TestRegistryParseStripsPlatform(t *testing.T) {
	r := NewRegistry(&fakeFormat{
		name:       "leaky",
		extensions: []string{".json"},
		parse: func(_ []byte) ([]danmaku.Danmaku, error) {
			return []danmaku.Danmaku{{Platform: danmaku.PlatformBilibili, SourceID: "1", Text: "hi"}}, nil
		},
	})
	got, err := r.Parse("a.json", []byte("{}"))
	if err != nil {
		t.Fatalf("r.Parse: %v", err)
	}
	if len(got) != 1 || got[0].Platform != danmaku.PlatformNone {
		t.Fatalf("Platform not cleared: %+v", got)
	}
}
