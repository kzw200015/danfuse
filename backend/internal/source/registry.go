package source

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	// ErrAdapterNotFound Registry 按 ID 查不到适配器时返回。
	ErrAdapterNotFound = errors.New("source: adapter not found")
	// ErrCollectionUnsupported 适配器不支持合集季绑定时返回。
	ErrCollectionUnsupported = errors.New("source: adapter does not support collections")
	// ErrAuthCheckUnsupported 适配器不支持按需凭据检测时返回。
	ErrAuthCheckUnsupported = errors.New("source: adapter does not support auth check")
	// ErrSearchUnsupported 适配器不支持搜索能力时返回。
	ErrSearchUnsupported = errors.New("source: adapter does not support search")
)

var shareURLPattern = regexp.MustCompile(`https?://[^\s<>"'\]）】》」』，。！？；：、]+`)

// extractURL 从分享文案（例如 App 复制的“【标题】 https://b23.tv/xxx”）中提取首个合法的 HTTP(S) URL。
// 仅在提取出的链接与原文 trim 后不同、且通过 url.Parse 基本结构校验时返回 true。
func extractURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	loc := shareURLPattern.FindString(trimmed)
	if loc == "" {
		return "", false
	}
	candidate := strings.TrimRight(loc, ".,;:!?)}")
	if candidate == "" || candidate == trimmed {
		return "", false
	}
	u, err := url.Parse(candidate)
	if err != nil || u.Host == "" {
		return "", false
	}
	return candidate, true
}

// Capabilities 源适配器具备的能力清单，由注册表从可选接口推导。
type Capabilities struct {
	Link           bool
	CollectionLink bool
	Search         bool
}

// Descriptor 已注册源适配器的静态描述与当前凭据状态。
type Descriptor struct {
	ID           string
	Name         string
	Capabilities Capabilities
	Auth         *AuthStatus
}

// Provider 按请求上下文按需提供源适配器实例（供动态热重载管理器注入）。
type Provider interface {
	Get(ctx context.Context, id string) (Adapter, error)
	All(ctx context.Context) ([]Adapter, error)
}

type staticProvider struct {
	adapters []Adapter
}

var _ Provider = (*staticProvider)(nil)

func (p *staticProvider) Get(_ context.Context, id string) (Adapter, error) {
	i := slices.IndexFunc(p.adapters, func(a Adapter) bool { return a.ID() == id })
	if i < 0 {
		return nil, fmt.Errorf("%w: %q", ErrAdapterNotFound, id)
	}
	return p.adapters[i], nil
}

func (p *staticProvider) All(_ context.Context) ([]Adapter, error) {
	return p.adapters, nil
}

// Registry 已注册的源适配器，收口所有能力查询与链接分发。
type Registry struct {
	provider Provider
}

// NewRegistry 按给定顺序构造静态注册表，ParseEpisodeLink 与合集链接回退询问也按这个顺序进行。
func NewRegistry(adapters ...Adapter) *Registry {
	registered := make([]Adapter, 0, len(adapters))
	for _, a := range adapters {
		if a != nil {
			registered = append(registered, a)
		}
	}
	return &Registry{provider: &staticProvider{adapters: registered}}
}

// NewDynamicRegistry 使用动态提供器构造注册表，每次读取时按上下文实时解析最新适配器实例。
func NewDynamicRegistry(provider Provider) *Registry {
	if provider == nil {
		return NewRegistry()
	}
	return &Registry{provider: provider}
}

// Get 按 binding_remotes.adapter 取适配器；没有注册这个 ID 时返回包装了 ErrAdapterNotFound 的错误。
func (r *Registry) Get(ctx context.Context, id string) (Adapter, error) {
	return r.provider.Get(ctx, id)
}

// AdapterOption 多源链接消歧时供用户选择的适配器项。
type AdapterOption struct {
	ID   string
	Name string
}

