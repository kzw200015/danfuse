package bahamut

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

type danmuResponse struct {
	Danmu []rawDanmu `json:"danmu"`
}

type rawDanmu struct {
	SN       int64  `json:"sn"`
	Time     int64  `json:"time"`     // 单位 0.1 秒
	Position int    `json:"position"` // 0 滚动，1 顶部，2 底部
	Color    string `json:"color"`    // 十六进制 RGB，如 #FFFFFF
	Text     string `json:"text"`
}

// fetchDanmaku 从动画疯弹幕接口拉取单集全部弹幕（TW,HK 合并池）。
// 每条弹幕优先使用原生正整数 sn 作为 SourceID，缺失时退回确定性内容指纹。
func (a *Adapter) fetchDanmaku(ctx context.Context, videoSN int64) (items []danmaku.Danmaku, nativeCount, fpCount int, err error) {
	target := fmt.Sprintf("%s/anime/v1/danmu.php?videoSn=%d&geo=TW%%2CHK", apiBaseURL, videoSN)
	var resp danmuResponse
	if err := a.client.getJSON(ctx, target, false, &resp); err != nil {
		return nil, 0, 0, err
	}
	items, nativeCount, fpCount = mapDanmu(resp.Danmu)
	return items, nativeCount, fpCount, nil
}

func mapDanmu(raw []rawDanmu) (items []danmaku.Danmaku, nativeCount, fpCount int) {
	items = make([]danmaku.Danmaku, 0, len(raw))
	var fp danmaku.Fingerprinter
	for _, r := range raw {
		if r.Time < 0 || r.Time > math.MaxInt32/100 {
			continue
		}
		timeMs := int32(r.Time * 100)
		mode, ok := mapPosition(r.Position)
		if !ok {
			continue
		}
		text := danmaku.CleanText(r.Text)
		if strings.TrimSpace(text) == "" {
			continue
		}
		color := parseColor(r.Color)
		sourceID := ""
		if r.SN > 0 {
			sourceID = strconv.FormatInt(r.SN, 10)
			nativeCount++
		} else {
			sourceID = fp.Next(timeMs, mode, color, text)
			fpCount++
		}
		items = append(items, danmaku.Danmaku{
			Platform: danmaku.PlatformBahamut,
			SourceID: sourceID,
			TimeMs:   timeMs,
			Mode:     mode,
			Color:    color,
			Text:     text,
		})
	}
	return items, nativeCount, fpCount
}

func mapPosition(pos int) (danmaku.Mode, bool) {
	switch pos {
	case 0:
		return danmaku.ModeScroll, true
	case 1:
		return danmaku.ModeTop, true
	case 2:
		return danmaku.ModeBottom, true
	default:
		return 0, false
	}
}

func parseColor(s string) uint32 {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(hex) != 6 {
		return 0xFFFFFF
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0xFFFFFF
	}
	return uint32(v & 0xFFFFFF)
}

// videoResponse api.gamer.com.tw/anime/v1/video.php 的 data 结构。
type videoResponse struct {
	Video struct {
		VideoSN int64  `json:"videoSn"`
		AnimeSN int64  `json:"animeSn"`
		Type    int    `json:"type"`
		Title   string `json:"title"`
	} `json:"video"`
	Anime struct {
		AnimeSN   int64                      `json:"animeSn"`
		Title     string                     `json:"title"`
		SeasonEnd string                     `json:"seasonEnd"`
		Episodes  map[string][]episodeRecord `json:"episodes"`
	} `json:"anime"`
}

type episodeRecord struct {
	Episode episodeLabel `json:"episode"`
	VideoSN int64        `json:"videoSn"`
}

// episodeLabel 兼容 JSON 数字（1、12.5）和字符串（"01"、"OVA"、"電影"）形式的集号。
type episodeLabel string

func (e *episodeLabel) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*e = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*e = episodeLabel(strings.TrimSpace(str))
		return nil
	}
	*e = episodeLabel(s)
	return nil
}

func (a *Adapter) fetchVideo(ctx context.Context, param string, sn int64) (videoResponse, error) {
	target := fmt.Sprintf("%s/anime/v1/video.php?%s=%d", apiBaseURL, param, sn)
	var resp videoResponse
	if err := a.client.getJSON(ctx, target, true, &resp); err != nil {
		return videoResponse{}, err
	}
	if resp.Video.VideoSN <= 0 && resp.Anime.AnimeSN <= 0 {
		return videoResponse{}, sourceError(source.Upstream, fmt.Errorf("GET %s: missing video/anime metadata", target))
	}
	return resp, nil
}
