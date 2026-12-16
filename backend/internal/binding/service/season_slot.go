package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// MaxOffsetSeconds 偏移允许的最大绝对值（正负一天，秒）。
const MaxOffsetSeconds = 86400

// 供季绑定与目录领域调用的事务内方法：文件集（file_sets / file_set_files）的创建与回收，
// 以及季绑定在各集槽位上的写/删（一个季绑定在一集上至多建出一个绑定，唯一约束 (season_binding_id, episode_id)）。
// 调用方自己开事务，先锁住上层行（季、季绑定）；这里先锁集，再写绑定。

var (
	// ErrEpisodeGone CreateRemoteSlotInTx、CreateFileSlotInTx：要写入的集已被删除（例如拉取期间）。
	ErrEpisodeGone = errors.New("episode deleted")
	// ErrSourceBound CreateRemoteSlotInTx：集上已有同一个弹幕源的绑定（手动绑的、别的季绑定建的），什么都没写。
	ErrSourceBound = errors.New("source already bound")
)

// RemoteSlot 合集的季绑定在一集上建出的远端绑定：弹幕源，以及在事务之外拉取的结果。
type RemoteSlot struct {
	SeasonBindingID, EpisodeID int64
	Adapter                    string
	Ref                        []byte
	Offset                     float64
	Fetched                    source.Fetched
	CreatedAt                  time.Time // 建出时间，也是拉取时间；定时拉取按它算窗口
}

// FileSlot 文件夹的季绑定按一个条目在一集上建出的文件绑定，通过 FileSetID 关联条目的文件集。
type FileSlot struct {
	SeasonBindingID, EpisodeID, FileSetID int64
	Title                                 string            // 条目名称
	Offset                                float64           // 初始偏移，继承自季绑定的默认偏移
	Danmaku                               []danmaku.Danmaku // 条目的各份文件经 danmakufile.Parse 解析、合并后的弹幕
}

// CreateFileSetInTx 在调用方事务内创建一个文件集并写入文件；files 为空时返回错误。
// file_sets.created_at 由 Go time.Now() 传入。
func (s *Service) CreateFileSetInTx(ctx context.Context, tx pgx.Tx, files []danmakufile.ParsedFile, uploadedAt *time.Time) (int64, error) {
	fileSetID, _, err := createFileSet(ctx, s.q.WithTx(tx), files, uploadedAt)
	return fileSetID, err
}

// DeleteFileSetsInTx 在调用方事务内批量删除文件集；fileSetIDs 为空时直接返回 nil。
// 存在仍被 binding_file_sources / season_binding_folder_entries 引用的 file_set 时受 ON DELETE RESTRICT 拦截。
func (s *Service) DeleteFileSetsInTx(ctx context.Context, tx pgx.Tx, fileSetIDs []int64) error {
	if len(fileSetIDs) == 0 {
		return nil
	}
	if err := s.q.WithTx(tx).DeleteFileSets(ctx, fileSetIDs); err != nil {
		return fmt.Errorf("delete file sets %v: %w", fileSetIDs, err)
	}
	return nil
}

// CreateRemoteSlotInTx 在季绑定的写入事务里建出一个远端绑定：锁住集（已被删除时返回 ErrEpisodeGone），
// 两步插入 bindings + binding_remotes（撞上同源唯一约束时立刻删除主表行并返回 ErrSourceBound），写入弹幕。
// 这一集的槽位要先空出来（替换时先 DeleteSlotsInTx），撞上槽位约束是程序错误。提交之后调用 LogFetched。
func (s *Service) CreateRemoteSlotInTx(ctx context.Context, tx pgx.Tx, b RemoteSlot) (Saved, error) {
	return insertRemoteBinding(ctx, s.q.WithTx(tx), remoteInsertParams{
		EpisodeID:       b.EpisodeID,
		Adapter:         b.Adapter,
		Ref:             b.Ref,
		Offset:          b.Offset,
		SeasonBindingID: &b.SeasonBindingID,
		CreatedAt:       b.CreatedAt,
	}, b.Fetched, ErrEpisodeGone)
}

