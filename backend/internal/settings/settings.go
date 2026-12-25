// Package settings 系统设置的纯值类型、默认值、规整与校验规则，以及启动期遗留 YAML/环境变量的兼容加载。
// 根包不访问数据库、不依赖 HTTP 层；持久化、内存快照缓存与订阅通知在 settings/service，管理 API 在 settings/handler。
package settings

import (
	"fmt"
	"slices"
	"time"

	"github.com/spf13/viper"
)

var defaultConfig Config

func init() {
	v := viper.New()
	setDefaults(v)
	if err := v.Unmarshal(&defaultConfig); err != nil {
		panic(fmt.Sprintf("settings: unmarshal defaults: %v", err))
	}
}

// Config 7 组可由遗留配置文件/环境变量迁入数据库的系统设置值集合（不含仅存库的 ch_convert_settings）。
type Config struct {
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

// Defaults 返回全部系统设置的默认值副本（不读配置文件与环境变量）。
func Defaults() Config {
	cfg := defaultConfig
	if cfg.CatalogSource.Jellyfin.Libraries != nil {
		cfg.CatalogSource.Jellyfin.Libraries = slices.Clone(cfg.CatalogSource.Jellyfin.Libraries)
	} else {
		cfg.CatalogSource.Jellyfin.Libraries = []string{}
	}
	return cfg
}

func setDefaults(v *viper.Viper) {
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
