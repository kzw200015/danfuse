// Package chconvert 弹弹 API 输出期的字形简繁转换（ADR 0014）。
// 根包只放模式定义与纯 Go OpenCC 字形转换（t2s / s2t），不访问数据库或 HTTP。
package chconvert

import (
	"fmt"
	"sync"

	"github.com/longbridgeapp/opencc"
)

// Mode 简繁转换模式，取值对齐弹弹play 协议的 chConvert 参数。
type Mode int

const (
	ModeNone        Mode = 0 // 不转换
	ModeSimplified  Mode = 1 // 转换为简体中文（t2s 字形）
	ModeTraditional Mode = 2 // 转换为繁体中文（s2t 字形）
)

// ParseMode 校验整数是否为合法转换模式。
func ParseMode(v int) (Mode, bool) {
	switch Mode(v) {
	case ModeNone, ModeSimplified, ModeTraditional:
		return Mode(v), true
	default:
		return ModeNone, false
	}
}

// ParseQuery 解析弹弹 API 查询参数 chConvert；仅接受精确的 "0"、"1"、"2"。
func ParseQuery(raw string) (Mode, bool) {
	switch raw {
	case "0":
		return ModeNone, true
	case "1":
		return ModeSimplified, true
	case "2":
		return ModeTraditional, true
	default:
		return ModeNone, false
	}
}

var (
	initOnce sync.Once
	t2sConv  *opencc.OpenCC
	s2tConv  *opencc.OpenCC
)

func converters() (*opencc.OpenCC, *opencc.OpenCC) {
	initOnce.Do(func() {
		var err error
		if t2sConv, err = opencc.New("t2s"); err != nil {
			panic(fmt.Sprintf("chconvert: init t2s: %v", err))
		}
		if s2tConv, err = opencc.New("s2t"); err != nil {
			panic(fmt.Sprintf("chconvert: init s2t: %v", err))
		}
	})
	return t2sConv, s2tConv
}

// Convert 按 mode 对正文做字形简繁转换；ModeNone 或空串原样返回。
// 内部字典为只读数据结构，初始化后并发安全。
func Convert(mode Mode, text string) string {
	if text == "" || mode == ModeNone {
		return text
	}
	t2s, s2t := converters()
	switch mode {
	case ModeSimplified:
		out, err := t2s.Convert(text)
		if err != nil {
			panic(fmt.Sprintf("chconvert: t2s convert: %v", err))
		}
		return out
	case ModeTraditional:
		out, err := s2t.Convert(text)
		if err != nil {
			panic(fmt.Sprintf("chconvert: s2t convert: %v", err))
		}
		return out
	default:
		return text
	}
}
