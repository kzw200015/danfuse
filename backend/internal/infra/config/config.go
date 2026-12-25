// Package config 基于 viper 加载应用配置：配置文件 + 环境变量覆盖。
// 配置分为两层：
//   - 启动配置（server、log、database）：加载期强制 fail-fast 校验，变更需重启；
//   - 遗留业务配置（7 组业务段）：兼容解析并探测外部显式传入的非空残留，供首次启动自动迁入数据库；
//     加载期不因遗留配置残缺或非法阻断启动，仅在目标设置表尚未初始化时按组规整与严格校验。
package config

import (
	"errors"
	"fmt"
	"maps"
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

// LegacyGroup 标识一组可自动迁入数据库的遗留业务配置。
type LegacyGroup string

const (
	LegacyGroupDandanplay       LegacyGroup = "dandanplay"
	LegacyGroupCatalogSource    LegacyGroup = "catalog_source"
	LegacyGroupSync             LegacyGroup = "sync"
	LegacyGroupFollow           LegacyGroup = "follow"
	LegacyGroupScheduledFetch   LegacyGroup = "scheduled_fetch"
	LegacyGroupSourceBilibili   LegacyGroup = "sources.bilibili"
	LegacyGroupSourceBahamut    LegacyGroup = "sources.bahamut"
	LegacyGroupSourceAnimeko    LegacyGroup = "sources.animeko"
	LegacyGroupSourceDandanplay LegacyGroup = "sources.dandanplay"
	LegacyGroupDanmakuFile      LegacyGroup = "danmaku_file"
)

type legacyGroupSpec struct {
	group LegacyGroup
	keys  []string
}

// legacyGroupSpecs 按确定性顺序列出全部 10 组遗留业务配置及其键名清单。
var legacyGroupSpecs = []legacyGroupSpec{
	{
		group: LegacyGroupDandanplay,
		keys:  []string{"dandanplay.token"},
	},
	{
		group: LegacyGroupCatalogSource,
		keys: []string{
			"catalog_source.kind",
			"catalog_source.jellyfin.url",
			"catalog_source.jellyfin.public_url",
			"catalog_source.jellyfin.api_key",
			"catalog_source.jellyfin.libraries",
			"catalog_source.jellyfin.list_timeout",
			"catalog_source.jellyfin.poster_timeout",
		},
	},
	{
		group: LegacyGroupSync,
		keys:  []string{"sync.interval", "sync.keep_runs"},
	},
	{
		group: LegacyGroupFollow,
		keys:  []string{"follow.scan_interval", "follow.check_interval"},
	},
	{
		group: LegacyGroupScheduledFetch,
		keys:  []string{"scheduled_fetch.interval", "scheduled_fetch.window"},
	},
	{
		group: LegacyGroupSourceBilibili,
		keys: []string{
			"sources.bilibili.sessdata",
			"sources.bilibili.requests_per_second",
			"sources.bilibili.burst",
			"sources.bilibili.fetch_concurrency",
			"sources.bilibili.request_timeout",
		},
	},
	{
		group: LegacyGroupSourceBahamut,
		keys: []string{
			"sources.bahamut.requests_per_second",
			"sources.bahamut.burst",
			"sources.bahamut.request_timeout",
			"sources.bahamut.proxy",
		},
	},
	{
		group: LegacyGroupSourceAnimeko,
		keys: []string{
			"sources.animeko.base_url",
			"sources.animeko.rate_limit",
			"sources.animeko.proxy",
		},
	},
	{
		group: LegacyGroupSourceDandanplay,
		keys: []string{
			"sources.dandanplay.app_id",
			"sources.dandanplay.app_secret",
			"sources.dandanplay.with_related",
			"sources.dandanplay.base_url",
			"sources.dandanplay.rate_limit",
			"sources.dandanplay.proxy",
		},
	},
	{
		group: LegacyGroupDanmakuFile,
		keys: []string{
			"danmaku_file.max_files",
			"danmaku_file.max_file_mb",
			"danmaku_file.max_upload_mb",
			"danmaku_file.season_max_files",
			"danmaku_file.season_max_upload_mb",
		},
	},
}

// LegacyState 记录兼容解析遗留业务配置时的探测结果与按组解码错误。
// 仅在目标设置表尚未写入行（首次迁库）时校验对应组；已有行时跳过导入，若存在非空残留则汇总记录 WARN。
type LegacyState struct {
	residuals  map[LegacyGroup]bool
	decodeErrs map[LegacyGroup]error
}

// HasResidual 返回指定遗留配置组是否探测到外部显式传入的非空值。
func (s LegacyState) HasResidual(group LegacyGroup) bool {
	return s.residuals[group]
}

// ResidualGroups 按固定顺序返回所有探测到非空外部残留的遗留配置组。
func (s LegacyState) ResidualGroups() []LegacyGroup {
	if len(s.residuals) == 0 {
		return nil
	}
	groups := make([]LegacyGroup, 0, len(s.residuals))
	for _, spec := range legacyGroupSpecs {
		if s.residuals[spec.group] {
			groups = append(groups, spec.group)
		}
	}
	return groups
}

// DecodeErr 返回指定遗留配置组在加载期解码失败的错误（如有）。
func (s LegacyState) DecodeErr(group LegacyGroup) error {
	return s.decodeErrs[group]
}

// Equal 供 go-cmp 比较 LegacyState。
func (s LegacyState) Equal(other LegacyState) bool {
	if !maps.Equal(s.residuals, other.residuals) {
		return false
	}
	if len(s.decodeErrs) != len(other.decodeErrs) {
		return false
	}
	for k, err := range s.decodeErrs {
		otherErr, ok := other.decodeErrs[k]
		if !ok || err.Error() != otherErr.Error() {
			return false
		}
	}
	return true
}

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
	Legacy         LegacyState    `mapstructure:"-"`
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
	// Sessdata 可选的 B 站登录凭据（浏览器 Cookie 里 SESSDATA 的值），只作为 Cookie 发给 B 站，不写日志。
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
	// AppID 弹弹play 开放平台 AppId，仅用于请求头鉴权，不写日志。
	AppID string `mapstructure:"app_id"`
	// AppSecret 弹弹play 开放平台 AppSecret，仅用于签名鉴权，不写日志。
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
// 测试和系统设置初始化用它取得默认值，不手抄默认值。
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
// 加载期仅对启动配置（server、log、database）、未知 YAML 键与历史顶层 bilibili 键/旧环境变量做 fail-fast 校验；
// 7 组遗留业务配置按组兼容解码并探测外部非空残留，不阻断已迁库实例启动。
func Load(path string) (*Config, error) {
	if err := checkLegacyEnv(); err != nil {
		return nil, err
	}

	var fileViper *viper.Viper
	if path != "" {
		fileViper = viper.New()
		fileViper.SetConfigFile(path)
		if err := fileViper.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
		// viper 的 AllKeys 会跳过空映射（bilibili: {}），InConfig 与 AllKeys 合并拦截。
		if fileViper.InConfig("bilibili") || slices.Contains(fileViper.AllKeys(), "bilibili") {
			return nil, errors.New(`config: legacy top-level key "bilibili" is no longer supported; use "sources.bilibili" instead`)
		}
		if err := validateKnownYAMLKeys(fileViper); err != nil {
			return nil, err
		}
	}

	v, err := readConfig(path)
	if err != nil {
		return nil, err
	}

	cfg := Defaults()

	var startup struct {
		Server   Server   `mapstructure:"server"`
		Log      Log      `mapstructure:"log"`
		Database Database `mapstructure:"database"`
	}
	if err := v.Unmarshal(&startup); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	cfg.Server = startup.Server
	cfg.Log = startup.Log
	cfg.Database = startup.Database
	cfg.normalizeStartup()
	if err := cfg.validateStartup(); err != nil {
		return nil, err
	}

	decodeErrs := cfg.decodeLegacyGroups(v)
	residuals := detectLegacyResiduals(fileViper)
	if len(residuals) > 0 || len(decodeErrs) > 0 {
		cfg.Legacy = LegacyState{
			residuals:  residuals,
			decodeErrs: decodeErrs,
		}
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

// setStartupDefaults 为启动配置（server、log、database）设置默认值。
// configs/config.example.yaml 只列出启动配置项，取值与这里一致（config_test 检查两者同步）。
func setStartupDefaults(v *viper.Viper) {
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
}

// setLegacyDefaults 为 7 组遗留业务配置设置默认值，确保 viper AutomaticEnv 仍能兼容覆盖并供首次迁库使用。
func setLegacyDefaults(v *viper.Viper) {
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

func setDefaults(v *viper.Viper) {
	setStartupDefaults(v)
	setLegacyDefaults(v)
}

func validateKnownYAMLKeys(fileViper *viper.Viper) error {
	defaults := viper.New()
	setDefaults(defaults)
	knownLeaves := make(map[string]bool)
	knownPrefixes := make(map[string]bool)
	for _, key := range defaults.AllKeys() {
		knownLeaves[key] = true
		parts := strings.Split(key, ".")
		for i := 1; i < len(parts); i++ {
			knownPrefixes[strings.Join(parts[:i], ".")] = true
		}
	}
	allKeys := fileViper.AllKeys()
	slices.Sort(allKeys)
	for _, key := range allKeys {
		if !knownLeaves[key] && !knownPrefixes[key] {
			return fmt.Errorf("unmarshal config: unknown config key %q", key)
		}
	}
	return walkYAMLSettings("", fileViper.AllSettings(), knownLeaves, knownPrefixes)
}

func walkYAMLSettings(prefix string, m map[string]any, knownLeaves, knownPrefixes map[string]bool) error {
	keys := slices.Sorted(maps.Keys(m))
	for _, k := range keys {
		full := k
		if prefix != "" {
			full = prefix + "." + k
		}
		val := m[k]
		if sub, ok := val.(map[string]any); ok {
			if !knownPrefixes[full] {
				return fmt.Errorf("unmarshal config: unknown config key %q", full)
			}
			if err := walkYAMLSettings(full, sub, knownLeaves, knownPrefixes); err != nil {
				return err
			}
			continue
		}
		if !knownLeaves[full] && !knownPrefixes[full] {
			return fmt.Errorf("unmarshal config: unknown config key %q", full)
		}
	}
	return nil
}

func (c *Config) decodeLegacyGroups(v *viper.Viper) map[LegacyGroup]error {
	var errs map[LegacyGroup]error
	recordErr := func(group LegacyGroup, err error) {
		if err == nil {
			return
		}
		if errs == nil {
			errs = make(map[LegacyGroup]error)
		}
		errs[group] = fmt.Errorf("config: decode %s: %w", group, err)
	}

	{
		var dst struct {
			Dandanplay Dandanplay `mapstructure:"dandanplay"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupDandanplay, err)
		} else {
			c.Dandanplay = dst.Dandanplay
			c.Dandanplay.Normalize()
		}
	}
	{
		var dst struct {
			CatalogSource CatalogSource `mapstructure:"catalog_source"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupCatalogSource, err)
		} else {
			c.CatalogSource = dst.CatalogSource
			c.CatalogSource.Normalize()
		}
	}
	{
		var dst struct {
			Sync Sync `mapstructure:"sync"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSync, err)
		} else {
			c.Sync = dst.Sync
		}
	}
	{
		var dst struct {
			Follow Follow `mapstructure:"follow"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupFollow, err)
		} else {
			c.Follow = dst.Follow
		}
	}
	{
		var dst struct {
			ScheduledFetch ScheduledFetch `mapstructure:"scheduled_fetch"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupScheduledFetch, err)
		} else {
			c.ScheduledFetch = dst.ScheduledFetch
		}
	}
	{
		var dst struct {
			Sources struct {
				Bilibili Bilibili `mapstructure:"bilibili"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceBilibili, err)
		} else {
			c.Sources.Bilibili = dst.Sources.Bilibili
			c.Sources.Bilibili.Normalize()
		}
	}
	{
		var dst struct {
			Sources struct {
				Bahamut Bahamut `mapstructure:"bahamut"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceBahamut, err)
		} else {
			c.Sources.Bahamut = dst.Sources.Bahamut
			c.Sources.Bahamut.Normalize()
		}
	}
	{
		var dst struct {
			Sources struct {
				Animeko Animeko `mapstructure:"animeko"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceAnimeko, err)
		} else {
			c.Sources.Animeko = dst.Sources.Animeko
			c.Sources.Animeko.Normalize()
		}
	}
	{
		var dst struct {
			Sources struct {
				Dandanplay DandanplaySource `mapstructure:"dandanplay"`
			} `mapstructure:"sources"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupSourceDandanplay, err)
		} else {
			c.Sources.Dandanplay = dst.Sources.Dandanplay
			c.Sources.Dandanplay.Normalize()
		}
	}
	{
		var dst struct {
			DanmakuFile DanmakuFile `mapstructure:"danmaku_file"`
		}
		if err := v.Unmarshal(&dst); err != nil {
			recordErr(LegacyGroupDanmakuFile, err)
		} else {
			c.DanmakuFile = dst.DanmakuFile
		}
	}
	return errs
}

func detectLegacyResiduals(fileViper *viper.Viper) map[LegacyGroup]bool {
	var residuals map[LegacyGroup]bool
	mark := func(g LegacyGroup) {
		if residuals == nil {
			residuals = make(map[LegacyGroup]bool)
		}
		residuals[g] = true
	}

	for _, spec := range legacyGroupSpecs {
		found := false
		for _, key := range spec.keys {
			envKey := envPrefix + "_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
			if val, ok := os.LookupEnv(envKey); ok && strings.TrimSpace(val) != "" {
				found = true
				break
			}
			if fileViper != nil && fileViper.InConfig(key) && hasNonEmptyYAMLValue(fileViper.Get(key)) {
				found = true
				break
			}
		}
		// 兼容将整个配置段写成非映射标量的异常残留（如 sync: "bad"）
		if !found && fileViper != nil && fileViper.InConfig(string(spec.group)) {
			val := fileViper.Get(string(spec.group))
			if _, isMap := val.(map[string]any); !isMap && hasNonEmptyYAMLValue(val) {
				found = true
			}
		}
		if found {
			mark(spec.group)
		}
	}
	return residuals
}

func hasNonEmptyYAMLValue(v any) bool {
	switch val := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(val) != ""
	case []string:
		return slices.ContainsFunc(val, func(elem string) bool {
			return strings.TrimSpace(elem) != ""
		})
	case []any:
		return slices.ContainsFunc(val, hasNonEmptyYAMLValue)
	case map[string]any:
		for _, elem := range val {
			if hasNonEmptyYAMLValue(elem) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func (c *Config) normalizeStartup() {
	c.Server.Addr = strings.TrimSpace(c.Server.Addr)
	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	c.Log.Format = strings.ToLower(strings.TrimSpace(c.Log.Format))
	c.Database.DSN = strings.TrimSpace(c.Database.DSN)
}

func (c *Config) validateStartup() error {
	if err := c.validateServerAndLog(); err != nil {
		return err
	}
	return c.Database.validate()
}

// Normalize 规整各组遗留业务配置（去掉首尾空白、去掉 URL 末尾斜杠、丢弃空白媒体库名）。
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

// ValidateLegacyGroup 规整并严格校验指定遗留配置组（包括加载期的类型解码错误），供首次自动迁库使用。
func (c *Config) ValidateLegacyGroup(group LegacyGroup) error {
	if err := c.Legacy.DecodeErr(group); err != nil {
		return err
	}
	switch group {
	case LegacyGroupDandanplay:
		c.Dandanplay.Normalize()
		return c.Dandanplay.Validate()
	case LegacyGroupCatalogSource:
		c.CatalogSource.Normalize()
		return c.CatalogSource.Validate()
	case LegacyGroupSync:
		return c.Sync.Validate()
	case LegacyGroupFollow:
		return c.Follow.Validate()
	case LegacyGroupScheduledFetch:
		return c.ScheduledFetch.Validate()
	case LegacyGroupSourceBilibili:
		c.Sources.Bilibili.Normalize()
		return c.Sources.Bilibili.Validate()
	case LegacyGroupSourceBahamut:
		c.Sources.Bahamut.Normalize()
		return c.Sources.Bahamut.Validate()
	case LegacyGroupSourceAnimeko:
		c.Sources.Animeko.Normalize()
		return c.Sources.Animeko.Validate()
	case LegacyGroupSourceDandanplay:
		c.Sources.Dandanplay.Normalize()
		return c.Sources.Dandanplay.Validate()
	case LegacyGroupDanmakuFile:
		return c.DanmakuFile.Validate()
	default:
		return fmt.Errorf("config: unknown legacy group %q", group)
	}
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
