// Package danmaku 弹幕的内部格式（源适配器拉取的产出，也是绑定落库的内容），
// 以及读取一集弹幕时与弹幕是否落库无关的处理：屏蔽、校正、跨源去重、内容指纹。
// 纯计算，不访问数据库和网络，不依赖任何业务包。
package danmaku

import "math"

// MaxOffsetSeconds 弹幕偏移绝对值的上限（秒，正负一天）。
const MaxOffsetSeconds = 86400

// MaxOffsetMs 弹幕偏移绝对值的上限（毫秒，正负一天）。
const MaxOffsetMs = MaxOffsetSeconds * 1000

// OffsetToMs 校验偏移（秒）是否在 [-MaxOffsetSeconds, MaxOffsetSeconds] 内并四舍五入为毫秒整数。
func OffsetToMs(v float64) (int32, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	ms := math.Round(v * 1000)
	if ms < -MaxOffsetMs || ms > MaxOffsetMs {
		return 0, false
	}
	return int32(ms), true
}

// ValidOffsetMs 校验毫秒偏移是否在 [-MaxOffsetMs, MaxOffsetMs] 内。
func ValidOffsetMs(ms int32) bool {
	return ms >= -MaxOffsetMs && ms <= MaxOffsetMs
}

// AddOffsetMs 将毫秒偏移叠加 deltaMs，结果超出 [-MaxOffsetMs, MaxOffsetMs] 时返回 false。
func AddOffsetMs(base, delta int32) (int32, bool) {
	sum := int64(base) + int64(delta)
	if sum < -MaxOffsetMs || sum > MaxOffsetMs {
		return 0, false
	}
	return int32(sum), true
}

// MsToOffset 把毫秒整数偏移换算为秒（用于对外 JSON 输出）。
func MsToOffset(ms int32) float64 {
	return float64(ms) / 1000
}

// Platform 弹幕所在的平台；空串表示没有平台（用弹幕文件建的绑定）。
// 取值一经发布不能再改：它参与 cid 计算与跨源去重。
type Platform string

const (
	PlatformNone       Platform = ""
	PlatformBilibili   Platform = "bilibili"
	PlatformBahamut    Platform = "bahamut"
	PlatformAnimeko    Platform = "animeko"
	PlatformDandanplay Platform = "dandanplay"
)

// Mode 弹幕模式，沿用 B 站的编号。平台的其他模式由适配器合并或丢弃，不会出现在这里。
type Mode uint8

const (
	ModeScroll  Mode = 1 // 滚动
	ModeBottom  Mode = 4 // 底部
	ModeTop     Mode = 5 // 顶部
	ModeReverse Mode = 6 // 逆向滚动
)

// ParseMode 将 B 站 / 弹弹play 协议里的弹幕模式编号转为内部 Mode：
// 1、2、3 合并为滚动，4、5、6 原样保留，其余（高级、代码、BAS 等）返回 false。
func ParseMode(n int) (Mode, bool) {
	switch n {
	case 1, 2, 3:
		return ModeScroll, true
	case 4:
		return ModeBottom, true
	case 5:
		return ModeTop, true
	case 6:
		return ModeReverse, true
	default:
		return 0, false
	}
}

// Danmaku 一条弹幕的内部格式。
type Danmaku struct {
	Platform Platform
	SourceID string // 平台原始弹幕 ID 或确定性内容指纹（如 "fp:<hex>"）
	TimeMs   int32  // 相对弹幕源视频开头的毫秒数
	Mode     Mode
	Color    uint32 // RGB888，0～0xFFFFFF
	Text     string
}
