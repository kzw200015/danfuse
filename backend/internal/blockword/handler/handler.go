// Package handler 屏蔽词的管理 API：只解析与校验参数、调用 service、输出响应。
package handler

import "github.com/kzw200015/danfuse/backend/internal/blockword/service"

// Handler 屏蔽词的管理 API，接口在 blocked_word.go。
type Handler struct {
	svc *service.Service
}

func NewHandler(svc *service.Service) *Handler {
	return &Handler{svc: svc}
}
