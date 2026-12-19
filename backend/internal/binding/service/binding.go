package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
)

// View 绑定的 JSON。不对外暴露原始 ref。sourceUrl / sourceLabel：远端绑定由适配器的
// Describe 生成（无网页链接时 sourceUrl 为 null）；文件绑定没有链接，标签写明文件集的份数。
type View struct {
	ID           int64   `json:"id"`
	Kind         string  `json:"kind"`        // remote | file
	Adapter      *string `json:"adapter"`     // 用弹幕文件建的为 null
	SourceURL    *string `json:"sourceUrl"`   // 用弹幕文件建的、或源无网页链接时为 null
	SourceLabel  string  `json:"sourceLabel"` // 例如"B 站投稿 BV1xx411c7XX P2"、"弹幕文件 · 5 份"
	Title        string  `json:"title"`       // 弹幕源的标题；季绑定建出的文件绑定为条目名称
	Duration     *int32  `json:"duration"`    // 弹幕源视频的时长，秒；无时长或用弹幕文件建的为 null
	Offset       float64 `json:"offset"`      // 秒，正数表示弹幕延后
	Status       string  `json:"status"`      // active | dead
	DanmakuCount int32   `json:"danmakuCount"`
	// ContentVersion 弹幕内容的版本：插入了新弹幕、或替换了全部弹幕时加 1，改偏移不变。管理界面据此刷新已打开的弹幕列表
	ContentVersion int32 `json:"contentVersion"`
	// MaxTimeMs 最晚一条弹幕的时间（毫秒，未校正），管理界面查看弹幕时作为拖动条的长度；没有弹幕时为 0
	MaxTimeMs        int32      `json:"maxTimeMs"`
	LastFetchedAt    *time.Time `json:"lastFetchedAt"`
	FetchAttemptedAt *time.Time `json:"fetchAttemptedAt"`
	LastError        *string    `json:"lastError"`
	// SeasonBindingID 建出这个绑定的季绑定；在集上手动建的为 null
	SeasonBindingID *int64 `json:"seasonBindingId"`
}

// ListBySeries 一部剧的全部绑定，按集 ID 分组，组内按创建顺序。剧详情用。
func (s *Service) ListBySeries(ctx context.Context, seriesID int64) (map[int64][]View, error) {
	rows, err := s.q.ListBindingsBySeries(ctx, seriesID)
	if err != nil {
		return nil, fmt.Errorf("list bindings of series %d: %w", seriesID, err)
	}
	views := make(map[int64][]View) // 集 ID → 这一集的绑定
	for _, r := range rows {
		v, err := s.describe(dao.GetBindingRow(r))
		if err != nil {
			return nil, err
		}
		views[r.Binding.EpisodeID] = append(views[r.Binding.EpisodeID], v)
	}
	return views, nil
}

// view 读出绑定并组装 JSON 视图。
func (s *Service) view(ctx context.Context, id int64) (View, error) {
	b, err := s.getBinding(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.describe(b)
}

// describe 绑定的 JSON：远端绑定的链接和标签交给适配器生成（d.URL 为空串时 sourceUrl 为 null）；
// 文件绑定 status 恒为 "active"，duration/sourceUrl 为 null，标签写明文件集的份数。
func (s *Service) describe(r dao.GetBindingRow) (View, error) {
	b := r.Binding
	v := View{
		ID:              b.ID,
		Kind:            b.Kind,
		Title:           b.Title,
		Offset:          danmaku.MsToOffset(b.OffsetMs),
		DanmakuCount:    b.DanmakuCount,
		ContentVersion:  b.ContentVersion,
		MaxTimeMs:       b.MaxTimeMs,
		SeasonBindingID: b.SeasonBindingID,
	}
	if b.Kind == KindFile {
		v.Status = "active"
		v.SourceLabel = fmt.Sprintf("弹幕文件 · %d 份", r.FileCount)
		return v, nil
	}
	if r.Status == nil {
		return View{}, fmt.Errorf("binding %d: remote binding has no status", b.ID)
	}
	v.Adapter = r.Adapter
	v.Duration = r.Duration
	v.Status = *r.Status
	v.LastFetchedAt = r.LastFetchedAt
	v.FetchAttemptedAt = r.FetchAttemptedAt
	v.LastError = r.LastError

	adapter, err := s.remoteAdapter(b.ID, r.Adapter)
	if err != nil {
		return View{}, err
	}
	d, err := adapter.Describe(r.Ref)
	if err != nil {
		return View{}, fmt.Errorf("describe binding %d: %w", b.ID, err)
	}
	if d.URL != "" {
		v.SourceURL = &d.URL
	}
	v.SourceLabel = d.Label
	return v, nil
}

// Update 部分更新绑定的偏移（毫秒）和/或标题（content_version 不变）：
//   - offsetMs 任意绑定都可修改；
//   - title 仅允许用于独立文件绑定（kind = 'file' 且 season_binding_id IS NULL），远端绑定返回 400，季绑定建出的返回 409。
func (s *Service) Update(ctx context.Context, id int64, offsetMs *int32, title *string) (View, error) {
	if offsetMs == nil && title == nil {
		return View{}, apierr.ErrBadRequest.WithMessage("没有要修改的内容")
	}
	if offsetMs != nil && !danmaku.ValidOffsetMs(*offsetMs) {
		return View{}, errInvalidOffset
	}
	if title == nil {
		if _, err := s.q.UpdateBinding(ctx, dao.UpdateBindingParams{ID: id, OffsetMs: offsetMs}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return View{}, errBindingNotFound
			}
			return View{}, fmt.Errorf("update offset of binding %d: %w", id, err)
		}
		return s.view(ctx, id)
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.LockStructureShared(ctx, tx); err != nil {
			return err
		}
		if err := database.LockBinding(ctx, tx, id); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		locked, err := q.GetBindingWithSource(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errBindingNotFound
			}
			return fmt.Errorf("get binding %d: %w", id, err)
		}
		if locked.Kind != KindFile {
			return apierr.ErrBadRequest.WithMessage("只有用弹幕文件建的绑定才能修改标题")
		}
		if err := checkNotBuilt(ctx, q, locked.ID, locked.SeasonBindingID); err != nil {
			return err
		}
		if _, err := q.UpdateBinding(ctx, dao.UpdateBindingParams{
			ID:       id,
			OffsetMs: offsetMs,
			Title:    title,
		}); err != nil {
			return fmt.Errorf("update binding %d: %w", id, err)
		}
		return nil
	})
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, id)
}

// Delete 删除绑定（弹幕随外键级联删除）：在事务内先拿结构共享锁与绑定排他咨询锁，校验非季绑定建出（409），
// 删除绑定行后，若是独立文件绑定则显式删除其 file_set。
func (s *Service) Delete(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.LockStructureShared(ctx, tx); err != nil {
			return err
		}
		if err := database.LockBinding(ctx, tx, id); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		b, err := q.GetBindingWithSource(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errBindingNotFound
			}
			return fmt.Errorf("get binding %d: %w", id, err)
		}
		if err := checkNotBuilt(ctx, q, b.ID, b.SeasonBindingID); err != nil {
			return err
		}
		if err := q.DeleteBindingByID(ctx, id); err != nil {
			return fmt.Errorf("delete binding %d: %w", id, err)
		}
		if b.Kind == KindFile && b.FileSetID != nil {
			return s.DeleteFileSetsInTx(ctx, tx, []int64{*b.FileSetID})
		}
		return nil
	})
}
