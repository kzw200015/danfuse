package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/locks"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kzw200015/gokit/database"

	"github.com/kzw200015/danfuse/backend/internal/catalog"
	"github.com/kzw200015/danfuse/backend/internal/catalog/dao"
)

// syncCatalog 列出目录源的清单，再一部剧一部剧地写入目录。每处理完一部剧（包括跳过的）写入一次进度。
func (s *SyncService) syncCatalog(lease *database.Lease, run *syncRun, src catalog.Source) error {
	ctx := lease.Context()
	knownRows, err := s.q.ListKnownPosterTags(ctx)
	if err != nil {
		return fmt.Errorf("list known poster tags: %w", err)
	}
	knownPosterTags := make(map[string]string, len(knownRows))
	for _, r := range knownRows {
		if r.CatalogSourceID != nil {
			knownPosterTags[*r.CatalogSourceID] = r.PosterTag
		}
	}
	listing, err := src.List(ctx, knownPosterTags)
	if err != nil {
		return err
	}
	total := int32(listing.Total)
	run.total = &total
	for _, w := range listing.Warnings {
		run.warn(w)
	}
	if err := s.saveProgress(lease, run); err != nil {
		return err
	}

	for item, err := range listing.Items {
		if err != nil {
			return err
		}
		if err := s.syncItem(lease, run, item); err != nil {
			return err
		}
		run.done++
		if err := s.saveProgress(lease, run); err != nil {
			return err
		}
	}
	return nil
}

// saveProgress 写入进度。保存的警告没有新增时不重写 warnings 列（最多 maxSyncWarnings 条，每部剧都重写一遍不划算）。
func (s *SyncService) saveProgress(lease *database.Lease, run *syncRun) error {
	ctx := lease.Context()
	p := run.params(statusRunning, nil, nil)
	if len(run.warnings) == run.savedWarnings {
		p.Warnings = nil
	}
	if err := lease.InTx(ctx, func(tx pgx.Tx) error {
		return s.q.WithTx(tx).UpdateSyncRun(ctx, p)
	}); err != nil {
		return fmt.Errorf("save sync progress: %w", err)
	}
	run.savedWarnings = len(run.warnings)
	return nil
}

// syncItem 处理一部剧：适配给的警告和校验的警告都加上剧名；Series 为 nil 或校验不通过的整部跳过，否则写入目录。
// 海报下载失败只记一条警告（旧海报保留，警告里是适配写的提示，完整的错误记 info 日志），不影响这部剧的其他内容。
func (s *SyncService) syncItem(lease *database.Lease, run *syncRun, item catalog.Item) error {
	for _, w := range item.Warnings {
		run.warn(item.Name + "：" + w)
	}
	if item.Series == nil {
		return nil
	}
	if err := item.Series.Validate(); err != nil {
		run.warn(fmt.Sprintf("%s：%v，整部跳过", item.Name, err))
		return nil
	}

	created, err := s.writeSeries(lease, *item.Series)
	if err != nil {
		return fmt.Errorf("write series %q: %w", item.Name, err)
	}
	if err := item.Series.PosterErr; err != nil {
		run.warn(fmt.Sprintf("%s：下载海报失败：%s", item.Name, failureReason(err)))
		s.logger.Info("download poster failed", "sync_run", run.id, "series", item.Name, "error", err)
	}
	run.createdSeries += created.series
	run.createdSeasons += created.seasons
	run.createdEpisodes += created.episodes
	return nil
}

type createdCounts struct{ series, seasons, episodes int32 }

