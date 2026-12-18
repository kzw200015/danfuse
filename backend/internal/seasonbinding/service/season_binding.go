package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// Get 季绑定的详情：季绑定的 JSON，加上各条目按补建的语义派生的结果（不删除槽位），以及没有条目对到、绑定还留着的槽位。
// 不请求平台：合集的条目是上次列出的结果，按季绑定现在的集号规则编号。不存在时返回 404。
func (s *Service) Get(ctx context.Context, id int64) (Detail, error) {
	row, err := s.q.GetSeasonBindingSummary(ctx, dao.GetSeasonBindingSummaryParams{
		ID: id, LeasePrefix: database.LeaseSeasonBackfillPrefix,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Detail{}, errSeasonBindingNotFound
		}
		return Detail{}, fmt.Errorf("get season binding %d: %w", id, err)
	}
	view, err := s.view(row)
	if err != nil {
		return Detail{}, err
	}
	sb := row.SeasonBinding
	rule, err := formRule(sb)
	if err != nil {
		return Detail{}, err
	}
	var (
		entries   []Entry
		itemRows  []dao.SeasonBindingCollectionItem
		adapterID string
	)
	switch sb.Kind {
	case KindCollection:
		adapterID = *row.Adapter
		itemRows, err = s.q.ListSeasonBindingItems(ctx, sb.ID)
		if err != nil {
			return Detail{}, fmt.Errorf("list items of season binding %d: %w", sb.ID, err)
		}
		entries = collectionEntries(storedCollection(row.NumberedByRule, itemRows), rule)
	case KindFolder:
		saved, err := savedEntries(ctx, s.q, sb.ID)
		if err != nil {
			return Detail{}, err
		}
		entries = folderEntries(sb.Title, saved, rule)
	}
	episodes, err := episodeSlots(ctx, s.q, sb.SeasonID, &sb.ID, adapterID)
	if err != nil {
		return Detail{}, err
	}
	r := Derive(entries, formMapping(sb), episodes)
	items := itemViews(r.Items)
	var pending int32
	for i := range items {
		if items[i].Status == StatusCreate || items[i].Status == StatusReplace {
			pending++
		}
		var itemErr ItemError
		if i < len(itemRows) {
			// season_binding_collection_items 主键为 (season_binding_id, ref)，与派生结果按位置一一对应
			itemErr = ItemError{LastError: itemRows[i].LastError, LastErrorAt: itemRows[i].LastErrorAt}
		}
		items[i].ItemError = &itemErr // 文件夹没有失败原因，恒为 null
	}
	if view.CollectionView != nil {
		view.PendingItemCount = pending
	}
	return Detail{View: view, Items: items, EmptySlots: slotViews(r.Empty)}, nil
}

// ListBySeries 一部剧的全部季绑定（不含条目表，两种季绑定都在内），按季 ID 分组，组内按创建顺序。剧详情用。
func (s *Service) ListBySeries(ctx context.Context, seriesID int64) (map[int64][]View, error) {
	rows, err := s.q.ListSeasonBindingSummariesBySeries(ctx, dao.ListSeasonBindingSummariesBySeriesParams{
		SeriesID: seriesID, LeasePrefix: database.LeaseSeasonBackfillPrefix,
	})
	if err != nil {
		return nil, fmt.Errorf("list season bindings of series %d: %w", seriesID, err)
	}
	views := make(map[int64][]View) // 季 ID → 这一季的季绑定
	var collectionRows []dao.GetSeasonBindingSummaryRow
	for _, row := range rows {
		summaryRow := dao.GetSeasonBindingSummaryRow(row)
		v, err := s.view(summaryRow)
		if err != nil {
			return nil, err
		}
		if v.CollectionView != nil {
			collectionRows = append(collectionRows, summaryRow)
		}
		views[row.SeasonBinding.SeasonID] = append(views[row.SeasonBinding.SeasonID], v)
	}
	if len(collectionRows) > 0 {
		pendingByID, err := s.countPendingCollectionItemsBatch(ctx, collectionRows)
		if err != nil {
			return nil, err
		}
		for seasonID, list := range views {
			for i := range list {
				if list[i].CollectionView != nil {
					list[i].PendingItemCount = pendingByID[list[i].ID]
				}
			}
			views[seasonID] = list
		}
	}
	return views, nil
}

