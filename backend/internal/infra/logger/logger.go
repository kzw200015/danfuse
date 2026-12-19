// Package logger 基于标准库 slog 构建全局日志。
package logger

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

// New 根据配置创建 logger，并设置为 slog 默认 logger。
func New(cfg config.Log) *slog.Logger {
	return newLogger(cfg, nil)
}

// NewWithBuffer 根据配置创建 logger 与定长内存日志缓冲，同时输出到 stdout 和内存缓冲，并设置为 slog 默认 logger。
func NewWithBuffer(cfg config.Log) (*slog.Logger, *Buffer) {
	buf := NewBuffer(cfg.BufferSize, parseLevel(cfg.Level))
	return newLogger(cfg, buf), buf
}

func newLogger(cfg config.Log, buf *Buffer) *slog.Logger {
	level := parseLevel(cfg.Level)
	opts := &slog.HandlerOptions{Level: level}

	var h slog.Handler
	if strings.EqualFold(cfg.Format, "json") {
		h = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	// NewContextHandler 包在最外层，保证 WithAttrs 注入的字段（如 request_id）同时写入 stdout 与内存缓冲。
	if buf != nil {
		h = slog.NewMultiHandler(h, buf.Handler())
	}

	l := slog.New(NewContextHandler(h))
	slog.SetDefault(l)
	return l
}

type (
	attrsKey  struct{}
	loggerKey struct{}
)

// WithLogger 把当前请求对应的 logger 放进 context，供下游（如 response.LogServerError）按请求获取。
func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, l)
}

// FromContext 从 context 取出 logger；未注入时回退到 slog.Default()。
func FromContext(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}

// WithAttrs 把日志字段放进 context，经 NewContextHandler 输出的带 context 日志都会带上它们。
func WithAttrs(ctx context.Context, attrs ...slog.Attr) context.Context {
	existing, _ := ctx.Value(attrsKey{}).([]slog.Attr)
	return context.WithValue(ctx, attrsKey{}, slices.Concat(existing, attrs))
}

// contextHandler 把 WithAttrs 放进 context 的字段写入日志。
type contextHandler struct {
	slog.Handler
}

// NewContextHandler 包装 h，让它输出 WithAttrs 放进 context 的字段。
func NewContextHandler(h slog.Handler) slog.Handler {
	return contextHandler{Handler: h}
}

func (h contextHandler) Handle(ctx context.Context, record slog.Record) error {
	attrs, _ := ctx.Value(attrsKey{}).([]slog.Attr)
	record.AddAttrs(attrs...)
	return h.Handler.Handle(ctx, record)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{Handler: h.Handler.WithGroup(name)}
}

func parseLevel(s string) slog.Level {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(s)); err != nil {
		return slog.LevelInfo
	}
	return lvl
}
