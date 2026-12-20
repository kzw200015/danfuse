package source

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// fakeAdapter 只实现最小核心 Adapter，不支持链接解析或合集。
type fakeAdapter struct {
	id   string
	name string
}

var _ Adapter = (*fakeAdapter)(nil)

func (a *fakeAdapter) ID() string { return a.id }
func (a *fakeAdapter) Name() string {
	if a.name != "" {
		return a.name
	}
	return a.id
}

func (a *fakeAdapter) Describe(Ref) (Display, error) {
	return Display{}, nil
}

func (a *fakeAdapter) Fetch(context.Context, Ref) (Fetched, error) {
	return Fetched{}, nil
}

// fakeAuthAdapter 额外实现 AuthReporter 的最小适配器。
type fakeAuthAdapter struct {
	fakeAdapter
	auth *AuthStatus
}

var (
	_ Adapter      = (*fakeAuthAdapter)(nil)
	_ AuthReporter = (*fakeAuthAdapter)(nil)
)

func (a *fakeAuthAdapter) AuthStatus() *AuthStatus { return a.auth }

// fakeLinkOnly 仅实现 LinkResolver（不实现 CollectionAdapter）。
type fakeLinkOnly struct {
	fakeAdapter
	prefix string
	asked  int
}

var _ LinkResolver = (*fakeLinkOnly)(nil)

func newFakeLinkOnly(id string) *fakeLinkOnly {
	l := &fakeLinkOnly{prefix: id + ":"}
	l.id = id
	return l
}

func (l *fakeLinkOnly) ParseLink(_ context.Context, link string) (Ref, error) {
	ref, err := parseFakePrefixed(&l.asked, l.prefix, link)
	if err != nil {
		return nil, err
	}
	return Ref(ref), nil
}

// fakeLinker 同时实现 LinkResolver 和 CollectionAdapter。
type fakeLinker struct {
	fakeAdapter
	prefix string
	asked  int
}

var (
	_ Adapter           = (*fakeLinker)(nil)
	_ LinkResolver      = (*fakeLinker)(nil)
	_ CollectionAdapter = (*fakeLinker)(nil)
)

func newFakeLinker(id string) *fakeLinker {
	l := &fakeLinker{prefix: id + ":"}
	l.id = id
	return l
}

func parseFakePrefixed(asked *int, prefix, link string) (string, error) {
	*asked++
	switch {
	case !strings.HasPrefix(link, prefix):
		return "", ErrUnrecognized
	case strings.Contains(link, "bad"):
		return "", &Error{Kind: InvalidLink, Message: "这个链接不能绑定"}
	}
	return `"` + strings.TrimPrefix(link, prefix) + `"`, nil
}

func (l *fakeLinker) ParseLink(_ context.Context, link string) (Ref, error) {
	ref, err := parseFakePrefixed(&l.asked, l.prefix, link)
	if err != nil {
		return nil, err
	}
	return Ref(ref), nil
}

func (l *fakeLinker) ParseCollectionLink(_ context.Context, link string) ([]CollectionCandidate, error) {
	ref, err := parseFakePrefixed(&l.asked, l.prefix, link)
	if err != nil {
		return nil, err
	}
	return []CollectionCandidate{{Kind: "list", Ref: CollectionRef(ref)}}, nil
}

func (l *fakeLinker) ListCollection(context.Context, CollectionRef) (Collection, error) {
	return Collection{}, nil
}

func (l *fakeLinker) DescribeCollection(CollectionRef) (Display, error) {
	return Display{}, nil
}

// fakeSearcher 实现 Searcher 的最小适配器。
type fakeSearcher struct {
	fakeAdapter
}

var _ Searcher = (*fakeSearcher)(nil)

func (s *fakeSearcher) SearchWorks(context.Context, string) ([]SearchWork, error) {
	return nil, nil
}

func (s *fakeSearcher) ResolveCollectionByWork(context.Context, string) ([]CollectionCandidate, error) {
	return nil, nil
}

func (s *fakeSearcher) ListWorkEpisodes(context.Context, string) ([]WorkEpisode, error) {
	return nil, nil
}

func (s *fakeSearcher) ResolveTarget(string) (Ref, error) {
	return nil, nil
}

