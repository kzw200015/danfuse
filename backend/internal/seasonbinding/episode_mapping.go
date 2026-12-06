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

// markDuplicateNumbers 返回标出重复序号之后的条目：同一个合集里两个以上的条目序号相同时，这些条目都对不上，
// 原因为 duplicateNumber。已经对不上的条目不参与判定。与集号对应无关，不改动传入的切片。
func markDuplicateNumbers(items []source.CollectionItem) []source.CollectionItem {
	count := make(map[int]int)
	for _, it := range items {
		if it.Unmatched == "" {
			count[it.Number]++
		}
	}
	marked := make([]source.CollectionItem, len(items))
	for i, it := range items {
		if it.Unmatched == "" && count[it.Number] > 1 {
			it.Number, it.Unmatched = 0, duplicateNumber
		}
		marked[i] = it
	}
	return marked
}

// UniqueRefs 返回去掉重复 ref 的条目：规范化之后（source.CanonicalRef）相同的 ref 只保留第一个（季绑定的条目按弹幕源区分）。
// 返回新的切片，不改动传入的切片。
func UniqueRefs(items []source.CollectionItem) []source.CollectionItem {
	seen := make(map[string]bool, len(items))
	unique := make([]source.CollectionItem, 0, len(items))
	for _, it := range items {
		if ref := source.CanonicalRef(it.Ref); !seen[ref] {
			seen[ref] = true
			unique = append(unique, it)
		}
	}
	return unique
}
