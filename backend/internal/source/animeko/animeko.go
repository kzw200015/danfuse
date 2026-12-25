// Package animeko Animeko 自有弹幕源适配器。
//
// 文件划分：
//   - animeko.go：Adapter 核心方法（ID、Name、Describe、ParseEpisodeLink、Fetch）与单集 ref；
//   - link.go：Bangumi（bgm.tv、bangumi.tv、chii.in）单集页（/ep/{id}）与作品页（/subject/{id}）链接解析；
//   - client.go：HTTP 客户端（可配置基地址、全局限流间隔、可选独立代理、重试退避与错误归类）；
//   - episode.go：单集元数据查询（/v2/episodes/{id}）、标题回退与时长解析；
//   - danmaku.go：Animeko 自有弹幕拉取（/v2/danmaku/episodes/{id}/ani）、字段映射与 UUID / 内容指纹去重；
//   - collection.go：合集 ref、作品分组（MAIN/SPECIAL）候选与分集列表。
//
// 测试平时只回放 testdata/ 里脱敏后的样本，不联网；实测与录制见 live_test.go。
package animeko

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// ref binding_remotes.ref 的结构：{"episodeId":N}。
type ref struct {
	EpisodeID int64 `json:"episodeId"`
}

func decodeRef(r source.Ref) (ref, error) {
	var v ref
	if err := json.Unmarshal(r, &v); err != nil {
		return ref{}, fmt.Errorf("animeko: decode ref %s: %w", r, err)
	}
	if v.EpisodeID <= 0 {
		return ref{}, fmt.Errorf("animeko: invalid ref %s", r)
	}
	return v, nil
}

func (v ref) encode() source.Ref {
	b, _ := json.Marshal(v)
	return b
}

// Adapter Animeko 自有弹幕源适配器，实现单集链接绑定与合集季绑定；免登录，不实现 Authenticator。
type Adapter struct {
	client *client
}

var (
	_ source.Adapter           = (*Adapter)(nil)
	_ source.EpisodeLinker     = (*Adapter)(nil)
	_ source.Collector         = (*Adapter)(nil)
	_ source.SharedLinkMatcher = (*Adapter)(nil)
)

// New 构造 Animeko 适配器，不做网络 IO；同一进程只应有一个实例以共用全局限流器。
func New(cfg config.Animeko, logger *slog.Logger) *Adapter {
	return &Adapter{client: newClient(cfg, logger)}
}

// ID 存入 binding_remotes.adapter、season_binding_collections.adapter 与 danmaku.platform，一经发布不能再改。
func (a *Adapter) ID() string { return "animeko" }

// Name 展示给用户的平台名称。
func (a *Adapter) Name() string { return "Animeko" }

// CloseIdleConnections 释放底层 HTTP 连接池中的空闲连接（不影响在途请求）。
func (a *Adapter) CloseIdleConnections() {
	a.client.http.CloseIdleConnections()
}

// Describe 生成 Animeko 单集的展示标签；Animeko 无独立播放网页，不附带外链（见 ADR 0016）。
func (a *Adapter) Describe(r source.Ref) (source.Display, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Display{}, err
	}
	return source.Display{
		Label: "Animeko ep" + strconv.FormatInt(v.EpisodeID, 10),
	}, nil
}

// EncodeTarget 将规范化单集 Ref 编码为十进制正整数 "<episodeId>"。
func (a *Adapter) EncodeTarget(r source.Ref) (string, error) {
	v, err := decodeRef(r)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(v.EpisodeID, 10), nil
}

// ResolveTarget 校验并还原十进制正整数 "<episodeId>" 为规范化单集 Ref。
func (a *Adapter) ResolveTarget(target string) (source.Ref, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(target), 10, 63)
	if err != nil || id == 0 {
		return nil, &source.Error{
			Kind:    source.InvalidLink,
			Message: "无效的 Animeko 分集目标",
			Err:     fmt.Errorf("invalid animeko target %q", target),
		}
	}
	return ref{EpisodeID: int64(id)}.encode(), nil
}

// ParseEpisodeLink 识别集面板粘贴的 Bangumi 单集链接；作品页链接提示去季面板绑定合集。
func (a *Adapter) ParseEpisodeLink(_ context.Context, link string) (source.Ref, error) {
	t, err := parseLink(link)
	if err != nil {
		return nil, err
	}
	switch t.kind {
	case targetEpisode:
		return ref{EpisodeID: t.id}.encode(), nil
	case targetSubject:
		return nil, &source.Error{
			Kind:    source.InvalidLink,
			Message: "Bangumi 作品链接请在季面板绑定合集",
			Err:     fmt.Errorf("animeko: bangumi subject %d is a collection page", t.id),
		}
	}
	return nil, source.ErrUnrecognized
}

// Fetch 拉取单集元数据与 Animeko 自有弹幕：先经 /v2/episodes/{id} 确认存在性并取得标题与时长，
// 再经 /v2/danmaku/episodes/{id}/ani 拉取纯 Animeko 自有弹幕。
func (a *Adapter) Fetch(ctx context.Context, r source.Ref) (source.Fetched, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Fetched{}, err
	}
	ep, err := a.fetchEpisode(ctx, v.EpisodeID)
	if err != nil {
		return source.Fetched{}, err
	}
	items, nativeCount, fpCount, err := a.fetchDanmaku(ctx, v.EpisodeID)
	if err != nil {
		return source.Fetched{}, err
	}
	return source.Fetched{
		Title:    episodeTitle(ep, v.EpisodeID),
		Duration: parseDuration(ep.Duration),
		Danmaku:  items,
		LogAttrs: []slog.Attr{
			slog.Int64("episode_id", v.EpisodeID),
			slog.Int64("subject_id", ep.SubjectID),
			slog.Int("native_id", nativeCount),
			slog.Int("fingerprinted", fpCount),
		},
	}, nil
}
