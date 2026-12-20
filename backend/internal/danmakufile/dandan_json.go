package danmakufile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/dandanfmt"
)

type dandanJSONFormat struct{}

var _ Format = dandanJSONFormat{}

func (dandanJSONFormat) Name() string { return "dandanplay-json" }

func (dandanJSONFormat) Extensions() []string { return []string{".json"} }

// Parse 解析弹弹play 协议导出的 JSON 弹幕文件：
// 要求顶层对象包含 comments 数组字段（避免把任意 JSON 误判为弹幕文件）；
// 每条弹幕按 p 的前 3 段（秒、模式、RGB 颜色）与 m 正文解码，平台一律置为 PlatformNone（ADR 0004 / 0013）。
func (dandanJSONFormat) Parse(data []byte) ([]danmaku.Danmaku, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("not a dandanplay json object")
	}
	var doc struct {
		Comments *[]dandanfmt.Comment `json:"comments"`
	}
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return nil, fmt.Errorf("decode dandanplay json: %w", err)
	}
	if doc.Comments == nil {
		return nil, errors.New("missing comments array")
	}

	items, _, _ := dandanfmt.DecodeComments(*doc.Comments, danmaku.PlatformNone)
	return items, nil
}
