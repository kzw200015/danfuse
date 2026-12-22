package source

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// AuthHealth 源适配器凭据的内存态健康状态。
type AuthHealth string

const (
	AuthHealthValid   AuthHealth = "valid"
	AuthHealthInvalid AuthHealth = "invalid"
)

// AuthStatus 源适配器的凭据配置与健康状态。
type AuthStatus struct {
	Configured bool
	Detail     string
	Health     AuthHealth // 内存态健康状态：""（未知）、"valid"（有效）、"invalid"（失效）
	CheckedAt  *time.Time // 最近一次健康检测或状态变更时间
	Checkable  bool       // 是否支持按需检测（由 Registry 自动填充）
}

// Authenticator 支持凭据状态上报与按需探活的可选能力接口，由 Registry 统一收口查询与检测。
// AuthStatus 返回 nil 表示该适配器无需凭据。
type Authenticator interface {
	Adapter
	AuthStatus() *AuthStatus
	CheckAuth(ctx context.Context) (*AuthStatus, error)
}

// AuthTracker 源适配器通用的内存态凭据健康追踪器（不入库，遵守 ADR 0013）：
// 维护单调递增的请求逻辑序号，按序号拦截乱序回调，并发安全地读写凭据健康态与检测时刻。
type AuthTracker struct {
	seq         atomic.Uint64
	mu          sync.RWMutex
	health      AuthHealth
	detail      string
	checkedAt   *time.Time
	observedSeq uint64
}

// NextSeq 分配一个单调递增的请求逻辑序号，供业务请求与主动探活共用。
func (t *AuthTracker) NextSeq() uint64 {
	return t.seq.Add(1)
}

// Status 返回当前凭据状态快照；configured 为 false 时返回未配置态与 unconfiguredDetail。
func (t *AuthTracker) Status(configured bool, unconfiguredDetail string) *AuthStatus {
	if !configured {
		return &AuthStatus{
			Configured: false,
			Detail:     unconfiguredDetail,
		}
	}
	t.mu.RLock()
	st := t.snapshotLocked()
	t.mu.RUnlock()
	return st
}

// Update 按请求序号单调更新内存态健康状态：跳过早于最近一次已采纳请求的乱序回调，
// 始终返回更新后的快照（Configured 恒为 true）。
func (t *AuthTracker) Update(seq uint64, health AuthHealth, detail string) *AuthStatus {
	t.mu.Lock()
	if seq > t.observedSeq {
		t.health = health
		t.detail = detail
		t.observedSeq = seq
		t.checkedAt = new(time.Now().UTC())
	}
	st := t.snapshotLocked()
	t.mu.Unlock()
	return st
}

func (t *AuthTracker) snapshotLocked() *AuthStatus {
	var checkedCopy *time.Time
	if t.checkedAt != nil {
		checkedCopy = new(*t.checkedAt)
	}
	return &AuthStatus{
		Configured: true,
		Detail:     t.detail,
		Health:     t.health,
		CheckedAt:  checkedCopy,
	}
}
