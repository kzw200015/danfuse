// Package app 组装应用并运行。New 只构造对象，不做 IO：配置、日志、连接池、迁移与初始设置快照由 main 准备好再传进来，
// 构造出的组件都不连外部系统；Run 运行 HTTP 服务、系统设置定时刷新、后台同步、追更补建与定时拉取。
package app

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	blockwordsvc "github.com/kzw200015/danfuse/backend/internal/blockword/service"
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
	sourcehandler "github.com/kzw200015/danfuse/backend/internal/source/handler"
	"github.com/kzw200015/danfuse/backend/web"
)

// App 装配完成的应用：HTTP 服务与中心后台任务管理器。
type App struct {
	server *server.Server
	bg     *background.Manager
	// startTasks 应用启动时向 bg 注册常驻后台任务（设置定时刷新、同步、追更、定时拉取）。
	// Run 在 HTTP 排空后再关闭 bg 并等所有后台任务收尾才返回。
	startTasks []func() error
	// runServer 为 nil 时调用 server.Start；测试可替换以在 synctest 中确定性验证关闭顺序。
	runServer func(context.Context) error
}

// New 组装各领域的 service 和 handler（纯内存构造，零 IO）。pool 已连通、已迁移，initialSettings 由启动期 Bootstrap 读出；
// pool 由调用方在 Run 返回之后关闭；logBuf 为 nil 时不挂载 /api/logs 路由（供不关注日志的测试使用）。
// 领域之间的依赖：catalog → seasonbinding → binding，dandan → binding、blockword；系统设置统一经无锁回调或订阅注入，同步与导出独立。
func New(cfg *config.Config, log *slog.Logger, logBuf *logger.Buffer, pool *pgxpool.Pool, initialSettings settingssvc.Snapshot) *App {
	// 适配器子包只由 app 引用，业务代码只依赖领域包的接口。
	// 各远端源适配器与目录源均由初始快照构造，并订阅 settings 变更通知原地原子重建。
	bg := background.NewManager()
	settings := settingssvc.NewService(pool, bg, initialSettings, jellyfin.ListLibraries, log)
	sources := newSourceRegistry(settings, log)
	catalogSource := NewCatalogSourceProvider(settings)

	bindings := bindingsvc.NewService(pool, sources, bg, log)
	scheduledFetch := bindingsvc.NewScheduledFetchService(pool, bindings, bg, settings.ScheduledFetch, log)
	settings.Subscribe(settingssvc.GroupScheduledFetch, func(settingssvc.Snapshot) { scheduledFetch.Wake() })

	seasonBindings := seasonbindingsvc.NewService(pool, sources, bindings, bg, settings.Follow, log)
	settings.Subscribe(settingssvc.GroupFollow, func(settingssvc.Snapshot) { seasonBindings.WakeFollow() })

	catalogs := catalogsvc.NewService(pool, catalogSource, bindings, seasonBindings)
	syncs := catalogsvc.NewSyncService(pool, catalogSource, settings.Sync, bg, log)
	settings.Subscribe(settingssvc.GroupCatalogSource, func(settingssvc.Snapshot) { syncs.Wake() })
	settings.Subscribe(settingssvc.GroupSync, func(settingssvc.Snapshot) { syncs.Wake() })

	blockedWords := blockwordsvc.NewService(pool)
	dandans := dandansvc.NewService(pool, bindings, blockedWords, settings.ChConvert)
	redactor := dandanhandler.NewPathRedactor(settings.DandanplayToken)

	handlers := Handlers{
		Health:        healthhandler.NewHandler(healthsvc.NewService(pool), log),
		Settings:      settingshandler.NewHandler(settings, sources),
		Sources:       sourcehandler.NewHandler(sources),
		Catalog:       cataloghandler.NewHandler(catalogs),
		Sync:          cataloghandler.NewSyncHandler(syncs),
		BlockWord:     blockwordhandler.NewHandler(blockedWords),
		SeasonBinding: seasonbindinghandler.NewHandler(seasonBindings, settings.DanmakuFile),
		Binding:       bindinghandler.NewHandler(bindings, settings.DanmakuFile),
		Export:        exporthandler.NewHandler(exportsvc.NewService(pool)),
		Dandan:        dandanhandler.NewHandler(dandans, settings.DandanplayToken, log),
	}
	if logBuf != nil {
		handlers.Logs = logshandler.NewHandler(logBuf)
	}
	return &App{
		server: server.New(cfg.Server, log, handlers.Mounts(cfg.Server.MaxBodyBytes), server.Options{
			UI:           web.FS(),
			SkipLogPaths: SkipLogPaths(),
			PathRedactor: redactor.Redact,
		}),
		bg:         bg,
		startTasks: []func() error{settings.Start, syncs.Start, seasonBindings.Start, scheduledFetch.Start},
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

	if a.runServer != nil {
		return a.runServer(ctx)
	}
	return a.server.Start(ctx)
}
