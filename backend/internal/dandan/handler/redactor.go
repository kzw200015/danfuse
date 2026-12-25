package handler

import "strings"

// PathRedactor 弹弹 API 请求日志路径脱敏器：
// 通过无锁 TokenGetter 读取当前生效的访问令牌，对 /dandanplay/<token>/... 中的令牌段进行脱敏。
type PathRedactor struct {
	token TokenGetter
}

// NewPathRedactor 构造基于实时 TokenGetter 的路径脱敏器。token 必须非 nil。
func NewPathRedactor(token TokenGetter) *PathRedactor {
	if token == nil {
		panic("dandan: nil token getter")
	}
	return &PathRedactor{token: token}
}

// Redact 在配置了访问令牌时脱敏 /dandanplay/<token>/... 中的首段路径，防止令牌进入请求日志。
// 非 /dandanplay/ 路径零开销原样返回；/dandanplay/api/... 在当前令牌不为 "api" 时保留原样，
// 令牌字面量为 "api" 时同样脱敏首段，避免 /dandanplay/api/api/v2/... 泄露。
func (r *PathRedactor) Redact(path string) string {
	rest, ok := strings.CutPrefix(path, Prefix+"/")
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
		return Prefix + "/{token}/" + after
	}
	return Prefix + "/{token}"
}
