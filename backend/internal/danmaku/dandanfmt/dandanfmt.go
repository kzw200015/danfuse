// Package dandanfmt 弹弹play 弹幕格式与内部格式的映射：解析弹弹play JSON 弹幕数组（API 与导出文件共用）。
// 纯计算，不访问网络。
package dandanfmt

import (
	"math"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

const defaultColor uint32 = 0xFFFFFF

// Comment 弹弹play 协议单条弹幕 JSON 结构（API /api/v2/comment/{episodeId} 与导出 JSON 文件共用）。
// 弹弹play 在 withRelated=true 时会定期重抓第三方关联站点弹幕并整批重新分配 Snowflake cid，
// 且单条记录无法与本站原生弹幕区分，因此结构上不解码 cid（同时兼容第三方导出 JSON 中的非整型 cid），
// 统一由 DecodeComments 按弹幕内容与同批同位出现序号生成确定性指纹。
type Comment struct {
	P string `json:"p"`
	M string `json:"m"`
}

// DecodeComments 将弹弹play 原始弹幕切片解码为内部 Danmaku 并赋予指定 platform。
// 每条按 p 的前 3 段（秒,模式,颜色[,用户]）与 m 正文解码：
//   - 时间：四舍五入为毫秒，负数、NaN/Inf 或超过 MaxInt32 时单条丢弃；
//   - 模式：经 danmaku.ParseMode 解析，不支持的模式单条丢弃；
//   - 颜色：十进制 RGB，解析失败或超出 [0, 0xFFFFFF] 时容错回退白色；
//   - 正文：经 danmaku.CleanText 清洗，去除空白后为空的单条丢弃；
//   - SourceID：按 (timeMs, mode, color, text) 及同批同位出现序号生成确定性内容指纹。
func DecodeComments(raw []Comment, platform danmaku.Platform) []danmaku.Danmaku {
	items := make([]danmaku.Danmaku, 0, len(raw))
	var fp danmaku.Fingerprinter
	for _, r := range raw {
		timeMs, mode, color, ok := parseParams(r.P)
		if !ok {
			continue
		}
		text := danmaku.CleanText(r.M)
		if strings.TrimSpace(text) == "" {
			continue
		}
		items = append(items, danmaku.Danmaku{
			Platform: platform,
			SourceID: fp.Next(timeMs, mode, color, text),
			TimeMs:   timeMs,
			Mode:     mode,
			Color:    color,
			Text:     text,
		})
	}
	return items
}

func parseParams(p string) (timeMs int32, mode danmaku.Mode, color uint32, ok bool) {
	secStr, rest, ok := strings.Cut(p, ",")
	if !ok {
		return 0, 0, 0, false
	}
	modeStr, rest, ok := strings.Cut(rest, ",")
	if !ok {
		return 0, 0, 0, false
	}
	colorStr, _, _ := strings.Cut(rest, ",")

	sec, err := strconv.ParseFloat(strings.TrimSpace(secStr), 64)
	if err != nil || math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		return 0, 0, 0, false
	}
	ms := math.Round(sec * 1000)
	if ms > math.MaxInt32 {
		return 0, 0, 0, false
	}
	modeNum, err := strconv.Atoi(strings.TrimSpace(modeStr))
	if err != nil {
		return 0, 0, 0, false
	}
	mode, ok = danmaku.ParseMode(modeNum)
	if !ok {
		return 0, 0, 0, false
	}
	color = defaultColor
	if c, err := strconv.ParseInt(strings.TrimSpace(colorStr), 10, 64); err == nil && c >= 0 && c <= 0xFFFFFF {
		color = uint32(c)
	}
	return int32(ms), mode, color, true
}
