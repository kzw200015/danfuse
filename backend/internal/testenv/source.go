package testenv

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// FakeRef 假适配器的弹幕源 ref：{"name":"<名字>"}。
type FakeRef struct {
	Name string `json:"name"`
}

// DescribeFake 假适配器共用的弹幕源链接和标签。
func DescribeFake(ref source.Ref) (source.Display, error) {
	var r FakeRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Display{}, err
	}
	return source.Display{URL: "https://fake.test/" + r.Name, Label: "假弹幕源 " + r.Name}, nil
}

// EncodeFakeTarget 假适配器共用的单集目标编码（"ep:<name>"）。
func EncodeFakeTarget(ref source.Ref) (string, error) {
	var r FakeRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return "", err
	}
	if strings.TrimSpace(r.Name) == "" {
		return "", &source.Error{Kind: source.InvalidLink, Message: "无效的分集引用"}
	}
	return "ep:" + r.Name, nil
}

// ResolveFakeTarget 假适配器共用的单集目标还原（"ep:<name>" → FakeRef）。
func ResolveFakeTarget(target string) (source.Ref, error) {
	name, ok := strings.CutPrefix(strings.TrimSpace(target), "ep:")
	if !ok || name == "" {
		return nil, &source.Error{Kind: source.InvalidLink, Message: "无效的分集目标"}
	}
	return json.Marshal(FakeRef{Name: name})
}

// UpstreamErr 与真实的适配器一样：ctx 结束（超时、取消）时按 Upstream 失败。
func UpstreamErr(ctx context.Context) error {
	return &source.Error{Kind: source.Upstream, Message: "B 站接口异常", Err: ctx.Err()}
}

// FakeVideos 每个名字一个弹幕源，各两条弹幕。
func FakeVideos(names ...string) map[string]source.Fetched {
	videos := make(map[string]source.Fetched, len(names))
	for _, name := range names {
		videos[name] = source.Fetched{Title: "弹幕源 " + name, Duration: new(1420), Danmaku: []danmaku.Danmaku{
			{SourceID: "1", TimeMs: 0, Mode: danmaku.ModeScroll, Text: name + " 前排"},
			{SourceID: "2", TimeMs: 1500, Mode: danmaku.ModeTop, Color: 0xFFFFFF, Text: name + " 来了"},
		}}
	}
	return videos
}

// FakeCollector 实现 Collector 的假适配器，不联网，ID 为 fake。
//   - 合集链接 "list/<名字>" 识别为一个种类为 list 的候选 {"list":"<名字>"}；
//     "both/<名字>" 识别为两个候选：种类 pages 的 {"pages":"<名字>"} 在前，种类 list 的 {"list":"<名字>"} 在后；
//     "series/<名字>" 为 InvalidLink"暂不支持系列"；其他链接认不出。
//   - ListCollection 按名字返回 Collections 里的合集（两种候选都按名字找），没有时为 NotFound；ListErr 不为 nil 时一律返回它。
//     ListStarted 不为 nil 时，ListCollection 先在 ListStarted 上报到，再等 ListRelease 关闭。
//   - 条目的弹幕源 ref 为 FakeRef，Fetch 返回 Videos 里这个名字的结果，没有时为 NotFound；FetchErrs 里有这个名字时返回那个错误。
//     Gate 后，Fetch 先在 Started 上报自己的名字，再从 Release 收到一次放行才继续；ctx 结束时与真实的适配器一样按 Upstream 失败。
//
// 测试在后台补建停下来（synctest.Wait）之后才改它的字段；后台读写的计数和记录有锁保护。
type FakeCollector struct {
	AdapterID   string
	DisplayName string
	Collections map[string]source.Collection
	ListErr     error
	Videos      map[string]source.Fetched
	FetchErrs   map[string]error

	Started     chan string
	Release     chan struct{}
	ListStarted chan struct{}
	ListRelease chan struct{}

	mu      sync.Mutex
	lists   int      // ListCollection 被调用的次数
	fetched []string // Fetch 过的弹幕源名字，按调用顺序
}

var _ source.Collector = (*FakeCollector)(nil)

type fakeCollectionRef struct {
	List  string `json:"list,omitempty"`
	Pages string `json:"pages,omitempty"`
}

func (f *FakeCollector) ID() string {
	if f.AdapterID != "" {
		return f.AdapterID
	}
	return "fake"
}

func (f *FakeCollector) Name() string {
	if f.DisplayName != "" {
		return f.DisplayName
	}
	return "假源"
}

