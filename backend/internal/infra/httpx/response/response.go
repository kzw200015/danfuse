// Package response 定义统一响应结构：
//
//	{"code": 0, "message": "ok", "data": {...}}
//
// code 为 0 表示成功，非 0 为业务错误码（见 apierr 包）。5xx 的日志见 LogServerError。
package response

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// OK 返回 200 成功响应。
func OK(w http.ResponseWriter, data any) error { return success(w, http.StatusOK, data) }

// Created 返回 201 成功响应。
func Created(w http.ResponseWriter, data any) error { return success(w, http.StatusCreated, data) }

// Accepted 返回 202 成功响应：请求已受理，在后台处理。
func Accepted(w http.ResponseWriter, data any) error { return success(w, http.StatusAccepted, data) }

// Text 返回纯文本响应（例如健康探针）。
func Text(w http.ResponseWriter, status int, body string) error {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, err := io.WriteString(w, body)
	return err
}

func success(w http.ResponseWriter, status int, data any) error {
	return JSON(w, status, Response{Code: apierr.CodeOK, Message: "ok", Data: data})
}

// Fail 返回错误响应。handler 中一般直接 return 错误，由全局错误处理器调用本函数。
func Fail(w http.ResponseWriter, e *apierr.Error) error {
	return JSON(w, e.HTTPStatus, Response{Code: e.Code, Message: e.Message})
}

// JSON 直接按给定状态码写出裸 JSON 响应（用于不套统一信封的外部协议，如弹弹 API）。
func JSON(w http.ResponseWriter, status int, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, err = w.Write(append(b, '\n'))
	return err
}
