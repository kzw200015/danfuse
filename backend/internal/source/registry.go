package source

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	// ErrAdapterNotFound Registry 按 ID 查不到适配器时返回。
	ErrAdapterNotFound = errors.New("source: adapter not found")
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

// Registry 已注册的源适配器，收口所有能力查询与链接分发。
type Registry struct {
	adapters []Adapter
}

// NewRegistry 按给定顺序注册，ParseLink / ParseCollectionLink 也按这个顺序询问。
func NewRegistry(adapters ...Adapter) *Registry {
	registered := make([]Adapter, 0, len(adapters))
	for _, a := range adapters {
		if a != nil {
			registered = append(registered, a)
		}
	}
	return &Registry{adapters: registered}
}

// Get 按 binding_remotes.adapter 取适配器；没有注册这个 ID 时返回包装了 ErrAdapterNotFound 的错误。
func (r *Registry) Get(id string) (Adapter, error) {
	i := slices.IndexFunc(r.adapters, func(a Adapter) bool { return a.ID() == id })
	if i < 0 {
		return nil, fmt.Errorf("%w: %q", ErrAdapterNotFound, id)
	}
	return r.adapters[i], nil
}

// GetCollection 按 season_binding_collections.adapter 取支持合集的适配器；未注册或不支持合集时返回错误。
func (r *Registry) GetCollection(id string) (CollectionAdapter, error) {
	a, err := r.Get(id)
	if err != nil {
		return nil, err
	}
	ca, ok := a.(CollectionAdapter)
	if !ok {
		return nil, fmt.Errorf("source: adapter %q does not support collections", id)
	}
	return ca, nil
}

// GetSearcher 按适配器 ID 取支持搜索能力的适配器；未注册返回 ErrAdapterNotFound，不支持返回 ErrSearchUnsupported。
func (r *Registry) GetSearcher(id string) (Searcher, error) {
	a, err := r.Get(id)
	if err != nil {
		return nil, err
	}
	s, ok := a.(Searcher)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrSearchUnsupported, id)
	}
	return s, nil
}

// ParseLink 依次交给实现 LinkResolver 的适配器，返回第一个认识这个链接的适配器和规范化的 ref。
// 原文都不认识时，尝试从分享文本提取首个 HTTP(S) URL 再询问一次。
// 适配器返回 ErrUnrecognized 以外的错误时直接返回；都不认识时返回 Kind 为 InvalidLink 的 *Error（"无法识别的链接"）。
func (r *Registry) ParseLink(ctx context.Context, link string) (LinkResolver, Ref, error) {
	return firstRecognized(r.adapters, link, func(a LinkResolver, target string) (Ref, error) {
		return a.ParseLink(ctx, target)
	})
}

// ParseCollectionLink 依次交给实现 CollectionAdapter 的适配器，返回第一个认识这个链接的适配器和它给出的候选。
// 原文都不认识时，尝试从分享文本提取首个 HTTP(S) URL 再询问一次。
// 适配器返回 ErrUnrecognized 以外的错误时直接返回；都不认识时返回 Kind 为 InvalidLink 的 *Error（"无法识别的链接"）。
func (r *Registry) ParseCollectionLink(ctx context.Context, link string) (CollectionAdapter, []CollectionCandidate, error) {
	return firstRecognized(r.adapters, link, func(a CollectionAdapter, target string) ([]CollectionCandidate, error) {
		return a.ParseCollectionLink(ctx, target)
	})
}

// CheckAuth 按需检测指定适配器的凭据健康状态（由 Registry 收口能力探测）。
func (r *Registry) CheckAuth(ctx context.Context, adapterID string) (*AuthStatus, error) {
	a, err := r.Get(adapterID)
	if err != nil {
		return nil, err
	}
	checker, ok := a.(AuthChecker)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrAuthCheckUnsupported, adapterID)
	}
	status, err := checker.CheckAuth(ctx)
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
func (r *Registry) Descriptors() []Descriptor {
	out := make([]Descriptor, 0, len(r.adapters))
	for _, a := range r.adapters {
		_, canLink := a.(LinkResolver)
		_, canCollection := a.(CollectionAdapter)
		_, canSearch := a.(Searcher)
		_, checkable := a.(AuthChecker)
		var auth *AuthStatus
		if reporter, ok := a.(AuthReporter); ok {
			if raw := reporter.AuthStatus(); raw != nil {
				cp := *raw
				cp.Checkable = checkable
				auth = &cp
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
			Auth: auth,
		})
	}
	return out
}

// firstRecognized 依次用 parse 询问实现 A 的适配器，返回第一个认识链接的适配器和它的结果；
// 若所有适配器均返回 ErrUnrecognized，则尝试从分享文本中提取首个 URL 再询问一次。
func firstRecognized[A Adapter, T any](adapters []Adapter, link string, parse func(A, string) (T, error)) (A, T, error) {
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
		if extracted, ok := extractURL(link); ok {
			a, v, _, err = tryOnce(extracted)
		}
	}
	return a, v, err
}