func (f *FakeCollector) Describe(ref source.Ref) (source.Display, error) { return DescribeFake(ref) }

func (f *FakeCollector) EncodeTarget(ref source.Ref) (string, error) { return EncodeFakeTarget(ref) }

func (f *FakeCollector) ResolveTarget(target string) (source.Ref, error) {
	return ResolveFakeTarget(target)
}

func (f *FakeCollector) Fetch(ctx context.Context, ref source.Ref) (source.Fetched, error) {
	var r FakeRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Fetched{}, err
	}
	f.mu.Lock()
	f.fetched = append(f.fetched, r.Name)
	f.mu.Unlock()
	if f.Started != nil {
		select {
		case f.Started <- r.Name:
		case <-ctx.Done():
			return source.Fetched{}, UpstreamErr(ctx)
		}
		select {
		case <-f.Release:
		case <-ctx.Done():
			return source.Fetched{}, UpstreamErr(ctx)
		}
	}
	f.mu.Lock()
	fetchErr := f.FetchErrs[r.Name]
	v, ok := f.Videos[r.Name]
	f.mu.Unlock()
	if fetchErr != nil {
		return source.Fetched{}, fetchErr
	}
	if !ok {
		return source.Fetched{}, &source.Error{Kind: source.NotFound, Message: "视频不存在、已删除或不可见"}
	}
	return v, nil
}

// SetFetchErrs 并发安全地替换 FetchErrs（供后台轮询 synctest 测试修改错误表）。
func (f *FakeCollector) SetFetchErrs(errs map[string]error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.FetchErrs = errs
}

// SetVideo 并发安全地更新单个假视频数据。
func (f *FakeCollector) SetVideo(name string, v source.Fetched) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Videos == nil {
		f.Videos = make(map[string]source.Fetched)
	}
	f.Videos[name] = v
}

func (f *FakeCollector) ParseCollectionLink(_ context.Context, link string) ([]source.CollectionCandidate, error) {
	candidate := func(kind string, r fakeCollectionRef) source.CollectionCandidate {
		b, _ := json.Marshal(r)
		return source.CollectionCandidate{Kind: kind, Ref: b}
	}
	if name, ok := strings.CutPrefix(link, "list/"); ok {
		return []source.CollectionCandidate{candidate("list", fakeCollectionRef{List: name})}, nil
	}
	if name, ok := strings.CutPrefix(link, "both/"); ok {
		return []source.CollectionCandidate{candidate("pages", fakeCollectionRef{Pages: name}), candidate("list", fakeCollectionRef{List: name})}, nil
	}
	if strings.HasPrefix(link, "series/") {
		return nil, &source.Error{Kind: source.InvalidLink, Message: "暂不支持系列"}
	}
	return nil, source.ErrUnrecognized
}

func (f *FakeCollector) ListCollection(ctx context.Context, ref source.CollectionRef) (source.Collection, error) {
	var r fakeCollectionRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Collection{}, err
	}
	f.mu.Lock()
	f.lists++
	f.mu.Unlock()
	if f.ListStarted != nil {
		f.ListStarted <- struct{}{}
		select {
		case <-f.ListRelease:
		case <-ctx.Done():
			return source.Collection{}, UpstreamErr(ctx)
		}
	}
	if f.ListErr != nil {
		return source.Collection{}, f.ListErr
	}
	c, ok := f.Collections[r.List+r.Pages]
	if !ok {
		return source.Collection{}, &source.Error{Kind: source.NotFound, Message: "合集不存在或已删除"}
	}
	return c, nil
}

func (f *FakeCollector) DescribeCollection(ref source.CollectionRef) (source.Display, error) {
	var r fakeCollectionRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Display{}, err
	}
	if r.Pages != "" {
		return source.Display{URL: "https://fake.test/pages/" + r.Pages, Label: "假多 P " + r.Pages}, nil
	}
	return source.Display{URL: "https://fake.test/list/" + r.List, Label: "假合集 " + r.List}, nil
}

// Gate 让之后的 Fetch 停住：在 Started 上报自己的名字，等 Release 放行一次再继续。
func (f *FakeCollector) Gate() {
	f.Started = make(chan string)
	f.Release = make(chan struct{})
}

// ListCount ListCollection 被调用的次数。
func (f *FakeCollector) ListCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists
}

// FetchedNames Fetch 过的弹幕源名字，按调用顺序。
func (f *FakeCollector) FetchedNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.fetched)
}

