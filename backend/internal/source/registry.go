package source

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Capabilities 源适配器具备的能力清单，由注册表从可选接口推导。
type Capabilities struct {
	Link           bool
	CollectionLink bool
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

// Get 按 binding_remotes.adapter 取适配器；没有注册这个 ID 时返回错误，调用方按服务器内部错误处理。
func (r *Registry) Get(id string) (Adapter, error) {
	i := slices.IndexFunc(r.adapters, func(a Adapter) bool { return a.ID() == id })
	if i < 0 {
		return nil, fmt.Errorf("source: unknown adapter %q", id)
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

// ParseLink 依次交给实现 LinkResolver 的适配器，返回第一个认识这个链接的适配器和规范化的 ref。
// 适配器返回 ErrUnrecognized 以外的错误时直接返回；都不认识时返回 Kind 为 InvalidLink 的 *Error（"无法识别的链接"）。
func (r *Registry) ParseLink(ctx context.Context, link string) (LinkResolver, Ref, error) {
	return firstRecognized(r.adapters, func(a LinkResolver) (Ref, error) { return a.ParseLink(ctx, link) })
}

// ParseCollectionLink 依次交给实现 CollectionAdapter 的适配器，返回第一个认识这个链接的适配器和它给出的候选。
// 适配器返回 ErrUnrecognized 以外的错误时直接返回；都不认识时返回 Kind 为 InvalidLink 的 *Error（"无法识别的链接"）。
func (r *Registry) ParseCollectionLink(ctx context.Context, link string) (CollectionAdapter, []CollectionCandidate, error) {
	return firstRecognized(r.adapters, func(a CollectionAdapter) ([]CollectionCandidate, error) { return a.ParseCollectionLink(ctx, link) })
}

// Descriptors 按注册顺序返回全部已注册源适配器的能力与凭据状态。
func (r *Registry) Descriptors() []Descriptor {
	out := make([]Descriptor, 0, len(r.adapters))
	for _, a := range r.adapters {
		_, canLink := a.(LinkResolver)
		_, canCollection := a.(CollectionAdapter)
		var auth *AuthStatus
		if reporter, ok := a.(AuthReporter); ok {
			auth = reporter.AuthStatus()
		}
		out = append(out, Descriptor{
			ID:   a.ID(),
			Name: a.Name(),
			Capabilities: Capabilities{
				Link:           canLink,
				CollectionLink: canCollection,
			},
			Auth: auth,
		})
	}
	return out
}

// firstRecognized 依次用 parse 询问实现 A 的适配器，返回第一个认识链接的适配器和它的结果，规则见 Registry.ParseLink。
func firstRecognized[A Adapter, T any](adapters []Adapter, parse func(A) (T, error)) (A, T, error) {
	var zeroA A
	var zeroT T
	for _, raw := range adapters {
		a, ok := raw.(A)
		if !ok {
			continue
		}
		v, err := parse(a)
		switch {
		case errors.Is(err, ErrUnrecognized):
			continue
		case err != nil:
			return zeroA, zeroT, err
		}
		return a, v, nil
	}
	return zeroA, zeroT, &Error{Kind: InvalidLink, Message: "无法识别的链接"}
}
