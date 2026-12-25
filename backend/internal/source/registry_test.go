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

func (a *fakeAdapter) EncodeTarget(r Ref) (string, error) {
	return strings.Trim(string(r), `"`), nil
}

func (a *fakeAdapter) ResolveTarget(target string) (Ref, error) {
	t := strings.TrimSpace(target)
	if t == "" {
		return nil, &Error{Kind: InvalidLink, Message: "无效的分集目标"}
	}
	return Ref(`"` + t + `"`), nil
}

func (a *fakeAdapter) Fetch(context.Context, Ref) (Fetched, error) {
	return Fetched{}, nil
}

// fakeAuthAdapter 额外实现 Authenticator 的最小适配器。
type fakeAuthAdapter struct {
	fakeAdapter
	auth *AuthStatus
}

var (
	_ Adapter       = (*fakeAuthAdapter)(nil)
	_ Authenticator = (*fakeAuthAdapter)(nil)
)

func (a *fakeAuthAdapter) AuthStatus() *AuthStatus { return a.auth }

func (a *fakeAuthAdapter) CheckAuth(context.Context) (*AuthStatus, error) { return a.auth, nil }

// fakeLinkOnly 仅实现 EpisodeLinker（不实现 Collector）。
type fakeLinkOnly struct {
	fakeAdapter
	prefix string
	asked  int
}

var _ EpisodeLinker = (*fakeLinkOnly)(nil)

func newFakeLinkOnly(id string) *fakeLinkOnly {
	l := &fakeLinkOnly{prefix: id + ":"}
	l.id = id
	return l
}

func (l *fakeLinkOnly) ParseEpisodeLink(_ context.Context, link string) (Ref, error) {
	ref, err := parseFakePrefixed(&l.asked, l.prefix, link)
	if err != nil {
		return nil, err
	}
	return Ref(ref), nil
}

// fakeLinker 同时实现 EpisodeLinker 和 Collector。
type fakeLinker struct {
	fakeAdapter
	prefix string
	asked  int
}

