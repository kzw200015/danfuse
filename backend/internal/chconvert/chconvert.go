// Package chconvert 弹弹 API 输出期的字形简繁转换（ADR 0014）。
// 根包只放模式、策略定义与纯 Go OpenCC 字形转换（t2s / s2t），不访问数据库或 HTTP。
package chconvert

import (
	"fmt"
	"sync"

	"github.com/longbridgeapp/opencc"
)

// Mode 实际执行的简繁转换模式，取值对齐弹弹play 协议的 chConvert 参数。
type Mode int

const (
	ModeNone        Mode = 0 // 不转换
	ModeSimplified  Mode = 1 // 转换为简体中文（t2s 字形）
	ModeTraditional Mode = 2 // 转换为繁体中文（s2t 字形）
)

// Policy 服务端配置的简繁转换策略：follow 遵循客户端 chConvert，其余三项强制覆盖客户端参数。
type Policy string

const (
	PolicyFollow      Policy = "follow"      // 遵循客户端 chConvert，未传或非法时不转换
	PolicyNone        Policy = "none"        // 强制不转换
	PolicySimplified  Policy = "simplified"  // 强制转简体
	PolicyTraditional Policy = "traditional" // 强制转繁体
)

// Valid 判断策略是否为合法取值。
func (p Policy) Valid() bool {
	switch p {
	case PolicyFollow, PolicyNone, PolicySimplified, PolicyTraditional:
		return true
	default:
		return false
	}
}

// ParsePolicy 校验字符串是否为合法策略。
func ParsePolicy(s string) (Policy, bool) {
	p := Policy(s)
	return p, p.Valid()
}

// Resolve 结合服务端策略与客户端显式传入的 chConvert（未传或非法时为 nil）决定最终执行的转换模式。
func (p Policy) Resolve(requested *Mode) Mode {
	switch p {
	case PolicyNone:
		return ModeNone
	case PolicySimplified:
		return ModeSimplified
	case PolicyTraditional:
		return ModeTraditional
	default: // PolicyFollow
		if requested != nil {
			return *requested
		}
		return ModeNone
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
	var conv *opencc.OpenCC
	switch mode {
	case ModeSimplified:
		conv = t2s
	case ModeTraditional:
		conv = s2t
	default:
		return text
	}
	out, err := conv.Convert(text)
	if err != nil {
		panic(fmt.Sprintf("chconvert: convert mode %d: %v", mode, err))
	}
	return out
}
