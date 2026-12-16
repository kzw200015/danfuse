package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmaku/bilifmt"
	"github.com/kzw200015/danfuse/backend/internal/export/dao"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

// ExportEpisode 导出一集：
//   - 默认（opts.Merged == false）：输出一个 zip（episodeZipName），平铺各绑定的原始 <绑定标题>.xml；
//   - 合并模式（opts.Merged == true）：输出经偏移校正、屏蔽词过滤、跨源去重及简繁转换后的单份 <剧名> S01E03.xml（电影为 <片名>.xml）。
//
// 集不存在时 404，这一集没有可导出的弹幕时也 404，都不调用 open。
func (s *Service) ExportEpisode(ctx context.Context, id int64, opts Options, open Open) error {
	if opts.Merged {
		var filename string
		var items []danmaku.Danmaku
		err := s.snapshot(ctx, func(q *dao.Queries) error {
			ep, err := q.GetEpisode(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				return errEpisodeNotFound
			}
			if err != nil {
				return fmt.Errorf("get episode %d: %w", id, err)
			}
			pipe, err := loadMergedPipeline(ctx, q, opts.ChConvert)
			if err != nil {
				return err
			}
			items, err = mergedEpisodeDanmaku(ctx, q, id, pipe)
			if err != nil {
				return fmt.Errorf("export merged episode %d: %w", id, err)
			}
			if len(items) == 0 {
				return errEpisodeEmpty
			}
			filename = episodeXMLName(ep.SeriesTitle, naming.SeriesType(ep.SeriesType), ep.SeasonNumber, ep.EpisodeNumber)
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

	return s.snapshot(ctx, func(q *dao.Queries) error {
		ep, err := q.GetEpisode(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errEpisodeNotFound
		}
		if err != nil {
			return fmt.Errorf("get episode %d: %w", id, err)
		}
		a := newArchive(episodeZipName(ep.SeriesTitle, naming.SeriesType(ep.SeriesType), ep.SeasonNumber, ep.EpisodeNumber), open)
		if err := addEpisode(ctx, q, a, "", id); err != nil {
			return fmt.Errorf("export episode %d: %w", id, err)
		}
		return a.close(errEpisodeEmpty)
	})
}
