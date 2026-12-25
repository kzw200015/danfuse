// Package config 基于 viper 加载应用配置：配置文件 + 环境变量覆盖。
package config

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// envPrefix 环境变量前缀，例如 DANFUSE_DATABASE_DSN 覆盖 database.dsn。
const envPrefix = "DANFUSE"

type Config struct {
	Server         Server         `mapstructure:"server"`
	Log            Log            `mapstructure:"log"`
	Database       Database       `mapstructure:"database"`
	Dandanplay     Dandanplay     `mapstructure:"dandanplay"`
	CatalogSource  CatalogSource  `mapstructure:"catalog_source"`
	Sync           Sync           `mapstructure:"sync"`
	Follow         Follow         `mapstructure:"follow"`
	ScheduledFetch ScheduledFetch `mapstructure:"scheduled_fetch"`
	Sources        Sources        `mapstructure:"sources"`
	DanmakuFile    DanmakuFile    `mapstructure:"danmaku_file"`
}

// Sources 远端弹幕源适配器的配置。
type Sources struct {
	Bilibili   Bilibili         `mapstructure:"bilibili"`
	Bahamut    Bahamut          `mapstructure:"bahamut"`
	Animeko    Animeko          `mapstructure:"animeko"`
	Dandanplay DandanplaySource `mapstructure:"dandanplay"`
}

type Server struct {
	Addr              string        `mapstructure:"addr"`
	GracefulTimeout   time.Duration `mapstructure:"graceful_timeout"`
	ReadTimeout       time.Duration `mapstructure:"read_timeout"` // 0 表示不限
	ReadHeaderTimeout time.Duration `mapstructure:"read_header_timeout"`
	WriteTimeout      time.Duration `mapstructure:"write_timeout"` // 0 表示不限
	IdleTimeout       time.Duration `mapstructure:"idle_timeout"`
	MaxBodyBytes      int64         `mapstructure:"max_body_bytes"` // 0 表示不限
}

type Log struct {
	Level      string `mapstructure:"level"`       // debug | info | warn | error
	Format     string `mapstructure:"format"`      // text | json
	BufferSize int    `mapstructure:"buffer_size"` // 内存中保留的最近日志条数上限，至少 1
}

type Database struct {
	DSN             string        `mapstructure:"dsn"`
	MaxConns        int32         `mapstructure:"max_conns"`
	MinConns        int32         `mapstructure:"min_conns"`
	MaxConnLifetime time.Duration `mapstructure:"max_conn_lifetime"`
	MaxConnIdleTime time.Duration `mapstructure:"max_conn_idle_time"`
	ConnectTimeout  time.Duration `mapstructure:"connect_timeout"` // 启动时建立连接池、检查连通性的超时
	AutoMigrate     bool          `mapstructure:"auto_migrate"`    // 启动时是否自动执行未应用的迁移
	MigrateTimeout  time.Duration `mapstructure:"migrate_timeout"` // 执行数据库迁移的超时上限
}

// Dandanplay 弹弹 API。
type Dandanplay struct {
	// Token 可选；设置后弹弹 API 挂在 /dandanplay/<token>/api/v2，否则为 /dandanplay/api/v2。
	// 只能用 URL 路径里不需要转义的字符，不写日志。
	Token string `mapstructure:"token"`
}

// CatalogSource 目录源。同一时间只有一个，用 Kind 选择种类，只读取选中那一种的设置块。
type CatalogSource struct {
	Kind     string   `mapstructure:"kind"` // 为空表示不启用同步；目前只支持 jellyfin
	Jellyfin Jellyfin `mapstructure:"jellyfin"`
}

// KindJellyfin 目录源种类：Jellyfin 10.11 及以上。
const KindJellyfin = "jellyfin"

