package config

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// tokenPattern dandanplay.token 允许的字符：RFC 3986 的 unreserved，放在 URL 路径里不需要转义。
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]*$`)

// Normalize 规整各组系统设置（去掉首尾空白、去掉 URL 末尾斜杠、丢弃空白媒体库名）。
func (d *Dandanplay) Normalize() {}

func (cs *CatalogSource) Normalize() {
	jf := &cs.Jellyfin
	jf.URL = strings.TrimRight(strings.TrimSpace(jf.URL), "/")
	jf.PublicURL = strings.TrimRight(strings.TrimSpace(jf.PublicURL), "/")
	libraries := make([]string, 0, len(jf.Libraries))
	for _, name := range jf.Libraries {
		if name = strings.TrimSpace(name); name != "" {
			libraries = append(libraries, name)
		}
	}
	jf.Libraries = libraries
}

func (b *Bilibili) Normalize() {
	b.Sessdata = strings.TrimSpace(b.Sessdata)
}

func (b *Bahamut) Normalize() {
	b.Proxy = strings.TrimSpace(b.Proxy)
}

func (a *Animeko) Normalize() {
	a.BaseURL = strings.TrimRight(strings.TrimSpace(a.BaseURL), "/")
	a.Proxy = strings.TrimSpace(a.Proxy)
}

func (d *DandanplaySource) Normalize() {
	d.AppID = strings.TrimSpace(d.AppID)
	d.AppSecret = strings.TrimSpace(d.AppSecret)
	d.BaseURL = strings.TrimRight(strings.TrimSpace(d.BaseURL), "/")
	d.Proxy = strings.TrimSpace(d.Proxy)
}

func (d Dandanplay) Validate() error {
	// "." 和 ".." 在路径里表示当前目录、上级目录，会被浏览器和反向代理改写
	if !tokenPattern.MatchString(d.Token) || d.Token == "." || d.Token == ".." {
		return errors.New("config: dandanplay.token may only contain letters, digits, '-', '.', '_' and '~', and must not be '.' or '..'")
	}
	return nil
}

func (cs CatalogSource) Validate() error {
	switch cs.Kind {
	case "":
		return nil
	case KindJellyfin:
		jf := cs.Jellyfin
		if err := validateHTTPURL("catalog_source.jellyfin.url", jf.URL); err != nil {
			return err
		}
		if jf.PublicURL != "" {
			if err := validateHTTPURL("catalog_source.jellyfin.public_url", jf.PublicURL); err != nil {
				return err
			}
		}
		if jf.APIKey == "" {
			return errors.New("config: catalog_source.jellyfin.api_key is required")
		}
		if len(jf.Libraries) == 0 {
			return errors.New("config: catalog_source.jellyfin.libraries is required")
		}
		if err := validatePositiveDuration("catalog_source.jellyfin.list_timeout", jf.ListTimeout); err != nil {
			return err
		}
		if err := validatePositiveDuration("catalog_source.jellyfin.poster_timeout", jf.PosterTimeout); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("config: catalog_source.kind must be empty or %q", KindJellyfin)
	}
}

func (s Sync) Validate() error {
	if err := validateNonNegativeDuration("sync.interval", s.Interval); err != nil {
		return err
	}
	if s.KeepRuns < 1 {
		return errors.New("config: sync.keep_runs must be at least 1")
	}
	return nil
}

func (f Follow) Validate() error {
	if err := validatePositiveDuration("follow.scan_interval", f.ScanInterval); err != nil {
		return err
	}
	return validatePositiveDuration("follow.check_interval", f.CheckInterval)
}

func (sf ScheduledFetch) Validate() error {
	if err := validatePositiveDuration("scheduled_fetch.interval", sf.Interval); err != nil {
		return err
	}
	if sf.Window < 0 {
		return errors.New("config: scheduled_fetch.window must not be negative (0 disables scheduled fetching)")
	}
	if sf.Window > 0 && sf.Window < time.Millisecond {
		return errors.New("config: scheduled_fetch.window must be 0 or at least 1ms")
	}
	return nil
}

func (b Bilibili) Validate() error {
	// 原样作为 Cookie 的值发送：只能是浏览器里看到的那一串（逗号编码成了 %2C）。
	// 含有 Cookie 值不允许的字符时 net/http 会加引号或丢掉这些字符，登录态悄悄失效，不如校验时直接报错
	if strings.ContainsFunc(b.Sessdata, func(r rune) bool { return !isCookieOctet(r) }) {
		return errors.New("config: sources.bilibili.sessdata must be the cookie value as shown in the browser (no spaces, commas, semicolons, quotes or backslashes)")
	}
	if err := validateSourceRateLimit("sources.bilibili", b.RequestsPerSecond, b.Burst, b.RequestTimeout); err != nil {
		return err
	}
	if b.FetchConcurrency < 1 {
		return errors.New("config: sources.bilibili.fetch_concurrency must be at least 1")
	}
	return nil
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
	if df.MaxFiles < 1 || df.MaxFileMB < 1 || df.MaxUploadMB < 1 || df.SeasonMaxFiles < 1 || df.SeasonMaxUploadMB < 1 {
		return errors.New("config: danmaku_file.max_files, max_file_mb, max_upload_mb, season_max_files and season_max_upload_mb must be at least 1")
	}
	return nil
}

func (c *Config) validateServerAndLog() error {
	if c.Server.Addr == "" {
		return errors.New("config: server.addr is required")
	}
	if c.Server.GracefulTimeout <= 0 {
		return errors.New("config: server.graceful_timeout must be positive")
	}
	if c.Server.ReadTimeout < 0 {
		return errors.New("config: server.read_timeout must not be negative (0 means no limit)")
	}
	if c.Server.ReadHeaderTimeout < 0 {
		return errors.New("config: server.read_header_timeout must not be negative (0 means no limit)")
	}
	if c.Server.WriteTimeout < 0 {
		return errors.New("config: server.write_timeout must not be negative (0 means no limit)")
	}
	if c.Server.IdleTimeout < 0 {
		return errors.New("config: server.idle_timeout must not be negative (0 means no limit)")
	}
	if c.Server.MaxBodyBytes < 0 {
		return errors.New("config: server.max_body_bytes must not be negative (0 means no limit)")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("config: invalid log.level %q (must be debug, info, warn, or error)", c.Log.Level)
	}
	switch c.Log.Format {
	case "text", "json":
	default:
		return fmt.Errorf("config: invalid log.format %q (must be text or json)", c.Log.Format)
	}
	if c.Log.BufferSize < 1 {
		return errors.New("config: log.buffer_size must be at least 1")
	}
	return nil
}

func (d Database) validate() error {
	if d.DSN == "" {
		return errors.New("config: database.dsn is required")
	}
	if d.MaxConns < 0 {
		return errors.New("config: database.max_conns must not be negative (0 means the pgx default)")
	}
	if d.MinConns < 0 {
		return errors.New("config: database.min_conns must not be negative")
	}
	if d.MaxConns > 0 && d.MinConns > d.MaxConns {
		return errors.New("config: database.min_conns must not exceed database.max_conns")
	}
	if d.MaxConnLifetime < 0 {
		return errors.New("config: database.max_conn_lifetime must not be negative")
	}
	if d.MaxConnIdleTime < 0 {
		return errors.New("config: database.max_conn_idle_time must not be negative")
	}
	if d.ConnectTimeout <= 0 {
		return errors.New("config: database.connect_timeout must be positive")
	}
	if d.MigrateTimeout <= 0 {
		return errors.New("config: database.migrate_timeout must be positive")
	}
	return nil
}

func validatePositiveDuration(key string, d time.Duration) error {
	if d <= 0 {
		return fmt.Errorf("config: %s must be positive", key)
	}
	if d < time.Millisecond {
		return fmt.Errorf("config: %s must be at least 1ms", key)
	}
	return nil
}

func validateNonNegativeDuration(key string, d time.Duration) error {
	if d < 0 {
		return fmt.Errorf("config: %s must not be negative", key)
	}
	if d > 0 && d < time.Millisecond {
		return fmt.Errorf("config: %s must be 0 or at least 1ms", key)
	}
	return nil
}

func validateSourceEndpoint(prefix, baseURL string, rateLimit time.Duration, proxy string) error {
	if err := validateHTTPURL(prefix+".base_url", baseURL); err != nil {
		return err
	}
	if err := validatePositiveDuration(prefix+".rate_limit", rateLimit); err != nil {
		return err
	}
	return validateProxyURL(prefix+".proxy", proxy)
}

func validateSourceRateLimit(prefix string, rps float64, burst int, timeout time.Duration) error {
	// !(rps > 0) 同时拦截 NaN 和非正数，IsInf 拦截 +Inf，避免穿透后破坏 rate.Limiter。
	if !(rps > 0) || math.IsInf(rps, 0) {
		return fmt.Errorf("config: %s.requests_per_second must be positive", prefix)
	}
	if burst < 1 {
		return fmt.Errorf("config: %s.burst must be at least 1", prefix)
	}
	return validatePositiveDuration(prefix+".request_timeout", timeout)
}

func validateProxyURL(key, value string) error {
	if value == "" {
		return nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return fmt.Errorf("config: %s must be a valid http(s) or socks5 proxy URL", key)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return nil
	default:
		return fmt.Errorf("config: %s must use http, https, socks5 or socks5h scheme", key)
	}
}

func validateHTTPURL(key, value string) error {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("config: %s must be an http(s) URL", key)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("config: %s must not contain a query or fragment", key)
	}
	return nil
}

// isCookieOctet RFC 6265 允许出现在 Cookie 值里的字符：可见的 ASCII 字符，除去 " , ; \。
func isCookieOctet(r rune) bool {
	return r > ' ' && r < 0x7f && r != '"' && r != ',' && r != ';' && r != '\\'
}