// writeSeries 同步核心，每部剧一个事务（经租约 token 校验）：按身份写入剧（见 upsertSeries），再按季号依次 upsert 季、每季一条语句 upsert 它的集，
// 键以外的字段用目录源的数据覆盖（没变的集不重写），最后按 sha256 处理海报（下载失败的保留旧海报）。
// 同一个身份出现多次时后写的覆盖先写的。返回这个事务里新增的剧、季、集数量。
// 网络请求都在事务之外：适配在交出这部剧之前已经取完了它的季和集、下载完了海报。
func (s *SyncService) writeSeries(lease *database.Lease, series catalog.Series) (createdCounts, error) {
	ctx := lease.Context()
	now := time.Now()
	// 在进入短事务前完成纯 CPU 计算（文本规范化含首次 OpenCC 字典加载、海报 SHA-256）
	searchTitle := catalog.SearchTextWords(series.Title)
	searchOriginalTitle := catalog.SearchTextWords(series.OriginalTitle)
	seasonSearchTitles := make([]string, len(series.Seasons))
	for i, season := range series.Seasons {
		seasonSearchTitles[i] = catalog.SearchTextWords(season.Title)
	}
	var posterSum []byte
	if series.PosterErr == nil && !series.PosterUnchanged && series.Poster != nil {
		sum := sha256.Sum256(series.Poster.Data)
		posterSum = sum[:]
	}

	var created createdCounts
	err := lease.InTx(ctx, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockShared, database.NewLockKey(locks.LockStructure)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		seriesRow, seriesCreated, err := upsertSeries(ctx, q, series, searchTitle, searchOriginalTitle, now)
		if err != nil {
			return err
		}
		if seriesCreated {
			created.series++
		}

		for i, season := range series.Seasons {
			seasonRow, err := q.UpsertSeason(ctx, dao.UpsertSeasonParams{
				SeriesID:         seriesRow.ID,
				Number:           int32(season.Number),
				Title:            nullIfEmpty(season.Title),
				SearchTitle:      seasonSearchTitles[i],
				BangumiSubjectID: season.BangumiSubjectID,
				Now:              now,
			})
			if err != nil {
				return fmt.Errorf("upsert season %d: %w", season.Number, err)
			}
			if seasonRow.Created {
				created.seasons++
			}

			n, err := upsertEpisodes(ctx, q, seasonRow.ID, season.Episodes, now)
			if err != nil {
				return fmt.Errorf("upsert episodes of season %d: %w", season.Number, err)
			}
			created.episodes += n
		}

		if series.PosterErr == nil { // 下载失败时保留旧海报，警告由 syncItem 记
			if err := writePoster(ctx, q, seriesRow, series, posterSum); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return createdCounts{}, err
	}
	return created, nil
}

// upsertEpisodes 一条语句写入一季的集（见 UpsertEpisodes），返回新增的集数。集号相同的以后出现的为准。
func upsertEpisodes(ctx context.Context, q *dao.Queries, seasonID int64, episodes []catalog.Episode, now time.Time) (int32, error) {
	if len(episodes) == 0 {
		return 0, nil
	}
	n := len(episodes)
	p := dao.UpsertEpisodesParams{
		SeasonID:          seasonID,
		Now:               now,
		Numbers:           make([]int32, 0, n),
		Titles:            make([]string, 0, n),
		Durations:         make([]int32, 0, n),
		BangumiEpisodeIds: make([]int64, 0, n),
	}
	index := make(map[int]int, n) // 集号 → 在参数数组里的下标
	for _, ep := range episodes {
		duration := int32(-1) // 存为 null
		if ep.Duration != nil {
			duration = int32(*ep.Duration)
		}
		bangumiEpisodeID := int64(-1) // 存为 null
		if ep.BangumiEpisodeID != nil {
			bangumiEpisodeID = *ep.BangumiEpisodeID
		}
		if i, ok := index[ep.Number]; ok {
			p.Titles[i], p.Durations[i], p.BangumiEpisodeIds[i] = ep.Title, duration, bangumiEpisodeID
			continue
		}
		index[ep.Number] = len(p.Numbers)
		p.Numbers = append(p.Numbers, int32(ep.Number))
		p.Titles = append(p.Titles, ep.Title)
		p.Durations = append(p.Durations, duration)
		p.BangumiEpisodeIds = append(p.BangumiEpisodeIds, bangumiEpisodeID)
	}
	return q.UpsertEpisodes(ctx, p)
}

type seriesPosterState struct {
	ID           int64
	PosterSha256 []byte
	PosterTag    string
}

// upsertSeries 按身份写入一部剧（见 docs/adr/0007），返回写入后的 ID、现有海报摘要和是否新增：
//  1. 有 TMDB ID 时先按（类型，TMDB ID）找，找到就覆盖标题、年份、原名、首播日期和目录源 ID；
//  2. 没找到（或没有 TMDB ID）再按（类型，标题，年份）在没有 TMDB ID 的剧里找，找到就覆盖原名、首播日期和目录源 ID、补上 TMDB ID。
//     只在没有 TMDB ID 的剧里找：已有 TMDB ID 的剧标题年份相同也是另一部，在 Jellyfin 里重新识别成另一个条目按新剧处理；
//  3. 都没找到就新增。
//
// 分三步而不是一条 ON CONFLICT：同步持有租约，没有并发的写入者；同步进行中删除的剧，下一步按新行处理即可。
func upsertSeries(ctx context.Context, q *dao.Queries, series catalog.Series, searchTitle, searchOriginalTitle string, updatedAt time.Time) (seriesPosterState, bool, error) {
	if series.TMDBID != nil {
		row, err := q.UpdateSeriesByTMDBID(ctx, dao.UpdateSeriesByTMDBIDParams{
			Type:                string(series.Type),
			TmdbID:              *series.TMDBID,
			Title:               series.Title,
			OriginalTitle:       nullIfEmpty(series.OriginalTitle),
			SearchTitle:         searchTitle,
			SearchOriginalTitle: searchOriginalTitle,
			Year:                int32Ptr(series.Year),
			PremiereDate:        date(series.PremiereDate),
			CatalogSourceID:     nullIfEmpty(series.SourceID),
			UpdatedAt:           updatedAt,
		})
		if err == nil {
			return seriesPosterState(row), false, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return seriesPosterState{}, false, fmt.Errorf("update series by tmdb id: %w", err)
		}
	}

	row, err := q.AdoptSeriesByNaturalKey(ctx, dao.AdoptSeriesByNaturalKeyParams{
		Type:                string(series.Type),
		Title:               series.Title,
		Year:                int32Ptr(series.Year),
		OriginalTitle:       nullIfEmpty(series.OriginalTitle),
		SearchTitle:         searchTitle,
		SearchOriginalTitle: searchOriginalTitle,
		PremiereDate:        date(series.PremiereDate),
		TmdbID:              series.TMDBID,
		CatalogSourceID:     nullIfEmpty(series.SourceID),
		UpdatedAt:           updatedAt,
	})
	if err == nil {
		return seriesPosterState(row), false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return seriesPosterState{}, false, fmt.Errorf("update series by natural key: %w", err)
	}

	id, err := q.InsertSeries(ctx, dao.InsertSeriesParams{
		Type:                string(series.Type),
		Title:               series.Title,
		OriginalTitle:       nullIfEmpty(series.OriginalTitle),
		SearchTitle:         searchTitle,
		SearchOriginalTitle: searchOriginalTitle,
		Year:                int32Ptr(series.Year),
		PremiereDate:        date(series.PremiereDate),
		TmdbID:              series.TMDBID,
		CatalogSourceID:     nullIfEmpty(series.SourceID),
		Now:                 updatedAt,
	})
	if err != nil {
		return seriesPosterState{}, false, fmt.Errorf("insert series: %w", err)
	}
	return seriesPosterState{ID: id}, true, nil
}

// writePoster 按标记与 sha256 处理一部剧的内联海报，在这部剧的事务里调用（upsert 已锁住剧这一行）：
//   - 目录源标记未变且库内海报与标记一致：跳过；否则清空标记待下次重新下载；
//   - 没有图：清空剧的海报与标记；
//   - 与旧图的 sha256 相同：仅在标记变更时更新标记；
//   - 不同（或原来没有海报）：单条语句直接覆盖海报字节、content-type、sha256 与标记。
//
// 数据库约束 series_poster_check 已保证无图时 poster_tag 恒为空串。
func writePoster(ctx context.Context, q *dao.Queries, seriesRow seriesPosterState, series catalog.Series, posterSum []byte) error {
	seriesID, oldSum, oldTag := seriesRow.ID, seriesRow.PosterSha256, seriesRow.PosterTag
	if series.PosterUnchanged {
		if oldTag != "" && oldTag != series.PosterTag {
			if err := q.SetSeriesPosterTag(ctx, dao.SetSeriesPosterTagParams{
				ID: seriesID, PosterTag: "",
			}); err != nil {
				return fmt.Errorf("reset poster tag: %w", err)
			}
		}
		return nil
	}
	if series.Poster == nil {
		if len(oldSum) == 0 {
			return nil
		}
		if err := q.SetSeriesPoster(ctx, dao.SetSeriesPosterParams{ID: seriesID, PosterTag: ""}); err != nil {
			return fmt.Errorf("clear poster: %w", err)
		}
		return nil
	}
	if len(oldSum) > 0 && bytes.Equal(oldSum, posterSum) {
		if oldTag != series.PosterTag {
			if err := q.SetSeriesPosterTag(ctx, dao.SetSeriesPosterTagParams{
				ID: seriesID, PosterTag: series.PosterTag,
			}); err != nil {
				return fmt.Errorf("update poster tag: %w", err)
			}
		}
		return nil
	}
	if err := q.SetSeriesPoster(ctx, dao.SetSeriesPosterParams{
		ID:          seriesID,
		ContentType: &series.Poster.ContentType,
		Data:        series.Poster.Data,
		Sha256:      posterSum,
		PosterTag:   series.PosterTag,
	}); err != nil {
		return fmt.Errorf("set poster: %w", err)
	}
	return nil
}

// nullIfEmpty 空串存为 null。
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	return new(int32(*v))
}

// date nil 存为 null。
func date(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *t, Valid: true}
}
