// Package handler 目录的管理 API：剧、季、集的浏览、删除与海报（series.go），同步（sync.go），文件与 service 里的同名。
// 只解析与校验参数、调用 service、输出响应。
package handler

import "github.com/kzw200015/danfuse/backend/internal/catalog/service"

// Handler 目录的管理 API：剧、季、集的浏览、删除与海报。
type Handler struct {
	svc *service.Service
}

func NewHandler(svc *service.Service) *Handler {
	return &Handler{svc: svc}
}

// SyncHandler 同步的管理 API：触发同步、同步记录。
type SyncHandler struct {
	svc *service.SyncService
}

func NewSyncHandler(svc *service.SyncService) *SyncHandler {
	return &SyncHandler{svc: svc}
}
