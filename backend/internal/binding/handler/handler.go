// Package handler 绑定的管理 API：显式解析路径/查询参数、校验请求体与上传文件、调用 service、输出响应。
package handler

import (
	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/settings"
)

// Handler 绑定的管理 API。接口按功能分文件，与 service 里的同名：binding.go（不分种类的改偏移、删除）、remote.go、file.go，
// 以及 danmaku.go（查看保存的弹幕）。
type Handler struct {
	svc          *service.Service
	uploadLimits func() settings.DanmakuFile // 每次上传无锁同步读取弹幕文件上限
}

func NewHandler(svc *service.Service, uploadLimits func() settings.DanmakuFile) *Handler {
	if uploadLimits == nil {
		panic("binding: nil upload limits getter")
	}
	return &Handler{svc: svc, uploadLimits: uploadLimits}
}