type Jellyfin struct {
	URL       string   `mapstructure:"url"`        // 同步和下载海报的地址，可带子路径，加载时去掉末尾的 /
	PublicURL string   `mapstructure:"public_url"` // 浏览器访问的地址；为空时沿用 URL，同样可带子路径
	APIKey    string   `mapstructure:"api_key"`    // 只作为请求头发送，不写日志
	Libraries []string `mapstructure:"libraries"`  // 要同步的媒体库名；环境变量里用逗号分隔
	// ListTimeout 列出媒体库、剧和电影、季和集，每个请求的超时。媒体库很大或 Jellyfin 很慢时调大
	ListTimeout time.Duration `mapstructure:"list_timeout"`
	// PosterTimeout 下载一张海报的超时
	PosterTimeout time.Duration `mapstructure:"poster_timeout"`
}

type Sync struct {
	Interval time.Duration `mapstructure:"interval"`  // 定时同步的间隔，0 表示关闭
	KeepRuns int32         `mapstructure:"keep_runs"` // 同步记录保留最近几次，至少 1
}

// Follow 季绑定追更的时间规则。
type Follow struct {
	// ScanInterval 后台扫描的间隔：目录同步进来新的集后，最迟过这么久补建
	ScanInterval time.Duration `mapstructure:"scan_interval"`
	// CheckInterval 检查合集的周期
	CheckInterval time.Duration `mapstructure:"check_interval"`
}

// ScheduledFetch 定时拉取的时间规则：能重新拉取的绑定，建出后 Window 之内，距上次尝试拉取满 Interval 时自动重新拉取。
type ScheduledFetch struct {
	// Interval 每个绑定两次定时拉取的最短间隔，从上次尝试拉取（不论成败，包括手动重新拉取）算起
	Interval time.Duration `mapstructure:"interval"`
	// Window 绑定建出后这么久之内定时拉取；0 表示关闭定时拉取
	Window time.Duration `mapstructure:"window"`
}

// Bilibili B 站源适配器。
type Bilibili struct {
	// Sessdata 可选的 B 站登录凭据（浏览器 Cookie 里 SESSDATA 的值），只作为 Cookie 发给 B 站，不写日志、不入库。
	// 未配置时以未登录的身份拉取，弹幕可能不全。
	Sessdata string `mapstructure:"sessdata"`
	// RequestsPerSecond 请求 B 站的平均速率上限（全局令牌桶，所有绑定共用，空闲之后允许连发几个请求），可以是小数。被 B 站限流时调小
	RequestsPerSecond float64 `mapstructure:"requests_per_second"`
	// Burst 全局令牌桶的容量：空闲之后最多连发几个请求，贴链接、重新拉取时开头几个请求不排队
	Burst int `mapstructure:"burst"`
	// FetchConcurrency 拉取一个弹幕源时同时进行的请求数（分段与 XML 一起算）
	FetchConcurrency int `mapstructure:"fetch_concurrency"`
	// RequestTimeout 单个请求的超时，超时后照常重试；整次拉取的总时限另见 source.FetchTimeout
	RequestTimeout time.Duration `mapstructure:"request_timeout"`
}

// Bahamut 动画疯源适配器。
type Bahamut struct {
	// RequestsPerSecond 请求动画疯的平均速率上限（全局令牌桶，所有绑定共用），可以是小数。
	RequestsPerSecond float64 `mapstructure:"requests_per_second"`
	// Burst 全局令牌桶容量：空闲之后最多连发几个请求，至少 1。
	Burst int `mapstructure:"burst"`
	// RequestTimeout 单个请求的超时，超时后照常重试；整次拉取的总时限另见 source.FetchTimeout。
	RequestTimeout time.Duration `mapstructure:"request_timeout"`
	// Proxy 可选的按源独立代理地址（支持 http://、https://、socks5://、socks5h://）；留空时沿用系统代理环境变量。不写日志。
	Proxy string `mapstructure:"proxy"`
}

