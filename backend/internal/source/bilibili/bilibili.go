// Package bilibili B 站源适配器。B 站只有这一个适配器，投稿和番剧用 ref 的 kind 区分：
// 拉弹幕都按 cid 请求同样的接口，弹幕 ID 在同一个空间里；令牌桶、SESSDATA 与重试策略共用；链接解析会跨类型。
//
// 文件划分：
//   - bilibili.go：source.Adapter 里弹幕源的方法，ref 的结构，Fetch 的编排（元数据 → protobuf 分段与 XML → 按 ID 合并），
//     以及共用的元数据 meta（弹幕字段的映射在 danmaku/bilifmt，与上传的弹幕文件共用）；
//   - collection.go：source.Adapter 里合集的方法：合集 ref 的结构，季面板链接的识别，番剧的一季、投稿合集、多 P 投稿的列出；
//   - link.go：链接解析（集面板与季面板共用，各自决定接受哪些）、短链跳转，BV 号与 aid 互转；
//   - client.go：HTTP 层：UA、Referer 与 SESSDATA、全局令牌桶、重试与退避、错误归类与给用户的提示；
//   - ugc.go：投稿（view 接口）的元数据，解析出 cid、标题、时长；带 redirect_url 的转给番剧；
//   - pgc.go：番剧单集的元数据，番剧一季的结构；
//   - segment.go：protobuf 分段弹幕的拉取与 protowire 解码；
//   - xml.go：XML 弹幕的拉取（解析在 danmaku/bilifmt），与 protobuf 的合并。
//
// 测试平时只回放 testdata/ 里脱敏后的样本，不联网；请求真实 B 站的 live 模式见 live_test.go。
package bilibili

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// ref binding_remotes.ref 的结构，kind 区分弹幕源的种类：
//   - 投稿 {"kind":"video","aid":N,"page":P}：aid 是规范 ID，BV 号只在展示时由 aid 算出；
//   - 番剧单集 {"kind":"episode","epId":N}。
//
// cid 不进 ref，每次拉取都重新解析。
type ref struct {
	Kind string `json:"kind"`
	Aid  int64  `json:"aid,omitempty"`
	Page int    `json:"page,omitempty"` // 从 1 开始
	EpID int64  `json:"epId,omitempty"`
}

const (
	kindVideo   = "video"
	kindEpisode = "episode"
)

// decodeRef 解析并校验 binding_remotes.ref。
func decodeRef(r source.Ref) (ref, error) {
	var v ref
	if err := json.Unmarshal(r, &v); err != nil {
		return ref{}, fmt.Errorf("bilibili: decode ref %s: %w", r, err)
	}
	switch {
	case v.Kind == kindVideo && validAid(v.Aid) && v.Page >= 1 && v.EpID == 0,
		v.Kind == kindEpisode && v.EpID > 0 && v.Aid == 0 && v.Page == 0:
		return v, nil
	}
	return ref{}, fmt.Errorf("bilibili: invalid ref %s", r)
}

// encode 编码成 binding_remotes.ref。字段只有字符串和整数，json.Marshal 不会出错。
func (v ref) encode() source.Ref {
	b, _ := json.Marshal(v)
	return b
}

type cachedUGCPage struct {
	data     archivesData
	storedAt time.Time
}

const ugcFirstPageTTL = 30 * time.Second

type Adapter struct {
	client           *client
	fetchConcurrency int // 拉取一个弹幕源时同时进行的请求数：分段与 XML 一起算

	// 内存态 SESSDATA 健康状态（不入库，遵守 ADR 0013）
	authMu        sync.RWMutex
	authHealth    source.AuthHealth
	authDetail    string
	authCheckedAt *time.Time

	// 投稿合集解析链接后供紧接的 ListCollection 一次性复用第 1 页，避免 1 秒内重拉同一接口
	ugcPageMu     sync.Mutex
	ugcFirstPages map[int64]cachedUGCPage
}

var (
	_ source.Adapter           = (*Adapter)(nil)
	_ source.LinkResolver      = (*Adapter)(nil)
	_ source.CollectionAdapter = (*Adapter)(nil)
	_ source.AuthReporter      = (*Adapter)(nil)
	_ source.AuthChecker       = (*Adapter)(nil)
)

