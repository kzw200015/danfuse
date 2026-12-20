package animeko

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

type targetKind int

const (
	targetEpisode targetKind = iota + 1 // /ep/{episodeId}
	targetSubject                       // /subject/{subjectId}
)

type target struct {
	kind targetKind
	id   int64
}

var bangumiHosts = []string{
	"bgm.tv",
	"www.bgm.tv",
	"bangumi.tv",
	"www.bangumi.tv",
	"chii.in",
	"www.chii.in",
}

func isBangumiHost(host string) bool {
	for _, h := range bangumiHosts {
		if strings.EqualFold(host, h) {
			return true
		}
	}
	return false
}

func hasBangumiHostPrefix(s string) bool {
	lower := strings.ToLower(s)
	for _, h := range bangumiHosts {
		if strings.HasPrefix(lower, h+"/") {
			return true
		}
	}
	return false
}

// parseLink 解析 Bangumi（bgm.tv、bangumi.tv、chii.in，含 www.）的单集页与作品页链接。
// 非 Bangumi 域名返回 source.ErrUnrecognized 交给其他适配器；
// Bangumi 域名下不支持的路径或非正整数 ID 返回 InvalidLink。
func parseLink(raw string) (target, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return target{}, source.ErrUnrecognized
	}
	if !strings.Contains(s, "://") {
		if !hasBangumiHostPrefix(s) {
			return target{}, source.ErrUnrecognized
		}
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !isBangumiHost(u.Hostname()) {
		return target{}, source.ErrUnrecognized
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return target{}, source.ErrUnrecognized
	}

	path := strings.Trim(u.Path, "/")
	seg, rest, ok := strings.Cut(path, "/")
	if !ok || strings.Contains(rest, "/") {
		return target{}, &source.Error{
			Kind:    source.InvalidLink,
			Message: "不支持的 Bangumi 链接，请粘贴单集页（/ep/）或作品页（/subject/）链接",
			Err:     fmt.Errorf("unsupported bangumi path %q", u.Path),
		}
	}

	var kind targetKind
	switch strings.ToLower(seg) {
	case "ep":
		kind = targetEpisode
	case "subject":
		kind = targetSubject
	default:
		return target{}, &source.Error{
			Kind:    source.InvalidLink,
			Message: "不支持的 Bangumi 链接，请粘贴单集页（/ep/）或作品页（/subject/）链接",
			Err:     fmt.Errorf("unsupported bangumi path %q", u.Path),
		}
	}

	id, err := strconv.ParseUint(rest, 10, 63)
	if err != nil || id == 0 {
		return target{}, &source.Error{
			Kind:    source.InvalidLink,
			Message: "Bangumi 链接中的编号无效",
			Err:     fmt.Errorf("invalid bangumi id %q in %q", rest, u.Path),
		}
	}
	return target{kind: kind, id: int64(id)}, nil
}
