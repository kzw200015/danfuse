package service

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/catalog/dao"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	seasonbindingsvc "github.com/kzw200015/danfuse/backend/internal/seasonbinding/service"
)

// SeriesSummary 剧列表里的一部剧：海报版本哈希、季数、集数与绑定统计。
type SeriesSummary struct {
	ID                        int64       `json:"id"`
	Type                      string      `json:"type"`
	Title                     string      `json:"title"`
	OriginalTitle             *string     `json:"originalTitle"`
	Year                      *int32      `json:"year"`
	PremiereDate              pgtype.Date `json:"premiereDate"` // 2019-04-06 这样只到日，没有时为 null
	TmdbID                    *int64      `json:"tmdbId"`
	PosterHash                *string     `json:"posterHash"` // 海报版本哈希（SHA-256 前 16 位 hex），没有海报时为 null
	SeasonCount               int32       `json:"seasonCount"`
	EpisodeCount              int32       `json:"episodeCount"`
	BoundEpisodeCount         int32       `json:"boundEpisodeCount"`
	BindingCount              int32       `json:"bindingCount"`
	DeadSourceCount           int32       `json:"deadSourceCount"`
	SeasonBindingFailureCount int32       `json:"seasonBindingFailureCount"`
	Following                 bool        `json:"following"`
}

// Poster 一部剧的内联海报原始字节、content-type 与版本哈希。
type Poster struct {
	ContentType string
	Data        []byte
	Hash        string
}

func posterHash(sha256 []byte) *string {
	if len(sha256) < 8 {
		return nil
	}
	return new(hex.EncodeToString(sha256[:8]))
}

// ListSeries 全部剧连同海报版本哈希、季数、集数与绑定统计，不分页：自用规模在几百到一两千部。筛选和排序（按首播日期倒序）由前端做。
func (s *Service) ListSeries(ctx context.Context) ([]SeriesSummary, error) {
	rows, err := s.q.ListSeries(ctx)
	if err != nil {
		return nil, fmt.Errorf("list series: %w", err)
	}
	series := make([]SeriesSummary, len(rows))
	for i, r := range rows {
		series[i] = SeriesSummary{
			ID:                        r.ID,
			Type:                      r.Type,
			Title:                     r.Title,
			OriginalTitle:             r.OriginalTitle,
			Year:                      r.Year,
			PremiereDate:              r.PremiereDate,
			TmdbID:                    r.TmdbID,
			PosterHash:                posterHash(r.PosterSha256),
			SeasonCount:               r.SeasonCount,
			EpisodeCount:              r.EpisodeCount,
			BoundEpisodeCount:         r.BoundEpisodeCount,
			BindingCount:              r.BindingCount,
			DeadSourceCount:           r.DeadSourceCount,
			SeasonBindingFailureCount: r.SeasonBindingFailureCount,
			Following:                 r.Following,
		}
	}
	return series, nil
}

// SeriesDetail 一部剧的完整子树：季按季号、集按集号排序。
type SeriesDetail struct {
	ID            int64          `json:"id"`
	Type          string         `json:"type"`
	Title         string         `json:"title"`
	OriginalTitle *string        `json:"originalTitle"`
	Year          *int32         `json:"year"`
	PremiereDate  pgtype.Date    `json:"premiereDate"` // 2019-04-06 这样只到日，没有时为 null
	TMDBID        *int64         `json:"tmdbId"`       // 没有 TMDB ID 时为 null
	PosterHash    *string        `json:"posterHash"`   // 没有海报时为 null
	SourceLink    *SourceLink    `json:"sourceLink"`   // 没有目录源 ID 或未配置目录源时为 null
	Seasons       []SeasonDetail `json:"seasons"`
}

// SourceLink 目录源里这部剧的页面，由目录源的 Link 生成。
type SourceLink struct {
	URL   string `json:"url"`
	Label string `json:"label"` // 目录源的名称，例如 Jellyfin
}

