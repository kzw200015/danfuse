// Package dandanplay 弹弹play 开放弹幕网络源适配器（番剧主库）。
//
// 文件划分：
//   - dandanplay.go：Adapter 核心方法（ID、Name、Describe、Fetch）、单集 ref 与凭据健康态管理；
//   - client.go：HTTP 客户端（签名模式鉴权、全局限流、独立代理、退避重试与 403 凭据失效感知）；
//   - link.go：Bangumi（bgm.tv、bangumi.tv、chii.in）作品页（/subject/{id}）链接解析；
//   - bangumi.go：作品详情接口（/api/v2/bangumi/{animeId}、/api/v2/bangumi/bgmtv/{subjectId}）与分集分组规则；
//   - collection.go：合集 ref、合集候选拆分与列表；
//   - search.go：Searcher 实现（作品搜索、按作品展开合集与分集、单集不透明目标还原）；
//   - danmaku.go：弹幕拉取（/api/v2/comment/{episodeId}）与字段解析。
//
// 测试平时只回放 testdata/ 里脱敏后的样本，不联网；实测与录制见 live_test.go。
package dandanplay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// ref binding_remotes.ref 的结构：{"animeId":N,"episodeId":M}。
type ref struct {
	AnimeID   int64 `json:"animeId"`
	EpisodeID int64 `json:"episodeId"`
}

func decodeRef(r source.Ref) (ref, error) {
	var v ref
	if err := json.Unmarshal(r, &v); err != nil {
		return ref{}, fmt.Errorf("dandanplay: decode ref %s: %w", r, err)
	}
	if v.AnimeID <= 0 || v.EpisodeID <= 0 {
		return ref{}, fmt.Errorf("dandanplay: invalid ref %s", r)
	}
	return v, nil
}

func (v ref) encode() source.Ref {
	b, _ := json.Marshal(v)
	return b
}

// Adapter 弹弹play 远端弹幕源适配器，实现合集季绑定、作品搜索与凭据健康态上报/检测，不实现单集 LinkResolver。
type Adapter struct {
	client      *client
	withRelated bool

	// 内存态凭据健康状态（不入库，遵守 ADR 0013）
	authMu          sync.RWMutex
	authHealth      source.AuthHealth
	authDetail      string
	authCheckedAt   *time.Time
	authObservedSeq uint64
}

var (
	_ source.Adapter               = (*Adapter)(nil)
	_ source.CollectionAdapter     = (*Adapter)(nil)
	_ source.CollectionLinkMatcher = (*Adapter)(nil)
	_ source.Searcher              = (*Adapter)(nil)
	_ source.AuthReporter          = (*Adapter)(nil)
	_ source.AuthChecker           = (*Adapter)(nil)
)

// New 构造弹弹play 适配器，不做网络 IO；同一进程只应有一个实例以共用全局限流器。
func New(cfg config.DandanplaySource, logger *slog.Logger) *Adapter {
	a := &Adapter{
		client:      newClient(cfg, logger),
		withRelated: cfg.WithRelated,
	}
	a.client.onAuthRequired = a.markAuthSuspectInvalid
	return a
}

// ID 存入 binding_remotes.adapter、season_binding_collections.adapter 与 danmaku.platform，一经发布不能再改。
func (a *Adapter) ID() string { return "dandanplay" }

// Name 展示给用户的平台名称。
func (a *Adapter) Name() string { return "弹弹play" }