// Animeko Animeko 自有弹幕源适配器。
type Animeko struct {
	// BaseURL Animeko 服务端基地址（可切换大陆镜像或自建服务端），加载时去掉末尾的 /。
	BaseURL string `mapstructure:"base_url"`
	// RateLimit 全局请求最小间隔（所有绑定、季绑定共用），必须大于 0。
	RateLimit time.Duration `mapstructure:"rate_limit"`
	// Proxy 可选的按源独立代理地址（支持 http://、https://、socks5://、socks5h://）；留空时沿用系统代理环境变量。不写日志。
	Proxy string `mapstructure:"proxy"`
}

// DandanplaySource 弹弹play 远端弹幕源适配器（区别于对外提供弹弹 API 的顶层 Dandanplay 配置）。
type DandanplaySource struct {
	// AppID 弹弹play 开放平台 AppId，仅用于请求头鉴权，不写日志、不入库。
	AppID string `mapstructure:"app_id"`
	// AppSecret 弹弹play 开放平台 AppSecret，仅用于签名鉴权，不写日志、不入库。
	AppSecret string `mapstructure:"app_secret"`
	// WithRelated 拉取弹幕时是否同时拉取关联的第三方平台弹幕（默认开启）。
	WithRelated bool `mapstructure:"with_related"`
	// BaseURL 弹弹play Open API 基地址（可切换反代），加载时去掉末尾的 /。
	BaseURL string `mapstructure:"base_url"`
	// RateLimit 全局请求最小间隔（所有绑定、季绑定与搜索共用），必须大于 0。
	RateLimit time.Duration `mapstructure:"rate_limit"`
	// Proxy 可选的按源独立代理地址（支持 http://、https://、socks5://、socks5h://）；留空时沿用系统代理环境变量。不写日志。
	Proxy string `mapstructure:"proxy"`
}

// DanmakuFile 上传弹幕文件的上限，按一次上传计；一个绑定累计追加的文件不设上限。
// 按季上传另有份数与合计的上限，单份仍受 MaxFileMB 限制。
type DanmakuFile struct {
	MaxFiles          int   `mapstructure:"max_files"`            // 一次最多几份
	MaxFileMB         int64 `mapstructure:"max_file_mb"`          // 单份的上限，单位 MB
	MaxUploadMB       int64 `mapstructure:"max_upload_mb"`        // 一次合计的上限，单位 MB
	SeasonMaxFiles    int   `mapstructure:"season_max_files"`     // 按季上传一次最多几份
	SeasonMaxUploadMB int64 `mapstructure:"season_max_upload_mb"` // 按季上传一次合计的上限，单位 MB
}

