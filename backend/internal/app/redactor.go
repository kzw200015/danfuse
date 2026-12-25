package app

import (
	"strings"

	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

// DandanPathRedactor 独立于 dandan/handler 的请求日志路径脱敏组件：
// 无锁读取当前生效的弹弹 API 访问令牌，对 /dandanplay/<token>/... 中的令牌段进行脱敏。
type DandanPathRedactor struct {
	token func() string
}

// NewDandanPathRedactor 构造基于 settings 内存快照的路径脱敏器（纯无锁读 Current().Dandanplay.Token）。
func NewDandanPathRedactor(settings *settingssvc.Service) *DandanPathRedactor {
	if settings == nil {
		panic("app: nil settings service")
	}
	return &DandanPathRedactor{
		token: func() string { return settings.Current().Dandanplay.Token },
	}
}

// NewStaticDandanPathRedactor 构造固定令牌的路径脱敏器，主要供未装配 settings.Service 的路由与契约测试使用。
func NewStaticDandanPathRedactor(token string) *DandanPathRedactor {
	return &DandanPathRedactor{
		token: func() string { return token },
	}
}

// Redact 在配置了访问令牌时脱敏 /dandanplay/<token>/... 中的首段路径，防止令牌进入请求日志。
// 非 /dandanplay/ 路径零开销原样返回；/dandanplay/api/... 在当前令牌不为 "api" 时保留原样，
// 令牌字面量为 "api" 时同样脱敏首段，避免 /dandanplay/api/api/v2/... 泄露。
func (r *DandanPathRedactor) Redact(path string) string {
	rest, ok := strings.CutPrefix(path, dandanhandler.Prefix+"/")
	if !ok {
		return path
	}
	seg, after, hasSlash := strings.Cut(rest, "/")
	if seg == "" {
		return path
	}
	token := r.token()
	if token == "" || (seg == "api" && token != "api") {
		return path
	}
	if hasSlash {
		return dandanhandler.Prefix + "/{token}/" + after
	}
	return dandanhandler.Prefix + "/{token}"
}
