package settings

import (
	"errors"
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

// ValidateDandanplayToken 校验弹弹 API 访问令牌（空串合法；非空仅允许 RFC 3986 unreserved 字符且不能为 "." 或 ".."）。
func ValidateDandanplayToken(token string) error {
	// "." 和 ".." 在路径里表示当前目录、上级目录，会被浏览器和反向代理改写
	if !tokenPattern.MatchString(token) || token == "." || token == ".." {
		return errors.New("settings: dandanplay.token may only contain letters, digits, '-', '.', '_' and '~', and must not be '.' or '..'")
	}
	return nil
}

// ValidateBilibiliSessdata 校验 B 站 SESSDATA Cookie 值（空串合法；非空仅允许 RFC 6265 cookie-octet）。
func ValidateBilibiliSessdata(sessdata string) error {
	// 原样作为 Cookie 的值发送：只能是浏览器里看到的那一串（逗号编码成了 %2C）。
	// 含有 Cookie 值不允许的字符时 net/http 会加引号或丢掉这些字符，登录态悄悄失效，不如校验时直接报错
	if strings.ContainsFunc(sessdata, func(r rune) bool { return !isCookieOctet(r) }) {
		return errors.New("settings: sources.bilibili.sessdata must be the cookie value as shown in the browser (no spaces, commas, semicolons, quotes or backslashes)")
	}
	return nil
}

// ValidateHTTPURL 校验无查询参数与片段的 http(s) 基地址。
func ValidateHTTPURL(key, value string) error {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("settings: %s must be an http(s) URL", key)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("settings: %s must not contain a query or fragment", key)
	}
	return nil
}

// ValidateProxyURL 校验可选的按源代理地址（空串合法；非空须为带 host 的 http/https/socks5/socks5h URL）。
func ValidateProxyURL(key, value string) error {
	if value == "" {
		return nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return fmt.Errorf("settings: %s must be a valid http(s) or socks5 proxy URL", key)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return nil
	default:
		return fmt.Errorf("settings: %s must use http, https, socks5 or socks5h scheme", key)
	}
}

// Normalize 规整各组系统设置（去掉首尾空白、去掉 URL 末尾斜杠、去空并去重媒体库名）。
func (cs *CatalogSource) Normalize() {
	jf := &cs.Jellyfin
	jf.URL = NormalizeURL(jf.URL)
	jf.PublicURL = NormalizeURL(jf.PublicURL)
	jf.Libraries = NormalizeLibraries(jf.Libraries)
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
	return ValidateDandanplayToken(d.Token)
}

func (cs CatalogSource) Validate() error {
	switch cs.Kind {
	case "":
		return nil
	case KindJellyfin:
		jf := cs.Jellyfin
		if err := ValidateHTTPURL("catalog_source.jellyfin.url", jf.URL); err != nil {
			return err
		}
		if jf.PublicURL != "" {
			if err := ValidateHTTPURL("catalog_source.jellyfin.public_url", jf.PublicURL); err != nil {
				return err
			}
		}
		if jf.APIKey == "" {
			return errors.New("settings: catalog_source.jellyfin.api_key is required")
		}
		if len(jf.Libraries) == 0 {
			return errors.New("settings: catalog_source.jellyfin.libraries is required")
		}
		if err := ValidatePositiveDuration("catalog_source.jellyfin.list_timeout", jf.ListTimeout); err != nil {
			return err
		}
		if err := ValidatePositiveDuration("catalog_source.jellyfin.poster_timeout", jf.PosterTimeout); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("settings: catalog_source.kind must be empty or %q", KindJellyfin)
	}
}

func (s Sync) Validate() error {
	if err := ValidateNonNegativeDuration("sync.interval", s.Interval); err != nil {
		return err
	}
	if s.KeepRuns < 1 {
		return errors.New("settings: sync.keep_runs must be at least 1")
	}
	return nil
}

func (f Follow) Validate() error {
	if err := ValidatePositiveDuration("follow.scan_interval", f.ScanInterval); err != nil {
		return err
	}
	return ValidatePositiveDuration("follow.check_interval", f.CheckInterval)
}

