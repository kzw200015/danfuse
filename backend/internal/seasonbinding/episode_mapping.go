package seasonbinding

import "github.com/kzw200015/danfuse/backend/internal/source"

// duplicateNumber 同一个合集或文件夹里序号相同的条目对不上的原因。
const duplicateNumber = "集号重复"

// Mapping 集号对应：合集第 From 集为本地第 To 集，之后一一顺延，序号小于 From 的不参与。都不小于 0。
type Mapping struct {
	From int
	To   int
}

// Episode 合集序号 n 对应的本地集号；n 在起点之前时 ok 为 false。
func (m Mapping) Episode(n int) (episode int, ok bool) {
	if n < m.From {
		return 0, false
	}
	return n - m.From + m.To, true
}

// UniqueRefs 返回去掉重复 ref 并将 Ref 规范化（source.CanonicalRef）后的新条目切片：
// 规范化后相同的 ref 只保留第一个（季绑定的条目按弹幕源区分）。不改动传入的切片。
func UniqueRefs(items []source.CollectionItem) []source.CollectionItem {
	seen := make(map[string]bool, len(items))
	unique := make([]source.CollectionItem, 0, len(items))
	for _, it := range items {
		ref := source.CanonicalRef(it.Ref)
		if !seen[ref] {
			seen[ref] = true
			it.Ref = source.Ref(ref)
			unique = append(unique, it)
		}
	}
	return unique
}
