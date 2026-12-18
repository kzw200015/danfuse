package service

import (
	"context"
	"fmt"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/export/dao"
)

// Options 集或季导出的选项。零值为默认原始导出（按绑定拆分，不屏蔽、不去重、不转简繁）。
type Options struct {
	Merged    bool            // true 时输出经偏移校正、屏蔽词过滤、跨源去重及简繁转换处理后的每集单份 XML
	ChConvert *chconvert.Mode // 合并导出时可选显式覆盖客户端 chConvert 参数
}

// mergedPipeline 一次合并导出快照里共用的屏蔽词表与简繁转换最终模式。
type mergedPipeline struct {
	blocklist danmaku.Blocklist
	mode      chconvert.Mode
}

func loadMergedPipeline(ctx context.Context, q *dao.Queries, requested *chconvert.Mode) (mergedPipeline, error) {
	wordRows, err := q.ListBlockedWords(ctx)
	if err != nil {
		return mergedPipeline{}, fmt.Errorf("list blocked words for merged export: %w", err)
	}
	words := make([]danmaku.BlockedWord, len(wordRows))
	for i, r := range wordRows {
		words[i] = danmaku.BlockedWord{Kind: danmaku.BlockedWordKind(r.Kind), Pattern: r.Pattern}
	}
	bl, err := danmaku.NewBlocklist(words)
	if err != nil {
		return mergedPipeline{}, fmt.Errorf("compile blocklist for merged export: %w", err)
	}

	var mode chconvert.Mode
	if requested != nil {
		// 合并导出允许调用方通过 chConvert=0|1|2 按需覆盖全局策略
		mode = *requested
	} else {
		rawMode, err := q.GetChConvertPolicy(ctx)
		if err != nil {
			return mergedPipeline{}, fmt.Errorf("get ch convert policy for merged export: %w", err)
		}
		policy, ok := chconvert.ParsePolicy(rawMode)
		if !ok {
			return mergedPipeline{}, fmt.Errorf("invalid ch convert policy %q", rawMode)
		}
		mode = policy.Resolve(nil)
	}
	return mergedPipeline{blocklist: bl, mode: mode}, nil
}

type mergedBinding struct {
	id       int64
	offsetMs int32
}

// mergedEpisodeDanmaku 按与弹弹 API 相同的处理顺序（偏移校正 → 屏蔽词 → 跨源去重 → 字形简繁转换）生成一集合并后的弹幕。
func mergedEpisodeDanmaku(ctx context.Context, q *dao.Queries, bindings []mergedBinding, p mergedPipeline) ([]danmaku.Danmaku, error) {
	if len(bindings) == 0 {
		return nil, nil
	}
	bindingIDs := make([]int64, len(bindings))
	for i, b := range bindings {
		bindingIDs[i] = b.id
	}
	rows, err := q.ListDanmakuByBindings(ctx, bindingIDs)
	if err != nil {
		return nil, fmt.Errorf("list danmaku of %d bindings: %w", len(bindingIDs), err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	byBinding := make(map[int64][]danmaku.Danmaku, len(bindings))
	for _, r := range rows {
		byBinding[r.BindingID] = append(byBinding[r.BindingID], danmakuFromRow(r.Platform, r.SourceID, r.TimeMs, r.Mode, r.Color, r.Text))
	}
	tracks := make([]danmaku.Track, 0, len(bindings))
	for _, b := range bindings {
		items := byBinding[b.id]
		if len(items) == 0 {
			continue
		}
		tracks = append(tracks, danmaku.Track{BindingID: b.id, OffsetMs: b.offsetMs, Items: items})
	}
	if len(tracks) == 0 {
		return nil, nil
	}
	items := danmaku.Merge(tracks, p.blocklist)
	if p.mode != chconvert.ModeNone {
		for i := range items {
			items[i].Text = chconvert.Convert(p.mode, items[i].Text)
		}
	}
	return items, nil
}