func (sf ScheduledFetch) Validate() error {
	if err := ValidateScheduledFetchInterval(sf.Interval); err != nil {
		return err
	}
	return ValidateNonNegativeDuration("scheduled_fetch.window", sf.Window)
}

func (b Bilibili) Validate() error {
	if err := ValidateBilibiliSessdata(b.Sessdata); err != nil {
		return err
	}
	if err := validateSourceRateLimit("sources.bilibili", b.RequestsPerSecond, b.Burst, b.RequestTimeout); err != nil {
		return err
	}
	return ValidatePositiveInt32("sources.bilibili.fetch_concurrency", b.FetchConcurrency)
}

func (b Bahamut) Validate() error {
	if err := validateSourceRateLimit("sources.bahamut", b.RequestsPerSecond, b.Burst, b.RequestTimeout); err != nil {
		return err
	}
	return ValidateProxyURL("sources.bahamut.proxy", b.Proxy)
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
		return errors.New("settings: danmaku_file.max_files, max_file_mb, max_upload_mb, season_max_files and season_max_upload_mb must be at least 1 and within safe limits")
	}
	return nil
}

// ValidatePositiveDuration 校验正时长参数（必须 >= 1ms）。
func ValidatePositiveDuration(key string, d time.Duration) error {
	if d <= 0 {
		return fmt.Errorf("settings: %s must be positive", key)
	}
	if d < time.Millisecond {
		return fmt.Errorf("settings: %s must be at least 1ms", key)
	}
	return nil
}

// ValidateNonNegativeDuration 校验非负时长参数（0 表示关闭，否则必须 >= 1ms）。
func ValidateNonNegativeDuration(key string, d time.Duration) error {
	if d < 0 {
		return fmt.Errorf("settings: %s must not be negative", key)
	}
	if d > 0 && d < time.Millisecond {
		return fmt.Errorf("settings: %s must be 0 or at least 1ms", key)
	}
	return nil
}

// ValidateScheduledFetchInterval 校验定时拉取基础间隔（>= 1ms 且不超过阶梯退避安全上限）。
func ValidateScheduledFetchInterval(d time.Duration) error {
	if err := ValidatePositiveDuration("scheduled_fetch.interval", d); err != nil {
		return err
	}
	if d > MaxScheduledFetchInterval {
		return errors.New("settings: scheduled_fetch.interval exceeds safe maximum")
	}
	return nil
}

// ValidateRequestsPerSecond 校验平均请求速率（必须为大于 0 的有限浮点数）。
func ValidateRequestsPerSecond(key string, rps float64) error {
	// !(rps > 0) 同时拦截 NaN 和非正数，IsInf 拦截 +Inf，避免穿透后破坏 rate.Limiter。
	if !(rps > 0) || math.IsInf(rps, 0) {
		return fmt.Errorf("settings: %s must be positive", key)
	}
	return nil
}

// ValidatePositiveInt32 校验正 int32 整数参数（1 <= v <= math.MaxInt32）。
func ValidatePositiveInt32(key string, v int) error {
	if v < 1 || v > math.MaxInt32 {
		return fmt.Errorf("settings: %s must be between 1 and MaxInt32", key)
	}
	return nil
}

func validateSourceEndpoint(prefix, baseURL string, rateLimit time.Duration, proxy string) error {
	if err := ValidateHTTPURL(prefix+".base_url", baseURL); err != nil {
		return err
	}
	if err := ValidatePositiveDuration(prefix+".rate_limit", rateLimit); err != nil {
		return err
	}
	return ValidateProxyURL(prefix+".proxy", proxy)
}

func validateSourceRateLimit(prefix string, rps float64, burst int, timeout time.Duration) error {
	if err := ValidateRequestsPerSecond(prefix+".requests_per_second", rps); err != nil {
		return err
	}
	if err := ValidatePositiveInt32(prefix+".burst", burst); err != nil {
		return err
	}
	return ValidatePositiveDuration(prefix+".request_timeout", timeout)
}

// isCookieOctet RFC 6265 允许出现在 Cookie 值里的字符：可见的 ASCII 字符，除去 " , ; \。
func isCookieOctet(r rune) bool {
	return r > ' ' && r < 0x7f && r != '"' && r != ',' && r != ';' && r != '\\'
}
