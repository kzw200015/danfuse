package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/export/dao"
)

// ExportSeason 导出一季：<剧名> S01.zip：
//   - 默认（opts.Merged == false）：里面一层根目录 <剧名> S01/，每集一个 S01E03/ 子目录放该集各绑定的原始 XML；
//   - 合并模式（opts.Merged == true）：里面一层根目录 <剧名> S01/，每集直接产出单份经屏蔽/去重/简繁转换后的 S01E03.xml（跳过空集）。
//
// 季不存在时 404，整季没有可导出的弹幕时也 404（不输出空的 zip），都不调用 open。
func (s *Service) ExportSeason(ctx context.Context, id int64, opts Options, open Open) error {
	return s.snapshot(ctx, func(q *dao.Queries) error {
		season, err := q.GetSeason(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSeasonNotFound
		}
		if err != nil {
			return fmt.Errorf("get season %d: %w", id, err)
		}
		episodes, err := q.ListEpisodesBySeason(ctx, id)
		if err != nil {
			return fmt.Errorf("list episodes of season %d: %w", id, err)
		}
		root := seasonDirName(season.SeriesTitle, season.SeasonNumber)
		a := newArchive(root+".zip", open)
		if opts.Merged {
			pipe, err := loadMergedPipeline(ctx, q, opts.ChConvert)
			if err != nil {
				return err
			}
			seasonBindings, err := q.ListBindingsBySeason(ctx, id)
			if err != nil {
				return fmt.Errorf("list bindings of season %d: %w", id, err)
			}
			bindingsByEpisode := make(map[int64][]mergedBinding)
			for _, b := range seasonBindings {
				bindingsByEpisode[b.EpisodeID] = append(bindingsByEpisode[b.EpisodeID], mergedBinding{id: b.ID, offsetMs: b.OffsetMs})
			}
			for _, ep := range episodes {
				items, err := mergedEpisodeDanmaku(ctx, q, bindingsByEpisode[ep.ID], pipe)
				if err != nil {
					return fmt.Errorf("export merged season %d episode %d: %w", id, ep.ID, err)
				}
				if len(items) == 0 {
					continue
				}
				path := root + "/" + episodeCode(season.SeasonNumber, ep.Number) + ".xml"
				if err := a.add(path, items); err != nil {
					return fmt.Errorf("export merged season %d episode %d: %w", id, ep.ID, err)
				}
			}
			return a.close(errSeasonEmpty)
		}
		for _, ep := range episodes {
			dir := root + "/" + episodeCode(season.SeasonNumber, ep.Number) + "/"
			if err := addEpisode(ctx, q, a, dir, ep.ID); err != nil {
				return fmt.Errorf("export season %d: %w", id, err)
			}
		}
		return a.close(errSeasonEmpty)
	})
}
