package app

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	chconverthandler "github.com/kzw200015/danfuse/backend/internal/chconvert/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	exporthandler "github.com/kzw200015/danfuse/backend/internal/export/handler"
	healthhandler "github.com/kzw200015/danfuse/backend/internal/health/handler"
	"github.com/kzw200015/danfuse/backend/internal/infra/server"
	logshandler "github.com/kzw200015/danfuse/backend/internal/logs/handler"
	seasonbindinghandler "github.com/kzw200015/danfuse/backend/internal/seasonbinding/handler"
	settingshandler "github.com/kzw200015/danfuse/backend/internal/settings/handler"
)

const (
	apiPrefix      = "/api"
	livezPath      = "/livez"
	readyzPath     = "/readyz"
	logsPath       = "/logs"
	syncLatestPath = "/sync-runs/latest"
)

// Handlers 汇集各业务领域的 HTTP handler；任一字段可为 nil（测试按需装配子集时跳过对应路由）。
type Handlers struct {
	Health        *healthhandler.Handler
	Settings      *settingshandler.Handler
	Logs          *logshandler.Handler
	Catalog       *cataloghandler.Handler
	Sync          *cataloghandler.SyncHandler
	BlockWord     *blockwordhandler.Handler
	ChConvert     *chconverthandler.Handler
	SeasonBinding *seasonbindinghandler.Handler
	Binding       *bindinghandler.Handler
	Export        *exporthandler.Handler
	Dandan        *dandanhandler.Handler
}

// Mounts 返回所有按前缀挂载的后端路由组（/api 与可选的 /dandanplay），前缀同时作为前端托管的 404 边界与请求日志识别依据。
func (h Handlers) Mounts(maxBodyBytes int64) []server.Mount {
	mounts := []server.Mount{
		{Prefix: apiPrefix, Register: h.registerAPI(maxBodyBytes)},
	}
	if h.Dandan != nil {
		mounts = append(mounts, server.Mount{
			Prefix:   dandanhandler.Prefix,
			Register: h.registerDandan(maxBodyBytes),
		})
	}
	return mounts
}

// registerAPI 集中注册 /api 下的管理 API 与探针路由：
// 健康探针与 4 个自带流式限额的 multipart 上传接口不挂 BodyLimit；其余管理接口挂在内层 r.Group 上统一应用 BodyLimit，
// 避免与上传接口路径前缀冲突，且未命中子路径直接 404 不经过中间件。
func (h Handlers) registerAPI(maxBodyBytes int64) server.RegisterFunc {
	return func(api chi.Router) {
		if h.Health != nil {
			api.Get(livezPath, server.Handle(h.Health.Livez))
			api.Get(readyzPath, server.Handle(h.Health.Readyz))
		}

		// 4 个自带流式限额的 multipart 上传接口放在 BodyLimit 分组外，避免被全局 1 MiB 上限拦截。
		if h.SeasonBinding != nil {
			api.Post("/seasons/{id}/season-bindings/folder", server.Handle(h.SeasonBinding.CreateFolder))
			api.Put("/season-bindings/{id}/folder", server.Handle(h.SeasonBinding.SaveFolder))
		}
		if h.Binding != nil {
			api.Post("/episodes/{id}/file-bindings", server.Handle(h.Binding.CreateFromFiles))
			api.Post("/bindings/{id}/files", server.Handle(h.Binding.AppendFiles))
		}

		api.Group(func(g chi.Router) {
			g.Use(server.BodyLimit(maxBodyBytes))

			if h.Settings != nil {
				g.Get("/settings", server.Handle(h.Settings.Get))
				g.Post("/sources/resolve-link", server.Handle(h.Settings.ResolveSourceLink))
				g.Post("/sources/{id}/auth-check", server.Handle(h.Settings.CheckSourceAuth))
				g.Get("/sources/{id}/search", server.Handle(h.Settings.SearchSources))
				g.Get("/sources/{id}/search/{workId}/episodes", server.Handle(h.Settings.ListSourceWorkEpisodes))
			}

			if h.Logs != nil {
				g.Get(logsPath, server.Handle(h.Logs.List))
				g.Delete(logsPath, server.Handle(h.Logs.Clear))
			}

			if h.Catalog != nil {
				g.Get("/series", server.Handle(h.Catalog.ListSeries))
				g.Get("/series/{id}", server.Handle(h.Catalog.GetSeries))
				g.Get("/series/{id}/poster", server.Handle(h.Catalog.GetSeriesPoster))
				g.Delete("/series/{id}", server.Handle(h.Catalog.DeleteSeries))
				g.Delete("/seasons/{id}", server.Handle(h.Catalog.DeleteSeason))
				g.Delete("/episodes/{id}", server.Handle(h.Catalog.DeleteEpisode))
			}

			if h.Sync != nil {
				g.Post("/sync-runs", server.Handle(h.Sync.Trigger))
				g.Get("/sync-runs", server.Handle(h.Sync.List))
				g.Get(syncLatestPath, server.Handle(h.Sync.Latest))
				g.Get("/sync-runs/{id}", server.Handle(h.Sync.Get))
			}

			if h.BlockWord != nil {
				g.Get("/blocked-words", server.Handle(h.BlockWord.List))
				g.Post("/blocked-words", server.Handle(h.BlockWord.Create))
				g.Post("/blocked-words/batch", server.Handle(h.BlockWord.BatchCreate))
				g.Post("/blocked-words/test", server.Handle(h.BlockWord.Test))
				g.Delete("/blocked-words/{id}", server.Handle(h.BlockWord.Delete))
			}

			if h.ChConvert != nil {
				g.Get("/ch-convert", server.Handle(h.ChConvert.Get))
				g.Put("/ch-convert", server.Handle(h.ChConvert.Update))
			}

			if h.SeasonBinding != nil {
				g.Post("/seasons/{id}/season-bindings/collection/preview", server.Handle(h.SeasonBinding.PreviewNewCollection))
				g.Post("/seasons/{id}/season-bindings/collection", server.Handle(h.SeasonBinding.CreateCollection))
				g.Post("/seasons/{id}/season-bindings/folder/preview", server.Handle(h.SeasonBinding.PreviewNewFolder))
				g.Get("/season-bindings/{id}", server.Handle(h.SeasonBinding.Get))
				g.Patch("/season-bindings/{id}", server.Handle(h.SeasonBinding.Update))
				g.Patch("/season-bindings/{id}/offset", server.Handle(h.SeasonBinding.UpdateOffset))
				g.Delete("/season-bindings/{id}", server.Handle(h.SeasonBinding.Delete))
				g.Post("/season-bindings/{id}/backfill", server.Handle(h.SeasonBinding.Backfill))
				g.Post("/season-bindings/{id}/collection/preview", server.Handle(h.SeasonBinding.PreviewCollectionEdit))
				g.Put("/season-bindings/{id}/collection", server.Handle(h.SeasonBinding.SaveCollection))
				g.Post("/season-bindings/{id}/folder/preview", server.Handle(h.SeasonBinding.PreviewFolderEdit))
				g.Get("/episode-rules/default", server.Handle(h.SeasonBinding.DefaultEpisodeRule))
			}

			if h.Binding != nil {
				g.Post("/episodes/{id}/bindings", server.Handle(h.Binding.Create))
				g.Post("/seasons/{id}/refetch", server.Handle(h.Binding.RefetchSeason))
				g.Patch("/bindings/{id}", server.Handle(h.Binding.Update))
				g.Delete("/bindings/{id}", server.Handle(h.Binding.Delete))
				g.Post("/bindings/{id}/refetch", server.Handle(h.Binding.Refetch))
				g.Get("/bindings/{id}/danmaku", server.Handle(h.Binding.ListDanmaku))
				g.Get("/bindings/{id}/files", server.Handle(h.Binding.ListFiles))
				g.Delete("/bindings/{id}/files/{fileId}", server.Handle(h.Binding.DeleteFile))
				g.Post("/bindings/{id}/reparse", server.Handle(h.Binding.Reparse))
			}

			if h.Export != nil {
				g.Get("/bindings/{id}/export", server.Handle(h.Export.ExportBinding))
				g.Get("/episodes/{id}/export", server.Handle(h.Export.ExportEpisode))
				g.Get("/seasons/{id}/export", server.Handle(h.Export.ExportSeason))
			}
		})
	}
}