// countPendingCollectionItemsBatch 批量计算多个合集季绑定当前待补建（新建或替换）的条目数，与 Get 详情口径完全一致。
func (s *Service) countPendingCollectionItemsBatch(ctx context.Context, rows []dao.GetSeasonBindingSummaryRow) (map[int64]int32, error) {
	sbIDs := make([]int64, len(rows))
	for i, r := range rows {
		sbIDs[i] = r.SeasonBinding.ID
	}
	itemRows, err := s.q.ListSeasonBindingItemsBySeasonBindings(ctx, sbIDs)
	if err != nil {
		return nil, fmt.Errorf("list items of season bindings: %w", err)
	}
	itemsBySB := make(map[int64][]dao.SeasonBindingCollectionItem, len(rows))
	for _, it := range itemRows {
		itemsBySB[it.SeasonBindingID] = append(itemsBySB[it.SeasonBindingID], it)
	}

	var activeSBIDs, seasonIDs []int64
	seenSeason := make(map[int64]bool)
	for _, r := range rows {
		if len(itemsBySB[r.SeasonBinding.ID]) == 0 {
			continue
		}
		activeSBIDs = append(activeSBIDs, r.SeasonBinding.ID)
		if sid := r.SeasonBinding.SeasonID; !seenSeason[sid] {
			seenSeason[sid] = true
			seasonIDs = append(seasonIDs, sid)
		}
	}
	pendingByID := make(map[int64]int32, len(rows))
	if len(activeSBIDs) == 0 {
		for _, r := range rows {
			if _, err := formRule(r.SeasonBinding); err != nil {
				return nil, err
			}
		}
		return pendingByID, nil
	}

	slotRows, err := s.q.ListSeasonEpisodeSlotsBySeasons(ctx, dao.ListSeasonEpisodeSlotsBySeasonsParams{
		SeasonIds:        seasonIDs,
		SeasonBindingIds: activeSBIDs,
	})
	if err != nil {
		return nil, fmt.Errorf("list episode slots of seasons: %w", err)
	}
	occupiedRows, err := s.q.ListSeasonOccupiedSourcesBySeasons(ctx, seasonIDs)
	if err != nil {
		return nil, fmt.Errorf("list occupied sources of seasons: %w", err)
	}

	episodesBySeason := make(map[int64]map[int]int64, len(seasonIDs))
	slotsBySB := make(map[int64]map[int]Slot, len(activeSBIDs))
	for _, sr := range slotRows {
		eps := episodesBySeason[sr.SeasonID]
		if eps == nil {
			eps = make(map[int]int64)
			episodesBySeason[sr.SeasonID] = eps
		}
		eps[int(sr.Number)] = sr.ID
		if sr.BindingID != nil && sr.SeasonBindingID != nil {
			slots := slotsBySB[*sr.SeasonBindingID]
			if slots == nil {
				slots = make(map[int]Slot)
				slotsBySB[*sr.SeasonBindingID] = slots
			}
			slots[int(sr.Number)] = slotFromBinding(*sr.BindingID, sr.BindingFileSetID, sr.BindingRef, sr.BindingTitle, sr.BindingStatus)
		}
	}

	occupiedBySeason := make(map[int64][]dao.ListSeasonOccupiedSourcesBySeasonsRow, len(seasonIDs))
	for _, o := range occupiedRows {
		occupiedBySeason[o.SeasonID] = append(occupiedBySeason[o.SeasonID], o)
	}

	for _, row := range rows {
		sb := row.SeasonBinding
		rule, err := formRule(sb)
		if err != nil {
			return nil, err
		}
		items := itemsBySB[sb.ID]
		if len(items) == 0 {
			continue
		}
		baseEps := episodesBySeason[sb.SeasonID]
		episodes := make(map[int]Episode, len(baseEps))
		sbSlots := slotsBySB[sb.ID]
		for num, epID := range baseEps {
			ep := Episode{ID: epID}
			if slot, ok := sbSlots[num]; ok {
				sCopy := slot
				ep.Slot = &sCopy
			}
			episodes[num] = ep
		}
		adapter := *row.Adapter
		for _, o := range occupiedBySeason[sb.SeasonID] {
			if o.Adapter != adapter {
				continue
			}
			if o.SeasonBindingID != nil && *o.SeasonBindingID == sb.ID {
				continue
			}
			ep := episodes[int(o.Number)]
			if ep.Occupied == nil {
				ep.Occupied = make(map[string]bool)
			}
			ep.Occupied[source.CanonicalRef(o.Ref)] = true
			episodes[int(o.Number)] = ep
		}
		res := Derive(collectionEntries(storedCollection(row.NumberedByRule, items), rule), formMapping(sb), episodes)
		var pending int32
		for _, it := range res.Items {
			if it.Status == StatusCreate || it.Status == StatusReplace {
				pending++
			}
		}
		pendingByID[sb.ID] = pending
	}
	return pendingByID, nil
}

// SetFollow 开关追更（只有合集的季绑定有），不删绑定、不拿租约；打开时随即在后台补建一次（正在补建时不另起一轮）。
// 不存在时 404，文件夹的季绑定 400。返回详情。
func (s *Service) SetFollow(ctx context.Context, id int64, follow bool) (Detail, error) {
	if _, err := s.getCollection(ctx, id); err != nil {
		return Detail{}, err
	}
	n, err := s.q.SetSeasonBindingFollow(ctx, dao.SetSeasonBindingFollowParams{ID: id, Follow: follow})
	if err != nil {
		return Detail{}, fmt.Errorf("set follow of season binding %d: %w", id, err)
	}
	if n == 0 {
		return Detail{}, errSeasonBindingNotFound
	}
	if follow {
		s.startBackfill(ctx, id, nil)
	}
	return s.Get(ctx, id)
}

