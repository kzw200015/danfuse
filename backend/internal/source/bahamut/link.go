package bahamut

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

type targetKind int

const (
	targetVideo targetKind = iota + 1 // animeVideo.php?sn=<videoSn>
	targetAnime                       // animeRef.php?sn=<animeSn>
)

type target struct {
	kind targetKind
	sn   int64
}

const webHost = "ani.gamer.com.tw"

// parseLink 解析动画疯单集页或作品页链接。非动画疯域名返回 source.ErrUnrecognized 交给其他适配器；
// 动画疯域名下缺少合法正整数 sn 或不是支持的页面返回 InvalidLink。
func parseLink(raw string) (target, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return target{}, source.ErrUnrecognized
	}
	if !strings.Contains(s, "://") {
		if !strings.HasPrefix(strings.ToLower(s), webHost+"/") {
			return target{}, source.ErrUnrecognized
		}
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Hostname(), webHost) {
		return target{}, source.ErrUnrecognized
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return target{}, source.ErrUnrecognized
	}

	var kind targetKind
	switch strings.ToLower(u.Path) {
	case "/animevideo.php":
		kind = targetVideo
	case "/animeref.php":
		kind = targetAnime
	default:
		return target{}, &source.Error{
			Kind:    source.InvalidLink,
			Message: "不支持的动画疯链接，请粘贴单集页（animeVideo.php）或作品页（animeRef.php）链接",
			Err:     fmt.Errorf("unsupported bahamut path %q", u.Path),
		}
	}

	rawSN := strings.TrimSpace(u.Query().Get("sn"))
	sn, err := strconv.ParseInt(rawSN, 10, 64)
	if err != nil || sn <= 0 {
		return target{}, &source.Error{
			Kind:    source.InvalidLink,
			Message: "动画疯链接缺少有效的 sn 参数",
			Err:     fmt.Errorf("invalid bahamut sn %q", rawSN),
		}
	}
	return target{kind: kind, sn: sn}, nil
}