// FakeLinkAdapter 仅支持单集贴链接（EpisodeLinker，不实现 Collector）的假适配器。
// 通过 Videos 中预设的 source.Fetched，支持测试多平台（Platform）、无时长（Duration=nil）、
// 无网页链接（EmptyURL=true）以及非整数字符串 SourceID。
type FakeLinkAdapter struct {
	AdapterID   string
	DisplayName string
	Prefix      string
	EmptyURL    bool
	Videos      map[string]source.Fetched
	FetchErrs   map[string]error
}

var _ source.EpisodeLinker = (*FakeLinkAdapter)(nil)

func (a *FakeLinkAdapter) ID() string {
	if a.AdapterID != "" {
		return a.AdapterID
	}
	return "linkfake"
}

func (a *FakeLinkAdapter) Name() string {
	if a.DisplayName != "" {
		return a.DisplayName
	}
	return "仅单集假源"
}

func (a *FakeLinkAdapter) Describe(ref source.Ref) (source.Display, error) {
	d, err := DescribeFake(ref)
	if err != nil {
		return source.Display{}, err
	}
	if a.EmptyURL {
		d.URL = ""
	}
	return d, nil
}

func (a *FakeLinkAdapter) EncodeTarget(ref source.Ref) (string, error) { return EncodeFakeTarget(ref) }

func (a *FakeLinkAdapter) ResolveTarget(target string) (source.Ref, error) {
	return ResolveFakeTarget(target)
}

func (a *FakeLinkAdapter) ParseEpisodeLink(_ context.Context, link string) (source.Ref, error) {
	prefix := a.Prefix
	if prefix == "" {
		prefix = "link/"
	}
	name, ok := strings.CutPrefix(link, prefix)
	if !ok {
		return nil, source.ErrUnrecognized
	}
	return json.Marshal(FakeRef{Name: name})
}

func (a *FakeLinkAdapter) Fetch(_ context.Context, ref source.Ref) (source.Fetched, error) {
	var r FakeRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Fetched{}, err
	}
	if err := a.FetchErrs[r.Name]; err != nil {
		return source.Fetched{}, err
	}
	v, ok := a.Videos[r.Name]
	if !ok {
		return source.Fetched{}, &source.Error{Kind: source.NotFound, Message: "视频不存在、已删除或不可见"}
	}
	return v, nil
}

// FakeSearcher 实现 Collector、SharedLinkMatcher、Searcher 与 Authenticator 的假适配器，
// 用于测试源搜索、单集结构化目标绑定、无链接季绑定与共享链接多源消歧。
type FakeSearcher struct {
	AdapterID         string
	DisplayName       string
	Auth              *source.AuthStatus
	SharedPrefixes    []string
	Works             []source.SearchWork
	SearchErr         error
	CollectionsByWork map[string][]source.CollectionCandidate
	EpisodesByWork    map[string][]source.WorkEpisode
	EpisodesErr       error
	LinkCollections   map[string][]source.CollectionCandidate
	Collections       map[string]source.Collection
	ListErr           error
	Videos            map[string]source.Fetched
	FetchErrs         map[string]error

	mu     sync.Mutex
	lists  int
	parses int
}

var (
	_ source.SharedLinkMatcher = (*FakeSearcher)(nil)
	_ source.Searcher          = (*FakeSearcher)(nil)
	_ source.Authenticator     = (*FakeSearcher)(nil)
)

type fakeSearchCollectionRef struct {
	Work string `json:"work"`
	Type string `json:"type"`
}

// FakeSearchCollectionRef 构造 FakeSearcher 使用的合集 Ref。
func FakeSearchCollectionRef(work, typ string) source.CollectionRef {
	b, _ := json.Marshal(fakeSearchCollectionRef{Work: work, Type: typ})
	return b
}

func (s *FakeSearcher) ID() string {
	if s.AdapterID != "" {
		return s.AdapterID
	}
	return "searchfake"
}

func (s *FakeSearcher) Name() string {
	if s.DisplayName != "" {
		return s.DisplayName
	}
	return "搜索假源"
}

func (s *FakeSearcher) AuthStatus() *source.AuthStatus { return s.Auth }

func (s *FakeSearcher) CheckAuth(context.Context) (*source.AuthStatus, error) { return s.Auth, nil }

func (s *FakeSearcher) Describe(ref source.Ref) (source.Display, error) {
	var r FakeRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Display{}, err
	}
	return source.Display{Label: s.Name() + " " + r.Name}, nil
}

