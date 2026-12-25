// Package app 组装应用并运行。New 只构造对象，不做 IO：配置、日志、连接池与迁移由 main 准备好再传进来，
// 构造出的组件都不连外部系统；Run 运行 HTTP 服务、后台同步、补建与定时拉取。
package app

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	blockwordsvc "github.com/kzw200015/danfuse/backend/internal/blockword/service"
	"github.com/kzw200015/danfuse/backend/internal/catalog"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	"github.com/kzw200015/danfuse/backend/internal/catalog/jellyfin"
	catalogsvc "github.com/kzw200015/danfuse/backend/internal/catalog/service"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	dandansvc "github.com/kzw200015/danfuse/backend/internal/dandan/service"
	exporthandler "github.com/kzw200015/danfuse/backend/internal/export/handler"
	exportsvc "github.com/kzw200015/danfuse/backend/internal/export/service"
	healthhandler "github.com/kzw200015/danfuse/backend/internal/health/handler"
	healthsvc "github.com/kzw200015/danfuse/backend/internal/health/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/background"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/logger"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	logshandler "github.com/kzw200015/danfuse/backend/internal/logs/handler"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	seasonbindingsvc "github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
	settingssvc "github.com/kzw200015/danfuse/backend/internal/settings/service"
	"github.com/kzw200015/danfuse/backend/internal/source"
	"github.com/kzw200015/danfuse/backend/internal/source/animeko"
	"github.com/kzw200015/danfuse/backend/internal/source/bahamut"
	"github.com/kzw200015/danfuse/backend/internal/source/bilibili"
	"github.com/kzw200015/danfuse/backend/internal/source/dandanplay"
	"github.com/kzw200015/danfuse/backend/web"
)

// httpServer HTTP 服务：处理请求并阻塞到 ctx 取消后优雅退出。
type httpServer interface {
	Start(ctx context.Context) error
}

// App 装配完成的应用：HTTP 服务与中心后台任务管理器。
type App struct {
	server httpServer
	bg     *background.Manager
	// startTasks 应用启动时向 bg 注册常驻后台任务（同步、追更、定时拉取）。
	// Run 在 HTTP 排空后再关闭 bg 并等所有后台任务收尾才返回。
	startTasks []func() error
}

// New 组装各领域的 service 和 handler。pool 已连通、已迁移，由调用方在 Run 返回之后关闭；
// logBuf 为 nil 时不挂载 /api/logs 路由（供不关注日志的测试使用）。
// 领域之间的依赖：catalog → seasonbinding → binding，dandan → binding、blockword、settings；同步（catalog.SyncService）与导出独立。
func New(cfg *config.Config, log *slog.Logger, logBuf *logger.Buffer, pool *pgxpool.Pool) *App {
	// 适配器子包只由 app 引用，业务代码只依赖领域包的接口。
	// 各源适配器里有全局令牌桶，整个进程只构造这一个。
	sources := source.NewRegistry(
		bilibili.New(cfg.Sources.Bilibili, log),
		bahamut.New(cfg.Sources.Bahamut, log),
		animeko.New(cfg.Sources.Animeko, log),
		dandanplay.New(cfg.Sources.Dandanplay, log),
	)
	bg := background.NewManager()
	settings := settingssvc.NewService(pool, log, settingssvc.WithJellyfinTester(NewJellyfinTester()))
	catalogSource := NewCatalogSourceProvider(settings)
	bindings := bindingsvc.NewService(pool, sources, bg, log)
	scheduledFetch := bindingsvc.NewScheduledFetchService(pool, bindings, bg, cfg.ScheduledFetch, log)
	seasonBindings := seasonbindingsvc.NewService(pool, sources, bindings, bg, cfg.Follow, log)
	catalogs := catalogsvc.NewService(pool, catalogSource, bindings, seasonBindings)
	syncs := catalogsvc.NewSyncService(pool, catalogSource, bg, cfg.Sync, log)
	blockedWords := blockwordsvc.NewService(pool)
	dandans := dandansvc.NewService(pool, bindings, blockedWords, settings)

	handlers := Handlers{
		Health:        healthhandler.NewHandler(healthsvc.NewService(pool), log),
		Settings:      settingshandler.NewHandler(settings, sources),
		Catalog:       cataloghandler.NewHandler(catalogs),
		Sync:          cataloghandler.NewSyncHandler(syncs),
		BlockWord:     blockwordhandler.NewHandler(blockedWords),
		SeasonBinding: seasonbindinghandler.NewHandler(seasonBindings, cfg.DanmakuFile),
		Binding:       bindinghandler.NewHandler(bindings, cfg.DanmakuFile),
		Export:        exporthandler.NewHandler(exportsvc.NewService(pool)),
		Dandan:        dandanhandler.NewHandler(dandans, settings.DandanplayToken, log),
	}
	if logBuf != nil {
		handlers.Logs = logshandler.NewHandler(logBuf)
	}
	return &App{
		server:     server.New(cfg.Server, log, handlers.Mounts(cfg.Server.MaxBodyBytes), web.FS(), handlers.ServerOptions()),
		bg:         bg,
		startTasks: []func() error{syncs.Start, seasonBindings.Start, scheduledFetch.Start},
	}
}

// NewCatalogSourceProvider 返回按请求实时读库并构造轻量无状态目录源实例的提供器；
// 未启用目录源时返回 (nil, nil)。外部适配器仅在此装配层引用。
func NewCatalogSourceProvider(settings *settingssvc.Service) catalog.SourceProvider {
	return func(ctx context.Context) (catalog.Source, error) {
		cfg, err := settings.CatalogSource(ctx)
		if err != nil {
			return nil, err
		}
		return newCatalogSource(cfg), nil
	}
}

// NewJellyfinTester 返回经 Jellyfin 适配器探测连通性与媒体库列表的测试函数，注入给 settings.Service。
func NewJellyfinTester() settingssvc.JellyfinTester {
	return func(ctx context.Context, cfg config.Jellyfin) ([]settingssvc.CatalogLibrary, error) {
		libs, err := jellyfin.ListLibraries(ctx, cfg)
		if err != nil {
			return nil, err
		}
		out := make([]settingssvc.CatalogLibrary, len(libs))
		for i, lib := range libs {
			out[i] = settingssvc.CatalogLibrary{
				Name:           lib.Name,
				CollectionType: lib.CollectionType,
				Supported:      lib.Supported,
			}
		}
		return out, nil
	}
}

// newCatalogSource 按 kind 选择目录源适配；kind 为空时返回 nil，表示未配置目录源。
func newCatalogSource(cfg config.CatalogSource) catalog.Source {
	switch cfg.Kind {
	case config.KindJellyfin:
		return jellyfin.New(cfg.Jellyfin)
	default: // config 已校验，只能为空
		return nil
	}
}

// Run 同时运行 HTTP 服务与中心后台任务管理器并阻塞。
// 关闭顺序：ctx 取消时先让 HTTP 服务优雅排空在途请求（期间后台管理器仍存活，响应在途请求的 Add），
// HTTP 服务停止（或启动出错返回）后再关闭后台管理器并等全部任务收尾（进行中的同步记为 interrupted，进行中的补建与定时拉取停下）。
// Run 等后台管理器全部任务停下才返回，调用方之后才能关闭连接池。
func (a *App) Run(ctx context.Context) error {
	defer a.bg.Shutdown()

	for _, start := range a.startTasks {
		if err := start(); err != nil {
			return err
		}
	}

	return a.server.Start(ctx)
}