func TestRegistryGetAndGetCollection(t *testing.T) {
	plain := &fakeAdapter{id: "plain"}
	linkOnly := newFakeLinkOnly("linkonly")
	linker := newFakeLinker("site")
	r := NewRegistry(nil, plain, linkOnly, linker)

	for _, want := range []Adapter{plain, linkOnly, linker} {
		if got, err := r.Get(want.ID()); err != nil || got != want {
			t.Errorf("Get(%q) = (%v, %v), want (%v, nil)", want.ID(), got, err, want)
		}
	}
	if got, err := r.Get("other"); err == nil || !strings.Contains(err.Error(), `"other"`) || got != nil {
		t.Errorf("Get(未注册的 ID) = (%v, %v), want (nil, 指出 other 的错误)", got, err)
	}

	if got, err := r.GetCollection("site"); err != nil || got != linker {
		t.Errorf("GetCollection(\"site\") = (%v, %v), want (%v, nil)", got, err, linker)
	}
	for _, id := range []string{"plain", "linkonly"} {
		if got, err := r.GetCollection(id); err == nil || got != nil {
			t.Errorf("GetCollection(%q) = (%v, %v), want error for unsupported collection", id, got, err)
		}
	}
	if got, err := r.GetCollection("other"); err == nil || !strings.Contains(err.Error(), `"other"`) || got != nil {
		t.Errorf("GetCollection(\"other\") = (%v, %v), want unknown adapter error", got, err)
	}
}

func TestRegistryGetSearcher(t *testing.T) {
	plain := &fakeAdapter{id: "plain"}
	searcher := &fakeSearcher{id: "searcher", name: "搜索源"}
	r := NewRegistry(plain, searcher)

	if got, err := r.GetSearcher("searcher"); err != nil || got != searcher {
		t.Errorf("GetSearcher(\"searcher\") = (%v, %v), want (%v, nil)", got, err, searcher)
	}
	if got, err := r.GetSearcher("plain"); !errors.Is(err, ErrSearchUnsupported) || got != nil {
		t.Errorf("GetSearcher(\"plain\") = (%v, %v), want (nil, ErrSearchUnsupported)", got, err)
	}
	if got, err := r.GetSearcher("missing"); !errors.Is(err, ErrAdapterNotFound) || got != nil {
		t.Errorf("GetSearcher(\"missing\") = (%v, %v), want (nil, ErrAdapterNotFound)", got, err)
	}
}

// TestRegistryParse ParseLink 只问 LinkResolver、ParseCollectionLink 只问 CollectionAdapter，均按注册顺序匹配。
func TestRegistryParse(t *testing.T) {
	methods := map[string]func(ctx context.Context, r *Registry, link string) (Adapter, string, error){
		"ParseLink": func(ctx context.Context, r *Registry, link string) (Adapter, string, error) {
			adapter, ref, err := r.ParseLink(ctx, link)
			return adapter, string(ref), err
		},
		"ParseCollectionLink": func(ctx context.Context, r *Registry, link string) (Adapter, string, error) {
			adapter, candidates, err := r.ParseCollectionLink(ctx, link)
			switch len(candidates) {
			case 0:
				return adapter, "", err
			case 1:
				return adapter, string(candidates[0].Ref), err
			}
			return nil, "", errors.New("候选不止一个")
		},
	}
	tests := []struct {
		name        string
		link        string
		wantAdapter string // 为空表示期望出错
		wantRef     string
		wantMessage string
		wantAsked   [2]int // 两个实现该能力的适配器各被问了几次
	}{
		{name: "第一个适配器认识", link: "a:1", wantAdapter: "a", wantRef: `"1"`, wantAsked: [2]int{1, 0}},
		{name: "第一个不认识时交给下一个", link: "b:2", wantAdapter: "b", wantRef: `"2"`, wantAsked: [2]int{1, 1}},
		{name: "都不认识", link: "c:3", wantMessage: "无法识别的链接", wantAsked: [2]int{1, 1}},
		{name: "认识但不能绑定：直接返回适配器的错误", link: "a:bad", wantMessage: "这个链接不能绑定", wantAsked: [2]int{1, 0}},
	}
	for method, parse := range methods {
		for _, tt := range tests {
			t.Run(method+"/"+tt.name, func(t *testing.T) {
				a, b := newFakeLinker("a"), newFakeLinker("b")
				linkOnly := newFakeLinkOnly("lo")
				r := NewRegistry(&fakeAdapter{id: "plain"}, linkOnly, a, b)

				adapter, ref, err := parse(t.Context(), r, tt.link)

				if tt.wantAdapter != "" {
					if err != nil || adapter == nil || adapter.ID() != tt.wantAdapter || ref != tt.wantRef {
						t.Errorf("%s() = (%v, %s, %v), want (%s, %s, nil)", method, adapter, ref, err, tt.wantAdapter, tt.wantRef)
					}
				} else {
					srcErr, ok := errors.AsType[*Error](err)
					if !ok || srcErr.Kind != InvalidLink || srcErr.Message != tt.wantMessage || adapter != nil || ref != "" {
						t.Errorf("%s() = (%v, %s, %v), want InvalidLink %q", method, adapter, ref, err, tt.wantMessage)
					}
				}
				if got := [2]int{a.asked, b.asked}; got != tt.wantAsked {
					t.Errorf("询问次数 = %v, want %v", got, tt.wantAsked)
				}
				wantLinkOnlyAsked := 0
				if method == "ParseLink" {
					wantLinkOnlyAsked = 1
				}
				if linkOnly.asked != wantLinkOnlyAsked {
					t.Errorf("linkOnly.asked = %d, want %d", linkOnly.asked, wantLinkOnlyAsked)
				}
			})
		}
	}
}