// CollectionLinkResult ResolveCollectionLink 的解析结果：
//   - 命中单个适配器：Adapter 与 Candidates 非空，Adapters 为空；
//   - 未指定 adapter 且命中多个可用适配器：Adapters 包含全部候选适配器（不发任何上游请求），Adapter 为 nil。
type CollectionLinkResult struct {
	Adapter    Collector
	Candidates []CollectionCandidate
	Adapters   []AdapterOption
}

// ResolveLinkKind 集面板统一链接解析的结果种类。
type ResolveLinkKind string

const (
	ResolveLinkEpisode    ResolveLinkKind = "episode"
	ResolveLinkAdapters   ResolveLinkKind = "adapters"
	ResolveLinkCollection ResolveLinkKind = "collection"
)

// EpisodeGroup 作品/合集链接展开后的单个分组。
type EpisodeGroup struct {
	Group      string
	GroupLabel string
	Items      []EpisodeOption
}

// EpisodeOption 作品/合集链接展开后的单个可选分集。
type EpisodeOption struct {
	EpisodeNumber string
	Title         string
	Target        string
}

// LinkResolveResult ResolveLink 的统一解析结果。
type LinkResolveResult struct {
	Kind        ResolveLinkKind
	Adapter     string
	AdapterName string
	Target      string
	Title       string
	Adapters    []AdapterOption
	Groups      []EpisodeGroup
}

// GetCollector 按 season_binding_collections.adapter 取支持合集的适配器；未注册返回 ErrAdapterNotFound，不支持合集返回 ErrCollectionUnsupported。
func (r *Registry) GetCollector(ctx context.Context, id string) (Collector, error) {
	a, err := r.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	c, ok := a.(Collector)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrCollectionUnsupported, id)
	}
	return c, nil
}

// GetSearcher 按适配器 ID 取支持搜索能力的适配器；未注册返回 ErrAdapterNotFound，不支持返回 ErrSearchUnsupported。
func (r *Registry) GetSearcher(ctx context.Context, id string) (Searcher, error) {
	a, err := r.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	s, ok := a.(Searcher)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrSearchUnsupported, id)
	}
	return s, nil
}

// ParseEpisodeLink 依次交给实现 EpisodeLinker 的适配器，返回第一个认识这个链接的适配器和规范化的 ref。
// 原文都不认识时，尝试从分享文本提取首个 HTTP(S) URL 再询问一次。
// 适配器返回 ErrUnrecognized 以外的错误时直接返回；都不认识时返回 Kind 为 InvalidLink 的 *Error（"无法识别的链接"）。
func (r *Registry) ParseEpisodeLink(ctx context.Context, link string) (EpisodeLinker, Ref, error) {
	adapters, err := r.provider.All(ctx)
	if err != nil {
		return nil, nil, err
	}
	return firstRecognized(adapters, link, "", false, func(a EpisodeLinker, target string) (Ref, error) {
		return a.ParseEpisodeLink(ctx, target)
	})
}