type SeasonDetail struct {
	ID               int64                   `json:"id"`
	Number           int32                   `json:"number"`
	Title            *string                 `json:"title"`
	BangumiSubjectID *int64                  `json:"bangumiSubjectId"` // 没有 Bangumi Subject ID 时为 null
	SeasonBindings   []seasonbindingsvc.View `json:"seasonBindings"`   // 按创建顺序，不含条目表
	Episodes         []EpisodeDetail         `json:"episodes"`
}

type EpisodeDetail struct {
	ID               int64             `json:"id"`
	Number           int32             `json:"number"`
	Title            *string           `json:"title"`
	Duration         *int32            `json:"duration"`         // 秒
	BangumiEpisodeID *int64            `json:"bangumiEpisodeId"` // 没有 Bangumi Episode ID 时为 null
	Bindings         []bindingsvc.View `json:"bindings"`         // 按创建顺序
}

// GetSeries 一部剧的完整子树：季 → 季绑定、集 → 绑定。剧、季、季绑定、集、绑定分开查询，在 Go 里组装；剧不存在时返回 404。
// 几次查询不在同一个快照里：查完季之后同步新增的季，它的集会出现在集的查询结果里；查完集之后新增的集，
// 它的绑定会出现在绑定的查询结果里。组装时都丢弃，下次加载就完整了。
func (s *Service) GetSeries(ctx context.Context, id int64) (SeriesDetail, error) {
	series, err := s.q.GetSeries(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SeriesDetail{}, errSeriesNotFound
		}
		return SeriesDetail{}, fmt.Errorf("get series %d: %w", id, err)
	}
	seasons, err := s.q.ListSeasonsBySeries(ctx, id)
	if err != nil {
		return SeriesDetail{}, fmt.Errorf("list seasons of series %d: %w", id, err)
	}
	detail := SeriesDetail{
		ID:            series.ID,
		Type:          series.Type,
		Title:         series.Title,
		OriginalTitle: series.OriginalTitle,
		Year:          series.Year,
		PremiereDate:  series.PremiereDate,
		TMDBID:        series.TmdbID,
		PosterHash:    posterHash(series.PosterSha256),
		Seasons:       make([]SeasonDetail, len(seasons)),
	}
	if s.catalogSource != nil && series.CatalogSourceID != nil {
		src, err := s.catalogSource(ctx)
		if err != nil {
			return SeriesDetail{}, fmt.Errorf("resolve catalog source: %w", err)
		}
		if src != nil {
			link := src.Link(*series.CatalogSourceID)
			detail.SourceLink = &SourceLink{URL: link.URL, Label: link.Label}
		}
	}
	if len(seasons) == 0 {
		return detail, nil
	}
	episodes, err := s.q.ListEpisodesBySeries(ctx, id)
	if err != nil {
		return SeriesDetail{}, fmt.Errorf("list episodes of series %d: %w", id, err)
	}
	bindings, err := s.bindings.ListBySeries(ctx, id)
	if err != nil {
		return SeriesDetail{}, err
	}
	seasonBindings, err := s.seasonBindings.ListBySeries(ctx, id)
	if err != nil {
		return SeriesDetail{}, err
	}
	seasonIndex := make(map[int64]int, len(seasons)) // 季 ID → 在 detail.Seasons 里的下标
	for i, se := range seasons {
		detail.Seasons[i] = SeasonDetail{
			ID:               se.ID,
			Number:           se.Number,
			Title:            se.Title,
			BangumiSubjectID: se.BangumiSubjectID,
			SeasonBindings:   nonNil(seasonBindings[se.ID]), // 没有季绑定时输出 []
			Episodes:         []EpisodeDetail{},
		}
		seasonIndex[se.ID] = i
	}
	for _, e := range episodes {
		i, ok := seasonIndex[e.SeasonID]
		if !ok {
			continue
		}
		detail.Seasons[i].Episodes = append(detail.Seasons[i].Episodes, EpisodeDetail{
			ID:               e.ID,
			Number:           e.Number,
			Title:            e.Title,
			Duration:         e.Duration,
			BangumiEpisodeID: e.BangumiEpisodeID,
			Bindings:         nonNil(bindings[e.ID]), // 没有绑定时输出 []
		})
	}
	return detail, nil
}

