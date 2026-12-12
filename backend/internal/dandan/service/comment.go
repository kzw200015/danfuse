package service

import (
	"context"

	"golang.org/x/sync/errgroup"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
)

// Comments 一集合并后的全部弹幕（danmaku.Merge），去掉了正文命中屏蔽词的；集不存在或没有绑定时返回空。
// requested 为客户端显式传入的简繁转换模式，为 nil 时并发读取服务端默认策略（不额外增加往返时间）。
// 简繁转换始终在 Merge 之后执行，确保屏蔽词过滤与跨源去重不随客户端 chConvert 参数漂移（ADR 0014）。
func (d *Service) Comments(ctx context.Context, episodeID int64, requested *chconvert.Mode) ([]danmaku.Danmaku, error) {
	var (
		tracks    []danmaku.Track
		blocklist danmaku.Blocklist
		mode      chconvert.Mode
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		tracks, err = d.bindings.EpisodeTracks(gctx, episodeID)
		return err
	})
	g.Go(func() (err error) {
		blocklist, err = d.blockedWords.Blocklist(gctx)
		return err
	})
	if requested != nil {
		mode = *requested
	} else {
		g.Go(func() (err error) {
			mode, err = d.chConvert.Default(gctx)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, nil
	}
	items := danmaku.Merge(tracks, blocklist)
	if mode != chconvert.ModeNone {
		for i := range items {
			items[i].Text = chconvert.Convert(mode, items[i].Text)
		}
	}
	return items, nil
}
