// Package source 源适配器的接口：与某个平台通信，把用户贴的链接认成弹幕源或合集，拉取弹幕、列出合集。
// 适配器只负责请求、限速、重试、解析，不含匹配、缓存和存储决策，不访问数据库。
// 各平台的适配器在子包里（bilibili、bahamut、animeko、dandanplay），由 app 注册进 Registry；业务代码只依赖这里的接口。
//   - adapter.go：适配器的接口与交换的类型（Ref、Fetched）；collection.go：合集的类型；search.go：搜索能力接口与类型；
//   - error.go：适配器的错误；http.go：跨适配器共用的限速、重试与响应体读取原语；
//   - registry.go：按链接与能力分发给适配器的注册表。
package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

// Ref 弹幕源在平台内的引用，是适配器自己定义的 JSON，存入 binding_remotes.ref（jsonb），
// 参与唯一约束 (episode_id, adapter, ref)。适配器之外的代码不解析它。
type Ref []byte

// CanonicalRef 返回 ref 的规范写法，用来比较两个 ref 是不是同一个弹幕源：对象的键按顺序排列、没有多余的空格、
// 数字保留原文（大整数不丢精度）、字符串的转义统一。从 jsonb 读出的文本带空格、键会重排，不能直接逐字节比较。
// 季绑定的派生把适配器列出的、条目表里存的和绑定上存的 ref 都经它规范化后再比较。
// ref 不是单个 JSON 值时原样返回（数据库和适配器给出的 ref 都是合法的 JSON，不会走到这里）。
func CanonicalRef(ref Ref) string {
	dec := json.NewDecoder(bytes.NewReader(ref))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return string(ref)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return string(ref)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return string(ref)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// Adapter 源适配器的最小核心接口。
// 只适用于按 ref 能重新拉取的弹幕源：弹幕文件没有链接、不能重新拉取，不是这个接口的实现。
// 贴链接解析（LinkResolver）、合集（CollectionAdapter）和凭据状态上报（AuthReporter）均为可选能力接口。
type Adapter interface {
	// ID 存入 binding_remotes.adapter、season_binding_collections.adapter，一经发布不能再改。
	ID() string
	// Name 展示给用户的来源名称（例如"B 站"）。
	Name() string
	// Describe 由 ref 生成展示用的弹幕源链接和标签，纯计算，不联网。Display.URL 允许为空串。
	Describe(ref Ref) (Display, error)
	// EncodeTarget 将规范化单集 ref 编码为不透明短字符串目标（供前端回传创建绑定），纯计算，不联网。
	EncodeTarget(ref Ref) (string, error)
	// ResolveTarget 校验并还原不透明单集目标为规范化单集 ref，纯计算，不联网；非法目标返回 Kind 为 InvalidLink 的 *Error。
	ResolveTarget(target string) (Ref, error)
	// Fetch 按 ref 重新解析出当前的弹幕源（例如 B 站每次重新取 cid），取标题、时长和全部弹幕。
	// 每条弹幕自带 Platform 与 SourceID。全有或全无：任何一个请求最终失败，整次返回 *Error，不返回部分弹幕。
	// 重试已在内部做完；总时限由调用方的 ctx 决定，超时也返回 Kind 为 Upstream 的 *Error。
	Fetch(ctx context.Context, ref Ref) (Fetched, error)
}

// LinkResolver 支持单集贴链接的源适配器。
type LinkResolver interface {
	Adapter
	// ParseLink 识别集面板贴的链接并返回规范化的 ref：同一个弹幕源不论链接怎么写，ref 都相同。
	// 不是本平台的链接返回 ErrUnrecognized；是本平台的但不能绑定（例如番剧一季的链接）返回 Kind 为 InvalidLink 的 *Error。
	// 可能联网，例如跟随短链跳转。
	ParseLink(ctx context.Context, link string) (Ref, error)
}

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

// AuthReporter 上报源适配器凭据配置状态的可选接口；AuthStatus 返回 nil 表示该适配器无需凭据。
type AuthReporter interface {
	AuthStatus() *AuthStatus
}

// AuthChecker 支持按需检测当前凭据有效性的可选接口，由 Registry 统一收口探测。
type AuthChecker interface {
	AuthReporter
	CheckAuth(ctx context.Context) (*AuthStatus, error)
}

// FetchTimeout 调用方给一次拉取的总时限，创建绑定时也包括解析链接（跟随短链也要联网），季绑定的预览、创建与补建也用它限定
// 识别链接、列出合集。管理界面这些请求的超时（slowRequestTimeout，35 秒）比它多留出写库和响应的时间，改它时一起改那边。
// 超时由适配器按 Upstream 返回。
const FetchTimeout = 25 * time.Second

// RateLimitBackoff 后台拉取或追更补建遇平台限流时的短退避时长，避免直接冷却整个检查周期。
const RateLimitBackoff = 20 * time.Minute

// Display 弹幕源在管理界面上的展示：链接和标签。
type Display struct {
	URL   string // 空串表示没有网页链接；例如 https://www.bilibili.com/video/BV1xx411c7XX?p=2
	Label string // 例如"B 站投稿 BV1xx411c7XX P2"
}

// Fetched 一次拉取的结果。
type Fetched struct {
	Title    string // 弹幕源的标题，例如 B 站投稿为"视频标题 / 分 P 标题"
	Duration *int   // 弹幕源视频的时长，秒；nil 表示无视频时长
	Danmaku  []danmaku.Danmaku
	// LogAttrs 适配器自己的统计（例如 B 站的 protobuf 条数、XML 条数和两者的交集），由调用方连同新增条数记一条 info 日志。
	LogAttrs []slog.Attr
}