// ResolveCollectionLink 解析合集链接，支持显式指定 adapter 与共享链接的无网络预认领消歧：
//   - adapterID 非空时直达该适配器（未注册返回 ErrAdapterNotFound，不支持合集返回 ErrCollectionUnsupported），
//     原文不认领时尝试提取分享文本中的首个 URL 再试一次，仍不认领返回 InvalidLink；
//   - adapterID 为空时，先用所有实现 SharedLinkMatcher 的适配器在本地无网络预认领：
//     命中多个当前可用源时直接返回 Adapters 候选清单（不发任何上游请求）；
//     命中 1 个可用源时直接由该源解析；全部认领源均未配置凭据时返回 AuthRequired；
//     无预认领命中时退回按注册顺序逐个询问，全部不认领则提取分享文本中的 URL 重试一次。
func (r *Registry) ResolveCollectionLink(ctx context.Context, link, adapterID string) (CollectionLinkResult, error) {
	if adapterID != "" {
		a, err := r.GetCollector(ctx, adapterID)
		if err != nil {
			return CollectionLinkResult{}, err
		}
		cands, err := a.ParseCollectionLink(ctx, link)
		if errors.Is(err, ErrUnrecognized) {
			if extracted, ok := extractURL(link); ok {
				cands, err = a.ParseCollectionLink(ctx, extracted)
			}
		}
		if errors.Is(err, ErrUnrecognized) {
			return CollectionLinkResult{}, &Error{Kind: InvalidLink, Message: "该弹幕源无法识别此链接"}
		}
		if err != nil {
			return CollectionLinkResult{}, err
		}
		return CollectionLinkResult{Adapter: a, Candidates: cands}, nil
	}

	adapters, err := r.provider.All(ctx)
	if err != nil {
		return CollectionLinkResult{}, err
	}

	if res, matched, err := resolveMatchedCollection(ctx, adapters, link); matched {
		return res, err
	}
	extracted, hasExtracted := extractURL(link)
	if hasExtracted {
		if res, matched, err := resolveMatchedCollection(ctx, adapters, extracted); matched {
			return res, err
		}
	}

	adapter, cands, err := firstRecognized(adapters, link, extracted, true, func(a Collector, target string) ([]CollectionCandidate, error) {
		return a.ParseCollectionLink(ctx, target)
	})
	if err != nil {
		return CollectionLinkResult{}, err
	}
	return CollectionLinkResult{Adapter: adapter, Candidates: cands}, nil
}

// ResolveLink 集面板统一的只读链接解析入口：
//   - 显式指定 adapterID 时直接按合集链接交给该适配器解析并展开分组；
//   - 未指定 adapterID 时先尝试单集链接（ParseEpisodeLink），命中则返回 episode；
//     单集解析遇到非 InvalidLink 错误时直接透传，仅在 InvalidLink 时回退到 ResolveCollectionLink，
//     多源共享返回 adapters（不发上游请求），单源则展开全部候选合集分组。
func (r *Registry) ResolveLink(ctx context.Context, link, adapterID string) (LinkResolveResult, error) {
	if adapterID == "" {
		epAdapter, ref, err := r.ParseEpisodeLink(ctx, link)
		if err == nil {
			target, err := epAdapter.EncodeTarget(ref)
			if err != nil {
				return LinkResolveResult{}, fmt.Errorf("encode target for %s: %w", epAdapter.ID(), err)
			}
			return LinkResolveResult{
				Kind:    ResolveLinkEpisode,
				Adapter: epAdapter.ID(),
				Target:  target,
			}, nil
		}
		if srcErr, ok := errors.AsType[*Error](err); !ok || srcErr.Kind != InvalidLink {
			return LinkResolveResult{}, err
		}
	}

	colRes, err := r.ResolveCollectionLink(ctx, link, adapterID)
	if err != nil {
		return LinkResolveResult{}, err
	}
	if len(colRes.Adapters) > 0 {
		return LinkResolveResult{
			Kind:     ResolveLinkAdapters,
			Adapters: colRes.Adapters,
		}, nil
	}
	return expandCollectionCandidates(ctx, colRes.Adapter, colRes.Candidates)
}

func expandCollectionCandidates(ctx context.Context, adapter Collector, candidates []CollectionCandidate) (LinkResolveResult, error) {
	groups := make([]EpisodeGroup, 0, len(candidates))
	var workTitle string
	for _, cand := range candidates {
		var (
			col Collection
			err error
		)
		if cand.Collection != nil {
			col = *cand.Collection
		} else {
			col, err = adapter.ListCollection(ctx, cand.Ref)
			if err != nil {
				return LinkResolveResult{}, err
			}
		}
		if workTitle == "" {
			workTitle = strings.TrimSpace(col.Title)
		}
		groupLabel, err := resolveGroupLabel(adapter, cand)
		if err != nil {
			return LinkResolveResult{}, err
		}
		items, err := expandCollectionItems(adapter, col)
		if err != nil {
			return LinkResolveResult{}, err
		}
		groups = append(groups, EpisodeGroup{
			Group:      cand.Kind,
			GroupLabel: groupLabel,
			Items:      items,
		})
	}
	return LinkResolveResult{
		Kind:        ResolveLinkCollection,
		Adapter:     adapter.ID(),
		AdapterName: adapter.Name(),
		Title:       workTitle,
		Groups:      groups,
	}, nil
}

