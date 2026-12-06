package handler

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/request"
)

// commentResponse 官方的 CommentResponseV2：只有 count 和 comments，不带 ResponseBase。
type commentResponse struct {
	Count    int       `json:"count"`
	Comments []comment `json:"comments"` // 插件读不到这个字段时按出错处理，任何时候都输出 []
}

// comment 官方的 CommentData。插件只读 p 和 m。
type comment struct {
	CID int64  `json:"cid"`
	P   string `json:"p"`
	M   string `json:"m"`
}

// Comment GET comment/{episodeId}
// 这一集所有绑定合并后的全部弹幕原文，按校正后时间升序。withRelated、from、chConvert 忽略。
// 不存在的 episodeId（包括不是整数的）、没有绑定的集返回空列表。
func (h *Handler) Comment(w http.ResponseWriter, r *http.Request) error {
	start := time.Now()
	resp := commentResponse{Comments: []comment{}}
	rawID := request.PathParam(r, "episodeId")
	episodeID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		logRequest(r, start, "dandanplay comment", slog.String("episode_id", rawID), slog.Int("count", 0))
		return writeJSON(w, http.StatusOK, resp)
	}

	items, err := h.svc.Comments(r.Context(), episodeID)
	if err != nil {
		return serverError(w, r, err, resp) // 官方没有为 comment 定义错误响应，响应体沿用它的 schema
	}
	resp.Count = len(items)
	resp.Comments = make([]comment, len(items))
	for i, it := range items {
		resp.Comments[i] = toComment(it)
	}
	logRequest(r, start, "dandanplay comment", slog.Int64("episode_id", episodeID), slog.Int("count", len(items)))
	return writeJSON(w, http.StatusOK, resp)
}

// userPrefixes p 里用户字段的平台前缀，插件靠它按来源过滤（[BiliBili] 归为 B 站）。前缀是协议对平台的叫法，
// 所以放在弹弹 API 一侧；没有平台的弹幕源不加前缀，插件把它归为"弹弹"。
var userPrefixes = map[danmaku.Platform]string{
	danmaku.PlatformBilibili: "[BiliBili]",
}

// toComment 一条弹幕转成协议里的 comment：cid 由平台与原始 ID 现算；
// p 为"秒（两位小数）,模式,颜色（十进制）,用户"，用户字段只写平台前缀，后面不跟任何内容。
// 协议只定义了模式 1、4、5，逆向（6）输出为 1。
func toComment(it danmaku.Item) comment {
	mode := it.Mode
	if mode == danmaku.ModeReverse {
		mode = danmaku.ModeScroll
	}
	return comment{
		CID: cid(it.Platform, it.SourceID),
		P:   fmt.Sprintf("%.2f,%d,%d,%s", float64(it.TimeMs)/1000, mode, it.Color, userPrefixes[it.Platform]),
		M:   it.Text,
	}
}

// cid 弹弹play comment 的 cid：对"平台 ‖ 0x00 ‖ 原始 ID 的 8 字节大端"取 SHA-256，取前 8 字节、
// 保留低 53 位（cid 在 JavaScript 里按 number 读），结果为 0 时取 1。原始 ID 最大约 2.2e18，不能直接当作 cid。
// 输出时现算、不存储：同一条弹幕不论来自哪个绑定，cid 都相同。
// 算法一经发布不能再改；一集 10 万条弹幕时撞号的概率约为百万分之 0.5，撞了不处理。
func cid(p danmaku.Platform, sourceID int64) int64 {
	buf := make([]byte, 0, len(p)+1+8)
	buf = append(buf, p...)
	buf = append(buf, 0)
	buf = binary.BigEndian.AppendUint64(buf, uint64(sourceID))
	sum := sha256.Sum256(buf)
	if id := int64(binary.BigEndian.Uint64(sum[:8]) & (1<<53 - 1)); id != 0 {
		return id
	}
	return 1
}