func nonNil[S ~[]E, E any](s S) S {
	if s == nil {
		return S{}
	}
	return s
}

// GetSeriesPoster 一部剧的海报原始字节、content-type 与版本哈希；剧不存在或没有海报时返回 404。
func (s *Service) GetSeriesPoster(ctx context.Context, seriesID int64) (Poster, error) {
	row, err := s.q.GetSeriesPoster(ctx, seriesID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Poster{}, errPosterNotFound
		}
		return Poster{}, fmt.Errorf("get poster of series %d: %w", seriesID, err)
	}
	hash := posterHash(row.Sha256)
	if row.ContentType == nil || hash == nil {
		return Poster{}, fmt.Errorf("series %d: inconsistent poster columns", seriesID)
	}
	return Poster{
		ContentType: *row.ContentType,
		Data:        row.Data,
		Hash:        *hash,
	}, nil
}

// deleteWithFileSets 目录级联删除共用骨架：事务内先拿结构排他锁排空在途子写入，
// 收集待回收的 file_set_id，删除目标行（0 行说明不存在，返回 404），再显式回收 file_sets。
func (s *Service) deleteWithFileSets(
	ctx context.Context,
	entity string,
	id int64,
	notFound error,
	listFileSets func(*dao.Queries) ([]int64, error),
	deleteRow func(*dao.Queries) (int64, error),
) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockExclusive, database.NewLockKey(database.LockStructure)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		fileSetIDs, err := listFileSets(q)
		if err != nil {
			return fmt.Errorf("list file sets of %s %d: %w", entity, id, err)
		}
		n, err := deleteRow(q)
		if err != nil {
			return fmt.Errorf("delete %s %d: %w", entity, id, err)
		}
		if n == 0 {
			return notFound
		}
		return s.bindings.DeleteFileSetsInTx(ctx, tx, fileSetIDs)
	})
}

// DeleteSeries 删除一部剧，连同内联海报与关联文件集。剧不存在时返回 404。
func (s *Service) DeleteSeries(ctx context.Context, id int64) error {
	return s.deleteWithFileSets(ctx, "series", id, errSeriesNotFound,
		func(q *dao.Queries) ([]int64, error) { return q.ListFileSetIDsBySeries(ctx, id) },
		func(q *dao.Queries) (int64, error) { return q.DeleteSeries(ctx, id) },
	)
}

// DeleteSeason 删除一季（集、季绑定、绑定随外键级联删除）并回收本季全部关联文件集。季不存在时返回 404。
func (s *Service) DeleteSeason(ctx context.Context, id int64) error {
	return s.deleteWithFileSets(ctx, "season", id, errSeasonNotFound,
		func(q *dao.Queries) ([]int64, error) { return q.ListFileSetIDsBySeason(ctx, id) },
		func(q *dao.Queries) (int64, error) { return q.DeleteSeason(ctx, id) },
	)
}

// DeleteEpisode 删除一集，仅回收独立文件绑定（season_binding_id IS NULL）的文件集，绝不回收季绑定文件夹条目文件集。集不存在时返回 404。
func (s *Service) DeleteEpisode(ctx context.Context, id int64) error {
	return s.deleteWithFileSets(ctx, "episode", id, errEpisodeNotFound,
		func(q *dao.Queries) ([]int64, error) { return q.ListStandaloneFileSetIDsByEpisode(ctx, id) },
		func(q *dao.Queries) (int64, error) { return q.DeleteEpisode(ctx, id) },
	)
}