func resolveGroupLabel(adapter Collector, cand CollectionCandidate) (string, error) {
	d, err := adapter.DescribeCollection(cand.Ref)
	if err != nil {
		return "", fmt.Errorf("describe collection for %s: %w", adapter.ID(), err)
	}
	return cmp.Or(
		strings.TrimSpace(strings.TrimPrefix(d.Label, adapter.Name())),
		strings.TrimSpace(d.Label),
		cand.Kind,
	), nil
}

func expandCollectionItems(adapter Adapter, col Collection) ([]EpisodeOption, error) {
	seen := make(map[string]struct{}, len(col.Items))
	items := make([]EpisodeOption, 0, len(col.Items))
	title := strings.TrimSpace(col.Title)
	titlePrefix := ""
	if title != "" {
		titlePrefix = title + LabelSeparator
	}
	for _, it := range col.Items {
		target, err := adapter.EncodeTarget(it.Ref)
		if err != nil {
			return nil, fmt.Errorf("encode target for %s: %w", adapter.ID(), err)
		}
		if _, dup := seen[target]; dup {
			continue
		}
		seen[target] = struct{}{}

		items = append(items, EpisodeOption{
			EpisodeNumber: resolvedEpisodeNumber(col.NumberedByRule, it),
			Title:         resolvedEpisodeTitle(it.Label, titlePrefix, title),
			Target:        target,
		})
	}
	return items, nil
}

func resolvedEpisodeNumber(numberedByRule bool, it CollectionItem) string {
	if numberedByRule {
		return ""
	}
	if it.Unmatched == "" {
		if it.Number > 0 {
			return strconv.Itoa(it.Number)
		}
		return ""
	}
	if raw, ok := parseNotInteger(it.Unmatched); ok {
		return raw
	}
	return ""
}

func resolvedEpisodeTitle(label, titlePrefix, fallback string) string {
	s := strings.TrimSpace(label)
	if titlePrefix != "" {
		if trimmed, ok := strings.CutPrefix(s, titlePrefix); ok {
			if trimmed = strings.TrimSpace(trimmed); trimmed != "" {
				return trimmed
			}
		}
	}
	return cmp.Or(s, fallback)
}

func resolveMatchedCollection(ctx context.Context, adapters []Adapter, target string) (CollectionLinkResult, bool, error) {
	var allMatched, availableMatched []Collector
	for _, raw := range adapters {
		m, ok := raw.(SharedLinkMatcher)
		if !ok || !m.MatchCollectionLink(target) {
			continue
		}
		allMatched = append(allMatched, m)
		if isAdapterAvailable(m) {
			availableMatched = append(availableMatched, m)
		}
	}
	if len(allMatched) == 0 {
		return CollectionLinkResult{}, false, nil
	}

	switch {
	case len(availableMatched) > 1:
		opts := make([]AdapterOption, len(availableMatched))
		for i, a := range availableMatched {
			opts[i] = AdapterOption{ID: a.ID(), Name: a.Name()}
		}
		return CollectionLinkResult{Adapters: opts}, true, nil
	case len(availableMatched) == 1:
		cands, err := availableMatched[0].ParseCollectionLink(ctx, target)
		if err != nil {
			return CollectionLinkResult{}, true, err
		}
		return CollectionLinkResult{Adapter: availableMatched[0], Candidates: cands}, true, nil
	default:
		// 全部认领该链接的适配器均未配置凭据：先交首位适配器返回其精确 AuthRequired 提示，否则由注册表兜底返回 AuthRequired。
		if _, err := allMatched[0].ParseCollectionLink(ctx, target); err != nil {
			return CollectionLinkResult{}, true, err
		}
		msg := fmt.Sprintf("%s 未配置凭据", allMatched[0].Name())
		if auth, ok := allMatched[0].(Authenticator); ok {
			if st := auth.AuthStatus(); st != nil && st.Detail != "" {
				msg = st.Detail
			}
		}
		return CollectionLinkResult{}, true, &Error{Kind: AuthRequired, Message: msg}
	}
}

