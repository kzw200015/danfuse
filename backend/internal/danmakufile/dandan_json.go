package danmakufile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

type dandanJSONFormat struct{}

var _ Format = dandanJSONFormat{}

func (dandanJSONFormat) Name() string { return "dandanplay-json" }

func (dandanJSONFormat) Extensions() []string { return []string{".json"} }

type dandanJSONComment struct {
	CID int64  `json:"cid"`
	P   string `json:"p"`
	M   string `json:"m"`
}

// Parse 解析弹弹play 协议导出的 JSON 弹幕文件：
// 要求顶层对象包含 comments 数组字段（避免把任意 JSON 误判为弹幕文件）；
// 每条弹幕按 p 的前 3 段（秒、模式、RGB 颜色）与 m 正文解码，平台一律置为 PlatformNone（ADR 0004 / 0013）。
func (dandanJSONFormat) Parse(data []byte) ([]danmaku.Danmaku, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("not a dandanplay json object")
	}
	var doc struct {
		Comments *[]dandanJSONComment `json:"comments"`
	}
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return nil, fmt.Errorf("decode dandanplay json: %w", err)
	}
	if doc.Comments == nil {
		return nil, errors.New("missing comments array")
	}

	raw := *doc.Comments
	items := make([]danmaku.Danmaku, 0, len(raw))
	var fp danmaku.Fingerprinter
	for _, c := range raw {
		d, ok := decodeDandanComment(c, &fp)
		if ok {
			items = append(items, d)
		}
	}
	return items, nil
}

func decodeDandanComment(c dandanJSONComment, fp *danmaku.Fingerprinter) (danmaku.Danmaku, bool) {
	text := danmaku.CleanText(c.M)
	if strings.TrimSpace(text) == "" {
		return danmaku.Danmaku{}, false
	}
	parts := strings.Split(c.P, ",")
	if len(parts) < 3 {
		return danmaku.Danmaku{}, false
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		return danmaku.Danmaku{}, false
	}
	msFloat := math.Round(sec * 1000)
	if msFloat > math.MaxInt32 {
		return danmaku.Danmaku{}, false
	}
	timeMs := int32(msFloat)

	modeNum, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return danmaku.Danmaku{}, false
	}
	mode, ok := mapDandanMode(modeNum)
	if !ok {
		return danmaku.Danmaku{}, false
	}

	colorNum, err := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 32)
	if err != nil || colorNum > 0xFFFFFF {
		colorNum = 0xFFFFFF
	}

	var sourceID string
	if c.CID > 0 {
		sourceID = strconv.FormatInt(c.CID, 10)
	} else {
		sourceID = fp.Next(timeMs, mode, uint32(colorNum), text)
	}

	return danmaku.Danmaku{
		Platform: danmaku.PlatformNone,
		SourceID: sourceID,
		TimeMs:   timeMs,
		Mode:     mode,
		Color:    uint32(colorNum),
		Text:     text,
	}, true
}

func mapDandanMode(n int) (danmaku.Mode, bool) {
	switch n {
	case 1, 2, 3:
		return danmaku.ModeScroll, true
	case 4:
		return danmaku.ModeBottom, true
	case 5:
		return danmaku.ModeTop, true
	case 6:
		return danmaku.ModeReverse, true
	default:
		return 0, false
	}
}