// CreateFileSlotInTx 在季绑定的写入事务里按一个文件集建出文件绑定：锁住集（已被删除时返回 ErrEpisodeGone），
// 插入带季绑定的文件绑定并关联 FileSetID，写入弹幕（按主键去重）。
// 同一集上已有别的绑定时照常建。这一集的槽位要先空出来，撞上槽位约束是程序错误。
func (s *Service) CreateFileSlotInTx(ctx context.Context, tx pgx.Tx, b FileSlot) error {
	q := s.q.WithTx(tx)
	if err := lockEpisode(ctx, q, b.EpisodeID, ErrEpisodeGone); err != nil {
		return err
	}
	_, _, err := insertFileBinding(ctx, q, fileInsertParams{
		EpisodeID:       b.EpisodeID,
		Title:           b.Title,
		Offset:          b.Offset,
		SeasonBindingID: &b.SeasonBindingID,
		FileSetID:       b.FileSetID,
	}, b.Danmaku)
	return err
}

// SetSeasonBindingSlotOffsetsInTx 在调用方已锁季与季绑定的事务内，将该季绑定全部槽位绑定偏移统一设为 offset。
func (s *Service) SetSeasonBindingSlotOffsetsInTx(ctx context.Context, tx pgx.Tx, seasonBindingID int64, offset float64) error {
	q := s.q.WithTx(tx)
	if _, err := q.LockSeasonBindingSlotBindings(ctx, &seasonBindingID); err != nil {
		return fmt.Errorf("lock slot bindings of season binding %d: %w", seasonBindingID, err)
	}
	if err := q.SetSeasonBindingSlotOffsets(ctx, dao.SetSeasonBindingSlotOffsetsParams{
		SeasonBindingID: seasonBindingID,
		BindingOffset:   roundOffset(offset),
	}); err != nil {
		return fmt.Errorf("set slot offsets of season binding %d: %w", seasonBindingID, err)
	}
	return nil
}

// DeltaSeasonBindingSlotOffsetsInTx 在调用方已锁季与季绑定的事务内，将该季绑定全部槽位绑定偏移统一叠加 delta；
// 只要任一槽位叠加后超出 [-MaxOffsetSeconds, MaxOffsetSeconds]，立即拒绝并返回 400。
func (s *Service) DeltaSeasonBindingSlotOffsetsInTx(ctx context.Context, tx pgx.Tx, seasonBindingID int64, delta float64) error {
	q := s.q.WithTx(tx)
	rows, err := q.LockSeasonBindingSlotBindings(ctx, &seasonBindingID)
	if err != nil {
		return fmt.Errorf("lock slot bindings of season binding %d: %w", seasonBindingID, err)
	}
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, len(rows))
	offsets := make([]float64, len(rows))
	for i, r := range rows {
		next := roundOffset(r.Offset + delta)
		if math.IsNaN(next) || math.IsInf(next, 0) || next < -MaxOffsetSeconds || next > MaxOffsetSeconds {
			return errOffsetOutOfRange
		}
		ids[i] = r.ID
		offsets[i] = next
	}
	if err := q.UpdateSlotOffsetsBatch(ctx, dao.UpdateSlotOffsetsBatchParams{
		Ids:     ids,
		Offsets: offsets,
	}); err != nil {
		return fmt.Errorf("delta slot offsets of season binding %d: %w", seasonBindingID, err)
	}
	return nil
}

func roundOffset(v float64) float64 {
	r := math.Round(v*1000) / 1000
	if r == 0 {
		return 0 // 避免 -0
	}
	return r
}

// DeleteSlotsInTx 在季绑定的写入事务里删掉它在这些集上的槽位（建出的绑定，弹幕与子表行随之级联删除）：
// 先锁住这些集（随后可能在同一集上建出新的绑定，期间删不掉这一集），再删绑定。
// 已被删除的集、没有槽位的集跳过。
func (s *Service) DeleteSlotsInTx(ctx context.Context, tx pgx.Tx, seasonBindingID int64, episodeIDs []int64) error {
	q := s.q.WithTx(tx)
	if _, err := q.LockEpisodes(ctx, episodeIDs); err != nil {
		return fmt.Errorf("lock episodes of season binding %d: %w", seasonBindingID, err)
	}
	err := q.DeleteSlots(ctx, dao.DeleteSlotsParams{SeasonBindingID: seasonBindingID, EpisodeIds: episodeIDs})
	if err != nil {
		return fmt.Errorf("delete slots of season binding %d: %w", seasonBindingID, err)
	}
	return nil
}