// isAdapterAvailable 判定适配器当前是否可用：无需凭据，或凭据已配置。
func isAdapterAvailable(a Adapter) bool {
	auth, ok := a.(Authenticator)
	if !ok {
		return true
	}
	st := auth.AuthStatus()
	return st == nil || st.Configured
}

// CheckAuth 按需检测指定适配器的凭据健康状态（由 Registry 收口能力探测）。
func (r *Registry) CheckAuth(ctx context.Context, adapterID string) (*AuthStatus, error) {
	a, err := r.Get(ctx, adapterID)
	if err != nil {
		return nil, err
	}
	auth, ok := a.(Authenticator)
	if !ok || auth.AuthStatus() == nil {
		return nil, fmt.Errorf("%w: %q", ErrAuthCheckUnsupported, adapterID)
	}
	status, err := auth.CheckAuth(ctx)
	if err != nil {
		return nil, err
	}
	if status != nil {
		cp := *status
		cp.Checkable = true
		return &cp, nil
	}
	return nil, nil
}

// Descriptors 按注册顺序返回全部已注册源适配器的能力与凭据状态。
func (r *Registry) Descriptors(ctx context.Context) ([]Descriptor, error) {
	adapters, err := r.provider.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Descriptor, 0, len(adapters))
	for _, a := range adapters {
		_, canLink := a.(EpisodeLinker)
		_, canCollection := a.(Collector)
		_, canSearch := a.(Searcher)
		var authStatus *AuthStatus
		if auth, ok := a.(Authenticator); ok {
			if raw := auth.AuthStatus(); raw != nil {
				cp := *raw
				cp.Checkable = true
				authStatus = &cp
			}
		}
		out = append(out, Descriptor{
			ID:   a.ID(),
			Name: a.Name(),
			Capabilities: Capabilities{
				Link:           canLink,
				CollectionLink: canCollection,
				Search:         canSearch,
			},
			Auth: authStatus,
		})
	}
	return out, nil
}

// firstRecognized 依次用 parse 询问实现 A 的适配器，返回第一个认识链接的适配器和它的结果；
// 若所有适配器均返回 ErrUnrecognized，则尝试从分享文本中提取首个 URL 再询问一次。
// extractedKnown 为 true 时直接复用调用方已计算好的 extracted（空串表示无可提取 URL），避免重复跑正则。
func firstRecognized[A Adapter, T any](adapters []Adapter, link, extracted string, extractedKnown bool, parse func(A, string) (T, error)) (A, T, error) {
	var zeroA A
	var zeroT T
	tryOnce := func(target string) (A, T, bool, error) {
		for _, raw := range adapters {
			a, ok := raw.(A)
			if !ok {
				continue
			}
			v, err := parse(a, target)
			switch {
			case errors.Is(err, ErrUnrecognized):
				continue
			case err != nil:
				return zeroA, zeroT, false, err
			}
			return a, v, false, nil
		}
		return zeroA, zeroT, true, &Error{Kind: InvalidLink, Message: "无法识别的链接"}
	}
	a, v, unrecognized, err := tryOnce(link)
	if unrecognized {
		if !extractedKnown {
			extracted, _ = extractURL(link)
		}
		if extracted != "" {
			a, v, _, err = tryOnce(extracted)
		}
	}
	return a, v, err
}