// ServerOptions 返回传给 server.New 的日志过滤与路径脱敏选项：
// 跳过健康探针与高频轮询接口（日志查询、最新同步状态）的请求日志，避免冲空内存日志缓冲；
// 在弹弹 API 配置了 token 时对请求日志里的路径脱敏。
func (h Handlers) ServerOptions() server.Options {
	opts := server.Options{
		SkipLogPaths: []string{
			apiPrefix + livezPath,
			apiPrefix + readyzPath,
			apiPrefix + logsPath,
			apiPrefix + syncLatestPath,
		},
	}
	if h.Dandan != nil && h.Dandan.HasToken() {
		opts.PathRedactor = h.Dandan.RedactPath
	}
	return opts
}

// registerDandan 挂载 /dandanplay[/<token>]/api/v2 下的弹弹 API，独立配置 BodyLimit、token 校验、CORS 与 Gzip 压缩。
func (h Handlers) registerDandan(maxBodyBytes int64) server.RegisterFunc {
	return func(r chi.Router) {
		r.Use(server.BodyLimit(maxBodyBytes))

		prefix := "/api/v2"
		if h.Dandan.HasToken() {
			prefix = "/{token}/api/v2"
		}
		r.Route(prefix, func(r chi.Router) {
			if h.Dandan.HasToken() {
				r.Use(h.Dandan.CheckToken(http.HandlerFunc(server.NotFound)))
			}
			// CheckToken 未通过返回 404；CORS 故意挂在 r.Route 上而非内层 r.Group，确保未命中子路径的 404 响应同样携带 CORS 头。
			r.Use(
				h.Dandan.CORS,
				chimiddleware.Compress(5),
			)
			r.Post("/match", server.Handle(h.Dandan.Match))
			r.Get("/search/episodes", server.Handle(h.Dandan.SearchEpisodes))
			r.Get("/search/anime", server.Handle(h.Dandan.SearchAnime))
			r.Get("/bangumi/{bangumiId}", server.Handle(h.Dandan.Bangumi))
			r.Get("/comment/{episodeId}", server.Handle(h.Dandan.Comment))
			r.Get("/related/{episodeId}", server.Handle(h.Dandan.Related))
		})
	}
}
