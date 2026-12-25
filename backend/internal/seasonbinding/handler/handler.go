// Package handler 季绑定的管理 API：显式解析路径/表单参数、校验请求体与上传的文件夹、调用 service、输出响应。
package handler

import (
	"context"

	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
)

// UploadLimitsGetter 实时读取当前弹幕文件上传上限（上传文件夹使用其中按季的那组）。
// 由装配层注入，避免 handler 跨领域导入其他领域的 service。
type UploadLimitsGetter func(ctx context.Context) (config.DanmakuFile, error)

// StaticUploadLimits 返回固定上传上限读取函数，主要供测试使用。
func StaticUploadLimits(limits config.DanmakuFile) UploadLimitsGetter {
	return func(context.Context) (config.DanmakuFile, error) { return limits, nil }
}

// Handler 季绑定的管理 API。接口按功能分文件，与 service 里的同名：season_binding.go（不分种类的详情、开关追更、立即补建、删除、
// 默认的集号规则，以及两种表单共有的集号规则部分）、collection.go（合集）、folder.go（文件夹）。
type Handler struct {
	svc          *service.Service
	uploadLimits UploadLimitsGetter // 每次上传文件夹实时读取弹幕文件上限
}

func NewHandler(svc *service.Service, uploadLimits UploadLimitsGetter) *Handler {
	if uploadLimits == nil {
		panic("seasonbinding: nil upload limits getter")
	}
	return &Handler{svc: svc, uploadLimits: uploadLimits}
}