func (s *FakeSearcher) DescribeCollection(ref source.CollectionRef) (source.Display, error) {
	var r fakeSearchCollectionRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Display{}, err
	}
	label := s.Name() + " 本篇"
	if r.Type == "SPECIAL" {
		label = s.Name() + " 特别篇"
	}
	return source.Display{Label: label}, nil
}

func (s *FakeSearcher) Fetch(_ context.Context, ref source.Ref) (source.Fetched, error) {
	var r FakeRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Fetched{}, err
	}
	s.mu.Lock()
	fetchErr := s.FetchErrs[r.Name]
	v, ok := s.Videos[r.Name]
	s.mu.Unlock()
	if fetchErr != nil {
		return source.Fetched{}, fetchErr
	}
	if !ok {
		return source.Fetched{}, &source.Error{Kind: source.NotFound, Message: "分集不存在"}
	}
	return v, nil
}

func (s *FakeSearcher) MatchCollectionLink(link string) bool {
	return slices.ContainsFunc(s.SharedPrefixes, func(p string) bool { return strings.HasPrefix(link, p) })
}

func (s *FakeSearcher) ParseCollectionLink(_ context.Context, link string) ([]source.CollectionCandidate, error) {
	s.mu.Lock()
	s.parses++
	s.mu.Unlock()
	if s.Auth != nil && !s.Auth.Configured {
		return nil, &source.Error{Kind: source.AuthRequired, Message: s.Name() + " 未配置凭据"}
	}
	if cands, ok := s.LinkCollections[link]; ok {
		return cands, nil
	}
	if s.MatchCollectionLink(link) {
		return nil, &source.Error{Kind: source.NotFound, Message: s.Name() + " 作品不存在"}
	}
	return nil, source.ErrUnrecognized
}

func (s *FakeSearcher) ListCollection(_ context.Context, ref source.CollectionRef) (source.Collection, error) {
	s.mu.Lock()
	s.lists++
	listErr := s.ListErr
	s.mu.Unlock()
	if listErr != nil {
		return source.Collection{}, listErr
	}
	var r fakeSearchCollectionRef
	if err := json.Unmarshal(ref, &r); err != nil {
		return source.Collection{}, err
	}
	key := r.Work + ":" + r.Type
	s.mu.Lock()
	col, ok := s.Collections[key]
	s.mu.Unlock()
	if !ok {
		return source.Collection{}, &source.Error{Kind: source.NotFound, Message: "合集不存在"}
	}
	return col, nil
}

func (s *FakeSearcher) SearchWorks(_ context.Context, keyword string) ([]source.SearchWork, error) {
	if s.SearchErr != nil {
		return nil, s.SearchErr
	}
	q := strings.TrimSpace(keyword)
	out := make([]source.SearchWork, 0, len(s.Works))
	for _, w := range s.Works {
		if strings.Contains(strings.ToLower(w.Title), strings.ToLower(q)) {
			out = append(out, w)
		}
	}
	return out, nil
}

func (s *FakeSearcher) WorkCollections(_ context.Context, workID string) ([]source.CollectionCandidate, error) {
	s.mu.Lock()
	s.parses++
	s.mu.Unlock()
	if strings.TrimSpace(workID) == "" || workID == "bad" {
		return nil, &source.Error{Kind: source.InvalidLink, Message: "无效的作品编号"}
	}
	cands, ok := s.CollectionsByWork[workID]
	if !ok {
		return nil, &source.Error{Kind: source.NotFound, Message: "作品不存在"}
	}
	return cands, nil
}

func (s *FakeSearcher) WorkEpisodes(_ context.Context, workID string) ([]source.WorkEpisode, error) {
	if s.EpisodesErr != nil {
		return nil, s.EpisodesErr
	}
	if strings.TrimSpace(workID) == "" || workID == "bad" {
		return nil, &source.Error{Kind: source.InvalidLink, Message: "无效的作品编号"}
	}
	eps, ok := s.EpisodesByWork[workID]
	if !ok {
		return nil, &source.Error{Kind: source.NotFound, Message: "作品不存在"}
	}
	return eps, nil
}

func (s *FakeSearcher) EncodeTarget(ref source.Ref) (string, error) { return EncodeFakeTarget(ref) }

func (s *FakeSearcher) ResolveTarget(target string) (source.Ref, error) {
	return ResolveFakeTarget(target)
}

func (s *FakeSearcher) ListCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lists
}

func (s *FakeSearcher) ParseCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.parses
}
