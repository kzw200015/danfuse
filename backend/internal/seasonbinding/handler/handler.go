// Package handler 季绑定的管理 API：显式解析路径/表单参数、校验请求体与上传的文件夹、调用 service、输出响应。
package handler

import (
	"github.com/kzw200015/danfuse/backend/internal/infra/config"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
)

// Handler 季绑定的管理 API。接口按功能分文件，与 service 里的同名：season_binding.go（不分种类的详情、开关追更、立即补建、删除、
// 默认的集号规则，以及两种表单共有的集号规则部分）、collection.go（合集）、folder.go（文件夹）。
type Handler struct {
	svc    *service.Service
	upload config.DanmakuFile // 一次上传弹幕文件的上限，上传文件夹用其中按季的那组
}

func NewHandler(svc *service.Service, upload config.DanmakuFile) *Handler {
	return &Handler{svc: svc, upload: upload}
}
