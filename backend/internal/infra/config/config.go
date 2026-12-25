// Package config 基于 viper 加载应用启动配置（server、log、database）：配置文件 + 环境变量覆盖，加载期强制 fail-fast 校验。
// 运行期可变的业务系统设置位于 internal/settings（根包放值类型与遗留兼容加载，settings/service 负责持久化与快照缓存）。
package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// EnvPrefix 环境变量前缀，例如 DANFUSE_DATABASE_DSN 覆盖 database.dsn。
const EnvPrefix = "DANFUSE"

var (
	defaultConfig Config
	startupKeys   []string
)

func init() {
	v := viper.New()
	setDefaults(v)
	if err := v.Unmarshal(&defaultConfig); err != nil {
		panic(fmt.Sprintf("config: unmarshal defaults: %v", err))
	}
	startupKeys = v.AllKeys()
	slices.Sort(startupKeys)
}

type Config struct {
	Server   Server   `mapstructure:"server"`
	Log      Log      `mapstructure:"log"`
	Database Database `mapstructure:"database"`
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

// Defaults 返回启动配置默认值：不读配置文件和环境变量，也不校验（database.dsn 为空）。
func Defaults() Config {
	return defaultConfig
}

// Load 读取并校验启动配置（server、log、database）。path 为空时仅使用默认值和环境变量。
// extraKnownKeys 可附加放行的额外点分 YAML 键名（例如遗留业务配置键），其余未知键一律 fail-fast 报错。
func Load(path string, extraKnownKeys ...string) (*Config, error) {
	var fileViper *viper.Viper
	if path != "" {
		fileViper = viper.New()
		fileViper.SetConfigFile(path)
		if err := fileViper.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
		if err := validateKnownYAMLKeys(fileViper, extraKnownKeys); err != nil {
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
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	cfg.normalize()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// LoadDatabase 仅读取并校验数据库配置，供 -migrate-only 或独立迁移命令使用，避免依赖其余启动配置项。
func LoadDatabase(path string) (Database, error) {
	v := newBaseViper()
	if path != "" {
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			return Database{}, fmt.Errorf("read config %s: %w", path, err)
		}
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

	v.SetEnvPrefix(EnvPrefix)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	return v
}

// setDefaults 为启动配置（server、log、database）设置默认值。
// configs/config.example.yaml 只列出启动配置项，取值与这里一致（config_test 检查两者同步）。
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
}

func (c *Config) normalize() {
	c.Server.Addr = strings.TrimSpace(c.Server.Addr)
	c.Log.Level = strings.ToLower(strings.TrimSpace(c.Log.Level))
	c.Log.Format = strings.ToLower(strings.TrimSpace(c.Log.Format))
	c.Database.DSN = strings.TrimSpace(c.Database.DSN)
}

func (c *Config) validate() error {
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

func validateKnownYAMLKeys(fileViper *viper.Viper, extraKnownKeys []string) error {
	knownLeaves := make(map[string]bool, len(startupKeys)+len(extraKnownKeys))
	knownPrefixes := make(map[string]bool)
	addKey := func(key string) {
		knownLeaves[key] = true
		parts := strings.Split(key, ".")
		for i := 1; i < len(parts); i++ {
			knownPrefixes[strings.Join(parts[:i], ".")] = true
		}
	}
	for _, key := range startupKeys {
		addKey(key)
	}
	for _, key := range extraKnownKeys {
		addKey(key)
	}

	// viper.AllSettings 会跳过值为 null 的键，而 AllKeys 会跳过空映射 {}，两者必须互补检查。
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
