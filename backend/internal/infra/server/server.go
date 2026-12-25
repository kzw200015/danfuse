// Package server 基于标准库 net/http 与 chi/v5 组装 HTTP 服务：中间件、全局错误处理、路由与优雅关闭。
package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// Options 配置 HTTP 服务的前端静态托管、日志过滤与路径脱敏；零值可用。
type Options struct {
	// UI 前端构建产物文件系统（根下是 index.html 与 assets/）；为 nil 时不托管前端。
	UI fs.FS
	// SkipLogPaths 不记录请求日志的完整路径（例如健康探针 /api/livez、/api/readyz）。
	SkipLogPaths []string
	// PathRedactor 请求日志写入 path 字段前的脱敏函数（例如隐藏路径中的访问令牌），不影响路由匹配。
	PathRedactor func(string) string
}

// Server 一个已经装配好路由与中间件的 HTTP 服务；Start 负责监听与优雅退出。
type Server struct {
	cfg    config.Server
	logger *slog.Logger
	router chi.Router
}

var _ http.Handler = (*Server)(nil)

// Logger 返回装配到当前 Server 的日志器，供路由注册阶段传给需要显式 logger 的中间件。
func (s *Server) Logger() *slog.Logger {
	return s.logger
}

// ServeHTTP 经完整的中间件与路由处理请求。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// New 组装 HTTP 路由器：按 mounts 依次挂载各组后端路由，非空前缀自动作为后端前缀（用于前端 404 边界与请求日志）；
// 其余路径按 opts.UI 托管前端文件（根下是 index.html 与 assets/），opts.UI 为 nil 时不托管前端。logger 必须非 nil。
func New(cfg config.Server, logger *slog.Logger, mounts []Mount, opts Options) *Server {
	if logger == nil {
		panic("server: nil logger")
	}

	backendPrefixes := make([]string, 0, len(mounts))
	for _, m := range mounts {
		if prefix := strings.TrimRight(m.Prefix, "/"); prefix != "" {
			backendPrefixes = append(backendPrefixes, prefix)
		}
	}

	r := chi.NewRouter()
	s := &Server{cfg: cfg, logger: logger, router: r}

	r.Use(
		requestID(logger),
		// 放在 recoverMiddleware 外层，发生 panic 的请求也能记录状态码 500
		requestLogger(logger, backendPrefixes, opts.SkipLogPaths, opts.PathRedactor),
		s.recoverMiddleware(),
	)

	r.MethodNotAllowed(s.Handle(func(http.ResponseWriter, *http.Request) error {
		return apierr.ErrMethodNotAllowed
	}))
	if opts.UI != nil {
		r.NotFound(s.Handle(frontendHandler(opts.UI, backendPrefixes)))
	} else {
		r.NotFound(s.NotFound)
	}

	for _, m := range mounts {
		if m.Register == nil {
			continue
		}
		register := m.Register
		if prefix := strings.TrimRight(m.Prefix, "/"); prefix != "" {
			r.Route(prefix, func(sub chi.Router) { register(sub, s) })
		} else {
			register(r, s)
		}
	}

	return s
}

// Start 启动 HTTP 服务并阻塞，ctx 取消后在 GracefulTimeout 内排空在途请求并退出。
func (s *Server) Start(ctx context.Context) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.Addr, err)
	}

	hs := &http.Server{
		Handler:           s.router,
		ReadTimeout:       s.cfg.ReadTimeout,
		ReadHeaderTimeout: s.cfg.ReadHeaderTimeout,
		WriteTimeout:      s.cfg.WriteTimeout,
		IdleTimeout:       s.cfg.IdleTimeout,
	}

	serveErr := make(chan error, 1)
	go func() {
		err := hs.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	s.logger.InfoContext(ctx, "http server started", "addr", ln.Addr().String())

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.GracefulTimeout)
	defer cancel()
	shutdownErr := hs.Shutdown(shutdownCtx)
	if err := <-serveErr; err != nil && shutdownErr == nil {
		shutdownErr = err
	}
	if shutdownErr != nil {
		return fmt.Errorf("shutdown http server: %w", shutdownErr)
	}
	s.logger.Info("http server stopped")
	return nil
}
