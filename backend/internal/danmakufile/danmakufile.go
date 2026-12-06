// Package danmakufile 弹幕文件：用户上传的、保存着一批弹幕的文件（见 GLOSSARY.md）。只做解析、哈希与文件名整理，纯计算，不访问数据库。
// 弹幕文件不是源适配器：没有链接、不能重新拉取，弹幕不属于任何平台（见 docs/adr/0004）。目前只认 B 站 XML。
package danmakufile

import (
	"crypto/sha256"
	"fmt"
	"path"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/bilifmt"
)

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

// Parse 解析一份弹幕文件，name 只用于提示。原始弹幕 ID 直接取 XML 里的 dmid：同一个视频不同日期的快照
// 按 ID 去重，重复加入同一份文件也不会多出弹幕。认不出、或文件不完整时返回 *Error，不返回部分弹幕；
// 认得出但没有弹幕的文件解出 0 条。
func Parse(name string, data []byte) ([]danmaku.Danmaku, error) {
	items, err := bilifmt.Decode(data)
	if err != nil {
		return nil, &Error{Message: fmt.Sprintf("无法识别「%s」：目前只支持 B 站的 XML 弹幕文件，且文件要完整", name), Err: err}
	}
	return items, nil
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
