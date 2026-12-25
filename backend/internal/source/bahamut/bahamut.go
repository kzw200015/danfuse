// Package bahamut 巴哈姆特动画疯源适配器。
//
// 文件划分：
//   - bahamut.go：Adapter 核心方法（ID、Name、Describe、ParseEpisodeLink、Fetch）与单集 ref；
//   - link.go：动画疯单集页（animeVideo.php）与作品页（animeRef.php）链接解析；
//   - client.go：HTTP 客户端（移动端 UA、可选独立代理、全局令牌桶、重试退避与错误归类）；
//   - video.go：单集与作品元数据查询（video.php）及分集集号解码；
//   - danmu.go：弹幕拉取（danmu.php）、字段映射与原生 sn / 内容指纹去重；
//   - collection.go：合集 ref、作品分组候选与分集列表；
//   - search.go：Searcher 实现（作品搜索与简体转繁回退、按作品展开合集与分集、单集目标还原）。
//
// 测试平时只回放 testdata/ 里脱敏后的样本，不联网；实测与录制见 live_test.go。
package bahamut

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// ref binding_remotes.ref 的结构：{"videoSn":N}。
type ref struct {
	VideoSN int64 `json:"videoSn"`
}

func decodeRef(r source.Ref) (ref, error) {
	var v ref
	if err := json.Unmarshal(r, &v); err != nil {
		return ref{}, fmt.Errorf("bahamut: decode ref %s: %w", r, err)
	}
	if v.VideoSN <= 0 {
		return ref{}, fmt.Errorf("bahamut: invalid ref %s", r)
	}
	return v, nil
}

func (v ref) encode() source.Ref {
	b, _ := json.Marshal(v)
	return b
}

// Adapter 动画疯源适配器，实现单集链接绑定、合集季绑定与作品/分集搜索；无需登录凭据，不实现 Authenticator。
type Adapter struct {
	client *client
}

var (
	_ source.Adapter       = (*Adapter)(nil)
	_ source.EpisodeLinker = (*Adapter)(nil)
	_ source.Collector     = (*Adapter)(nil)
	_ source.Searcher      = (*Adapter)(nil)
)

// New 构造动画疯适配器，不做网络 IO；同一进程只应有一个实例以共用令牌桶。
func New(cfg config.Bahamut, logger *slog.Logger) *Adapter {
	return &Adapter{client: newClient(cfg, logger)}
}

// ID 存入 binding_remotes.adapter 与 danmaku.platform，一经发布不能再改。
func (a *Adapter) ID() string { return "bahamut" }

// Name 展示给用户的平台名称。
func (a *Adapter) Name() string { return "动画疯" }

// CloseIdleConnections 释放底层 HTTP 连接池中的空闲连接（不影响在途请求）。
func (a *Adapter) CloseIdleConnections() {
	a.client.http.CloseIdleConnections()
}

// Describe 生成动画疯单集的展示链接和标签。
func (a *Adapter) Describe(r source.Ref) (source.Display, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Display{}, err
	}
	sn := strconv.FormatInt(v.VideoSN, 10)
	return source.Display{
		URL:   "https://ani.gamer.com.tw/animeVideo.php?sn=" + sn,
		Label: "动画疯 sn" + sn,
	}, nil
}

// EncodeTarget 将规范化单集 Ref 编码为十进制正整数 "<videoSn>"。
func (a *Adapter) EncodeTarget(r source.Ref) (string, error) {
	v, err := decodeRef(r)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(v.VideoSN, 10), nil
}

// ResolveTarget 校验并还原十进制正整数 "<videoSn>" 为规范化单集 Ref。
func (a *Adapter) ResolveTarget(target string) (source.Ref, error) {
	sn, err := parsePositiveSN(target, "无效的动画疯分集目标", "target")
	if err != nil {
		return nil, err
	}
	return ref{VideoSN: sn}.encode(), nil
}

// ParseEpisodeLink 识别集面板粘贴的动画疯单集链接；作品页链接提示去季面板绑定合集。
func (a *Adapter) ParseEpisodeLink(_ context.Context, link string) (source.Ref, error) {
	t, err := parseLink(link)
	if err != nil {
		return nil, err
	}
	switch t.kind {
	case targetVideo:
		return ref{VideoSN: t.sn}.encode(), nil
	case targetAnime:
		return nil, &source.Error{
			Kind:    source.InvalidLink,
			Message: "动画疯作品链接请在季面板绑定合集",
			Err:     fmt.Errorf("bahamut: animeRef sn %d is a collection page", t.sn),
		}
	}
	return nil, source.ErrUnrecognized
}

// Fetch 拉取单集元数据与全部弹幕。
func (a *Adapter) Fetch(ctx context.Context, r source.Ref) (source.Fetched, error) {
	v, err := decodeRef(r)
	if err != nil {
		return source.Fetched{}, err
	}
	info, err := a.fetchVideoByVideoSN(ctx, v.VideoSN)
	if err != nil {
		return source.Fetched{}, err
	}
	items, nativeCount, fpCount, err := a.fetchDanmaku(ctx, v.VideoSN)
	if err != nil {
		return source.Fetched{}, err
	}
	return source.Fetched{
		Title:    info.Video.Title,
		Duration: nil, // 动画疯接口仅提供整分钟精度，省略时长避免与本地视频秒级时长产生误报
		Danmaku:  items,
		LogAttrs: []slog.Attr{
			slog.Int64("video_sn", v.VideoSN),
			slog.Int64("anime_sn", info.Video.AnimeSN),
			slog.Int("native_id", nativeCount),
			slog.Int("fingerprinted", fpCount),
		},
	}, nil
}
