package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/dandan/dao"
	"github.com/kzw200015/danfuse/backend/internal/naming"
)

// SeasonKind 季的类别。
type SeasonKind int

const (
	KindSeries  SeasonKind = iota + 1 // 剧集的第 1 季及以后
	KindSpecial                       // 剧集的第 0 季
	KindMovie
)

// SeasonName 季对外的名称（弹弹play 的 animeTitle）：第 1 季和电影为"剧名"，第 N 季为"剧名 第N季"，
// 第 0 季为"剧名 特别篇"，都不带年份。naming.Parse 认得"第N季""特别篇"这两种写法，能从它拆回剧名和季号，
// 拿它搜索能找回这一季。
func SeasonName(t naming.SeriesType, seriesTitle string, number int) string {
	switch {
	case t == naming.TypeMovie || number == 1:
		return seriesTitle
	case number == 0:
		return seriesTitle + " 特别篇"
	default:
		return fmt.Sprintf("%s 第%d季", seriesTitle, number)
	}
}

// kindOf 季的类别：电影的季为电影，剧集的第 0 季为特别篇，其余为剧集。
func kindOf(t naming.SeriesType, number int) SeasonKind {
	switch {
	case t == naming.TypeMovie:
		return KindMovie
	case number == 0:
		return KindSpecial
	default:
		return KindSeries
	}
}

type Season struct {
	ID           int64
	Name         string   // 按 SeasonName 拼
	Titles       []string // 所属剧的标题，有原名时加上原名；识别时用来判断文件名里的标题是不是这部剧
	Kind         SeasonKind
	Year         *int32
	Episodes     []Episode // 按集号升序
	EpisodeCount int       // 这一季的总集数；按集号过滤时 Episodes 只有那一集，总集数不变
	number       int       // 原始季号，供同包 Match 精确变体校验使用，不对外暴露
}

type Episode struct {
	ID     int64
	Number int
	Title  string // 可以为空
}

// Season 一季连同它的全部集，与 Search 返回的同一季相同；季不存在时 found 为 false，不是错误。不包事务：查完季后它被删除时，集列表读成空的。
func (d *Service) Season(ctx context.Context, id int64) (Season, bool, error) {
	row, err := d.q.GetSeason(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Season{}, false, nil
	}
	if err != nil {
		return Season{}, false, fmt.Errorf("get season %d: %w", id, err)
	}
	episodes, err := d.listEpisodes(ctx, []int64{id}, nil)
	if err != nil {
		return Season{}, false, err
	}
	return seasonOfRow(row, episodes[id]), true, nil
}

// seasonEpisodes 一季查出的集（按集号升序）与总集数。
type seasonEpisodes struct {
	list  []Episode
	count int
}

// listEpisodes 各季的集，按季 ID 分组；number 不为 nil 时只要这个集号的集，总集数不变。
func (d *Service) listEpisodes(ctx context.Context, seasonIDs []int64, number *int) (map[int64]seasonEpisodes, error) {
	rows, err := d.q.ListEpisodesBySeasons(ctx, dao.ListEpisodesBySeasonsParams{SeasonIds: seasonIDs, Number: int32Ptr(number)})
	if err != nil {
		return nil, fmt.Errorf("list episodes of seasons: %w", err)
	}
	bySeason := make(map[int64]seasonEpisodes, len(seasonIDs)) // 查询已按集号排序
	for _, e := range rows {
		s := bySeason[e.SeasonID]
		s.list = append(s.list, Episode{ID: e.ID, Number: int(e.Number), Title: emptyIfNull(e.Title)})
		s.count = int(e.EpisodeCount)
		bySeason[e.SeasonID] = s
	}
	return bySeason, nil
}

// seasonOfRow 由查出的一季（季号与所属剧的类型、剧名、原名、年份）和它的集组装一季，名称和类别按目录的规则得出。
func seasonOfRow(r dao.GetSeasonRow, episodes seasonEpisodes) Season {
	typ, n := naming.SeriesType(r.Type), int(r.Number)
	titles := []string{r.Title}
	if r.OriginalTitle != nil {
		titles = append(titles, *r.OriginalTitle)
	}
	return Season{
		ID:           r.ID,
		Name:         SeasonName(typ, r.Title, n),
		Titles:       titles,
		Kind:         kindOf(typ, n),
		Year:         r.Year,
		Episodes:     episodes.list,
		EpisodeCount: episodes.count,
		number:       n,
	}
}
