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

// fakeSharedCollector 实现 CollectionLinkMatcher 与可选 AuthReporter，用于测试多源共享链接消歧。
type fakeSharedCollector struct {
	fakeAdapter
	prefixes []string
	auth     *AuthStatus
	parseErr error
	asked    int
}

var (
	_ CollectionAdapter     = (*fakeSharedCollector)(nil)
	_ CollectionLinkMatcher = (*fakeSharedCollector)(nil)
	_ AuthReporter          = (*fakeSharedCollector)(nil)
)

func (f *fakeSharedCollector) AuthStatus() *AuthStatus { return f.auth }

func (f *fakeSharedCollector) MatchCollectionLink(link string) bool {
	for _, p := range f.prefixes {
		if strings.HasPrefix(link, p) {
			return true
		}
	}
	return false
}

func (f *fakeSharedCollector) ParseCollectionLink(_ context.Context, link string) ([]CollectionCandidate, error) {
	f.asked++
	if !f.MatchCollectionLink(link) {
		return nil, ErrUnrecognized
	}
	if f.parseErr != nil {
		return nil, f.parseErr
	}
	return []CollectionCandidate{{Kind: "MAIN", Ref: CollectionRef(`"` + f.id + ":" + link + `"`)}}, nil
}

func (f *fakeSharedCollector) ListCollection(context.Context, CollectionRef) (Collection, error) {
	return Collection{}, nil
}

