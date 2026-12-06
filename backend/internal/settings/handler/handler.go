// Package handler 只读的设置（GET /api/settings）：从运行中的配置里挑出管理界面要用的部分。
// 没有业务逻辑，直接读配置，不设 service。
package handler

import (
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// Handler 拿整份配置与源注册表：多返回一项配置时只改 Get，不改构造函数；不该返回的（API key、SESSDATA 的值）由 Get 自己挑出去。
type Handler struct {
	cfg     *config.Config
	sources *source.Registry
}

func NewHandler(cfg *config.Config, sources *source.Registry) *Handler {
	return &Handler{cfg: cfg, sources: sources}
}
