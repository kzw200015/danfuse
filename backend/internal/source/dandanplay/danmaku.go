package dandanplay

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

const defaultColor uint32 = 0xFFFFFF

type commentResponse struct {
	Count    int          `json:"count"`
	Comments []rawComment `json:"comments"`
}

type rawComment struct {
	CID int64  `json:"cid"`
	P   string `json:"p"`
	M   string `json:"m"`
}

// fetchDanmaku 从弹弹play 拉取单集原文弹幕（强制 chConvert=0，由 danfuse 统一处理简繁转换）。
func (a *Adapter) fetchDanmaku(ctx context.Context, episodeID int64) (items []danmaku.Danmaku, nativeCount, fpCount int, err error) {
	apiPath := fmt.Sprintf("/api/v2/comment/%d", episodeID)
	query := url.Values{
		"chConvert":   {"0"},
		"withRelated": {strconv.FormatBool(a.withRelated)},
	}
	var resp commentResponse
	if err := a.client.getJSON(ctx, apiPath, query, &resp); err != nil {
		return nil, 0, 0, err
	}
	items, nativeCount, fpCount = mapComments(resp.Comments)
	return items, nativeCount, fpCount, nil
}

func mapComments(raw []rawComment) (items []danmaku.Danmaku, nativeCount, fpCount int) {
	items = make([]danmaku.Danmaku, 0, len(raw))
	var fp danmaku.Fingerprinter
	for _, r := range raw {
		timeMs, mode, color, ok := parseCommentParams(r.P)
		if !ok {
			continue
		}
		text := danmaku.CleanText(r.M)
		if strings.TrimSpace(text) == "" {
			continue
		}
		var sourceID string
		if r.CID > 0 {
			sourceID = strconv.FormatInt(r.CID, 10)
			nativeCount++
		} else {
			sourceID = fp.Next(timeMs, mode, color, text)
			fpCount++
		}
		items = append(items, danmaku.Danmaku{
			Platform: danmaku.PlatformDandanplay,
			SourceID: sourceID,
			TimeMs:   timeMs,
			Mode:     mode,
			Color:    color,
			Text:     text,
		})
	}
	return items, nativeCount, fpCount
}

// parseCommentParams 解析弹弹play p 字段前 3 段（秒,模式,颜色[,用户]）：
// 时间四舍五入为毫秒，模式经 danmaku.ParseMode 解析，颜色越界或解析失败容错回退白色。
func parseCommentParams(p string) (timeMs int32, mode danmaku.Mode, color uint32, ok bool) {
	parts := strings.Split(p, ",")
	if len(parts) < 3 {
		return 0, 0, 0, false
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		return 0, 0, 0, false
	}
	ms := math.Round(sec * 1000)
	if ms > math.MaxInt32 {
		return 0, 0, 0, false
	}
	modeNum, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, 0, false
	}
	mode, ok = danmaku.ParseMode(modeNum)
	if !ok {
		return 0, 0, 0, false
	}
	color = defaultColor
	if c, err := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64); err == nil && c >= 0 && c <= 0xFFFFFF {
		color = uint32(c)
	}
	return int32(ms), mode, color, true
}
