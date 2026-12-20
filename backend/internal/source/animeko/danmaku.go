package animeko

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

type danmakuResponse struct {
	Status string       `json:"status"`
	Items  []rawDanmaku `json:"items"`
}

type rawDanmaku struct {
	ID       string `json:"id"`
	PlayTime int64  `json:"playTime"` // 毫秒
	Location string `json:"location"` // NORMAL | TOP | BOTTOM
	Color    int64  `json:"color"`    // 24 位 RGB 或 32 位有符号 ARGB（如 -1 表示白色）
	Text     string `json:"text"`
	Quality  int    `json:"quality"` // 全部质量等级均保留，不按此字段过滤
}

// fetchDanmaku 从 Animeko 自有弹幕接口拉取单集全部弹幕（不拉取第三方弹弹play 聚合池）。
func (a *Adapter) fetchDanmaku(ctx context.Context, episodeID int64) (items []danmaku.Danmaku, nativeCount, fpCount int, err error) {
	path := fmt.Sprintf("/v2/danmaku/episodes/%d/ani", episodeID)
	var resp danmakuResponse
	if err := a.client.getJSON(ctx, path, false, &resp); err != nil {
		return nil, 0, 0, err
	}
	if resp.Status != "READY" {
		return nil, 0, 0, sourceError(source.Upstream, fmt.Errorf("GET %s: unexpected status %q", path, resp.Status))
	}
	items, nativeCount, fpCount = mapDanmaku(resp.Items)
	return items, nativeCount, fpCount, nil
}

func mapDanmaku(raw []rawDanmaku) (items []danmaku.Danmaku, nativeCount, fpCount int) {
	items = make([]danmaku.Danmaku, 0, len(raw))
	var fp danmaku.Fingerprinter
	for _, r := range raw {
		// 单条弹幕容错：丢弃负值或溢出 int32 的时间、未知位置与空白正文。
		if r.PlayTime < 0 || r.PlayTime > math.MaxInt32 {
			continue
		}
		mode, ok := mapLocation(r.Location)
		if !ok {
			continue
		}
		text := danmaku.CleanText(r.Text)
		if strings.TrimSpace(text) == "" {
			continue
		}
		timeMs := int32(r.PlayTime)
		// 历史弹幕可能带 32 位有符号 ARGB（例如 -1 表示 0xFFFFFFFF 白色），按低 24 位提取 RGB888。
		color := uint32(r.Color) & 0xFFFFFF
		sourceID := strings.TrimSpace(r.ID)
		if sourceID != "" {
			nativeCount++
		} else {
			sourceID = fp.Next(timeMs, mode, color, text)
			fpCount++
		}
		items = append(items, danmaku.Danmaku{
			Platform: danmaku.PlatformAnimeko,
			SourceID: sourceID,
			TimeMs:   timeMs,
			Mode:     mode,
			Color:    color,
			Text:     text,
		})
	}
	return items, nativeCount, fpCount
}

func mapLocation(loc string) (danmaku.Mode, bool) {
	switch loc {
	case "NORMAL":
		return danmaku.ModeScroll, true
	case "TOP":
		return danmaku.ModeTop, true
	case "BOTTOM":
		return danmaku.ModeBottom, true
	default:
		return 0, false
	}
}
