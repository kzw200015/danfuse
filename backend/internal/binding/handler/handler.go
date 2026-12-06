// Package handler 绑定的管理 API：显式解析路径/查询参数、校验请求体与上传文件、调用 service、输出响应。
package handler

import (
	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

// Handler 绑定的管理 API。接口按功能分文件，与 service 里的同名：binding.go（不分种类的改偏移、删除）、remote.go、file.go，
// 以及 danmaku.go（查看保存的弹幕）。
type Handler struct {
	svc    *service.Service
	upload config.DanmakuFile // 一次上传弹幕文件的上限
}

func NewHandler(svc *service.Service, upload config.DanmakuFile) *Handler {
	return &Handler{svc: svc, upload: upload}
}
