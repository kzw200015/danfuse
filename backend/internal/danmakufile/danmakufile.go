// Package danmakufile 弹幕文件：用户上传的、保存着一批弹幕的文件（见 GLOSSARY.md）。只做解析、哈希与文件名整理，纯计算，不访问数据库。
// 弹幕文件不是源适配器：没有链接、不能重新拉取，弹幕不属于任何平台（见 docs/adr/0004）。当前内置 B 站 XML 格式。
package danmakufile

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/bilifmt"
)

// Format 一种弹幕文件格式解析器；所有解析产出的弹幕一律不含平台归属（danmaku.PlatformNone）。
// 无法识别或文件不完整时必须返回非 nil error（由 Registry 丢弃部分结果并尝试下一个格式）。
type Format interface {
	Name() string
	Extensions() []string // 小写带前导点，例如 []string{".xml"}
	Parse(data []byte) ([]danmaku.Danmaku, error)
}

type registeredFormat struct {
	format Format
	exts   []string // 规整并去重后的扩展名列表（小写、带前导点）
}

// Registry 弹幕文件格式注册表：按扩展名优先匹配、未命中时回退探测，并统一导出允许上传的扩展名清单。
type Registry struct {
	formats    []registeredFormat
	extensions []string // 规范化（trim + lowercase + 忽略空串 + 确保前导点）、去重、保持首次出现顺序
}

// NewRegistry 用给定的格式构造注册表；按注册顺序规范化并去重各格式声明的扩展名（忽略空白后为空的字符串）。
func NewRegistry(formats ...Format) *Registry {
	registered := make([]registeredFormat, 0, len(formats))
	extensions := []string{}
	seen := make(map[string]struct{})
	for _, f := range formats {
		if f == nil {
			continue
		}
		var formatExts []string
		for _, raw := range f.Extensions() {
			ext := normalizeExtension(raw)
			if ext == "" {
				continue
			}
			if !slices.Contains(formatExts, ext) {
				formatExts = append(formatExts, ext)
			}
			if _, ok := seen[ext]; ok {
				continue
			}
			seen[ext] = struct{}{}
			extensions = append(extensions, ext)
		}
		registered = append(registered, registeredFormat{format: f, exts: formatExts})
	}
	return &Registry{
		formats:    registered,
		extensions: extensions,
	}
}

func normalizeExtension(raw string) string {
	ext := strings.ToLower(strings.TrimSpace(raw))
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return ext
}

// Extensions 返回已注册格式支持的扩展名清单副本（小写、带前导点、去重、按注册首次出现顺序）。
func (r *Registry) Extensions() []string {
	out := make([]string, len(r.extensions))
	copy(out, r.extensions)
	return out
}

// SupportsExtension 判断给定文件名（可带路径）的基础文件名是否具有受支持的扩展名，且不是纯扩展名文件（如 ".xml"）。
func (r *Registry) SupportsExtension(name string) bool {
	base := path.Base(name)
	ext := strings.ToLower(path.Ext(base))
	if ext == "" || len(ext) == len(base) {
		return false
	}
	return slices.Contains(r.extensions, ext)
}

// Parse 解析一份弹幕文件，name 只用于扩展名提示与错误文案（保留相对路径）。
// 先按 name 的扩展名尝试匹配的格式（按注册顺序），均失败时回退尝试其余已注册格式（按注册顺序）。
// 第一个返回 err == nil 的格式胜出，并统一清除平台归属（danmaku.PlatformNone）；全部失败时返回 *Error，不返回部分弹幕。
func (r *Registry) Parse(name string, data []byte) ([]danmaku.Danmaku, error) {
	if len(r.formats) == 0 {
		return nil, &Error{
			Message: formatUnsupportedMessage(name, r.extensions),
			Err:     errors.New("no danmaku formats registered"),
		}
	}

	ext := strings.ToLower(path.Ext(path.Base(name)))
	var errs []error
	for _, wantMatch := range []bool{true, false} {
		for _, rf := range r.formats {
			matched := ext != "" && slices.Contains(rf.exts, ext)
			if matched != wantMatch {
				continue
			}
			items, err := rf.format.Parse(data)
			if err == nil {
				for i := range items {
					items[i].Platform = danmaku.PlatformNone
				}
				return items, nil
			}
			errs = append(errs, fmt.Errorf("%s: %w", rf.format.Name(), err))
		}
	}

	return nil, &Error{
		Message: formatUnsupportedMessage(name, r.extensions),
		Err:     errors.Join(errs...),
	}
}