// tokenPattern dandanplay.token 允许的字符：RFC 3986 的 unreserved，放在 URL 路径里不需要转义。
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]*$`)

// Defaults 全部取默认值的配置：不读配置文件和环境变量，也不校验（database.dsn 为空）。
// 测试用它构造适配器和 service，只改关心的字段，不手抄默认值。
func Defaults() Config {
	v := viper.New()
	setDefaults(v)
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		panic(fmt.Sprintf("config: unmarshal defaults: %v", err))
	}
	return cfg
}

// Load 读取配置。path 为空时仅使用默认值和环境变量。
func Load(path string) (*Config, error) {
	if err := checkLegacyEnv(); err != nil {
		return nil, err
	}

	v, err := readConfig(path)
	if err != nil {
		return nil, err
	}
	if path != "" {
		// viper 的 UnmarshalExact 只校验叶子键，空映射（bilibili: {}）和空值（bilibili:）会悄悄跳过；
		// 前者在 InConfig 为 true，后者会进入 AllKeys，两者合并拦截。
		if v.InConfig("bilibili") || slices.Contains(v.AllKeys(), "bilibili") {
			return nil, errors.New(`config: legacy top-level key "bilibili" is no longer supported; use "sources.bilibili" instead`)
		}
	}

	var cfg Config
	if err := v.UnmarshalExact(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	cfg.normalize()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// LoadDatabase 仅读取并校验数据库配置，供 -migrate-only 或独立迁移命令使用，避免依赖其余业务配置项。
func LoadDatabase(path string) (Database, error) {
	v, err := readConfig(path)
	if err != nil {
		return Database{}, err
	}
	var cfg struct {
		Database Database `mapstructure:"database"`
	}
	if err := v.Unmarshal(&cfg); err != nil {
		return Database{}, fmt.Errorf("unmarshal database config: %w", err)
	}
	cfg.Database.DSN = strings.TrimSpace(cfg.Database.DSN)
	if err := cfg.Database.validate(); err != nil {
		return Database{}, err
	}
	return cfg.Database, nil
}

func readConfig(path string) (*viper.Viper, error) {
	v := viper.New()
	setDefaults(v)

	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	if path != "" {
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
	}
	return v, nil
}

// setDefaults 为所有配置项设置默认值。默认值面向生产：不传 -config 时（镜像里就是这样运行的）只用默认值和环境变量。
// configs/config.example.yaml 列出全部配置项，取值与这里一致（config_test 检查两者同步）。
// 注意：viper 的 AutomaticEnv 只对已知 key 生效，新增配置项时务必在这里登记默认值，环境变量才能覆盖。
func setDefaults(v *viper.Viper) {
	v.SetDefault("server.addr", ":8080")
	v.SetDefault("server.graceful_timeout", 10*time.Second)
	// 上传整季弹幕文件（默认上限 200 MB）和当场拉取、导出弹幕都可能耗时较长，默认不限制整次请求的读、写超时（0 表示不限）；
	// 仍通过 read_header_timeout 和 idle_timeout 限制慢速连接。
	v.SetDefault("server.read_timeout", time.Duration(0))
	v.SetDefault("server.read_header_timeout", 5*time.Second)
	v.SetDefault("server.write_timeout", time.Duration(0))
	v.SetDefault("server.idle_timeout", 2*time.Minute)
	v.SetDefault("server.max_body_bytes", int64(1<<20))

	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "json") // 便于日志系统采集
	v.SetDefault("log.buffer_size", 1000)

	v.SetDefault("database.dsn", "")
	v.SetDefault("database.max_conns", 10)
	v.SetDefault("database.min_conns", 1)
	v.SetDefault("database.max_conn_lifetime", time.Hour)
	v.SetDefault("database.max_conn_idle_time", 30*time.Minute)
	v.SetDefault("database.connect_timeout", 10*time.Second)
	v.SetDefault("database.auto_migrate", true)
	v.SetDefault("database.migrate_timeout", 5*time.Minute)

	v.SetDefault("dandanplay.token", "")

	v.SetDefault("catalog_source.kind", "")
	v.SetDefault("catalog_source.jellyfin.url", "")
	v.SetDefault("catalog_source.jellyfin.public_url", "")
	v.SetDefault("catalog_source.jellyfin.api_key", "")
	v.SetDefault("catalog_source.jellyfin.libraries", []string{})
	v.SetDefault("catalog_source.jellyfin.list_timeout", 2*time.Minute)
	v.SetDefault("catalog_source.jellyfin.poster_timeout", 30*time.Second)

	v.SetDefault("sync.interval", time.Duration(0))
	v.SetDefault("sync.keep_runs", 20)

	v.SetDefault("follow.scan_interval", time.Minute)
	v.SetDefault("follow.check_interval", 12*time.Hour)

	v.SetDefault("scheduled_fetch.interval", 12*time.Hour)
	v.SetDefault("scheduled_fetch.window", 60*24*time.Hour)

	v.SetDefault("sources.bilibili.sessdata", "")
	v.SetDefault("sources.bilibili.requests_per_second", 3.0)
	v.SetDefault("sources.bilibili.burst", 10)
	v.SetDefault("sources.bilibili.fetch_concurrency", 10)
	v.SetDefault("sources.bilibili.request_timeout", 10*time.Second)

	v.SetDefault("sources.bahamut.requests_per_second", 2.0)
	v.SetDefault("sources.bahamut.burst", 5)
	v.SetDefault("sources.bahamut.request_timeout", 10*time.Second)
	v.SetDefault("sources.bahamut.proxy", "")

	v.SetDefault("sources.animeko.base_url", "https://api.animeko.org")
	v.SetDefault("sources.animeko.rate_limit", 200*time.Millisecond)
	v.SetDefault("sources.animeko.proxy", "")

	v.SetDefault("sources.dandanplay.app_id", "")
	v.SetDefault("sources.dandanplay.app_secret", "")
	v.SetDefault("sources.dandanplay.with_related", true)
	v.SetDefault("sources.dandanplay.base_url", "https://api.dandanplay.net")
	v.SetDefault("sources.dandanplay.rate_limit", 200*time.Millisecond)
	v.SetDefault("sources.dandanplay.proxy", "")

	v.SetDefault("danmaku_file.max_files", 50)
	v.SetDefault("danmaku_file.max_file_mb", 10)
	v.SetDefault("danmaku_file.max_upload_mb", 50)
	v.SetDefault("danmaku_file.season_max_files", 500)
	v.SetDefault("danmaku_file.season_max_upload_mb", 200)
}

// normalize 在校验之前规整配置值：去掉首尾空白、统一大小写；url 去掉末尾的 /；媒体库名丢弃空项（例如环境变量末尾多了逗号）。
func (c *Config) normalize() {
	c.Server.Addr = strings.TrimSpace(c.Server.Addr)
	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	c.Log.Format = strings.ToLower(strings.TrimSpace(c.Log.Format))
	c.Database.DSN = strings.TrimSpace(c.Database.DSN)

	c.Sources.Bilibili.Sessdata = strings.TrimSpace(c.Sources.Bilibili.Sessdata)
	c.Sources.Bahamut.Proxy = strings.TrimSpace(c.Sources.Bahamut.Proxy)
	c.Sources.Animeko.BaseURL = strings.TrimRight(strings.TrimSpace(c.Sources.Animeko.BaseURL), "/")
	c.Sources.Animeko.Proxy = strings.TrimSpace(c.Sources.Animeko.Proxy)
	c.Sources.Dandanplay.AppID = strings.TrimSpace(c.Sources.Dandanplay.AppID)
	c.Sources.Dandanplay.AppSecret = strings.TrimSpace(c.Sources.Dandanplay.AppSecret)
	c.Sources.Dandanplay.BaseURL = strings.TrimRight(strings.TrimSpace(c.Sources.Dandanplay.BaseURL), "/")
	c.Sources.Dandanplay.Proxy = strings.TrimSpace(c.Sources.Dandanplay.Proxy)
	jf := &c.CatalogSource.Jellyfin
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

func (c *Config) validate() error {
	if err := c.validateServerAndLog(); err != nil {
		return err
	}
	if err := c.validateDatabase(); err != nil {
		return err
	}
	// "." 和 ".." 在路径里表示当前目录、上级目录，会被浏览器和反向代理改写
	if t := c.Dandanplay.Token; !tokenPattern.MatchString(t) || t == "." || t == ".." {
		return errors.New("config: dandanplay.token may only contain letters, digits, '-', '.', '_' and '~', and must not be '.' or '..'")
	}
	if err := c.validateCatalogAndJobs(); err != nil {
		return err
	}
	if err := c.validateSources(); err != nil {
		return err
	}
	if df := c.DanmakuFile; df.MaxFiles < 1 || df.MaxFileMB < 1 || df.MaxUploadMB < 1 || df.SeasonMaxFiles < 1 || df.SeasonMaxUploadMB < 1 {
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

func (c *Config) validateDatabase() error {
	return c.Database.validate()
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

func (c *Config) validateCatalogAndJobs() error {
	switch c.CatalogSource.Kind {
	case "":
	case KindJellyfin:
		jf := c.CatalogSource.Jellyfin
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
		if jf.ListTimeout <= 0 {
			return errors.New("config: catalog_source.jellyfin.list_timeout must be positive")
		}
		if jf.PosterTimeout <= 0 {
			return errors.New("config: catalog_source.jellyfin.poster_timeout must be positive")
		}
	default:
		return fmt.Errorf("config: catalog_source.kind must be empty or %q", KindJellyfin)
	}
	if c.Sync.Interval < 0 {
		return errors.New("config: sync.interval must not be negative")
	}
	if c.Sync.Interval > 0 && c.CatalogSource.Kind == "" {
		return errors.New("config: sync.interval requires catalog_source.kind")
	}
	if c.Sync.KeepRuns < 1 {
		return errors.New("config: sync.keep_runs must be at least 1")
	}
	if c.Follow.ScanInterval <= 0 {
		return errors.New("config: follow.scan_interval must be positive")
	}
	if c.Follow.CheckInterval <= 0 {
		return errors.New("config: follow.check_interval must be positive")
	}
	if c.ScheduledFetch.Interval <= 0 {
		return errors.New("config: scheduled_fetch.interval must be positive")
	}
	if c.ScheduledFetch.Window < 0 {
		return errors.New("config: scheduled_fetch.window must not be negative (0 disables scheduled fetching)")
	}
	return nil
}

func (c *Config) validateSources() error {
	// 原样作为 Cookie 的值发送：只能是浏览器里看到的那一串（逗号编码成了 %2C）。
	// 含有 Cookie 值不允许的字符时 net/http 会加引号或丢掉这些字符，登录态悄悄失效，不如启动时就报错
	if strings.ContainsFunc(c.Sources.Bilibili.Sessdata, func(r rune) bool { return !isCookieOctet(r) }) {
		return errors.New("config: sources.bilibili.sessdata must be the cookie value as shown in the browser (no spaces, commas, semicolons, quotes or backslashes)")
	}
	if err := validateSourceRateLimit("sources.bilibili", c.Sources.Bilibili.RequestsPerSecond, c.Sources.Bilibili.Burst, c.Sources.Bilibili.RequestTimeout); err != nil {
		return err
	}
	if c.Sources.Bilibili.FetchConcurrency < 1 {
		return errors.New("config: sources.bilibili.fetch_concurrency must be at least 1")
	}
	if err := validateSourceRateLimit("sources.bahamut", c.Sources.Bahamut.RequestsPerSecond, c.Sources.Bahamut.Burst, c.Sources.Bahamut.RequestTimeout); err != nil {
		return err
	}
	if err := validateProxyURL("sources.bahamut.proxy", c.Sources.Bahamut.Proxy); err != nil {
		return err
	}
	if err := validateSourceEndpoint("sources.animeko", c.Sources.Animeko.BaseURL, c.Sources.Animeko.RateLimit, c.Sources.Animeko.Proxy); err != nil {
		return err
	}
	if err := validateSourceEndpoint("sources.dandanplay", c.Sources.Dandanplay.BaseURL, c.Sources.Dandanplay.RateLimit, c.Sources.Dandanplay.Proxy); err != nil {
		return err
	}
	return nil
}

func validateSourceEndpoint(prefix, baseURL string, rateLimit time.Duration, proxy string) error {
	if err := validateHTTPURL(prefix+".base_url", baseURL); err != nil {
		return err
	}
	if rateLimit <= 0 {
		return fmt.Errorf("config: %s.rate_limit must be positive", prefix)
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
	if timeout <= 0 {
		return fmt.Errorf("config: %s.request_timeout must be positive", prefix)
	}
	return nil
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

// checkLegacyEnv 拦截仍保留旧 DANFUSE_BILIBILI_* 前缀的非空环境变量，避免升级后静默退化为默认值或未登录状态。
// 完全为空的字符串按未配置忽略（例如 compose 里的 ${VAR:-} 默认空串）。
func checkLegacyEnv() error {
	env := os.Environ()
	slices.Sort(env)
	legacyPrefix := envPrefix + "_BILIBILI_"
	for _, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(key, legacyPrefix) && val != "" {
			return fmt.Errorf("config: legacy environment variable %s is no longer supported; use %s_SOURCES_BILIBILI_* instead", key, envPrefix)
		}
	}
	return nil
}
