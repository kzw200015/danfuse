// Package request 显式解析路径、查询参数，并解码校验 JSON 请求体。
// 校验失败时返回 apierr.ErrBadRequest，由全局错误处理器转换为统一响应。
package request

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// validatable 约束 JSON 请求类型：*T 必须实现 Validate，遇到第一个不合法的参数即返回错误。
// Validate 中也可以规整参数，例如去除首尾空格、为未传的参数填默认值。
type validatable[T any] interface {
	*T
	Validate() error
}

// BindJSON 解码 JSON 请求体并校验：
//
//	req, err := request.BindJSON[createItemRequest](r)
//
// 请求体超过 BodyLimit 时返回 413，JSON 格式错误或含多余尾部内容返回 400。
func BindJSON[T any, P validatable[T]](r *http.Request) (*T, error) {
	var req T
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, apierr.ErrRequestEntityTooLarge
		}
		return nil, apierr.ErrBadRequest.Wrap(err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, apierr.ErrRequestEntityTooLarge
		}
		return nil, apierr.ErrBadRequest
	}
	if err := P(&req).Validate(); err != nil {
		return nil, err
	}
	return &req, nil
}

// PathParam 读取路径参数（优先 chi.URLParam，未命中时回退到标准库 r.PathValue）。
func PathParam(r *http.Request, name string) string {
	if raw := chi.URLParam(r, name); raw != "" {
		return raw
	}
	return r.PathValue(name)
}

// PathID 解析路径参数为正整数 ID，不合法时按 message 返回 400。
func PathID(r *http.Request, name, message string) (int64, error) {
	id, err := strconv.ParseInt(PathParam(r, name), 10, 64)
	if err != nil || id <= 0 {
		return 0, InvalidParam(message)
	}
	return id, nil
}

// QueryInt 解析整数查询参数；未传或为空时返回 defaultVal，无法解析为整数时按 message 返回 400。
func QueryInt(r *http.Request, name string, defaultVal int, message string) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return defaultVal, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, InvalidParam(message)
	}
	return v, nil
}

// InvalidParam 构造参数校验失败的错误，message 会直接展示给用户。
func InvalidParam(message string) error {
	return apierr.ErrBadRequest.WithMessage(message)
}