func (f *fakeSharedCollector) DescribeCollection(CollectionRef) (Display, error) {
	return Display{}, nil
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

func TestRegistryResolveCollectionLink(t *testing.T) {
	newShared := func(id, name string, prefixes []string, auth *AuthStatus) *fakeSharedCollector {
		f := &fakeSharedCollector{prefixes: prefixes, auth: auth}
		f.id = id
		f.name = name
		return f
	}

	t.Run("多个可用源均认领同一链接时不发上游请求返回候选清单", func(t *testing.T) {
		animeko := newShared("animeko", "Animeko", []string{"https://bgm.tv/subject/", "https://bgm.tv/ep/"}, nil)
		dandan := newShared("dandanplay", "弹弹play", []string{"https://bgm.tv/subject/"}, &AuthStatus{Configured: true})
		r := NewRegistry(animeko, dandan)

		res, err := r.ResolveCollectionLink(t.Context(), "https://bgm.tv/subject/400602", "")
		if err != nil {
			t.Fatalf("ResolveCollectionLink err = %v", err)
		}
		if res.Adapter != nil || len(res.Candidates) != 0 {
			t.Errorf("ambiguous result should have nil Adapter and empty Candidates, got %+v", res)
		}
		wantAdapters := []AdapterOption{
			{ID: "animeko", Name: "Animeko"},
			{ID: "dandanplay", Name: "弹弹play"},
		}
		if diff := cmp.Diff(wantAdapters, res.Adapters); diff != "" {
			t.Errorf("Adapters (-want +got):\n%s", diff)
		}
		if animeko.asked != 0 || dandan.asked != 0 {
			t.Errorf("ambiguous link must not call ParseCollectionLink, got asked=(%d, %d)", animeko.asked, dandan.asked)
		}
	})

	t.Run("分享文案含共享链接时提取 URL 后返回候选清单", func(t *testing.T) {
		animeko := newShared("animeko", "Animeko", []string{"https://bgm.tv/subject/"}, nil)
		dandan := newShared("dandanplay", "弹弹play", []string{"https://bgm.tv/subject/"}, &AuthStatus{Configured: true})
		r := NewRegistry(animeko, dandan)

		res, err := r.ResolveCollectionLink(t.Context(), "【葬送的芙莉莲】https://bgm.tv/subject/400602！", "")
		if err != nil {
			t.Fatalf("ResolveCollectionLink(share text) err = %v", err)
		}
		wantAdapters := []AdapterOption{
			{ID: "animeko", Name: "Animeko"},
			{ID: "dandanplay", Name: "弹弹play"},
		}
		if diff := cmp.Diff(wantAdapters, res.Adapters); diff != "" {
			t.Errorf("Adapters (-want +got):\n%s", diff)
		}
		if animeko.asked != 0 || dandan.asked != 0 {
			t.Errorf("asked = (%d, %d), want (0, 0)", animeko.asked, dandan.asked)
		}
	})

	t.Run("未配置凭据的源不参与多源消歧", func(t *testing.T) {
		animeko := newShared("animeko", "Animeko", []string{"https://bgm.tv/subject/"}, nil)
		dandan := newShared("dandanplay", "弹弹play", []string{"https://bgm.tv/subject/"}, &AuthStatus{Configured: false, Detail: "缺少 AppId"})
		r := NewRegistry(animeko, dandan)

		res, err := r.ResolveCollectionLink(t.Context(), "https://bgm.tv/subject/400602", "")
		if err != nil {
			t.Fatalf("ResolveCollectionLink err = %v", err)
		}
		if res.Adapter != animeko || len(res.Adapters) != 0 || len(res.Candidates) != 1 {
			t.Fatalf("got %+v, want animeko single result", res)
		}
		if animeko.asked != 1 || dandan.asked != 0 {
			t.Errorf("asked = (%d, %d), want (1, 0)", animeko.asked, dandan.asked)
		}
	})

	t.Run("仅单源认领的链接直达该源", func(t *testing.T) {
		animeko := newShared("animeko", "Animeko", []string{"https://bgm.tv/subject/", "https://bgm.tv/ep/"}, nil)
		dandan := newShared("dandanplay", "弹弹play", []string{"https://bgm.tv/subject/"}, &AuthStatus{Configured: true})
		r := NewRegistry(animeko, dandan)

		res, err := r.ResolveCollectionLink(t.Context(), "https://bgm.tv/ep/12345", "")
		if err != nil {
			t.Fatalf("ResolveCollectionLink(/ep/) err = %v", err)
		}
		if res.Adapter != animeko || len(res.Adapters) != 0 || len(res.Candidates) != 1 {
			t.Fatalf("got %+v, want animeko", res)
		}
		if animeko.asked != 1 || dandan.asked != 0 {
			t.Errorf("asked = (%d, %d), want (1, 0)", animeko.asked, dandan.asked)
		}
	})

	t.Run("全部已认领源均未配置凭据时返回 AuthRequired", func(t *testing.T) {
		d1 := newShared("d1", "源1", []string{"https://only.auth/"}, &AuthStatus{Configured: false, Detail: "源1未配置凭据"})
		d2 := newShared("d2", "源2", []string{"https://only.auth/"}, &AuthStatus{Configured: false, Detail: "源2未配置凭据"})
		r := NewRegistry(d1, d2)

		_, err := r.ResolveCollectionLink(t.Context(), "https://only.auth/1", "")
		srcErr, ok := errors.AsType[*Error](err)
		if !ok || srcErr.Kind != AuthRequired {
			t.Fatalf("err = %v, want *Error with Kind=AuthRequired", err)
		}
	})

	t.Run("显式指定 adapter 时直达该源且不询问其他源", func(t *testing.T) {
		animeko := newShared("animeko", "Animeko", []string{"https://bgm.tv/subject/"}, nil)
		dandan := newShared("dandanplay", "弹弹play", []string{"https://bgm.tv/subject/"}, &AuthStatus{Configured: true})
		r := NewRegistry(animeko, dandan)

		res, err := r.ResolveCollectionLink(t.Context(), "分享 https://bgm.tv/subject/400602", "dandanplay")
		if err != nil {
			t.Fatalf("ResolveCollectionLink(adapter=dandanplay) err = %v", err)
		}
		if res.Adapter != dandan || len(res.Adapters) != 0 || len(res.Candidates) != 1 {
			t.Fatalf("got %+v, want dandanplay", res)
		}
		if animeko.asked != 0 || dandan.asked != 2 { // 原文不认领后提取 URL 再问一次
			t.Errorf("asked = (%d, %d), want (0, 2)", animeko.asked, dandan.asked)
		}
	})

	t.Run("显式指定不存在或不支持合集的 adapter 返回明确错误", func(t *testing.T) {
		r := NewRegistry(&fakeAdapter{id: "plain"}, newFakeLinkOnly("linkonly"))

		if _, err := r.ResolveCollectionLink(t.Context(), "https://bgm.tv/subject/1", "missing"); !errors.Is(err, ErrAdapterNotFound) {
			t.Errorf("missing adapter err = %v, want ErrAdapterNotFound", err)
		}
		if _, err := r.ResolveCollectionLink(t.Context(), "https://bgm.tv/subject/1", "linkonly"); !errors.Is(err, ErrCollectionUnsupported) {
			t.Errorf("linkonly adapter err = %v, want ErrCollectionUnsupported", err)
		}
	})

	t.Run("显式指定 adapter 但链接不认领返回 InvalidLink", func(t *testing.T) {
		dandan := newShared("dandanplay", "弹弹play", []string{"https://bgm.tv/subject/"}, &AuthStatus{Configured: true})
		r := NewRegistry(dandan)

		_, err := r.ResolveCollectionLink(t.Context(), "https://bgm.tv/ep/123", "dandanplay")
		srcErr, ok := errors.AsType[*Error](err)
		if !ok || srcErr.Kind != InvalidLink {
			t.Fatalf("err = %v, want InvalidLink", err)
		}
	})
}
