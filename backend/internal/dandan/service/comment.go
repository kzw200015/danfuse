package service

import (
	"context"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

// Comments 一集合并后的全部弹幕（danmaku.Merge），去掉了正文命中屏蔽词的；集不存在或没有绑定时返回空。
// 每次读取服务端简繁转换策略：为 follow 时按客户端 chConvert（requested）决定，为其他策略时强制覆盖客户端参数。
// 简繁转换始终在 Merge 之后执行，确保屏蔽词过滤与跨源去重不随客户端 chConvert 参数漂移（ADR 0014）。
func (d *Service) Comments(ctx context.Context, episodeID int64, requested *chconvert.Mode) ([]danmaku.Danmaku, error) {
	tracks, err := d.bindings.EpisodeTracks(ctx, episodeID)
	if err != nil || len(tracks) == 0 {
		return nil, err
	}
	blocklist, err := d.blockedWords.Blocklist(ctx)
	if err != nil {
		return nil, err
	}
	policy, err := d.chConvert.Policy(ctx)
	if err != nil {
		return nil, err
	}
	items := danmaku.Merge(tracks, blocklist)
	mode := policy.Resolve(requested)
	if mode != chconvert.ModeNone {
		for i := range items {
			items[i].Text = chconvert.Convert(mode, items[i].Text)
		}
	}
	return items, nil
}
