package service

import (
	"context"

	"golang.org/x/sync/errgroup"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

// Comments 一集合并后的全部弹幕（danmaku.Merge），去掉了正文命中屏蔽词的；集不存在或没有绑定时返回空。
// 并发读取弹幕轨道与屏蔽词以降低起播延迟（见 docs/architecture/dandan-api.md），简繁转换策略直接无锁同步读内存快照。
// 简繁转换始终在 Merge 之后执行，确保屏蔽词过滤与跨源去重不随客户端 chConvert 参数漂移（ADR 0014）。
func (d *Service) Comments(ctx context.Context, episodeID int64, requested *chconvert.Mode) ([]danmaku.Danmaku, error) {
	var (
		tracks    []danmaku.Track
		blocklist danmaku.Blocklist
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		tracks, err = d.bindings.EpisodeTracks(gctx, episodeID)
		return err
	})
	g.Go(func() error {
		var err error
		blocklist, err = d.blockedWords.Blocklist(gctx)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, nil
	}
	items := danmaku.Merge(tracks, blocklist)
	mode := d.settings.Current().ChConvert.Resolve(requested)
	if mode != chconvert.ModeNone {
		for i := range items {
			items[i].Text = chconvert.Convert(mode, items[i].Text)
		}
	}
	return items, nil
}