// New 不连 B 站。同一个进程里只应有一个 Adapter：令牌桶在它里面，所有绑定共用。
func New(cfg config.Bilibili, logger *slog.Logger) *Adapter {
	a := &Adapter{
		client:           newClient(cfg, logger),
		fetchConcurrency: cfg.FetchConcurrency,
		ugcFirstPages:    make(map[int64]cachedUGCPage),
	}
	a.client.onAuthRequired = a.markAuthSuspectInvalid
	return a
}

// ID 存入 binding_remotes.adapter，一经发布不能再改。
func (a *Adapter) ID() string { return "bilibili" }

// Name 展示给用户的来源名称。
func (a *Adapter) Name() string { return "B 站" }

// AuthStatus 上报 SESSDATA 凭据是否配置及内存态健康状态；未配置时适配器仍正常工作，只是弹幕可能不全。
func (a *Adapter) AuthStatus() *source.AuthStatus {
	if a.client.sessdata == "" {
		return &source.AuthStatus{
			Configured: false,
			Detail:     "以未登录的身份拉取，弹幕可能不全",
		}
	}
	a.authMu.RLock()
	health, detail, checkedAt := a.authHealth, a.authDetail, a.authCheckedAt
	a.authMu.RUnlock()
	var checkedCopy *time.Time
	if checkedAt != nil {
		t := *checkedAt
		checkedCopy = &t
	}
	return &source.AuthStatus{
		Configured: true,
		Detail:     detail,
		Health:     health,
		CheckedAt:  checkedCopy,
	}
}

// markAuthSuspectInvalid 在运行中收到 AuthRequired 且已配置 SESSDATA 时自动标记凭据疑似失效。
func (a *Adapter) markAuthSuspectInvalid() {
	if a.client.sessdata == "" {
		return
	}
	now := time.Now().UTC()
	a.authMu.Lock()
	a.authHealth = source.AuthHealthInvalid
	a.authDetail = "最近拉取提示登录失效，请检测或更换 SESSDATA"
	a.authCheckedAt = &now
	a.authMu.Unlock()
}

// CheckAuth 按需请求 B 站导航接口校验当前 SESSDATA 是否有效，更新内存态健康状态并返回最新结果。
func (a *Adapter) CheckAuth(ctx context.Context) (*source.AuthStatus, error) {
	if a.client.sessdata == "" {
		return a.AuthStatus(), nil
	}
	var nav struct {
		IsLogin bool `json:"isLogin"`
	}
	err := a.client.getJSON(ctx, apiURL+"/x/web-interface/nav", &nav)
	now := time.Now().UTC()
	if err != nil {
		if srcErr, ok := errors.AsType[*source.Error](err); ok && srcErr.Kind == source.AuthRequired {
			a.setAuthHealth(source.AuthHealthInvalid, "登录态已失效，请更换 SESSDATA", now)
			return a.AuthStatus(), nil
		}
		return nil, err
	}
	if nav.IsLogin {
		a.setAuthHealth(source.AuthHealthValid, "登录态有效", now)
	} else {
		a.setAuthHealth(source.AuthHealthInvalid, "登录态已失效，请更换 SESSDATA", now)
	}
	return a.AuthStatus(), nil
}

func (a *Adapter) setAuthHealth(health source.AuthHealth, detail string, checkedAt time.Time) {
	a.authMu.Lock()
	a.authHealth = health
	a.authDetail = detail
	a.authCheckedAt = &checkedAt
	a.authMu.Unlock()
}

func (a *Adapter) putUGCFirstPage(seasonID int64, data archivesData) {
	now := time.Now()
	a.ugcPageMu.Lock()
	defer a.ugcPageMu.Unlock()
	if a.ugcFirstPages == nil {
		a.ugcFirstPages = make(map[int64]cachedUGCPage)
	}
	for id, item := range a.ugcFirstPages {
		if now.Sub(item.storedAt) > ugcFirstPageTTL {
			delete(a.ugcFirstPages, id)
		}
	}
	a.ugcFirstPages[seasonID] = cachedUGCPage{data: data, storedAt: now}
}

func (a *Adapter) takeUGCFirstPage(seasonID int64) (archivesData, bool) {
	now := time.Now()
	a.ugcPageMu.Lock()
	defer a.ugcPageMu.Unlock()
	item, ok := a.ugcFirstPages[seasonID]
	if ok {
		delete(a.ugcFirstPages, seasonID)
	}
	if !ok || now.Sub(item.storedAt) > ugcFirstPageTTL {
		return archivesData{}, false
	}
	return item.data, true
}

