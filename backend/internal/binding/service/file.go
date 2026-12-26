package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/kzw200015/danfuse/backend/internal/locks"

	"github.com/jackc/pgx/v5"

	"github.com/kzw200015/gokit/database"
	"github.com/kzw200015/gokit/httpx/apierr"

	"github.com/kzw200015/danfuse/backend/internal/binding/dao"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
)

var (
	errNotFileBinding = apierr.ErrBadRequest.WithMessage("这个绑定不是用弹幕文件建的")
	errEmptyFileSet   = errors.New("file set must contain at least one file")
)

// FilesAdded 追加文件的结果。
type FilesAdded struct {
	Binding View  `json:"binding"`
	Files   int   `json:"files"`   // 新加入的份数
	Skipped int   `json:"skipped"` // 绑定里已有、跳过的份数（按内容判断）
	Added   int64 `json:"added"`   // 新增的弹幕条数
}

// FileView 绑定里的一份弹幕文件，不含内容。
type FileView struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int32  `json:"size"` // 字节
	// UploadedAt 加入文件集的时间；季绑定文件夹条目建出的文件集不记加入时间，为 null
	UploadedAt *time.Time `json:"uploadedAt"`
}

// FileAPIError 把 *danmakufile.Error 转成管理 API 的 422 错误，提示用 Message，底层原因只进日志。
func FileAPIError(err error) error {
	if fileErr, ok := errors.AsType[*danmakufile.Error](err); ok {
		return apierr.ErrUnprocessable.WithMessage(fileErr.Message).Wrap(fileErr.Err)
	}
	return err
}

// CreateFromFiles 用一组弹幕文件给一集创建绑定：一次上传的几份文件合起来是一个弹幕源。
// 先解析（有一份认不出就不创建），再在一个事务里持结构共享锁并确认这一集存在、创建文件集、建出绑定并写入弹幕。
// 标题取第一份文件的文件名（去掉扩展名）。同一集可以有多个用弹幕文件建的绑定，不查重。
func (s *Service) CreateFromFiles(ctx context.Context, episodeID int64, files []danmakufile.File) (View, error) {
	if len(files) == 0 {
		return View{}, apierr.ErrBadRequest.WithMessage("请选择要上传的文件")
	}
	parsed, err := danmakufile.ParseAll(files)
	if err != nil {
		return View{}, FileAPIError(err)
	}
	var (
		bindingID int64
		newFiles  int
		added     int64
		view      View
	)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.AdvisoryLock(ctx, tx, database.LockShared, database.NewLockKey(locks.LockStructure)); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		if err := ensureEpisodeExists(ctx, q, episodeID, errEpisodeNotFound); err != nil {
			return err
		}
		uploadedAt := time.Now()
		fileSetID, inserted, err := createFileSet(ctx, q, parsed, &uploadedAt)
		if err != nil {
			return err
		}
		newFiles = len(inserted)
		bindingID, added, err = insertFileBinding(ctx, q, fileInsertParams{
			EpisodeID: episodeID,
			Title:     danmakufile.Title(parsed[0].Name),
			FileSetID: fileSetID,
		}, mergeParsedDanmaku(inserted))
		if err != nil {
			return err
		}
		view, err = s.viewWith(ctx, q, bindingID)
		return err
	})
	if err != nil {
		return View{}, err
	}
	s.logFiles(ctx, "danmaku files added", bindingID, newFiles, added)
	return view, nil
}

type fileInsertParams struct {
	EpisodeID       int64
	Title           string
	OffsetMs        int32
	SeasonBindingID *int64
	FileSetID       int64
}

// insertFileBinding 在调用方已持结构锁并确认集存在的写入事务里插入文件绑定主表、子表并写入弹幕（CreateFromFiles 与 CreateFileSlotInTx 共用）。
func insertFileBinding(ctx context.Context, q *dao.Queries, p fileInsertParams, items []danmaku.Danmaku) (int64, int64, error) {
	id, err := q.InsertFileBinding(ctx, dao.InsertFileBindingParams{
		EpisodeID:       p.EpisodeID,
		Title:           p.Title,
		OffsetMs:        p.OffsetMs,
		SeasonBindingID: p.SeasonBindingID,
	})
	if err != nil {
		return 0, 0, fmt.Errorf("insert file binding of episode %d: %w", p.EpisodeID, err)
	}
	if err := q.InsertBindingFileSource(ctx, dao.InsertBindingFileSourceParams{
		BindingID: id,
		FileSetID: p.FileSetID,
	}); err != nil {
		return 0, 0, fmt.Errorf("insert binding file source of binding %d: %w", id, err)
	}
	_, added, err := writeDanmaku(ctx, q, id, items, false)
	if err != nil {
		return 0, 0, err
	}
	return id, added, nil
}

