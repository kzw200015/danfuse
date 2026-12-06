package server

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// isBackendPath 判断 p 是否落在后端前缀下：这些路径不托管前端文件，未命中路由返回 404，不回退到 index.html。
func isBackendPath(prefixes []string, p string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool {
		return p == prefix || strings.HasPrefix(p, prefix+"/")
	})
}

// frontendHandler 挂载在 NotFound 上托管前端，files 的根目录下是 index.html 与 assets/。
// 所有已注册的后端路由优先匹配，不会经过这里；未命中的后端前缀和非 GET/HEAD 请求直接 404。
// assets/ 下的真实文件设置长期不可变缓存，不存在或目录直接 404（不回退到 index.html，免得 HTML 被长期缓存）；
// 其余静态文件与 SPA 路由回退返回 index.html，统一设置 no-cache。
func frontendHandler(files fs.FS, backendPrefixes []string) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if isBackendPath(backendPrefixes, r.URL.Path) {
			return apierr.ErrNotFound
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return apierr.ErrNotFound
		}

		// 编码方式与默认不同时（例如 %2D）使用 RawPath，避免绕过路径匹配
		p := r.URL.Path
		if raw := r.URL.RawPath; raw != "" {
			p = raw
		}
		name := strings.TrimPrefix(p, "/")

		if strings.HasPrefix(name, "assets/") {
			if !isRegularFile(files, name) {
				return apierr.ErrNotFound
			}
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			return serveFSFile(w, r, files, name)
		}

		target := "index.html"
		if isRegularFile(files, name) {
			target = name
		}
		w.Header().Set("Cache-Control", "no-cache")
		return serveFSFile(w, r, files, target)
	}
}

func isRegularFile(files fs.FS, name string) bool {
	if name == "" || !fs.ValidPath(name) {
		return false
	}
	info, err := fs.Stat(files, name)
	return err == nil && !info.IsDir()
}

func serveFSFile(w http.ResponseWriter, r *http.Request, files fs.FS, name string) error {
	f, err := files.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, info.Name(), info.ModTime(), rs)
		return nil
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), bytes.NewReader(data))
	return nil
}