// Describe 投稿显示由 aid 算出的 BV 号，分 P 不是第 1 个时加上 P 几；番剧显示 ep 号。
func (a *Adapter) Describe(r source.Ref) (source.Display, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Display{}, err
	}
	if v.Kind == kindEpisode {
		ep := "ep" + strconv.FormatInt(v.EpID, 10)
		return source.Display{URL: "https://www.bilibili.com/bangumi/play/" + ep, Label: "B 站番剧 " + ep}, nil
	}
	bvid := aidToBV(v.Aid)
	d := source.Display{URL: "https://www.bilibili.com/video/" + bvid, Label: "B 站投稿 " + bvid}
	if v.Page > 1 {
		d.URL += "?p=" + strconv.Itoa(v.Page)
		d.Label += " P" + strconv.Itoa(v.Page)
	}
	return d, nil
}

// ParseLink 接受投稿、番剧单集的链接和裸 ID（见 parseURL），以及 b23.tv、bili2233.cn 的短链。
// 只有短链要联网：请求一次，按跳转到的长链接解析。同一个弹幕源不论链接怎么写，ref 都相同；
// 投稿链接不联网，所以番剧的稿件（av、BV）与它的 ep 是不同的 ref，拉取时才按番剧处理。
// 番剧一季的 ss 链接、作品页与空间里的合集页返回 InvalidLink，提示到季面板绑定；系列页与其他链接一样认不出。
func (a *Adapter) ParseLink(ctx context.Context, link string) (source.Ref, error) {
	t, err := a.resolve(ctx, link)
	if err != nil {
		return nil, err
	}
	switch t.kind {
	case targetVideo:
		return ref{Kind: kindVideo, Aid: t.id, Page: t.page}.encode(), nil
	case targetEpisode:
		return ref{Kind: kindEpisode, EpID: t.id}.encode(), nil
	case targetSeason, targetMedia, targetUGCSeason:
		return nil, &source.Error{Kind: source.InvalidLink, Message: "整季或合集的链接请在季面板绑定", Err: fmt.Errorf("%s %d 是合集", t.kind, t.id)}
	}
	return nil, t.unsupported("短链指向的不是投稿或番剧单集")
}

// meta 解析出的弹幕源：拉弹幕用的 cid，以及绑定的标题和时长。
type meta struct {
	cid      int64
	title    string
	duration int // 秒
}

// Fetch 重新取元数据（cid、标题、时长），再拉取全部 protobuf 分段和 XML，按原始 ID 合并。全有或全无。
func (a *Adapter) Fetch(ctx context.Context, r source.Ref) (source.Fetched, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Fetched{}, err
	}
	var m meta
	if v.Kind == kindEpisode {
		m, err = a.episodeMeta(ctx, v.EpID)
	} else {
		m, err = a.videoMeta(ctx, v.Aid, v.Page)
	}
	if err != nil {
		return source.Fetched{}, err
	}
	proto, xml, err := a.fetchDanmaku(ctx, m.cid, m.duration)
	if err != nil {
		return source.Fetched{}, err
	}
	items, overlap := mergeXML(proto, xml)
	return source.Fetched{
		Title:    m.title,
		Duration: &m.duration,
		Danmaku:  items,
		LogAttrs: []slog.Attr{
			slog.Int64("cid", m.cid),
			slog.Int("protobuf", len(proto)),
			slog.Int("xml", len(xml)),
			slog.Int("overlap", overlap),
		},
	}, nil
}

// fetchDanmaku 并发拉取 cid 的 XML 和全部 protobuf 分段：段数为 ceil(时长 / 360)（至少 1 段），按段的顺序拼接。
// 同时进行的请求不超过 fetchConcurrency 个；任何一个最终失败都整体失败，不返回部分弹幕。
// 配置了 SESSDATA 也照样拉 XML：登录后的 protobuf 是否已经覆盖了它，还没有验证。
func (a *Adapter) fetchDanmaku(ctx context.Context, cid int64, duration int) (proto, xml []danmaku.Danmaku, err error) {
	parts := make([][]danmaku.Danmaku, max(1, (duration+segmentSeconds-1)/segmentSeconds))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(a.fetchConcurrency)
	g.Go(func() error {
		var err error
		xml, err = a.xmlDanmaku(ctx, cid)
		return err
	})
	for i := range parts {
		g.Go(func() error {
			var err error
			parts[i], err = a.segment(ctx, cid, i+1)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, nil, err
	}
	return slices.Concat(parts...), xml, nil
}
