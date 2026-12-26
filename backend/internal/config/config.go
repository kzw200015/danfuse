// Package config 组合 gokit 各组件启动配置（server、log、database），通过 configx 统一加载、覆写环境变量并做 fail-fast 校验。
// 运行期可变的业务系统设置位于 internal/settings（根包放值类型与遗留兼容加载，settings/service 负责持久化与快照缓存）。
package config

import (
	"github.com/kzw200015/gokit/configx"
	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/logger"
	"github.com/kzw200015/gokit/server"
)

// EnvPrefix 环境变量前缀，例如 DANFUSE_DATABASE_DSN 覆盖 database.dsn。
const EnvPrefix = "DANFUSE"

// Config 应用启动配置。
type Config struct {
	Server   server.Config   `mapstructure:"server"`
	Log      Log             `mapstructure:"log"`
	Database database.Config `mapstructure:"database"`
}

// Log 合并基础日志配置与 Web 日志页的内存环形缓冲容量配置。
type Log struct {
	logger.Config       `mapstructure:",squash"`
	logger.BufferConfig `mapstructure:",squash"`
}

// Defaults 返回启动配置默认值：不读配置文件和环境变量，也不校验（database.dsn 为空）。
func Defaults() Config {
	srv := server.DefaultConfig()
	// 上传整季弹幕文件（默认上限 200 MB）和当场拉取、导出弹幕都可能耗时较长，默认不限制整次请求的读、写超时（0 表示不限）；
	// 仍通过 read_header_timeout 和 idle_timeout 限制慢速连接。
	srv.ReadTimeout = 0
	srv.WriteTimeout = 0
	return Config{
		Server: srv,
		Log: Log{
			Config:       logger.DefaultConfig(),
			BufferConfig: logger.DefaultBufferConfig(),
		},
		Database: database.DefaultConfig(),
	}
}

// Load 读取并校验启动配置（server、log、database）。path 为空时仅使用默认值和环境变量。
// extraKnownKeys 可附加放行的额外点分 YAML 键名（例如遗留业务配置键），其余未知键（含 null 值与空映射）一律 fail-fast 报错。
func Load(path string, extraKnownKeys ...string) (*Config, error) {
	return configx.Load(path, Defaults(), configx.Options{
		EnvPrefix:      EnvPrefix,
		ExtraKnownKeys: extraKnownKeys,
	})
}

// LoadDatabase 仅读取并校验数据库配置，供 -migrate-only 或独立迁移命令使用，避免依赖其余启动配置项。
func LoadDatabase(path string) (database.Config, error) {
	return configx.LoadSection(path, "database", database.DefaultConfig(), configx.Options{
		EnvPrefix: EnvPrefix,
	})
}
