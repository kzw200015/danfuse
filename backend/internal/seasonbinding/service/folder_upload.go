package service

import (
	"bytes"
	"crypto/sha256"
	"slices"
	"strings"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// uploadedFolder 上传的文件夹：文件夹名，与按路径分好、逐份解析过的条目（按第一次出现的顺序）。
type uploadedFolder struct {
	name    string
	entries []uploadedEntry
}

// uploadedEntry 上传的文件夹里的一个条目，文件都已解析。
type uploadedEntry struct {
	label string
	files []danmakufile.ParsedFile
}

// mergedDanmaku 合并条目下全部已解析文件的弹幕；只有 1 份文件时直接复用切片避免额外拷贝。
func (e uploadedEntry) mergedDanmaku() []danmaku.Danmaku {
	if len(e.files) == 1 {
		return e.files[0].Danmaku
	}
	total := 0
	for _, f := range e.files {
		total += len(f.Danmaku)
	}
	items := make([]danmaku.Danmaku, 0, total)
	for _, f := range e.files {
		items = append(items, f.Danmaku...)
	}
	return items
}

// hashes 各条目的名称和文件哈希，按名称和哈希对上保存的条目用。
func (u uploadedFolder) hashes() []EntryHashes {
	out := make([]EntryHashes, len(u.entries))
	for i, e := range u.entries {
		out[i] = EntryHashes{Label: e.label, SHA256s: make([][sha256.Size]byte, len(e.files))}
		for j, f := range e.files {
			out[i].SHA256s[j] = f.Sum
		}
	}
	return out
}

// hashSetKey 排序、去重后的文件哈希（原始字节，各 32 字节）首尾相接，与文件的顺序和重复无关。
func hashSetKey(sums [][sha256.Size]byte) string {
	sorted := slices.Clone(sums)
	slices.SortFunc(sorted, func(a, b [sha256.Size]byte) int {
		return bytes.Compare(a[:], b[:])
	})
	sorted = slices.Compact(sorted)
	buf := make([]byte, 0, len(sorted)*sha256.Size)
	for _, s := range sorted {
		buf = append(buf, s[:]...)
	}
	return string(buf)
}

// readFolder 把上传的文件按路径分成条目（结构不对时 400），再逐份解析（有一份失败就 422，提示带着它的相对路径）。
func readFolder(files []danmakufile.File) (uploadedFolder, error) {
	name, groups, err := groupFolder(files)
	if err != nil {
		return uploadedFolder{}, err
	}
	u := uploadedFolder{name: name, entries: make([]uploadedEntry, len(groups))}
	for i, g := range groups {
		parsed, err := danmakufile.ParseAll(g.files)
		if err != nil {
			return uploadedFolder{}, bindingsvc.FileAPIError(err)
		}
		u.entries[i] = uploadedEntry{label: g.label, files: parsed}
	}
	return u, nil
}

// folderGroup groupFolder 分出的一个条目：一个子目录，或顶层的一份文件。
type folderGroup struct {
	label string // 子目录名，或去掉扩展名的文件名
	files []danmakufile.File
}

// groupFolder 按文件名（相对路径）把文件分成条目，前后端用同一套规则：每个路径是"文件夹/x.<ext>"或"文件夹/子目录/x.<ext>"
// （最多两层），只认 danmakufile.Extensions() 声明的扩展名（不分大小写），文件夹名都相同；子目录里的文件合成一个条目，名称为子目录名，
// 顶层的文件各自一个条目，名称为去掉扩展名的文件名；条目名称不能重复。不满足时 400。返回文件夹名和按第一次出现的顺序分好的条目。
func groupFolder(files []danmakufile.File) (string, []folderGroup, error) {
	type groupMeta struct {
		idx int
		dir bool
	}
	var (
		name   string
		groups []folderGroup
	)
	exts := danmakufile.Extensions()
	index := make(map[string]groupMeta) // 条目名称 → 下标与是否为子目录条目
	for i, f := range files {
		p := f.Name
		parts := strings.Split(p, "/")
		if len(parts) > 3 {
			return "", nil, apierr.ErrBadRequest.WithMessage("目录最多两层（文件夹 / 子目录 / 文件），这份文件超出了：" + p)
		}
		if len(parts) < 2 || slices.Contains(parts, "") {
			return "", nil, apierr.ErrBadRequest.WithMessage("文件路径不合法：" + p)
		}
		if !danmakufile.SupportsExtension(p) {
			return "", nil, apierr.ErrBadRequest.WithMessage("不支持的弹幕文件格式（仅支持 " + strings.Join(exts, "、") + "）：" + p)
		}
		if i == 0 {
			name = parts[0]
		}
		if parts[0] != name {
			return "", nil, apierr.ErrBadRequest.WithMessage("文件要在同一个文件夹里：" + p)
		}
		dir := len(parts) == 3
		label := parts[1]
		if !dir {
			label = stripExtension(label)
		}
		meta, ok := index[label]
		switch {
		case !ok:
			meta = groupMeta{idx: len(groups), dir: dir}
			index[label] = meta
			groups = append(groups, folderGroup{label: label})
		case !dir || !meta.dir:
			return "", nil, apierr.ErrBadRequest.WithMessage("条目名称重复：" + label)
		}
		groups[meta.idx].files = append(groups[meta.idx].files, f)
	}
	if len(groups) == 0 {
		return "", nil, apierr.ErrBadRequest.WithMessage("请选择要上传的文件")
	}
	return name, groups, nil
}

// stripExtension 去掉最后一个扩展名（保留开头的点），与前端 frontend/src/views/catalog/season-upload.ts 保持一致，不做 TrimSpace。
func stripExtension(name string) string {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		return name[:dot]
	}
	return name
}
