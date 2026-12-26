package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/logger"

	"github.com/kzw200015/danfuse/backend/db"
	"github.com/kzw200015/danfuse/backend/internal/app"
	"github.com/kzw200015/danfuse/backend/internal/config"
	"github.com/kzw200015/danfuse/backend/internal/settings"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
)

func main() {
	configPath := flag.String("config", "", "配置文件路径，不传时只用默认值和环境变量")
	migrateOnly := flag.Bool("migrate-only", false, "只执行数据库迁移并退出，不启动 HTTP 服务")
	flag.Parse()

	// 先按默认配置初始化全局 logger（stdout + json），保证配置加载失败时的日志流和格式与运行期一致
	slog.SetDefault(logger.New(config.Defaults().Log.Config))

	if err := run(*configPath, *migrateOnly); err != nil {
		slog.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run(configPath string, migrateOnly bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if migrateOnly {
		dbCfg, err := config.LoadDatabase(configPath)
		if err != nil {
			return err
		}
		log := slog.Default()
		pool, err := database.Connect(ctx, dbCfg, log)
		if err != nil {
			return err
		}
		defer pool.Close()

		migrateCtx, cancel := context.WithTimeout(ctx, dbCfg.MigrateTimeout)
		defer cancel()
		return db.Migrate(migrateCtx, pool, log)
	}

	legacySettings, err := settings.LoadLegacy(configPath)
	if err != nil {
		return err
	}
	cfg, err := config.Load(configPath, settings.LegacyKeys()...)
	if err != nil {
		return err
	}
	log, logBuf := logger.NewWithBuffer(cfg.Log.Config, cfg.Log.BufferSize)
	slog.SetDefault(log)

	// 启动时连接数据库并按配置执行未应用的迁移，不连目录源和 B 站
	pool, err := database.Connect(ctx, cfg.Database, log)
	if err != nil {
		return err
	}
	// Run 返回时同步已写完最终状态、补建已停下，这之后才关闭连接池
	defer pool.Close()

	if cfg.Database.AutoMigrate {
		migrateCtx, cancel := context.WithTimeout(ctx, cfg.Database.MigrateTimeout)
		err := db.Migrate(migrateCtx, pool, log)
		cancel()
		if err != nil {
			return err
		}
	}

	initialSettings, err := settingssvc.Bootstrap(ctx, pool, legacySettings, log)
	if err != nil {
		return err
	}

	return app.New(cfg, log, logBuf, pool, initialSettings).Run(ctx)
}