// AppendFiles 追加文件：往用弹幕文件建的绑定里再加入弹幕文件，只增不删。
// 绑定里已有内容相同的文件时跳过它，全部跳过时什么都不改（Files 为 0）。弹幕按主键去重。
// 季绑定建出的文件绑定不能追加（409）。
func (s *Service) AppendFiles(ctx context.Context, id int64, files []danmakufile.File) (FilesAdded, error) {
	if len(files) == 0 {
		return FilesAdded{}, apierr.ErrBadRequest.WithMessage("请选择要上传的文件")
	}
	b, fileSetID, err := s.getFileBinding(ctx, id)
	if err != nil {
		return FilesAdded{}, err
	}
	if err := checkNotBuilt(ctx, s.q, b.Binding.ID, b.Binding.SeasonBindingID); err != nil {
		return FilesAdded{}, err
	}
	parsed, err := danmakufile.ParseAll(files)
	if err != nil {
		return FilesAdded{}, FileAPIError(err)
	}
	var (
		newFiles int
		added    int64
		view     View
	)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := lockBinding(ctx, tx, q, id); err != nil {
			return err
		}
		uploadedAt := time.Now()
		inserted, err := addFilesToSet(ctx, q, fileSetID, parsed, &uploadedAt)
		if err != nil {
			return err
		}
		newFiles = len(inserted)
		if newFiles > 0 {
			if _, added, err = writeDanmaku(ctx, q, id, mergeParsedDanmaku(inserted), false); err != nil {
				return err
			}
		}
		view, err = s.viewWith(ctx, q, id)
		return err
	})
	if err != nil {
		return FilesAdded{}, err
	}
	s.logFiles(ctx, "danmaku files added", id, newFiles, added)
	return FilesAdded{Binding: view, Files: newFiles, Skipped: len(files) - newFiles, Added: added}, nil
}

// createFileSet 在写入事务里创建一个新文件集并插入所有文件，返回 file_set_id 和实际写入的文件列表。
func createFileSet(ctx context.Context, q *dao.Queries, files []danmakufile.ParsedFile, uploadedAt *time.Time) (int64, []danmakufile.ParsedFile, error) {
	if len(files) == 0 {
		return 0, nil, errEmptyFileSet
	}
	fileSetID, err := q.InsertFileSet(ctx)
	if err != nil {
		return 0, nil, fmt.Errorf("insert file set: %w", err)
	}
	inserted, err := addFilesToSet(ctx, q, fileSetID, files, uploadedAt)
	if err != nil {
		return 0, nil, err
	}
	return fileSetID, inserted, nil
}

// addFilesToSet 往已有文件集里加入解析好的文件（同文件集按 sha256 去重），返回本次实际新插入的文件。
func addFilesToSet(ctx context.Context, q *dao.Queries, fileSetID int64, files []danmakufile.ParsedFile, uploadedAt *time.Time) ([]danmakufile.ParsedFile, error) {
	inserted := make([]danmakufile.ParsedFile, 0, len(files))
	for _, f := range files {
		n, err := q.InsertFileSetFile(ctx, dao.InsertFileSetFileParams{
			FileSetID:  fileSetID,
			Name:       f.Name,
			Sha256:     f.Sum[:],
			Size:       int32(len(f.Data)),
			Content:    f.Data,
			UploadedAt: uploadedAt,
		})
		if err != nil {
			return nil, fmt.Errorf("insert file %q into file set %d: %w", f.Name, fileSetID, err)
		}
		if n > 0 {
			inserted = append(inserted, f)
		}
	}
	return inserted, nil
}

// mergeParsedDanmaku 合并多份已解析文件的弹幕；单份文件零拷贝直接返回。
func mergeParsedDanmaku(files []danmakufile.ParsedFile) []danmaku.Danmaku {
	switch len(files) {
	case 0:
		return nil
	case 1:
		return files[0].Danmaku
	}
	total := 0
	for _, f := range files {
		total += len(f.Danmaku)
	}
	items := make([]danmaku.Danmaku, 0, total)
	for _, f := range files {
		items = append(items, f.Danmaku...)
	}
	return items
}

// Reparse 重新解析：按绑定关联的 file_set 里的全部弹幕文件重新解析，在一个事务里替换现有弹幕。
// 无论是单集手动上传还是季绑定建出的槽位，均统一通过 file_set_id 读取。
// 文件逐份读出、解析、写入，不一次读进全部文件。有一份解析不了时返回 422，什么都不改。
func (s *Service) Reparse(ctx context.Context, id int64) (View, error) {
	var (
		added int64
		files int
		view  View
	)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := lockBindingWithSource(ctx, tx, q, id)
		if err != nil {
			return err
		}
		fileSetID, err := requireFileSetID(row)
		if err != nil {
			return err
		}
		list, err := q.ListFileSetFiles(ctx, fileSetID)
		if err != nil {
			return fmt.Errorf("list files of file set %d: %w", fileSetID, err)
		}
		files, added, err = reparseFileSetInTx(ctx, q, id, list)
		if err != nil {
			return err
		}
		view, err = s.viewWith(ctx, q, id)
		return err
	})
	if err != nil {
		return View{}, err
	}
	s.logFiles(ctx, "danmaku files reparsed", id, files, added)
	return view, nil
}

