package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// danmakuPageSize 查看绑定的弹幕时一页的条数。
const danmakuPageSize = 200

var errInvalidDanmakuCursor = apierr.ErrBadRequest.WithMessage("游标不合法")

// DanmakuView 管理界面查看的一条弹幕。时间未校正；不输出原始 ID（可能超出 JS 的安全整数）。
type DanmakuView struct {
	TimeMs int32  `json:"timeMs"` // 相对弹幕源视频开头的毫秒数
	Mode   int16  `json:"mode"`   // 1 滚动、4 底部、5 顶部、6 逆向
	Color  int32  `json:"color"`  // RGB888
	Text   string `json:"text"`
}

// DanmakuPage 一页弹幕。Next 是下一页的游标，没有下一页时为 null。
type DanmakuPage struct {
	Items []DanmakuView `json:"items"`
	Next  *string       `json:"next"`
}

type danmakuCursor struct {
	T *int32  `json:"t"`
	P *string `json:"p"`
	S *string `json:"s"`
}

// ListDanmaku 查看绑定保存的弹幕，按 (time_ms, platform, source_id) 升序，从游标 after 之后取一页；after 为空时从头取。
// fromMs 不为 nil 时只取弹幕源时间在它及以后的（跳转），keyword 非空时做不区分大小写的正文包含筛选，翻页时都照传。
// 绑定不存在时 404，游标不合法时 400。各页分别读取，翻页期间绑定的弹幕变了也不处理。
func (s *Service) ListDanmaku(ctx context.Context, id int64, fromMs *int32, after, keyword string) (DanmakuPage, error) {
	params := dao.ListBindingDanmakuPageParams{BindingID: id, FromMs: fromMs, PageLimit: danmakuPageSize + 1}
	if kw := strings.ToLower(strings.TrimSpace(keyword)); kw != "" {
		params.Keyword = &kw
	}
	if after != "" {
		timeMs, platform, sourceID, ok := parseDanmakuCursor(after)
		if !ok {
			return DanmakuPage{}, errInvalidDanmakuCursor
		}
		params.AfterTimeMs, params.AfterPlatform, params.AfterSourceID = &timeMs, &platform, &sourceID
	}
	rows, err := s.q.ListBindingDanmakuPage(ctx, params)
	if err != nil {
		return DanmakuPage{}, fmt.Errorf("list danmaku of binding %d: %w", id, err)
	}
	if len(rows) == 0 {
		exists, err := s.q.BindingExists(ctx, id)
		if err != nil {
			return DanmakuPage{}, fmt.Errorf("check binding %d: %w", id, err)
		}
		if !exists {
			return DanmakuPage{}, errBindingNotFound
		}
	}

	var page DanmakuPage
	// 多取的一条只用来判断还有没有下一页
	if len(rows) > danmakuPageSize {
		rows = rows[:danmakuPageSize]
		last := rows[len(rows)-1]
		next := formatDanmakuCursor(last.TimeMs, last.Platform, last.SourceID)
		page.Next = &next
	}
	page.Items = make([]DanmakuView, len(rows))
	for i, r := range rows {
		page.Items[i] = DanmakuView{TimeMs: r.TimeMs, Mode: r.Mode, Color: r.Color, Text: r.Text}
	}
	return page, nil
}

// formatDanmakuCursor 游标是一页最后一条的 (time_ms, platform, source_id) JSON 三元组经 base64.RawURLEncoding 编码的结果，对外不透明。
func formatDanmakuCursor(timeMs int32, platform, sourceID string) string {
	raw, _ := json.Marshal(danmakuCursor{T: &timeMs, P: &platform, S: &sourceID})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// parseDanmakuCursor 严格解析 formatDanmakuCursor 给出的游标：拒绝非法 base64、非法/尾随 JSON、未知字段、缺失或 null 字段、空 sourceID 以及 NUL 字节。
func parseDanmakuCursor(cursor string) (timeMs int32, platform, sourceID string, ok bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(cursor)
	if err != nil {
		return 0, "", "", false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c danmakuCursor
	if err := dec.Decode(&c); err != nil {
		return 0, "", "", false
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return 0, "", "", false
	}
	if c.T == nil || c.P == nil || c.S == nil || *c.S == "" ||
		strings.ContainsRune(*c.P, 0) || strings.ContainsRune(*c.S, 0) {
		return 0, "", "", false
	}
	return *c.T, *c.P, *c.S, true
}

// EpisodeTracks 一集的全部弹幕（弹弹 API 的 comment），交给 danmaku.Merge 屏蔽、校正、跨源去重、排序：
// 读出这一集的绑定（失效的照常参与），再用一条查询取出这些绑定的全部弹幕（直接从弹幕行读取 platform），按绑定分组。
// 集不存在或没有绑定时返回空。播放时不向平台现取（不做 live 存储模式，见 ADR 0002）。
// 不包事务：所有绑定的弹幕一条 SELECT 读完，不会读到某次重新拉取的一半；查完绑定列表后某个绑定被删除时，它的弹幕读成空的。
func (s *Service) EpisodeTracks(ctx context.Context, episodeID int64) ([]danmaku.Track, error) {
	bindings, err := s.q.ListBindingsByEpisode(ctx, episodeID)
	if err != nil {
		return nil, fmt.Errorf("list bindings of episode %d: %w", episodeID, err)
	}
	if len(bindings) == 0 {
		return nil, nil
	}
	tracks := make([]danmaku.Track, len(bindings))
	ids := make([]int64, len(bindings))
	byBinding := make(map[int64][]danmaku.Danmaku, len(bindings))
	for i, b := range bindings {
		tracks[i] = danmaku.Track{BindingID: b.ID, OffsetMs: b.OffsetMs}
		ids[i] = b.ID
		byBinding[b.ID] = make([]danmaku.Danmaku, 0, b.DanmakuCount)
	}
	rows, err := s.q.ListDanmakuByBindings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list danmaku of episode %d: %w", episodeID, err)
	}
	for _, r := range rows {
		byBinding[r.BindingID] = append(byBinding[r.BindingID], danmaku.Danmaku{
			Platform: danmaku.Platform(r.Platform),
			SourceID: r.SourceID,
			TimeMs:   r.TimeMs,
			Mode:     danmaku.Mode(r.Mode),
			Color:    uint32(r.Color),
			Text:     r.Text,
		})
	}
	for i := range tracks {
		tracks[i].Items = byBinding[tracks[i].BindingID]
	}
	return tracks, nil
}