func formatUnsupportedMessage(name string, extensions []string) string {
	supported := "无"
	if len(extensions) > 0 {
		supported = strings.Join(extensions, "、")
	}
	return fmt.Sprintf("无法识别「%s」：不支持的弹幕文件格式或文件不完整（支持：%s）", name, supported)
}

// ParseAll 逐份解析上传的弹幕文件并计算内容 SHA-256；ParsedFile.Name 统一取基础文件名（path.Base），
// 任一份解析失败时返回 *Error（提示里保留传入的 f.Name，便于指出文件夹里的相对路径）。
func (r *Registry) ParseAll(files []File) ([]ParsedFile, error) {
	parsed := make([]ParsedFile, len(files))
	for i, f := range files {
		items, err := r.Parse(f.Name, f.Data)
		if err != nil {
			return nil, err
		}
		parsed[i] = ParsedFile{
			Name:    path.Base(f.Name),
			Data:    f.Data,
			Sum:     sha256.Sum256(f.Data),
			Danmaku: items,
		}
	}
	return parsed, nil
}

type biliXMLFormat struct{}

var _ Format = biliXMLFormat{}

func (biliXMLFormat) Name() string { return "bilibili-xml" }

func (biliXMLFormat) Extensions() []string { return []string{".xml"} }

func (biliXMLFormat) Parse(data []byte) ([]danmaku.Danmaku, error) {
	return bilifmt.Decode(data, danmaku.PlatformNone)
}

var defaultRegistry = NewRegistry(biliXMLFormat{})

// File 上传的一份弹幕文件，单集上传（binding）和按季上传文件夹（seasonbinding）共用。
type File struct {
	// Name 上传的文件名，认不出时的提示用它；上传文件夹时是在所选文件夹里的相对路径（以文件夹名开头、用 / 分隔），
	// 存下的文件名取它的 base name（见 ParseAll）
	Name string
	Data []byte
}

// ParsedFile 解析好的一份弹幕文件，包含整理后的基础文件名、内容哈希与解码后的弹幕。
type ParsedFile struct {
	Name    string            // 基础文件名（已去掉目录）
	Data    []byte            // 原始文件内容
	Sum     [sha256.Size]byte // Data 的 SHA-256
	Danmaku []danmaku.Danmaku
}

// Error 一份弹幕文件解析不了。Message 是给用户看的提示，带着文件名；Err 是底层原因，只进日志。
// 调用方用 errors.AsType 取出。
type Error struct {
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// Extensions 返回默认注册表支持的所有弹幕文件扩展名（小写、带前导点、去重、顺序确定）。
func Extensions() []string {
	return defaultRegistry.Extensions()
}

// SupportsExtension 判断给定文件名是否具有默认注册表支持的扩展名。
func SupportsExtension(name string) bool {
	return defaultRegistry.SupportsExtension(name)
}

// Parse 用默认注册表解析一份弹幕文件，name 只用于扩展名提示与错误文案。认不出、或文件不完整时返回 *Error，不返回部分弹幕；
// 认得出但没有弹幕的文件解出 0 条。
func Parse(name string, data []byte) ([]danmaku.Danmaku, error) {
	return defaultRegistry.Parse(name, data)
}

// ParseAll 用默认注册表逐份解析上传的弹幕文件并计算内容 SHA-256；ParsedFile.Name 统一取基础文件名（path.Base），
// 任一份解析失败时返回 *Error（提示里保留传入的 f.Name，便于指出文件夹里的相对路径）。
func ParseAll(files []File) ([]ParsedFile, error) {
	return defaultRegistry.ParseAll(files)
}

// Title 用弹幕文件建绑定或生成文件夹顶层条目名时的标题：先取基础文件名，再去掉扩展名并去除首尾空白；
// 去掉之后为空时用原基础文件名。
func Title(name string) string {
	if name == "" {
		return ""
	}
	base := path.Base(name)
	if t := strings.TrimSpace(strings.TrimSuffix(base, path.Ext(base))); t != "" {
		return t
	}
	return base
}
