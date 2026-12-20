package dandanplay

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/dandanfmt"
)

type commentResponse struct {
	Count    int                 `json:"count"`
	Comments []dandanfmt.Comment `json:"comments"`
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
	items, nativeCount, fpCount = dandanfmt.DecodeComments(resp.Comments, danmaku.PlatformDandanplay)
	return items, nativeCount, fpCount, nil
}
