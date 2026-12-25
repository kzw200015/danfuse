// Package danmakufile 弹幕文件：用户上传的、保存着一批弹幕的文件（见 GLOSSARY.md）。只做解析、哈希与文件名整理，纯计算，不访问数据库。
// 弹幕文件不是源适配器：没有链接、不能重新拉取，弹幕不属于任何平台（见 docs/adr/0004）。当前内置 B 站 XML 与弹弹play JSON 两种格式。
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

type format struct {
	name  string
	ext   string // 小写带前导点，例如 ".xml"
	parse func(data []byte) ([]danmaku.Danmaku, error)
}

var builtinFormats = []format{
	{
		name: "bilibili-xml",
		ext:  ".xml",
		parse: func(data []byte) ([]danmaku.Danmaku, error) {
			return bilifmt.Decode(data, danmaku.PlatformNone)
		},
	},
	{
		name:  "dandanplay-json",
		ext:   ".json",
		parse: parseDandanJSON,
	},
}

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

// Extensions 返回支持的所有弹幕文件扩展名（小写、带前导点、按内置顺序返回副本）。
func Extensions() []string {
	exts := make([]string, len(builtinFormats))
	for i, f := range builtinFormats {
		exts[i] = f.ext
	}
	return exts
}

// SupportsExtension 判断给定文件名（可带路径）的基础文件名是否具有受支持的扩展名，且不是纯扩展名文件（如 ".xml"）。
func SupportsExtension(name string) bool {
	base := path.Base(name)
	ext := strings.ToLower(path.Ext(base))
	if ext == "" || len(ext) == len(base) {
		return false
	}
	return slices.ContainsFunc(builtinFormats, func(f format) bool { return f.ext == ext })
}

// Parse 解析一份弹幕文件，name 只用于扩展名提示与错误文案（保留相对路径）。
// 先按 name 的扩展名尝试匹配的内置格式，失败时回退尝试其余内置格式；第一个解析成功的格式胜出并确保清除平台归属。
// 认不出或文件不完整时返回 *Error，不返回部分弹幕；认得出但没有弹幕的文件解出 0 条。
func Parse(name string, data []byte) ([]danmaku.Danmaku, error) {
	ext := strings.ToLower(path.Ext(path.Base(name)))
	var errs []error
	for _, wantMatch := range []bool{true, false} {
		for _, f := range builtinFormats {
			if (ext != "" && f.ext == ext) != wantMatch {
				continue
			}
			items, err := f.parse(data)
			if err == nil {
				for i := range items {
					items[i].Platform = danmaku.PlatformNone
				}
				return items, nil
			}
			errs = append(errs, fmt.Errorf("%s: %w", f.name, err))
		}
	}

	return nil, &Error{
		Message: fmt.Sprintf("无法识别「%s」：不支持的弹幕文件格式或文件不完整（支持：%s）", name, strings.Join(Extensions(), "、")),
		Err:     errors.Join(errs...),
	}
}

// ParseAll 逐份解析上传的弹幕文件并计算内容 SHA-256；ParsedFile.Name 统一取基础文件名（path.Base），
// 任一份解析失败时返回 *Error（提示里保留传入的 f.Name，便于指出文件夹里的相对路径）。
func ParseAll(files []File) ([]ParsedFile, error) {
	parsed := make([]ParsedFile, len(files))
	for i, f := range files {
		items, err := Parse(f.Name, f.Data)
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
