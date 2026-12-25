// Package config 基于 viper 加载应用配置：配置文件 + 环境变量覆盖。
// 配置分为两层：
//   - 启动配置（server、log、database）：加载期强制 fail-fast 校验，变更需重启；
//   - 遗留业务配置（7 组业务段）：兼容解析并探测外部显式传入的非空残留，供首次启动自动迁入数据库；
//     加载期不因遗留配置残缺或非法阻断启动，仅在目标设置表尚未初始化时按组规整与严格校验。
//
// 文件划分：
//   - config.go：顶层 Config、启动配置类型（Server、Log、Database）、Defaults、Load、LoadDatabase 与启动默认值/规整校验入口
//   - settings.go：系统设置值类型及其默认值注册
//   - validate.go：全部规整（Normalize）与校验规则（Validate、启动配置及通用辅助校验）
//   - legacy.go：遗留 7 组业务配置兼容解析、未知键校验、残留探测与历史顶层 bilibili 拦截
package config

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/viper"
)

var (
	defaultConfig Config
	knownLeaves   map[string]bool
	knownPrefixes map[string]bool
)

func init() {
	v := viper.New()
	setDefaults(v)
	if err := v.Unmarshal(&defaultConfig); err != nil {
		panic(fmt.Sprintf("config: unmarshal defaults: %v", err))
	}
	knownLeaves = make(map[string]bool)
	knownPrefixes = make(map[string]bool)
	for _, key := range v.AllKeys() {
		knownLeaves[key] = true
		parts := strings.Split(key, ".")
		for i := 1; i < len(parts); i++ {
			knownPrefixes[strings.Join(parts[:i], ".")] = true
		}
	}
}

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
	Legacy         LegacyState    `mapstructure:"-"`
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

// Defaults 全部取默认值的配置：不读配置文件和环境变量，也不校验（database.dsn 为空）。
// 测试和系统设置初始化用它取得默认值，不手抄默认值。
func Defaults() Config {
	cfg := defaultConfig
	if cfg.CatalogSource.Jellyfin.Libraries != nil {
		cfg.CatalogSource.Jellyfin.Libraries = slices.Clone(cfg.CatalogSource.Jellyfin.Libraries)
	} else {
		cfg.CatalogSource.Jellyfin.Libraries = []string{}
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
		if err := checkLegacyBilibiliYAML(fileViper); err != nil {
			return nil, err
		}
		if err := validateKnownYAMLKeys(fileViper); err != nil {
			return nil, err
		}
	}

	v := newBaseViper()
	if fileViper != nil {
		if err := v.MergeConfigMap(fileViper.AllSettings()); err != nil {
			return nil, fmt.Errorf("merge config %s: %w", path, err)
		}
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

func newBaseViper() *viper.Viper {
	v := viper.New()
	setDefaults(v)

	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	return v
}

func readConfig(path string) (*viper.Viper, error) {
	v := newBaseViper()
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

func setDefaults(v *viper.Viper) {
	setStartupDefaults(v)
	setSettingsDefaults(v)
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