func TestRegistryDescriptors(t *testing.T) {
	t.Run("空注册表返回非 nil 空切片", func(t *testing.T) {
		got := NewRegistry().Descriptors()
		if got == nil || len(got) != 0 {
			t.Fatalf("Descriptors() = %#v, want non-nil empty slice", got)
		}
	})

	t.Run("按注册顺序输出能力与三态凭据状态", func(t *testing.T) {
		noAuth := &fakeAuthAdapter{auth: nil}
		noAuth.id, noAuth.name = "noauth", "无需凭据"
		authed := &fakeAuthAdapter{auth: &AuthStatus{Configured: true}}
		authed.id, authed.name = "authed", "已配置"
		unauthed := &fakeAuthAdapter{auth: &AuthStatus{Configured: false, Detail: "缺少 Token"}}
		unauthed.id, unauthed.name = "unauthed", "未配置"

		searcher := &fakeSearcher{id: "search", name: "可搜源"}

		r := NewRegistry(
			&fakeAdapter{id: "plain", name: "纯源"},
			newFakeLinkOnly("linkonly"),
			newFakeLinker("full"),
			searcher,
			noAuth,
			authed,
			unauthed,
		)
		want := []Descriptor{
			{ID: "plain", Name: "纯源", Capabilities: Capabilities{Link: false, CollectionLink: false, Search: false}, Auth: nil},
			{ID: "linkonly", Name: "linkonly", Capabilities: Capabilities{Link: true, CollectionLink: false, Search: false}, Auth: nil},
			{ID: "full", Name: "full", Capabilities: Capabilities{Link: true, CollectionLink: true, Search: false}, Auth: nil},
			{ID: "search", Name: "可搜源", Capabilities: Capabilities{Link: false, CollectionLink: false, Search: true}, Auth: nil},
			{ID: "noauth", Name: "无需凭据", Capabilities: Capabilities{Link: false, CollectionLink: false, Search: false}, Auth: nil},
			{ID: "authed", Name: "已配置", Capabilities: Capabilities{Link: false, CollectionLink: false, Search: false}, Auth: &AuthStatus{Configured: true}},
			{ID: "unauthed", Name: "未配置", Capabilities: Capabilities{Link: false, CollectionLink: false, Search: false}, Auth: &AuthStatus{Configured: false, Detail: "缺少 Token"}},
		}
		got := r.Descriptors()
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Descriptors() (-want +got):\n%s", diff)
		}
	})
}

func TestRegistryExtractURLFromShareText(t *testing.T) {
	a := newFakeLinker("https")
	r := NewRegistry(a)

	gotAdapter, ref, err := r.ParseLink(t.Context(), "【星海旅人 第1集】 https://b23.tv/abc123，快来看！")
	if err != nil {
		t.Fatalf("ParseLink(share text) err = %v", err)
	}
	if gotAdapter != a || string(ref) != `"//b23.tv/abc123"` {
		t.Errorf("ParseLink = (%v, %s), want (https, \"//b23.tv/abc123\")", gotAdapter, ref)
	}

	gotColAdapter, cands, err := r.ParseCollectionLink(t.Context(), "分享合集：https://b23.tv/abc123）")
	if err != nil {
		t.Fatalf("ParseCollectionLink(share text) err = %v", err)
	}
	if gotColAdapter != a || len(cands) != 1 || string(cands[0].Ref) != `"//b23.tv/abc123"` {
		t.Errorf("ParseCollectionLink = (%v, %+v)", gotColAdapter, cands)
	}
}
