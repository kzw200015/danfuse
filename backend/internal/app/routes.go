package app

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"

	bindinghandler "github.com/kzw200015/danfuse/backend/internal/binding/handler"
	blockwordhandler "github.com/kzw200015/danfuse/backend/internal/blockword/handler"
	cataloghandler "github.com/kzw200015/danfuse/backend/internal/catalog/handler"
	dandanhandler "github.com/kzw200015/danfuse/backend/internal/dandan/handler"
	exporthandler "github.com/kzw200015/danfuse/backend/internal/export/handler"
	healthhandler "github.com/kzw200015/danfuse/backend/internal/health/handler"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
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
	SeasonBinding *seasonbindinghandler.Handler
	Binding       *bindinghandler.Handler
	Export        *exporthandler.Handler
	Dandan        *dandanhandler.Handler
	PathRedactor  func(string) string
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
	return func(api chi.Router, s *server.Server) {
		if h.Health != nil {
			api.Get(livezPath, s.Handle(h.Health.Livez))
			api.Get(readyzPath, s.Handle(h.Health.Readyz))
		}

		// 4 个自带流式限额的 multipart 上传接口放在 BodyLimit 分组外，避免被全局 1 MiB 上限拦截。
		if h.SeasonBinding != nil {
			api.Post("/seasons/{id}/season-bindings/folder", s.Handle(h.SeasonBinding.CreateFolder))
			api.Put("/season-bindings/{id}/folder", s.Handle(h.SeasonBinding.SaveFolder))
		}
		if h.Binding != nil {
			api.Post("/episodes/{id}/file-bindings", s.Handle(h.Binding.CreateFromFiles))
			api.Post("/bindings/{id}/files", s.Handle(h.Binding.AppendFiles))
		}

		api.Group(func(g chi.Router) {
			g.Use(s.BodyLimit(maxBodyBytes))

			if h.Settings != nil {
				g.Get("/settings", s.Handle(h.Settings.Get))
				g.Put("/settings/dandanplay", s.Handle(h.Settings.UpdateDandanplay))
				g.Put("/settings/ch-convert", s.Handle(h.Settings.UpdateChConvert))
				g.Put("/settings/catalog-source", s.Handle(h.Settings.UpdateCatalogSource))
				g.Post("/settings/catalog-source/test", s.Handle(h.Settings.TestCatalogSource))
				g.Put("/settings/sync", s.Handle(h.Settings.UpdateSync))
				g.Put("/settings/scheduled-fetch", s.Handle(h.Settings.UpdateScheduledFetch))
				g.Put("/settings/follow", s.Handle(h.Settings.UpdateFollow))
				g.Put("/settings/danmaku-file", s.Handle(h.Settings.UpdateDanmakuFile))
				g.Put("/settings/sources/bilibili", s.Handle(h.Settings.UpdateSourceBilibili))
				g.Put("/settings/sources/bahamut", s.Handle(h.Settings.UpdateSourceBahamut))
				g.Put("/settings/sources/animeko", s.Handle(h.Settings.UpdateSourceAnimeko))
				g.Put("/settings/sources/dandanplay", s.Handle(h.Settings.UpdateSourceDandanplay))
				g.Post("/sources/resolve-link", s.Handle(h.Settings.ResolveSourceLink))
				g.Post("/sources/{id}/auth-check", s.Handle(h.Settings.CheckSourceAuth))
				g.Get("/sources/{id}/search", s.Handle(h.Settings.SearchSources))
				g.Get("/sources/{id}/search/{workId}/episodes", s.Handle(h.Settings.ListSourceWorkEpisodes))
			}

			if h.Logs != nil {
				g.Get(logsPath, s.Handle(h.Logs.List))
				g.Delete(logsPath, s.Handle(h.Logs.Clear))
			}

			if h.Catalog != nil {
				g.Get("/series", s.Handle(h.Catalog.ListSeries))
				g.Get("/series/{id}", s.Handle(h.Catalog.GetSeries))
				g.Get("/series/{id}/poster", s.Handle(h.Catalog.GetSeriesPoster))
				g.Delete("/series/{id}", s.Handle(h.Catalog.DeleteSeries))
				g.Delete("/seasons/{id}", s.Handle(h.Catalog.DeleteSeason))
				g.Delete("/episodes/{id}", s.Handle(h.Catalog.DeleteEpisode))
			}

			if h.Sync != nil {
				g.Post("/sync-runs", s.Handle(h.Sync.Trigger))
				g.Get("/sync-runs", s.Handle(h.Sync.List))
				g.Get(syncLatestPath, s.Handle(h.Sync.Latest))
				g.Get("/sync-runs/{id}", s.Handle(h.Sync.Get))
			}

			if h.BlockWord != nil {
				g.Get("/blocked-words", s.Handle(h.BlockWord.List))
				g.Post("/blocked-words", s.Handle(h.BlockWord.Create))
				g.Post("/blocked-words/batch", s.Handle(h.BlockWord.BatchCreate))
				g.Post("/blocked-words/test", s.Handle(h.BlockWord.Test))
				g.Delete("/blocked-words/{id}", s.Handle(h.BlockWord.Delete))
			}

			if h.SeasonBinding != nil {
				g.Post("/seasons/{id}/season-bindings/collection/preview", s.Handle(h.SeasonBinding.PreviewNewCollection))
				g.Post("/seasons/{id}/season-bindings/collection", s.Handle(h.SeasonBinding.CreateCollection))
				g.Post("/seasons/{id}/season-bindings/folder/preview", s.Handle(h.SeasonBinding.PreviewNewFolder))
				g.Get("/season-bindings/{id}", s.Handle(h.SeasonBinding.Get))
				g.Patch("/season-bindings/{id}", s.Handle(h.SeasonBinding.Update))
				g.Patch("/season-bindings/{id}/offset", s.Handle(h.SeasonBinding.UpdateOffset))
				g.Delete("/season-bindings/{id}", s.Handle(h.SeasonBinding.Delete))
				g.Post("/season-bindings/{id}/backfill", s.Handle(h.SeasonBinding.Backfill))
				g.Post("/season-bindings/{id}/collection/preview", s.Handle(h.SeasonBinding.PreviewCollectionEdit))
				g.Put("/season-bindings/{id}/collection", s.Handle(h.SeasonBinding.SaveCollection))
				g.Post("/season-bindings/{id}/folder/preview", s.Handle(h.SeasonBinding.PreviewFolderEdit))
				g.Get("/episode-rules/default", s.Handle(h.SeasonBinding.DefaultEpisodeRule))
			}

			if h.Binding != nil {
				g.Post("/episodes/{id}/bindings", s.Handle(h.Binding.Create))
				g.Post("/seasons/{id}/refetch", s.Handle(h.Binding.RefetchSeason))
				g.Patch("/bindings/{id}", s.Handle(h.Binding.Update))
				g.Delete("/bindings/{id}", s.Handle(h.Binding.Delete))
				g.Post("/bindings/{id}/refetch", s.Handle(h.Binding.Refetch))
				g.Get("/bindings/{id}/danmaku", s.Handle(h.Binding.ListDanmaku))
				g.Get("/bindings/{id}/files", s.Handle(h.Binding.ListFiles))
				g.Delete("/bindings/{id}/files/{fileId}", s.Handle(h.Binding.DeleteFile))
				g.Post("/bindings/{id}/reparse", s.Handle(h.Binding.Reparse))
			}

			if h.Export != nil {
				g.Get("/bindings/{id}/export", s.Handle(h.Export.ExportBinding))
				g.Get("/episodes/{id}/export", s.Handle(h.Export.ExportEpisode))
				g.Get("/seasons/{id}/export", s.Handle(h.Export.ExportSeason))
			}
		})
	}
}