var (
	_ Adapter       = (*fakeLinker)(nil)
	_ EpisodeLinker = (*fakeLinker)(nil)
	_ Collector     = (*fakeLinker)(nil)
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

func (l *fakeLinker) ParseEpisodeLink(_ context.Context, link string) (Ref, error) {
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

func (s *fakeSearcher) WorkCollections(context.Context, string) ([]CollectionCandidate, error) {
	return nil, nil
}

func (s *fakeSearcher) WorkEpisodes(context.Context, string) ([]WorkEpisode, error) {
	return nil, nil
}

// fakeSharedCollector 实现 SharedLinkMatcher 与可选 Authenticator，用于测试多源共享链接消歧。
type fakeSharedCollector struct {
	fakeAdapter
	prefixes []string
	auth     *AuthStatus
	parseErr error
	asked    int
}

var (
	_ Collector         = (*fakeSharedCollector)(nil)
	_ SharedLinkMatcher = (*fakeSharedCollector)(nil)
	_ Authenticator     = (*fakeSharedCollector)(nil)
)

func (f *fakeSharedCollector) AuthStatus() *AuthStatus { return f.auth }

func (f *fakeSharedCollector) CheckAuth(context.Context) (*AuthStatus, error) { return f.auth, nil }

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

func TestRegistryGetAndGetCollector(t *testing.T) {
	plain := &fakeAdapter{id: "plain"}
	linkOnly := newFakeLinkOnly("linkonly")
	linker := newFakeLinker("site")
	r := NewRegistry(nil, plain, linkOnly, linker)

	for _, want := range []Adapter{plain, linkOnly, linker} {
		if got, err := r.Get(t.Context(), want.ID()); err != nil || got != want {
			t.Errorf("Get(%q) = (%v, %v), want (%v, nil)", want.ID(), got, err, want)
		}
	}
	if got, err := r.Get(t.Context(), "other"); err == nil || !strings.Contains(err.Error(), `"other"`) || got != nil {
		t.Errorf("Get(未注册的 ID) = (%v, %v), want (nil, 指出 other 的错误)", got, err)
	}

	if got, err := r.GetCollector(t.Context(), "site"); err != nil || got != linker {
		t.Errorf("GetCollector(\"site\") = (%v, %v), want (%v, nil)", got, err, linker)
	}
	for _, id := range []string{"plain", "linkonly"} {
		if got, err := r.GetCollector(t.Context(), id); err == nil || got != nil {
			t.Errorf("GetCollector(%q) = (%v, %v), want error for unsupported collection", id, got, err)
		}
	}
	if got, err := r.GetCollector(t.Context(), "other"); err == nil || !strings.Contains(err.Error(), `"other"`) || got != nil {
		t.Errorf("GetCollector(\"other\") = (%v, %v), want unknown adapter error", got, err)
	}
}

func TestRegistryGetSearcher(t *testing.T) {
	plain := &fakeAdapter{id: "plain"}
	searcher := &fakeSearcher{id: "searcher", name: "搜索源"}
	r := NewRegistry(plain, searcher)

	if got, err := r.GetSearcher(t.Context(), "searcher"); err != nil || got != searcher {
		t.Errorf("GetSearcher(\"searcher\") = (%v, %v), want (%v, nil)", got, err, searcher)
	}
	if got, err := r.GetSearcher(t.Context(), "plain"); !errors.Is(err, ErrSearchUnsupported) || got != nil {
		t.Errorf("GetSearcher(\"plain\") = (%v, %v), want (nil, ErrSearchUnsupported)", got, err)
	}
	if got, err := r.GetSearcher(t.Context(), "missing"); !errors.Is(err, ErrAdapterNotFound) || got != nil {
		t.Errorf("GetSearcher(\"missing\") = (%v, %v), want (nil, ErrAdapterNotFound)", got, err)
	}
}

// TestRegistryParse ParseEpisodeLink 只问 EpisodeLinker、ResolveCollectionLink 只问 Collector，均按注册顺序匹配。
func TestRegistryParse(t *testing.T) {
	methods := map[string]func(ctx context.Context, r *Registry, link string) (Adapter, string, error){
		"ParseEpisodeLink": func(ctx context.Context, r *Registry, link string) (Adapter, string, error) {
			adapter, ref, err := r.ParseEpisodeLink(ctx, link)
			return adapter, string(ref), err
		},
		"ResolveCollectionLink": func(ctx context.Context, r *Registry, link string) (Adapter, string, error) {
			res, err := r.ResolveCollectionLink(ctx, link, "")
			switch len(res.Candidates) {
			case 0:
				return res.Adapter, "", err
			case 1:
				return res.Adapter, string(res.Candidates[0].Ref), err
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
				if method == "ParseEpisodeLink" {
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
		got, err := NewRegistry().Descriptors(t.Context())
		if err != nil {
			t.Fatalf("Descriptors() err = %v", err)
		}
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
			{ID: "authed", Name: "已配置", Capabilities: Capabilities{Link: false, CollectionLink: false, Search: false}, Auth: &AuthStatus{Configured: true, Checkable: true}},
			{ID: "unauthed", Name: "未配置", Capabilities: Capabilities{Link: false, CollectionLink: false, Search: false}, Auth: &AuthStatus{Configured: false, Detail: "缺少 Token", Checkable: true}},
		}
		got, err := r.Descriptors(t.Context())
		if err != nil {
			t.Fatalf("Descriptors() err = %v", err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Descriptors() (-want +got):\n%s", diff)
		}
	})
}

func TestRegistryExtractURLFromShareText(t *testing.T) {
	a := newFakeLinker("https")
	r := NewRegistry(a)

	gotAdapter, ref, err := r.ParseEpisodeLink(t.Context(), "【星海旅人 第1集】 https://b23.tv/abc123，快来看！")
	if err != nil {
		t.Fatalf("ParseEpisodeLink(share text) err = %v", err)
	}
	if gotAdapter != a || string(ref) != `"//b23.tv/abc123"` {
		t.Errorf("ParseEpisodeLink = (%v, %s), want (https, \"//b23.tv/abc123\")", gotAdapter, ref)
	}

	gotColRes, err := r.ResolveCollectionLink(t.Context(), "分享合集：https://b23.tv/abc123）", "")
	if err != nil {
		t.Fatalf("ResolveCollectionLink(share text) err = %v", err)
	}
	if gotColRes.Adapter != a || len(gotColRes.Candidates) != 1 || string(gotColRes.Candidates[0].Ref) != `"//b23.tv/abc123"` {
		t.Errorf("ResolveCollectionLink = %+v", gotColRes)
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

type fakeResolvableAdapter struct {
	fakeAdapter
	parseLinkFn func(link string) (Ref, error)
	matchFn     func(link string) bool
	parseColFn  func(link string) ([]CollectionCandidate, error)
	listColFn   func(ref CollectionRef) (Collection, error)
	colAsked    int
	listAsked   int
}

var (
	_ EpisodeLinker     = (*fakeResolvableAdapter)(nil)
	_ Collector         = (*fakeResolvableAdapter)(nil)
	_ SharedLinkMatcher = (*fakeResolvableAdapter)(nil)
)

func (f *fakeResolvableAdapter) ParseEpisodeLink(_ context.Context, link string) (Ref, error) {
	if f.parseLinkFn == nil {
		return nil, ErrUnrecognized
	}
	return f.parseLinkFn(link)
}

func (f *fakeResolvableAdapter) MatchCollectionLink(link string) bool {
	if f.matchFn == nil {
		return false
	}
	return f.matchFn(link)
}

func (f *fakeResolvableAdapter) ParseCollectionLink(_ context.Context, link string) ([]CollectionCandidate, error) {
	f.colAsked++
	if f.parseColFn == nil {
		return nil, ErrUnrecognized
	}
	return f.parseColFn(link)
}

func (f *fakeResolvableAdapter) ListCollection(_ context.Context, ref CollectionRef) (Collection, error) {
	f.listAsked++
	if f.listColFn == nil {
		return Collection{}, nil
	}
	return f.listColFn(ref)
}

func (f *fakeResolvableAdapter) DescribeCollection(ref CollectionRef) (Display, error) {
	return Display{Label: f.Name() + " " + strings.Trim(string(ref), `"`)}, nil
}

func TestRegistryResolveLink(t *testing.T) {
	t.Run("单集链接直接返回 episode 不触发合集解析", func(t *testing.T) {
		a := &fakeResolvableAdapter{
			id: "bili", name: "B 站",
			parseLinkFn: func(link string) (Ref, error) {
				if link == "https://bili/ep1" {
					return Ref(`"ep:1"`), nil
				}
				return nil, ErrUnrecognized
			},
			parseColFn: func(string) ([]CollectionCandidate, error) {
				t.Fatalf("unexpected ParseCollectionLink call")
				return nil, nil
			},
		}
		r := NewRegistry(a)

		got, err := r.ResolveLink(t.Context(), "https://bili/ep1", "")
		if err != nil {
			t.Fatalf("ResolveLink error = %v", err)
		}
		want := LinkResolveResult{
			Kind:    ResolveLinkEpisode,
			Adapter: "bili",
			Target:  "ep:1",
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("ResolveLink (-want +got):\n%s", diff)
		}
		if a.colAsked != 0 {
			t.Errorf("colAsked = %d, want 0", a.colAsked)
		}
	})

	t.Run("单集解析返回非 InvalidLink 错误时直接透传不回退合集", func(t *testing.T) {
		a := &fakeResolvableAdapter{
			id: "bili", name: "B 站",
			parseLinkFn: func(string) (Ref, error) {
				return nil, &Error{Kind: Upstream, Message: "短链请求失败"}
			},
		}
		r := NewRegistry(a)

		_, err := r.ResolveLink(t.Context(), "https://b23.tv/abc", "")
		srcErr, ok := errors.AsType[*Error](err)
		if !ok || srcErr.Kind != Upstream || srcErr.Message != "短链请求失败" {
			t.Fatalf("err = %v, want Upstream 短链请求失败", err)
		}
		if a.colAsked != 0 {
			t.Errorf("colAsked = %d, want 0", a.colAsked)
		}
	})

	t.Run("作品链接被单集解析拒收后回退合集，多源共享零上游请求返回 adapters", func(t *testing.T) {
		animeko := &fakeResolvableAdapter{
			id: "animeko", name: "Animeko",
			parseLinkFn: func(link string) (Ref, error) {
				if strings.HasPrefix(link, "https://bgm.tv/subject/") {
					return nil, &Error{Kind: InvalidLink, Message: "Bangumi 作品链接请在季面板绑定合集"}
				}
				return nil, ErrUnrecognized
			},
			matchFn: func(link string) bool { return strings.HasPrefix(link, "https://bgm.tv/subject/") },
		}
		dandan := &fakeSharedCollector{
			id: "dandanplay", name: "弹弹play",
			prefixes: []string{"https://bgm.tv/subject/"},
			auth:     &AuthStatus{Configured: true},
		}
		r := NewRegistry(animeko, dandan)

		got, err := r.ResolveLink(t.Context(), "https://bgm.tv/subject/400602", "")
		if err != nil {
			t.Fatalf("ResolveLink error = %v", err)
		}
		want := LinkResolveResult{
			Kind: ResolveLinkAdapters,
			Adapters: []AdapterOption{
				{ID: "animeko", Name: "Animeko"},
				{ID: "dandanplay", Name: "弹弹play"},
			},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("ResolveLink (-want +got):\n%s", diff)
		}
		if animeko.colAsked != 0 || dandan.asked != 0 {
			t.Errorf("upstream calls = (%d, %d), want (0, 0)", animeko.colAsked, dandan.asked)
		}
	})

	t.Run("单源或显式指定 adapter 展开合集：复用预取结果、去重保序并清洗分组与标题", func(t *testing.T) {
		prefilled := Collection{
			Title: "剧场版 铃芽之旅",
			Items: []CollectionItem{
				{Ref: Ref(`"ep1"`), Number: 1, Label: "剧场版 铃芽之旅 / 第1话 正片"},
				{Ref: Ref(`"ep1"`), Number: 1, Label: "剧场版 铃芽之旅 / 重复项应去掉"},
				{Ref: Ref(`"epSp"`), Unmatched: NotInteger("電影"), Label: "剧场版 铃芽之旅 / [電影]"},
			},
		}
		a := &fakeResolvableAdapter{
			id: "bahamut", name: "动画疯",
			parseLinkFn: func(string) (Ref, error) {
				return nil, &Error{Kind: InvalidLink, Message: "请在季面板绑定"}
			},
			parseColFn: func(string) ([]CollectionCandidate, error) {
				return []CollectionCandidate{
					{Kind: "category:1", Ref: CollectionRef(`"电影"`), Collection: &prefilled},
					{Kind: "category:4", Ref: CollectionRef(`"中文电影"`)},
				}, nil
			},
			listColFn: func(CollectionRef) (Collection, error) {
				return Collection{
					Title:          "剧场版 铃芽之旅",
					NumberedByRule: true,
					Items: []CollectionItem{
						{Ref: Ref(`"epZh"`), Label: "剧场版 铃芽之旅 / 中文配音正片"},
					},
				}, nil
			},
		}
		r := NewRegistry(a)

		got, err := r.ResolveLink(t.Context(), "https://ani.gamer.com.tw/animeRef.php?sn=100", "")
		if err != nil {
			t.Fatalf("ResolveLink error = %v", err)
		}
		want := LinkResolveResult{
			Kind:        ResolveLinkCollection,
			Adapter:     "bahamut",
			AdapterName: "动画疯",
			Title:       "剧场版 铃芽之旅",
			Groups: []EpisodeGroup{
				{
					Group:      "category:1",
					GroupLabel: "电影",
					Items: []EpisodeOption{
						{EpisodeNumber: "1", Title: "第1话 正片", Target: "ep1"},
						{EpisodeNumber: "電影", Title: "[電影]", Target: "epSp"},
					},
				},
				{
					Group:      "category:4",
					GroupLabel: "中文电影",
					Items: []EpisodeOption{
						{EpisodeNumber: "", Title: "中文配音正片", Target: "epZh"},
					},
				},
			},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("ResolveLink (-want +got):\n%s", diff)
		}
		if a.listAsked != 1 {
			t.Errorf("listAsked = %d, want 1 (prefilled candidate must not refetch)", a.listAsked)
		}

		// 显式指定 adapter 直接展开，不走 ParseEpisodeLink
		gotExplicit, err := r.ResolveLink(t.Context(), "https://ani.gamer.com.tw/animeRef.php?sn=100", "bahamut")
		if err != nil {
			t.Fatalf("ResolveLink(explicit) error = %v", err)
		}
		if diff := cmp.Diff(want, gotExplicit); diff != "" {
			t.Errorf("ResolveLink(explicit) (-want +got):\n%s", diff)
		}
	})

	t.Run("显式指定非法 adapter 或都不认识时返回预期错误", func(t *testing.T) {
		r := NewRegistry(newFakeLinkOnly("linkonly"))

		if _, err := r.ResolveLink(t.Context(), "https://example.com", "missing"); !errors.Is(err, ErrAdapterNotFound) {
			t.Errorf("missing adapter err = %v, want ErrAdapterNotFound", err)
		}
		if _, err := r.ResolveLink(t.Context(), "https://example.com", "linkonly"); !errors.Is(err, ErrCollectionUnsupported) {
			t.Errorf("unsupported collection err = %v, want ErrCollectionUnsupported", err)
		}
		_, err := r.ResolveLink(t.Context(), "https://example.com", "")
		srcErr, ok := errors.AsType[*Error](err)
		if !ok || srcErr.Kind != InvalidLink {
			t.Errorf("unrecognized err = %v, want InvalidLink", err)
		}
	})
}

type fakeProvider struct {
	get func(ctx context.Context, id string) (Adapter, error)
	all func(ctx context.Context) ([]Adapter, error)
}

var _ Provider = (*fakeProvider)(nil)

func (p *fakeProvider) Get(ctx context.Context, id string) (Adapter, error) {
	return p.get(ctx, id)
}

func (p *fakeProvider) All(ctx context.Context) ([]Adapter, error) {
	return p.all(ctx)
}

func TestDynamicRegistryPropagatesContextAndErrors(t *testing.T) {
	t.Run("动态提供器返回最新适配器并传递上下文", func(t *testing.T) {
		first := &fakeAuthAdapter{auth: &AuthStatus{Configured: false}}
		first.id, first.name = "bilibili", "B 站"
		second := &fakeAuthAdapter{auth: &AuthStatus{Configured: true}}
		second.id, second.name = "bilibili", "B 站"
		current := first

		type ctxKey struct{}
		ctx := context.WithValue(t.Context(), ctxKey{}, "trace-1")
		var gotTrace any

		r := NewDynamicRegistry(&fakeProvider{
			get: func(c context.Context, id string) (Adapter, error) {
				gotTrace = c.Value(ctxKey{})
				if id == "bilibili" {
					return current, nil
				}
				return nil, ErrAdapterNotFound
			},
			all: func(c context.Context) ([]Adapter, error) {
				gotTrace = c.Value(ctxKey{})
				return []Adapter{current}, nil
			},
		})

		got, err := r.Get(ctx, "bilibili")
		if err != nil || got != first || gotTrace != "trace-1" {
			t.Fatalf("Get = (%v, %v, trace=%v), want (first, nil, trace-1)", got, err, gotTrace)
		}
		descs, err := r.Descriptors(ctx)
		if err != nil || len(descs) != 1 || descs[0].Auth == nil || descs[0].Auth.Configured {
			t.Fatalf("Descriptors(first) = (%+v, %v)", descs, err)
		}

		// 切换底层实例后，下一次读取立即看到新实例
		current = second
		got, err = r.Get(ctx, "bilibili")
		if err != nil || got != second {
			t.Fatalf("Get(second) = (%v, %v), want second", got, err)
		}
		descs, err = r.Descriptors(ctx)
		if err != nil || len(descs) != 1 || descs[0].Auth == nil || !descs[0].Auth.Configured {
			t.Fatalf("Descriptors(second) = (%+v, %v)", descs, err)
		}
	})

	t.Run("提供器报错时各读方法直接向上传播错误", func(t *testing.T) {
		wantErr := errors.New("db down")
		r := NewDynamicRegistry(&fakeProvider{
			get: func(context.Context, string) (Adapter, error) { return nil, wantErr },
			all: func(context.Context) ([]Adapter, error) { return nil, wantErr },
		})

		if _, err := r.Get(t.Context(), "bilibili"); !errors.Is(err, wantErr) {
			t.Errorf("Get err = %v, want %v", err, wantErr)
		}
		if _, err := r.GetCollector(t.Context(), "bilibili"); !errors.Is(err, wantErr) {
			t.Errorf("GetCollector err = %v, want %v", err, wantErr)
		}
		if _, err := r.GetSearcher(t.Context(), "bilibili"); !errors.Is(err, wantErr) {
			t.Errorf("GetSearcher err = %v, want %v", err, wantErr)
		}
		if _, err := r.Descriptors(t.Context()); !errors.Is(err, wantErr) {
			t.Errorf("Descriptors err = %v, want %v", err, wantErr)
		}
		if _, _, err := r.ParseEpisodeLink(t.Context(), "https://example.com"); !errors.Is(err, wantErr) {
			t.Errorf("ParseEpisodeLink err = %v, want %v", err, wantErr)
		}
		if _, err := r.ResolveCollectionLink(t.Context(), "https://example.com", ""); !errors.Is(err, wantErr) {
			t.Errorf("ResolveCollectionLink err = %v, want %v", err, wantErr)
		}
		if _, err := r.CheckAuth(t.Context(), "bilibili"); !errors.Is(err, wantErr) {
			t.Errorf("CheckAuth err = %v, want %v", err, wantErr)
		}
	})
}