// AuthStatus 上报弹弹play AppId/AppSecret 配置及内存态健康状态。
func (a *Adapter) AuthStatus() *source.AuthStatus {
	if !a.client.configured() {
		return &source.AuthStatus{
			Configured: false,
			Detail:     "需要配置 AppId 和 AppSecret",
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

func (a *Adapter) markAuthSuspectInvalid(seq uint64) {
	if !a.client.configured() {
		return
	}
	a.updateAuthHealth(seq, source.AuthHealthInvalid, "最近请求返回鉴权失败，请检测 AppId、AppSecret 或系统时间")
}

// CheckAuth 请求 GET /api/v2/search/adv/config 校验签名凭据：
// HTTP 200 置 valid、HTTP 403 置 invalid、其他上游故障返回错误且不覆写既有内存态。
func (a *Adapter) CheckAuth(ctx context.Context) (*source.AuthStatus, error) {
	if !a.client.configured() {
		return a.AuthStatus(), nil
	}
	seq := a.client.nextAuthSeq()
	var env apiEnvelope
	if err := a.client.getJSONDirect(ctx, "/api/v2/search/adv/config", nil, &env); err != nil {
		if srcErr, ok := errors.AsType[*source.Error](err); ok && srcErr.Kind == source.AuthRequired {
			return a.updateAuthHealth(seq, source.AuthHealthInvalid, "凭据无效或已过期，请检查 AppId、AppSecret 或系统时间"), nil
		}
		return nil, err
	}
	if !env.Success {
		return nil, sourceError(source.Upstream, fmt.Errorf("GET /api/v2/search/adv/config: errorCode=%d %s", env.ErrorCode, env.ErrorMessage))
	}
	return a.updateAuthHealth(seq, source.AuthHealthValid, "凭据有效"), nil
}

func (a *Adapter) updateAuthHealth(seq uint64, health source.AuthHealth, detail string) *source.AuthStatus {
	checkedAt := time.Now().UTC()
	a.authMu.Lock()
	if seq > a.authObservedSeq {
		stored := checkedAt
		a.authHealth = health
		a.authDetail = detail
		a.authObservedSeq = seq
		a.authCheckedAt = &stored
	}
	curHealth, curDetail, curChecked := a.authHealth, a.authDetail, a.authCheckedAt
	a.authMu.Unlock()

	var checkedCopy *time.Time
	if curChecked != nil {
		t := *curChecked
		checkedCopy = &t
	}
	return &source.AuthStatus{
		Configured: true,
		Detail:     curDetail,
		Health:     curHealth,
		CheckedAt:  checkedCopy,
	}
}

// Describe 生成弹弹play 单集的纯文本展示标签；弹弹play 无播放网页，URL 留空（见 ADR 0016）。
func (a *Adapter) Describe(r source.Ref) (source.Display, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Display{}, err
	}
	return source.Display{
		Label: "弹弹play " + strconv.FormatInt(v.EpisodeID, 10),
	}, nil
}

// Fetch 拉取弹弹play 单集元数据与弹幕：先经 /api/v2/bangumi/{animeId} 校验作品与分集存在性并提取标题，
// 再经 /api/v2/comment/{episodeId}?chConvert=0&withRelated=<cfg> 拉取原文弹幕。
func (a *Adapter) Fetch(ctx context.Context, r source.Ref) (source.Fetched, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Fetched{}, err
	}
	b, err := a.fetchBangumi(ctx, v.AnimeID)
	if err != nil {
		return source.Fetched{}, source.NotFoundAs(err, "弹弹play 剧集不存在")
	}
	ep, ok := findEpisode(b.Episodes, v.EpisodeID)
	if !ok {
		return source.Fetched{}, sourceError(source.NotFound, fmt.Errorf("dandanplay: episode %d not found in anime %d", v.EpisodeID, v.AnimeID))
	}
	items, nativeCount, fpCount, err := a.fetchDanmaku(ctx, v.EpisodeID)
	if err != nil {
		return source.Fetched{}, err
	}
	return source.Fetched{
		Title:    episodeTitle(b, ep),
		Duration: nil,
		Danmaku:  items,
		LogAttrs: []slog.Attr{
			slog.Int64("anime_id", v.AnimeID),
			slog.Int64("episode_id", v.EpisodeID),
			slog.Bool("with_related", a.withRelated),
			slog.Int("native_id", nativeCount),
			slog.Int("fingerprinted", fpCount),
		},
	}, nil
}
