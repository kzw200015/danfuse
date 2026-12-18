package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/bilifmt"
	"github.com/kzw200015/danfuse/backend/internal/export/dao"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

func getEpisode(ctx context.Context, q *dao.Queries, id int64) (dao.GetEpisodeRow, error) {
	ep, err := q.GetEpisode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dao.GetEpisodeRow{}, errEpisodeNotFound
	}
	if err != nil {
		return dao.GetEpisodeRow{}, fmt.Errorf("get episode %d: %w", id, err)
	}
	return ep, nil
}

// ExportEpisode 导出一集：
//   - 默认（opts.Merged == false）：输出一个 zip（<剧名> S01E03.zip），平铺各绑定的原始 <绑定标题>.xml；
//   - 合并模式（opts.Merged == true）：输出经偏移校正、屏蔽词过滤、跨源去重及简繁转换后的单份 <剧名> S01E03.xml（电影为 <片名>.xml）。
//
// 集不存在时 404，这一集没有可导出的弹幕时也 404，都不调用 open。
func (s *Service) ExportEpisode(ctx context.Context, id int64, opts Options, open Open) error {
	if opts.Merged {
		return s.exportMergedEpisode(ctx, id, opts.ChConvert, open)
	}
	return s.snapshot(ctx, func(q *dao.Queries) error {
		ep, err := getEpisode(ctx, q, id)
		if err != nil {
			return err
		}
		name := episodeBaseName(ep.SeriesTitle, naming.SeriesType(ep.SeriesType), ep.SeasonNumber, ep.EpisodeNumber) + ".zip"
		a := newArchive(name, open)
		if err := addEpisode(ctx, q, a, "", id); err != nil {
			return fmt.Errorf("export episode %d: %w", id, err)
		}
		return a.close(errEpisodeEmpty)
	})
}

func (s *Service) exportMergedEpisode(ctx context.Context, id int64, chConvert *chconvert.Mode, open Open) error {
	var filename string
	var items []danmaku.Danmaku
	err := s.snapshot(ctx, func(q *dao.Queries) error {
		ep, err := getEpisode(ctx, q, id)
		if err != nil {
			return err
		}
		pipe, err := loadMergedPipeline(ctx, q, chConvert)
		if err != nil {
			return err
		}
		bindingRows, err := q.ListBindingsByEpisode(ctx, id)
		if err != nil {
			return fmt.Errorf("list bindings of episode %d: %w", id, err)
		}
		bindings := make([]mergedBinding, len(bindingRows))
		for i, b := range bindingRows {
			bindings[i] = mergedBinding{id: b.ID, offsetMs: b.OffsetMs}
		}
		items, err = mergedEpisodeDanmaku(ctx, q, bindings, pipe)
		if err != nil {
			return fmt.Errorf("export merged episode %d: %w", id, err)
		}
		if len(items) == 0 {
			return errEpisodeEmpty
		}
		filename = episodeBaseName(ep.SeriesTitle, naming.SeriesType(ep.SeriesType), ep.SeasonNumber, ep.EpisodeNumber) + ".xml"
		return nil
	})
	if err != nil {
		return err
	}
	if err := bilifmt.Encode(open(filename), items); err != nil {
		return fmt.Errorf("write merged episode %d: %w", id, err)
	}
	return nil
}
