package dandanplay

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/source"
)

var bangumiHosts = []string{
	"bgm.tv",
	"www.bgm.tv",
	"bangumi.tv",
	"www.bangumi.tv",
	"chii.in",
	"www.chii.in",
}

// parseSubjectLink 仅认领 Bangumi（bgm.tv、bangumi.tv、chii.in，含 www.）作品页链接（/subject/{subjectId}）。
// 非 Bangumi 域名以及 Bangumi 单集页（/ep/...）和其他路径一律返回 source.ErrUnrecognized，避免干扰 Animeko 等适配器。
func parseSubjectLink(raw string) (int64, error) {
	u, ok := source.ParseWebURL(raw, bangumiHosts...)
	if !ok {
		return 0, source.ErrUnrecognized
	}

	path := strings.Trim(u.Path, "/")
	seg, rest, ok := strings.Cut(path, "/")
	if !ok || !strings.EqualFold(seg, "subject") || strings.Contains(rest, "/") {
		return 0, source.ErrUnrecognized
	}

	id, err := strconv.ParseUint(rest, 10, 63)
	if err != nil || id == 0 {
		return 0, &source.Error{
			Kind:    source.InvalidLink,
			Message: "Bangumi 作品链接中的编号无效",
			Err:     fmt.Errorf("invalid bangumi subject id %q in %q", rest, u.Path),
		}
	}
	return int64(id), nil
}
