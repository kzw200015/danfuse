package apitest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/testenv"
)

// fakeAdapter apitest 共用的假源适配器，同时实现单集链接与合集能力：
//   - 单集链接 "fake/<名字>" → ref {"name":"<名字>"}；Fetch 对 gone 返回 NotFound、对 down 返回 Upstream，其余返回两条弹幕。
//   - 合集链接 "<listPrefix><名字>"（默认 "fakelist/"）→ 候选 {"list":"<名字>"}；ListCollection 对 gone 返回 NotFound、对 down 返回 Upstream。
//   - gate 不为 nil 时，ListCollection 先从 gate 收到一次放行才继续，用于把后台补建停住。
//   - emptyURL 为 true 时，DescribeCollection 返回空网页链接。
type fakeAdapter struct {
	id         string
	listPrefix string
	gate       chan struct{}
	emptyURL   bool
}

var (
	_ source.LinkResolver      = (*fakeAdapter)(nil)
	_ source.CollectionAdapter = (*fakeAdapter)(nil)
)

type fakeRef struct {
	Name string `json:"name"`
}

type fakeListRef struct {
	List string `json:"list"`
}

func (a fakeAdapter) ID() string {
	if a.id != "" {
		return a.id
	}
	return "fake"
}

func (fakeAdapter) Name() string { return "假源" }

func (fakeAdapter) Describe(ref source.Ref) (source.Display, error) {
	var r fakeRef
	err := json.Unmarshal(ref, &r)
	return source.Display{URL: "https://fake.test/" + r.Name, Label: "假弹幕源 " + r.Name}, err
}

func (fakeAdapter) EncodeTarget(ref source.Ref) (string, error) {
	return testenv.EncodeFakeTarget(ref)
}

func (fakeAdapter) ResolveTarget(target string) (source.Ref, error) {
	return testenv.ResolveFakeTarget(target)
}

func (fakeAdapter) ParseLink(_ context.Context, link string) (source.Ref, error) {
	name, ok := strings.CutPrefix(link, "fake/")
	if !ok {
		return nil, source.ErrUnrecognized
	}
	return json.Marshal(fakeRef{Name: name})
}

func (fakeAdapter) Fetch(_ context.Context, ref source.Ref) (source.Fetched, error) {
	var r fakeRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Fetched{}, err
	}
	switch r.Name {
	case "gone":
		return source.Fetched{}, &source.Error{Kind: source.NotFound, Message: "视频不存在、已删除或不可见"}
	case "down":
		return source.Fetched{}, &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: errors.New("HTTP 503")}
	}
	return source.Fetched{Title: "弹幕源 " + r.Name, Duration: new(1418), Danmaku: []danmaku.Danmaku{
		{SourceID: "1", TimeMs: 0, Mode: danmaku.ModeScroll, Text: "前排"},
		{SourceID: "2", TimeMs: 1500, Mode: danmaku.ModeTop, Color: 0xFFFFFF, Text: "来了"},
	}}, nil
}

func (a fakeAdapter) ParseCollectionLink(_ context.Context, link string) ([]source.CollectionCandidate, error) {
	prefix := a.listPrefix
	if prefix == "" {
		prefix = "fakelist/"
	}
	name, ok := strings.CutPrefix(link, prefix)
	if !ok {
		return nil, source.ErrUnrecognized
	}
	ref, err := json.Marshal(fakeListRef{List: name})
	return []source.CollectionCandidate{{Kind: "list", Ref: ref}}, err
}

func (a *fakeAdapter) ListCollection(ctx context.Context, ref source.CollectionRef) (source.Collection, error) {
	if a.gate != nil {
		select {
		case <-a.gate:
		case <-ctx.Done():
			return source.Collection{}, testenv.UpstreamErr(ctx)
		}
	}
	var r fakeListRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Collection{}, err
	}
	switch r.List {
	case "gone":
		return source.Collection{}, &source.Error{Kind: source.NotFound, Message: "合集不存在或已删除"}
	case "down":
		return source.Collection{}, &source.Error{Kind: source.Upstream, Message: "B 站接口异常"}
	}
	item := func(name string) source.Ref { return source.Ref(`{"name":"` + r.List + name + `"}`) }
	return source.Collection{Title: "合集 " + r.List, Items: []source.CollectionItem{
		{Ref: item("1"), Number: 1, Label: r.List + "1"},
		{Ref: item("2"), Number: 2, Label: r.List + "2"},
		{Ref: item("sp"), Unmatched: "集号「SP」不是整数", Label: r.List + "sp"},
	}}, nil
}

func (a fakeAdapter) DescribeCollection(ref source.CollectionRef) (source.Display, error) {
	var r fakeListRef
	err := json.Unmarshal(ref, &r)
	if a.emptyURL {
		return source.Display{URL: "", Label: "无网页合集 " + r.List}, err
	}
	return source.Display{URL: "https://fake.test/list/" + r.List, Label: "假合集 " + r.List}, err
}