// DeleteFile 从独立文件绑定的文件集中删除单份弹幕文件，并在同一事务内按剩余文件重新解析替换现有弹幕。
// 季绑定建出的文件绑定禁止删除（409）；仅剩最后 1 份文件时拒绝删除（409），确保文件集至少保留 1 份文件。
func (s *Service) DeleteFile(ctx context.Context, bindingID, fileID int64) (View, error) {
	var (
		files int
		added int64
		view  View
	)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := lockBindingWithSource(ctx, tx, q, bindingID)
		if err != nil {
			return err
		}
		fileSetID, err := requireFileSetID(row)
		if err != nil {
			return err
		}
		if err := checkNotBuilt(ctx, q, row.ID, row.SeasonBindingID); err != nil {
			return err
		}
		list, err := q.ListFileSetFiles(ctx, fileSetID)
		if err != nil {
			return fmt.Errorf("list files of file set %d: %w", fileSetID, err)
		}
		idx := slices.IndexFunc(list, func(f dao.ListFileSetFilesRow) bool { return f.ID == fileID })
		if idx < 0 {
			return apierr.ErrNotFound.WithMessage("弹幕文件不存在")
		}
		if len(list) <= 1 {
			return apierr.ErrConflict.WithMessage("至少保留一份弹幕文件；要移除请直接删除绑定")
		}
		if err := q.DeleteFileSetFile(ctx, dao.DeleteFileSetFileParams{FileSetID: fileSetID, ID: fileID}); err != nil {
			return fmt.Errorf("delete file %d from file set %d: %w", fileID, fileSetID, err)
		}
		files, added, err = reparseFileSetInTx(ctx, q, bindingID, slices.Delete(list, idx, idx+1))
		if err != nil {
			return err
		}
		view, err = s.viewWith(ctx, q, bindingID)
		return err
	})
	if err != nil {
		return View{}, err
	}
	s.logFiles(ctx, "danmaku file deleted and reparsed", bindingID, files, added)
	return view, nil
}

func requireFileSetID(row dao.GetBindingWithSourceRow) (int64, error) {
	if row.Kind != KindFile {
		return 0, errNotFileBinding
	}
	if row.FileSetID == nil {
		return 0, fmt.Errorf("file binding %d missing file_set_id", row.ID)
	}
	return *row.FileSetID, nil
}

func reparseFileSetInTx(ctx context.Context, q *dao.Queries, bindingID int64, list []dao.ListFileSetFilesRow) (files int, added int64, err error) {
	if err := q.DeleteDanmaku(ctx, bindingID); err != nil {
		return 0, 0, fmt.Errorf("delete danmaku of binding %d: %w", bindingID, err)
	}
	var latest int32
	for _, f := range list {
		content, err := q.GetFileSetFileContent(ctx, f.ID)
		if err != nil {
			return 0, 0, fmt.Errorf("get file %d of binding %d: %w", f.ID, bindingID, err)
		}
		items, err := danmakufile.Parse(f.Name, content)
		if err != nil {
			return 0, 0, FileAPIError(err)
		}
		n, err := insertDanmaku(ctx, q, bindingID, items)
		if err != nil {
			return 0, 0, err
		}
		added += n
		latest = max(latest, latestTime(items))
	}
	if _, err := recordDanmaku(ctx, q, bindingID, true, added, latest); err != nil {
		return 0, 0, err
	}
	return len(list), added, nil
}

// ListFiles 绑定关联文件集里的弹幕文件，按加入的顺序排列。
func (s *Service) ListFiles(ctx context.Context, id int64) ([]FileView, error) {
	_, fileSetID, err := s.getFileBinding(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListFileSetFiles(ctx, fileSetID)
	if err != nil {
		return nil, fmt.Errorf("list files of file set %d: %w", fileSetID, err)
	}
	views := make([]FileView, len(rows))
	for i, r := range rows {
		views[i] = FileView{ID: r.ID, Name: r.Name, Size: r.Size, UploadedAt: r.UploadedAt}
	}
	return views, nil
}

// getFileBinding 取出用弹幕文件建的绑定及其 file_set_id：不存在时 404，是远端绑定时 400。kind 建出后不变，在事务之外确认即可。
func (s *Service) getFileBinding(ctx context.Context, id int64) (dao.GetBindingRow, int64, error) {
	b, err := s.getBinding(ctx, id)
	if err != nil {
		return dao.GetBindingRow{}, 0, err
	}
	if b.Binding.Kind != KindFile {
		return dao.GetBindingRow{}, 0, errNotFileBinding
	}
	if b.FileSetID == nil {
		return dao.GetBindingRow{}, 0, fmt.Errorf("binding %d: file binding has no file_set_id", id)
	}
	return b, *b.FileSetID, nil
}

// logFiles 加入、重新解析弹幕文件之后记一条 info 日志。
func (s *Service) logFiles(ctx context.Context, msg string, bindingID int64, files int, added int64) {
	s.logger.LogAttrs(ctx, slog.LevelInfo, msg,
		slog.Int64("binding_id", bindingID), slog.Int("files", files), slog.Int64("added", added))
}