// Backfill 立即补建，按种类分派：合集在后台补建（正在补建时 409"正在补建"，不排第二次），返回时补建刚开始；
// 文件夹当场补建完（见 backfillFolder）。都返回详情。不存在时 404。
func (s *Service) Backfill(ctx context.Context, id int64) (Detail, error) {
	row, err := s.getSeasonBinding(ctx, id, errSeasonBindingNotFound)
	if err != nil {
		return Detail{}, err
	}
	switch row.SeasonBinding.Kind {
	case KindCollection:
		err = s.trigger(ctx, id, nil)
	case KindFolder:
		err = s.backfillFolder(ctx, row.SeasonBinding)
	default:
		err = fmt.Errorf("season binding %d: unknown kind %q", id, row.SeasonBinding.Kind)
	}
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, id)
}

// OffsetUpdateMode 季绑定批量改偏移的模式。
type OffsetUpdateMode string

const (
	OffsetModeSet   OffsetUpdateMode = "set"
	OffsetModeDelta OffsetUpdateMode = "delta"
)

// OffsetUpdate 季绑定批量修改偏移的参数。
type OffsetUpdate struct {
	Mode          OffsetUpdateMode // OffsetModeSet | OffsetModeDelta
	ValueMs       int32            // 目标偏移或增量（毫秒）
	UpdateDefault bool             // 是否同步更新季绑定的 defaultOffset
	ApplyToSlots  bool             // 是否应用到全部已建槽位绑定
}

// UpdateOffset 批量调整季绑定的默认偏移与全部已建槽位绑定偏移（单事务，任一槽位叠加越界则整体拒绝返回 400）。
func (s *Service) UpdateOffset(ctx context.Context, id int64, p OffsetUpdate) (Detail, error) {
	if !danmaku.ValidOffsetMs(p.ValueMs) {
		return Detail{}, apierr.ErrBadRequest.WithMessage("偏移须在正负一天以内")
	}
	row, err := s.getSeasonBinding(ctx, id, errSeasonBindingNotFound)
	if err != nil {
		return Detail{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sb, err := lockSeasonBinding(ctx, q, row.SeasonBinding.SeasonID, id)
		if err != nil {
			return err
		}
		nextDefaultMs := sb.DefaultOffsetMs
		if p.UpdateDefault {
			if p.Mode == OffsetModeDelta {
				next, ok := danmaku.AddOffsetMs(sb.DefaultOffsetMs, p.ValueMs)
				if !ok {
					return apierr.ErrBadRequest.WithMessage("默认偏移超出正负一天范围")
				}
				nextDefaultMs = next
			} else {
				nextDefaultMs = p.ValueMs
			}
		}
		if p.ApplyToSlots {
			if p.Mode == OffsetModeDelta {
				if err := s.bindings.DeltaSeasonBindingSlotOffsetsInTx(ctx, tx, id, p.ValueMs); err != nil {
					return err
				}
			} else {
				if err := s.bindings.SetSeasonBindingSlotOffsetsInTx(ctx, tx, id, p.ValueMs); err != nil {
					return err
				}
			}
		}
		if p.UpdateDefault {
			if err := q.SetSeasonBindingDefaultOffset(ctx, dao.SetSeasonBindingDefaultOffsetParams{
				ID:              id,
				DefaultOffsetMs: nextDefaultMs,
			}); err != nil {
				return fmt.Errorf("set default offset of season binding %d: %w", id, err)
			}
		}
		return nil
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, id)
}

// Delete 删除季绑定，两种一样，不拿租约：一个事务里先锁住季和它（lockSeasonBinding；进行中的补建写入事务先提交，
// 之后补建再也锁不到它，随即结束），若为文件夹季绑定先收集条目的 file_set_id，再删掉季绑定（建出的绑定、子表、条目随外键级联删除），
// 最后由 binding.Service.DeleteFileSetsInTx 显式回收 file_sets。
// 不存在时返回 404（删除前季被删除也是）。
func (s *Service) Delete(ctx context.Context, id int64) error {
	row, err := s.getSeasonBinding(ctx, id, errSeasonBindingNotFound)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		locked, err := lockSeasonBinding(ctx, q, row.SeasonBinding.SeasonID, id)
		if err != nil {
			return err
		}
		var fileSetIDs []int64
		if locked.Kind == KindFolder {
			fileSetIDs, err = q.ListFolderEntryFileSetIDs(ctx, id)
			if err != nil {
				return fmt.Errorf("list file sets of season binding %d: %w", id, err)
			}
		}
		if err := q.DeleteSeasonBinding(ctx, id); err != nil {
			return fmt.Errorf("delete season binding %d: %w", id, err)
		}
		return s.bindings.DeleteFileSetsInTx(ctx, tx, fileSetIDs)
	})
}
