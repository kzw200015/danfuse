package settings

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// MaxScheduledFetchInterval 定时拉取基础间隔上限（math.MaxInt64/8 向下对齐至整毫秒），
	// 保证 4 段阶梯（1x / 2x / 4x / 8x）计算不发生 int64 溢出。
	MaxScheduledFetchInterval = time.Duration((math.MaxInt64/8)/int64(time.Millisecond)) * time.Millisecond

	// MaxSafeUploadLimitMB 弹幕文件上传 MB 上限，保证 mb<<20 + 1MiB 不溢出 int64。
	MaxSafeUploadLimitMB = (math.MaxInt64 >> 20) - 1
)

// ValidationError 系统设置校验失败时的结构化错误：
// Error() 返回面向启动配置与运维日志的英文详情（绝不含敏感值），UserMessage 为面向管理界面的中文提示。
type ValidationError struct {
	Message     string
	UserMessage string
}

func (e *ValidationError) Error() string { return e.Message }

func invalid(msg, userMsg string) error {
	return &ValidationError{Message: msg, UserMessage: userMsg}
}

// tokenPattern dandanplay.token 允许的字符：RFC 3986 的 unreserved，放在 URL 路径里不需要转义。
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]*$`)

// NormalizeURL 规整服务端 HTTP(S) 基地址：去掉首尾空白及末尾所有斜杠。
func NormalizeURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

// NormalizeLibraries 规整媒体库名称列表：去首尾空白、丢弃空项并按原序去重。
func NormalizeLibraries(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// Normalize 规整各组系统设置（去掉首尾空白、去掉 URL 末尾斜杠、去空并去重媒体库名）。
func (jf *Jellyfin) Normalize() {
	jf.URL = NormalizeURL(jf.URL)
	jf.PublicURL = NormalizeURL(jf.PublicURL)
	jf.APIKey = strings.TrimSpace(jf.APIKey)
	jf.Libraries = NormalizeLibraries(jf.Libraries)
}

func (cs *CatalogSource) Normalize() {
	cs.Kind = strings.TrimSpace(cs.Kind)
	cs.Jellyfin.Normalize()
}

func (b *Bilibili) Normalize() {
	b.Sessdata = strings.TrimSpace(b.Sessdata)
}

func (b *Bahamut) Normalize() {
	b.Proxy = strings.TrimSpace(b.Proxy)
}

func (a *Animeko) Normalize() {
	a.BaseURL = NormalizeURL(a.BaseURL)
	a.Proxy = strings.TrimSpace(a.Proxy)
}

func (d *DandanplaySource) Normalize() {
	d.AppID = strings.TrimSpace(d.AppID)
	d.AppSecret = strings.TrimSpace(d.AppSecret)
	d.BaseURL = NormalizeURL(d.BaseURL)
	d.Proxy = strings.TrimSpace(d.Proxy)
}

func (d Dandanplay) Validate() error {
	// "." 和 ".." 在路径里表示当前目录、上级目录，会被浏览器和反向代理改写
	if !tokenPattern.MatchString(d.Token) || d.Token == "." || d.Token == ".." {
		return invalid(
			"settings: dandanplay.token may only contain letters, digits, '-', '.', '_' and '~', and must not be '.' or '..'",
			"访问令牌只能包含字母、数字和 - . _ ~，且不能为 . 或 ..",
		)
	}
	return nil
}

// ValidateFields 校验 Jellyfin 目录源的各配置项；requireAPIKey 为 false 时跳过 APIKey 非空检查（用于保存时省略 apiKey 沿用库内原值）。
func (jf Jellyfin) ValidateFields(requireAPIKey bool) error {
	if err := validateHTTPURL("catalog_source.jellyfin.url", jf.URL,
		"接口地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点"); err != nil {
		return err
	}
	if jf.PublicURL != "" {
		if err := validateHTTPURL("catalog_source.jellyfin.public_url", jf.PublicURL,
			"公网地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点"); err != nil {
			return err
		}
	}
	if requireAPIKey && jf.APIKey == "" {
		return invalid("settings: catalog_source.jellyfin.api_key is required", "请填写 Jellyfin API Key")
	}
	if len(jf.Libraries) == 0 {
		return invalid("settings: catalog_source.jellyfin.libraries is required", "请至少配置一个媒体库")
	}
	if err := validatePositiveDuration("catalog_source.jellyfin.list_timeout", jf.ListTimeout, "列表超时必须大于 0"); err != nil {
		return err
	}
	return validatePositiveDuration("catalog_source.jellyfin.poster_timeout", jf.PosterTimeout, "海报超时必须大于 0")
}

// ValidateTestTarget 校验 Jellyfin 连接测试所需的地址与列表超时。
func (jf Jellyfin) ValidateTestTarget() error {
	if err := validateHTTPURL("catalog_source.jellyfin.url", jf.URL,
		"接口地址必须是有效的 http:// 或 https:// 地址，且不能包含查询参数或锚点"); err != nil {
		return err
	}
	return validatePositiveDuration("catalog_source.jellyfin.list_timeout", jf.ListTimeout, "列表超时必须大于 0")
}

func (cs CatalogSource) Validate() error {
	switch cs.Kind {
	case "":
		return nil
	case KindJellyfin:
		return cs.Jellyfin.ValidateFields(true)
	default:
		return invalid(
			fmt.Sprintf("settings: catalog_source.kind must be empty or %q", KindJellyfin),
			"不支持的目录源种类",
		)
	}
}

func (s Sync) Validate() error {
	if err := validateNonNegativeDuration("sync.interval", s.Interval, "定时同步间隔必须为 0 或大于等于 1 毫秒"); err != nil {
		return err
	}
	if s.KeepRuns < 1 {
		return invalid("settings: sync.keep_runs must be at least 1", "同步记录保留次数必须为大于等于 1 的整数")
	}
	return nil
}

func (f Follow) Validate() error {
	if err := validatePositiveDuration("follow.scan_interval", f.ScanInterval, "后台扫描间隔必须大于 0（至少 1 毫秒）"); err != nil {
		return err
	}
	return validatePositiveDuration("follow.check_interval", f.CheckInterval, "合集检查周期必须大于 0（至少 1 毫秒）")
}

func (sf ScheduledFetch) Validate() error {
	const intervalUserMsg = "定时拉取间隔必须大于 0（至少 1 毫秒）"
	if err := validatePositiveDuration("scheduled_fetch.interval", sf.Interval, intervalUserMsg); err != nil {
		return err
	}
	if sf.Interval > MaxScheduledFetchInterval {
		return invalid("settings: scheduled_fetch.interval exceeds safe maximum", intervalUserMsg)
	}
	return validateNonNegativeDuration("scheduled_fetch.window", sf.Window, "定时拉取有效窗口不能为负数（设为 0 关闭，否则至少 1 毫秒）")
}

func (b Bilibili) Validate() error {
	// 原样作为 Cookie 的值发送：只能是浏览器里看到的那一串（逗号编码成了 %2C）。
	// 含有 Cookie 值不允许的字符时 net/http 会加引号或丢掉这些字符，登录态悄悄失效，不如校验时直接报错
	if strings.ContainsFunc(b.Sessdata, func(r rune) bool { return !isCookieOctet(r) }) {
		return invalid(
			"settings: sources.bilibili.sessdata must be the cookie value as shown in the browser (no spaces, commas, semicolons, quotes or backslashes)",
			"SESSDATA 只能包含浏览器 Cookie 值允许的字符，不能含空格、逗号、分号、引号或反斜杠",
		)
	}
	if err := validateSourceRateLimit("sources.bilibili", b.RequestsPerSecond, b.Burst, b.RequestTimeout); err != nil {
		return err
	}
	return validatePositiveInt32("sources.bilibili.fetch_concurrency", b.FetchConcurrency, "拉取并发数必须为不小于 1 的整数")
}

func (b Bahamut) Validate() error {
	if err := validateSourceRateLimit("sources.bahamut", b.RequestsPerSecond, b.Burst, b.RequestTimeout); err != nil {
		return err
	}
	return validateProxyURL("sources.bahamut.proxy", b.Proxy)
}

func (a Animeko) Validate() error {
	return validateSourceEndpoint("sources.animeko", a.BaseURL, a.RateLimit, a.Proxy)
}

func (d DandanplaySource) Validate() error {
	return validateSourceEndpoint("sources.dandanplay", d.BaseURL, d.RateLimit, d.Proxy)
}

func (df DanmakuFile) Validate() error {
	if df.MaxFiles < 1 || df.MaxFiles > math.MaxInt32 ||
		df.SeasonMaxFiles < 1 || df.SeasonMaxFiles > math.MaxInt32 ||
		df.MaxFileMB < 1 || df.MaxFileMB > MaxSafeUploadLimitMB ||
		df.MaxUploadMB < 1 || df.MaxUploadMB > MaxSafeUploadLimitMB ||
		df.SeasonMaxUploadMB < 1 || df.SeasonMaxUploadMB > MaxSafeUploadLimitMB {
		return invalid(
			"settings: danmaku_file.max_files, max_file_mb, max_upload_mb, season_max_files and season_max_upload_mb must be at least 1 and within safe limits",
			"弹幕文件上传上限各项数值必须为大于等于 1 的有效整数",
		)
	}
	return nil
}

func validateHTTPURL(key, value, userMsg string) error {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return invalid(fmt.Sprintf("settings: %s must be an http(s) URL", key), userMsg)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return invalid(fmt.Sprintf("settings: %s must not contain a query or fragment", key), userMsg)
	}
	return nil
}

func validateProxyURL(key, value string) error {
	const userMsg = "代理地址格式无效，仅支持 http、https、socks5 或 socks5h 协议"
	if value == "" {
		return nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return invalid(fmt.Sprintf("settings: %s must be a valid http(s) or socks5 proxy URL", key), userMsg)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return nil
	default:
		return invalid(fmt.Sprintf("settings: %s must use http, https, socks5 or socks5h scheme", key), userMsg)
	}
}

func validatePositiveDuration(key string, d time.Duration, userMsg string) error {
	if d <= 0 {
		return invalid(fmt.Sprintf("settings: %s must be positive", key), userMsg)
	}
	if d < time.Millisecond {
		return invalid(fmt.Sprintf("settings: %s must be at least 1ms", key), userMsg)
	}
	return nil
}

func validateNonNegativeDuration(key string, d time.Duration, userMsg string) error {
	if d < 0 {
		return invalid(fmt.Sprintf("settings: %s must not be negative", key), userMsg)
	}
	if d > 0 && d < time.Millisecond {
		return invalid(fmt.Sprintf("settings: %s must be 0 or at least 1ms", key), userMsg)
	}
	return nil
}

func validateRequestsPerSecond(key string, rps float64) error {
	// !(rps > 0) 同时拦截 NaN 和非正数，IsInf 拦截 +Inf，避免穿透后破坏 rate.Limiter。
	if !(rps > 0) || math.IsInf(rps, 0) {
		return invalid(fmt.Sprintf("settings: %s must be positive", key), "平均请求速率必须为大于 0 的有限数值")
	}
	return nil
}

func validatePositiveInt32(key string, v int, userMsg string) error {
	if v < 1 || v > math.MaxInt32 {
		return invalid(fmt.Sprintf("settings: %s must be between 1 and MaxInt32", key), userMsg)
	}
	return nil
}

func validateSourceEndpoint(prefix, baseURL string, rateLimit time.Duration, proxy string) error {
	if err := validateHTTPURL(prefix+".base_url", baseURL,
		"服务端地址必须为合法的 http 或 https 地址，且不能包含查询参数或片段"); err != nil {
		return err
	}
	if err := validatePositiveDuration(prefix+".rate_limit", rateLimit, "最小请求间隔必须大于 0（至少 1 毫秒）"); err != nil {
		return err
	}
	return validateProxyURL(prefix+".proxy", proxy)
}

func validateSourceRateLimit(prefix string, rps float64, burst int, timeout time.Duration) error {
	if err := validateRequestsPerSecond(prefix+".requests_per_second", rps); err != nil {
		return err
	}
	if err := validatePositiveInt32(prefix+".burst", burst, "突发上限必须为不小于 1 的整数"); err != nil {
		return err
	}
	return validatePositiveDuration(prefix+".request_timeout", timeout, "请求超时必须大于 0（至少 1 毫秒）")
}

// isCookieOctet RFC 6265 允许出现在 Cookie 值里的字符：可见的 ASCII 字符，除去 " , ; \。
func isCookieOctet(r rune) bool {
	return r > ' ' && r < 0x7f && r != '"' && r != ',' && r != ';' && r != '\\'
}