// ServerOptions 返回传给 server.New 的日志过滤与路径脱敏选项：
// 跳过健康探针与高频轮询接口（日志查询、最新同步状态）的请求日志，避免冲空内存日志缓冲；
// PathRedactor 由外部装配（例如 NewDandanPathRedactor），非 /dandanplay/ 路径零开销。
func (h Handlers) ServerOptions() server.Options {
	return server.Options{
		SkipLogPaths: []string{
			apiPrefix + livezPath,
			apiPrefix + readyzPath,
			apiPrefix + logsPath,
			apiPrefix + syncLatestPath,
		},
		PathRedactor: h.PathRedactor,
	}
}

// registerDandan 挂载 /dandanplay[/<token>]/api/v2 下的弹弹 API，独立配置 BodyLimit、CORS、实时 token 校验与 Gzip 压缩。
// 同时承接无令牌与带令牌两条路径，每次请求按数据库最新令牌放行或返回 404，并确保不匹配路径的 404 响应均携带 CORS 头。
func (h Handlers) registerDandan(maxBodyBytes int64) server.RegisterFunc {
	return func(r chi.Router, s *server.Server) {
		r.Use(
			s.BodyLimit(maxBodyBytes),
			h.Dandan.CORS,
		)

		notFound := http.HandlerFunc(s.NotFound)
		methodNotAllowed := s.Handle(func(http.ResponseWriter, *http.Request) error {
			return apierr.ErrMethodNotAllowed
		})
		mountV2 := func(sub chi.Router, tokenMW func(http.Handler) http.Handler) {
			// 错误令牌（或未启用/已启用令牌状态不匹配）的非法方法请求同样返回 404，避免通过 405 探测路径；
			// 令牌校验通过后的非法方法请求仍正常返回 405。
			sub.MethodNotAllowed(tokenMW(methodNotAllowed).ServeHTTP)
			sub.Group(func(g chi.Router) {
				g.Use(tokenMW, chimiddleware.Compress(5))
				g.Post("/match", s.Handle(h.Dandan.Match))
				g.Get("/search/episodes", s.Handle(h.Dandan.SearchEpisodes))
				g.Get("/search/anime", s.Handle(h.Dandan.SearchAnime))
				g.Get("/bangumi/{bangumiId}", s.Handle(h.Dandan.Bangumi))
				g.Get("/comment/{episodeId}", s.Handle(h.Dandan.Comment))
				g.Get("/related/{episodeId}", s.Handle(h.Dandan.Related))
			})
		}

		r.Route("/api/v2", func(sub chi.Router) {
			mountV2(sub, h.Dandan.RequireNoToken(notFound))
		})
		r.Route("/{token}/api/v2", func(sub chi.Router) {
			mountV2(sub, h.Dandan.RequireToken(notFound))
		})
	}
}
