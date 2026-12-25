// Package handler 绑定的管理 API：显式解析路径/查询参数、校验请求体与上传文件、调用 service、输出响应。
package handler

import (
	"context"

	"github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
)

// UploadLimitsGetter 实时读取当前弹幕文件上传上限。
// 由装配层注入，避免 handler 跨领域导入其他领域的 service。
type UploadLimitsGetter func(ctx context.Context) (config.DanmakuFile, error)

// StaticUploadLimits 返回固定上传上限读取函数，主要供测试使用。
func StaticUploadLimits(limits config.DanmakuFile) UploadLimitsGetter {
	return func(context.Context) (config.DanmakuFile, error) { return limits, nil }
}

// Handler 绑定的管理 API。接口按功能分文件，与 service 里的同名：binding.go（不分种类的改偏移、删除）、remote.go、file.go，
// 以及 danmaku.go（查看保存的弹幕）。
type Handler struct {
	svc          *service.Service
	uploadLimits UploadLimitsGetter // 每次上传实时读取弹幕文件上限
}

func NewHandler(svc *service.Service, uploadLimits UploadLimitsGetter) *Handler {
	if uploadLimits == nil {
		panic("binding: nil upload limits getter")
	}
	return &Handler{svc: svc, uploadLimits: uploadLimits}
}
