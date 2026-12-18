package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/danmakufile"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
)

var errNotFolder = apierr.ErrBadRequest.WithMessage("这不是文件夹的季绑定")

// 文件夹的季绑定：条目和条目的文件存在库里，四种写入（创建、保存表单、换文件夹、立即补建）都在一个事务里当场完成：
// 锁季、锁季绑定（FOR UPDATE，与另一次写入排队，不拿租约），写表单，派生，删掉要删的槽位，再按条目建出文件绑定。
// 有上传的文件时，先在事务之外分成条目、逐份解析，有一份失败就整次 422，什么都不保存。

// FolderForm 文件夹的表单里条目以外的部分：集号对应、集号规则。
type FolderForm struct {
	Mapping seasonbinding.Mapping
	Rule    seasonbinding.EpisodeRule
}

// PickedFolder 预览时选的文件夹：文件夹名，与各条目的名称和文件哈希（代替文件本身）。
type PickedFolder struct {
	Folder  string
	Entries []EntryHashes
}

// EntryHashes 文件夹里的一个条目：名称（不带文件夹名）与各份文件内容的 SHA-256。
type EntryHashes struct {
	Label   string
	SHA256s [][sha256.Size]byte
}

// CreateFolder 用上传的文件夹创建文件夹的季绑定：标题为文件夹名，保存全部条目（对不上的也保存）和条目的文件，
// 对到集的条目当场建出文件绑定，返回详情。files 的 Name 是以文件夹名开头的相对路径。
// 季不存在为 404，保存前被删除为 404"这一季已被删除"；文件夹的结构不对为 400，有一份文件解析失败为 422。
func (s *Service) CreateFolder(ctx context.Context, seasonID int64, files []danmakufile.File, f FolderForm) (Detail, error) {
	if err := s.checkSeason(ctx, seasonID); err != nil {
		return Detail{}, err
	}
	upload, err := readFolder(files)
	if err != nil {
		return Detail{}, err
	}
	var (
		id  int64
		res folderResult
	)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := lockSeason(ctx, q, seasonID, errSeasonDeleted); err != nil {
			return err
		}
		sb, err := q.InsertFolderSeasonBinding(ctx, dao.InsertFolderSeasonBindingParams{
			SeasonID:        seasonID,
			Title:           upload.name,
			MappingFrom:     int32(f.Mapping.From),
			MappingTo:       int32(f.Mapping.To),
			EpisodePatterns: f.Rule.Patterns(),
		})
		if err != nil {
			return fmt.Errorf("insert folder season binding of season %d: %w", seasonID, err)
		}
		id = sb.ID

		entries := make([]formEntry, len(upload.entries))
		for i, e := range upload.entries {
			entries[i] = formEntry{label: e.label}
		}
		episodes, err := episodeSlots(ctx, q, seasonID, nil, "")
		if err != nil {
			return err
		}
		r := Derive(folderEntries(sb.Title, entries, f.Rule), f.Mapping, episodes)
		entries, err = writeEntries(ctx, tx, q, s.bindings, sb.ID, nil, entries, upload.entries)
		if err != nil {
			return err
		}
		res, err = s.writeFolderSlots(ctx, tx, sb.ID, sb.DefaultOffsetMs, entries, r, upload.entries, nil)
		return err
	})
	if err != nil {
		return Detail{}, err
	}
	s.logFolder(ctx, "folder season binding created", id, res)
	return s.Get(ctx, id)
}

// SaveFolder 保存文件夹的季绑定的表单，当场完成，返回详情：files 为空时不换文件夹，只改集号规则、集号对应；
// 不为空时换文件夹，标题改为新的文件夹名，名称和文件哈希都没变的条目沿用（建出的绑定和偏移不动），其余的删掉重建。
// 派生之后删掉没有条目的槽位，替换、新建槽位。每次保存都走这一套，不比较表单改没改。
// 不存在时 404（保存前季或季绑定被删除也是），合集的季绑定 400；文件夹的结构不对为 400，有一份文件解析失败为 422。
func (s *Service) SaveFolder(ctx context.Context, id int64, files []danmakufile.File, f FolderForm) (Detail, error) {
	row, err := s.getFolder(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	sb := row.SeasonBinding
	var upload *uploadedFolder
	if len(files) > 0 {
		u, err := readFolder(files)
		if err != nil {
			return Detail{}, err
		}
		upload = &u
	}
	var res folderResult
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		locked, err := lockSeasonBinding(ctx, q, sb.SeasonID, id)
		if err != nil {
			return err
		}
		title := locked.Title
		if upload != nil {
			title = upload.name
		}
		saved, err := q.UpdateFolderSeasonBinding(ctx, dao.UpdateFolderSeasonBindingParams{
			ID:              id,
			Title:           title,
			MappingFrom:     int32(f.Mapping.From),
			MappingTo:       int32(f.Mapping.To),
			EpisodePatterns: f.Rule.Patterns(),
		})
		if err != nil {
			return fmt.Errorf("update folder season binding %d: %w", id, err)
		}
		res, err = s.applyFolder(ctx, tx, saved, upload, true)
		return err
	})
	if err != nil {
		return Detail{}, err
	}
	s.logFolder(ctx, "folder season binding saved", id, res)
	return s.Get(ctx, id)
}

// backfillFolder 文件夹的立即补建：在一个事务里按保存的表单派生，替换、新建槽位，不删除没有条目的槽位（补建从不删除，见 docs/architecture/season-binding.md 的"写入"）。
func (s *Service) backfillFolder(ctx context.Context, sb dao.SeasonBinding) error {
	var res folderResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := lockSeasonBinding(ctx, s.q.WithTx(tx), sb.SeasonID, sb.ID)
		if err != nil {
			return err
		}
		res, err = s.applyFolder(ctx, tx, locked, nil, false)
		return err
	})
	if err != nil {
		return err
	}
	s.logFolder(ctx, "folder season binding backfilled", sb.ID, res)
	return nil
}

// PreviewNewFolder 预览新建文件夹的季绑定：标题为这次的文件夹名，条目都是新的。不保存任何东西；季不存在为 404。
func (s *Service) PreviewNewFolder(ctx context.Context, seasonID int64, p PickedFolder, f FolderForm) (Preview, error) {
	if err := s.checkSeason(ctx, seasonID); err != nil {
		return Preview{}, err
	}
	entries := make([]formEntry, len(p.Entries))
	for i, e := range p.Entries {
		entries[i] = formEntry{label: e.Label}
	}
	episodes, err := episodeSlots(ctx, s.q, seasonID, nil, "")
	if err != nil {
		return Preview{}, err
	}
	return folderPreview(p.Folder, Derive(folderEntries(p.Folder, entries, f.Rule), f.Mapping, episodes), false), nil
}

// PreviewFolderEdit 预览保存文件夹的季绑定：p 为 nil 时不换文件夹，按保存的条目和标题算；否则按新的文件夹名，
// 新条目按名称和文件哈希对上保存的条目。removed 是保存后删除的槽位。不保存任何东西；不存在时 404，合集的季绑定 400。
func (s *Service) PreviewFolderEdit(ctx context.Context, id int64, p *PickedFolder, f FolderForm) (Preview, error) {
	row, err := s.getFolder(ctx, id)
	if err != nil {
		return Preview{}, err
	}
	sb := row.SeasonBinding
	title := sb.Title
	entries, err := savedEntries(ctx, s.q, id)
	if err != nil {
		return Preview{}, err
	}
	if p != nil {
		title = p.Folder
		if entries, err = matchEntries(ctx, s.q, id, entries, p.Entries); err != nil {
			return Preview{}, err
		}
	}
	episodes, err := episodeSlots(ctx, s.q, sb.SeasonID, &id, "")
	if err != nil {
		return Preview{}, err
	}
	return folderPreview(title, Derive(folderEntries(title, entries, f.Rule), f.Mapping, episodes), true), nil
}

// folderPreview 文件夹的预览只有一组，没有合集的字段；文件夹的条目都按集号规则编号。current 为编辑时，标出这一组是保存的。
func folderPreview(title string, r Result, current bool) Preview {
	c := newCandidate(r)
	c.Title, c.NumberedByRule, c.Current = title, true, current
	return Preview{Candidates: []Candidate{c}}
}

// getFolder 读文件夹的季绑定：不存在时 404，合集的季绑定 400（种类不符）。
func (s *Service) getFolder(ctx context.Context, id int64) (dao.GetSeasonBindingRow, error) {
	return s.getKind(ctx, id, KindFolder, errNotFolder)
}

// folderResult 一次写入建出、替换、删除的槽位数，记进日志。
type folderResult struct {
	created, replaced, removed int
}

func (s *Service) logFolder(ctx context.Context, msg string, id int64, r folderResult) {
	s.logger.LogAttrs(ctx, slog.LevelInfo, msg, slog.Int64("season_binding_id", id),
		slog.Int("created", r.created), slog.Int("replaced", r.replaced), slog.Int("removed", r.removed))
}

// applyFolder 在写入事务里按已有季绑定 sb 的表单（已写好、已锁住）落实 SaveFolder / backfillFolder：
//  1. 条目：upload 不为 nil（换文件夹）时为这次上传的，按名称和哈希对上保存的条目；否则为保存的条目。
//  2. 派生。
//  3. 先删槽位（DeleteSlotsInTx 先锁集）：被替换的，以及 deleteEmpty 时没有条目的。
//  4. 换文件夹时写条目（删没对上的并回收 file_set、沿用的改位置、新的建 file_set 并插入）；不换文件夹时读出需要建槽位的库内文件。
//  5. 替换、新建槽位（CreateFileSlotInTx）；集已被删除时跳过。
func (s *Service) applyFolder(ctx context.Context, tx pgx.Tx, sb dao.SeasonBinding, upload *uploadedFolder, deleteEmpty bool) (folderResult, error) {
	q := s.q.WithTx(tx)
	rule, err := formRule(sb)
	if err != nil {
		return folderResult{}, err
	}
	saved, err := savedEntries(ctx, q, sb.ID)
	if err != nil {
		return folderResult{}, err
	}
	entries := saved
	if upload != nil {
		if entries, err = matchEntries(ctx, q, sb.ID, saved, upload.hashes()); err != nil {
			return folderResult{}, err
		}
	}
	episodes, err := episodeSlots(ctx, q, sb.SeasonID, &sb.ID, "")
	if err != nil {
		return folderResult{}, err
	}
	r := Derive(folderEntries(sb.Title, entries, rule), formMapping(sb), episodes)

	var (
		slots   []int64 // 要删的槽位所在的集
		removed int
	)
	for _, it := range r.Items {
		if it.Status == StatusReplace {
			slots = append(slots, it.EpisodeID)
		}
	}
	if deleteEmpty {
		slots = append(slots, r.emptyEpisodeIDs()...)
		removed = len(r.Empty)
	}
	if len(slots) > 0 {
		if err := s.bindings.DeleteSlotsInTx(ctx, tx, sb.ID, slots); err != nil {
			return folderResult{}, err
		}
	}

	var (
		uploaded []uploadedEntry
		stored   map[int64][]dao.ListSeasonBindingEntryFilesRow
	)
	if upload != nil {
		if entries, err = writeEntries(ctx, tx, q, s.bindings, sb.ID, saved, entries, upload.entries); err != nil {
			return folderResult{}, err
		}
		uploaded = upload.entries
	} else {
		if stored, err = storedEntryFiles(ctx, q, entries, r); err != nil {
			return folderResult{}, err
		}
	}

	res, err := s.writeFolderSlots(ctx, tx, sb.ID, sb.DefaultOffsetMs, entries, r, uploaded, stored)
	res.removed = removed
	return res, err
}

// writeFolderSlots 按派生结果 r 为 StatusCreate / StatusReplace 的条目建出文件绑定槽位。
// uploaded 非 nil 时直接合并本次上传已解析的弹幕，否则从 stored 解析库内文件。
func (s *Service) writeFolderSlots(
	ctx context.Context,
	tx pgx.Tx,
	sbID int64,
	defaultOffsetMs int32,
	entries []formEntry,
	r Result,
	uploaded []uploadedEntry,
	stored map[int64][]dao.ListSeasonBindingEntryFilesRow,
) (folderResult, error) {
	var res folderResult
	for i, it := range r.Items {
		if it.Status != StatusCreate && it.Status != StatusReplace {
			continue
		}
		var (
			items []danmaku.Danmaku
			err   error
		)
		if uploaded != nil {
			for _, f := range uploaded[i].files {
				items = append(items, f.Danmaku...)
			}
		} else {
			items, err = parseStoredEntryFiles(stored[entries[i].fileSetID])
			if err != nil {
				return folderResult{}, err
			}
		}
		err = s.bindings.CreateFileSlotInTx(ctx, tx, bindingsvc.FileSlot{
			SeasonBindingID: sbID, EpisodeID: it.EpisodeID, FileSetID: entries[i].fileSetID, Title: entries[i].label, OffsetMs: defaultOffsetMs, Danmaku: items,
		})
		switch {
		case errors.Is(err, bindingsvc.ErrEpisodeGone):
			continue
		case err != nil:
			return folderResult{}, err
		case it.Status == StatusReplace:
			res.replaced++
		default:
			res.created++
		}
	}
	return res, nil
}

// formEntry 表单里的一个条目。保存的条目有 id 与 fileSetID；新建或换文件夹时没对上保存的条目这两者为 0，写条目时才创建 file_set 并插入。
type formEntry struct {
	id        int64
	fileSetID int64
	label     string // 条目名称，不带文件夹名
}

// source 条目作为弹幕源的身份（Entry.Source）：保存的条目为 fileSetSource(fileSetID)；换文件夹时没对上保存的条目的，
// 为临时身份 "new:<名称>"，不会与任何槽位相同。
func (e formEntry) source() string {
	if e.fileSetID == 0 {
		return "new:" + e.label
	}
	return fileSetSource(e.fileSetID)
}

func parseStoredEntryFiles(files []dao.ListSeasonBindingEntryFilesRow) ([]danmaku.Danmaku, error) {
	var items []danmaku.Danmaku
	for _, f := range files {
		parsed, err := danmakufile.Parse(f.Name, f.Content)
		if err != nil {
			return nil, bindingsvc.FileAPIError(err)
		}
		items = append(items, parsed...)
	}
	return items, nil
}

// storedEntryFiles 不换文件夹时，一条查询读出要新建、替换的槽位对应的条目文件，按文件集 ID 分组、按加入顺序排列。
func storedEntryFiles(ctx context.Context, q *dao.Queries, entries []formEntry, r Result) (map[int64][]dao.ListSeasonBindingEntryFilesRow, error) {
	var fileSetIDs []int64
	for i, it := range r.Items {
		if it.Status == StatusCreate || it.Status == StatusReplace {
			fileSetIDs = append(fileSetIDs, entries[i].fileSetID)
		}
	}
	if len(fileSetIDs) == 0 {
		return nil, nil
	}
	rows, err := q.ListSeasonBindingEntryFiles(ctx, fileSetIDs)
	if err != nil {
		return nil, fmt.Errorf("list files of file sets %v: %w", fileSetIDs, err)
	}
	files := make(map[int64][]dao.ListSeasonBindingEntryFilesRow, len(fileSetIDs))
	for _, f := range rows {
		files[f.FileSetID] = append(files[f.FileSetID], f)
	}
	return files, nil
}

// savedEntries 季绑定保存的条目，按位置排列。
func savedEntries(ctx context.Context, q *dao.Queries, id int64) ([]formEntry, error) {
	rows, err := q.ListSeasonBindingEntries(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list entries of season binding %d: %w", id, err)
	}
	entries := make([]formEntry, len(rows))
	for i, r := range rows {
		entries[i] = formEntry{id: r.ID, fileSetID: r.FileSetID, label: r.Label}
	}
	return entries, nil
}

// matchEntries 换文件夹时新的条目按"名称 + 文件哈希的集合"对上季绑定 id 保存的条目 saved（savedEntries 读出的）：
// 对上的沿用条目 ID 与 fileSetID，没对上的两者为 0。文件夹名不参与，文件夹改名后照样对得上。
func matchEntries(ctx context.Context, q *dao.Queries, id int64, saved []formEntry, picked []EntryHashes) ([]formEntry, error) {
	entries := make([]formEntry, len(picked))
	if len(saved) == 0 {
		for i, p := range picked {
			entries[i] = formEntry{label: p.Label}
		}
		return entries, nil
	}
	rows, err := q.ListSeasonBindingEntryHashes(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list file hashes of season binding %d: %w", id, err)
	}
	hashes := make(map[int64]string, len(rows)) // 条目 ID → SQL 按字节序拼接好的文件哈希集合
	for _, r := range rows {
		hashes[r.EntryID] = string(r.Hashes)
	}
	byKey := make(map[entryKey]formEntry, len(saved))
	for _, e := range saved {
		byKey[entryKey{label: e.label, hashes: hashes[e.id]}] = e
	}
	for i, p := range picked {
		matched := byKey[entryKey{label: p.Label, hashes: hashSetKey(p.SHA256s)}]
		entries[i] = formEntry{id: matched.id, fileSetID: matched.fileSetID, label: p.Label}
	}
	return entries, nil
}

// entryKey 条目的"名称 + 文件哈希的集合"。
type entryKey struct {
	label  string
	hashes string // 排序、去重后的文件哈希（原始字节，各 32 字节）首尾相接，与文件的顺序和重复无关
}

func hashSetKey(sums [][sha256.Size]byte) string {
	sorted := slices.Clone(sums)
	slices.SortFunc(sorted, func(a, b [sha256.Size]byte) int {
		return bytes.Compare(a[:], b[:])
	})
	sorted = slices.Compact(sorted)
	buf := make([]byte, 0, len(sorted)*sha256.Size)
	for _, s := range sorted {
		buf = append(buf, s[:]...)
	}
	return string(buf)
}

// writeEntries 新建或换文件夹时写条目：先删掉 saved 里没对上的条目（它们建出的槽位绑定已由 DeleteSlotsInTx 删掉），
// 再调用 DeleteFileSetsInTx 回收不再使用的 file_set；沿用的改位置；新的条目经 CreateFileSetInTx 建出 file_set 后插入条目表，
// 返回补齐 fileSetID 后的新条目切片（不修改入参 entries）。
func writeEntries(
	ctx context.Context,
	tx pgx.Tx,
	q *dao.Queries,
	bindings *bindingsvc.Service,
	id int64,
	saved, entries []formEntry,
	uploaded []uploadedEntry,
) ([]formEntry, error) {
	if len(saved) > 0 {
		kept := make(map[int64]bool, len(entries))
		for _, e := range entries {
			if e.id != 0 {
				kept[e.id] = true
			}
		}
		var staleIDs, staleFileSetIDs []int64
		for _, e := range saved {
			if !kept[e.id] {
				staleIDs = append(staleIDs, e.id)
				staleFileSetIDs = append(staleFileSetIDs, e.fileSetID)
			}
		}
		if len(staleIDs) > 0 {
			if err := q.DeleteSeasonBindingEntries(ctx, staleIDs); err != nil {
				return nil, fmt.Errorf("delete entries of season binding %d: %w", id, err)
			}
			if err := bindings.DeleteFileSetsInTx(ctx, tx, staleFileSetIDs); err != nil {
				return nil, err
			}
		}
	}

	written := slices.Clone(entries)
	var moved dao.SetSeasonBindingEntryPositionsParams
	added := dao.InsertSeasonBindingEntriesParams{SeasonBindingID: id}
	for i := range written {
		e := &written[i]
		position := int32(i + 1)
		if e.id != 0 {
			moved.Ids = append(moved.Ids, e.id)
			moved.Positions = append(moved.Positions, position)
			continue
		}
		fsID, err := bindings.CreateFileSetInTx(ctx, tx, uploaded[i].files, nil)
		if err != nil {
			return nil, fmt.Errorf("create file set for entry %q of season binding %d: %w", e.label, id, err)
		}
		e.fileSetID = fsID
		added.Labels = append(added.Labels, e.label)
		added.Positions = append(added.Positions, position)
		added.FileSetIds = append(added.FileSetIds, fsID)
	}
	if len(moved.Ids) > 0 {
		if err := q.SetSeasonBindingEntryPositions(ctx, moved); err != nil {
			return nil, fmt.Errorf("set positions of entries of season binding %d: %w", id, err)
		}
	}
	if len(added.Labels) > 0 {
		if err := q.InsertSeasonBindingEntries(ctx, added); err != nil {
			return nil, fmt.Errorf("insert entries of season binding %d: %w", id, err)
		}
	}
	return written, nil
}

// uploadedFolder 上传的文件夹：文件夹名，与按路径分好、逐份解析过的条目（按第一次出现的顺序）。
type uploadedFolder struct {
	name    string
	entries []uploadedEntry
}

// uploadedEntry 上传的文件夹里的一个条目，文件都已解析。
type uploadedEntry struct {
	label string
	files []danmakufile.ParsedFile
}

// hashes 各条目的名称和文件哈希，按名称和哈希对上保存的条目用。
func (u uploadedFolder) hashes() []EntryHashes {
	out := make([]EntryHashes, len(u.entries))
	for i, e := range u.entries {
		out[i] = EntryHashes{Label: e.label, SHA256s: make([][sha256.Size]byte, len(e.files))}
		for j, f := range e.files {
			out[i].SHA256s[j] = f.Sum
		}
	}
	return out
}

// readFolder 把上传的文件按路径分成条目（结构不对时 400），再逐份解析（有一份失败就 422，提示带着它的相对路径）。
func readFolder(files []danmakufile.File) (uploadedFolder, error) {
	name, groups, err := groupFolder(files)
	if err != nil {
		return uploadedFolder{}, err
	}
	u := uploadedFolder{name: name, entries: make([]uploadedEntry, len(groups))}
	for i, g := range groups {
		parsed, err := danmakufile.ParseAll(g.files)
		if err != nil {
			return uploadedFolder{}, bindingsvc.FileAPIError(err)
		}
		u.entries[i] = uploadedEntry{label: g.label, files: parsed}
	}
	return u, nil
}

// folderGroup groupFolder 分出的一个条目：一个子目录，或顶层的一份文件。
type folderGroup struct {
	label string // 子目录名，或去掉扩展名的文件名
	files []danmakufile.File
}

// groupFolder 按文件名（相对路径）把文件分成条目，前后端用同一套规则：每个路径是"文件夹/x.<ext>"或"文件夹/子目录/x.<ext>"
// （最多两层），只认 danmakufile.Extensions() 声明的扩展名（不分大小写），文件夹名都相同；子目录里的文件合成一个条目，名称为子目录名，
// 顶层的文件各自一个条目，名称为去掉扩展名的文件名；条目名称不能重复。不满足时 400。返回文件夹名和按第一次出现的顺序分好的条目。
func groupFolder(files []danmakufile.File) (string, []folderGroup, error) {
	type groupMeta struct {
		idx int
		dir bool
	}
	var (
		name   string
		groups []folderGroup
	)
	exts := danmakufile.Extensions()
	index := make(map[string]groupMeta) // 条目名称 → 下标与是否为子目录条目
	for i, f := range files {
		p := f.Name
		parts := strings.Split(p, "/")
		if len(parts) > 3 {
			return "", nil, apierr.ErrBadRequest.WithMessage("目录最多两层（文件夹 / 子目录 / 文件），这份文件超出了：" + p)
		}
		if len(parts) < 2 || slices.Contains(parts, "") {
			return "", nil, apierr.ErrBadRequest.WithMessage("文件路径不合法：" + p)
		}
		if !danmakufile.SupportsExtension(p) {
			return "", nil, apierr.ErrBadRequest.WithMessage("不支持的弹幕文件格式（仅支持 " + strings.Join(exts, "、") + "）：" + p)
		}
		if i == 0 {
			name = parts[0]
		}
		if parts[0] != name {
			return "", nil, apierr.ErrBadRequest.WithMessage("文件要在同一个文件夹里：" + p)
		}
		dir := len(parts) == 3
		label := parts[1]
		if !dir {
			label = stripExtension(label)
		}
		meta, ok := index[label]
		switch {
		case !ok:
			meta = groupMeta{idx: len(groups), dir: dir}
			index[label] = meta
			groups = append(groups, folderGroup{label: label})
		case !dir || !meta.dir:
			return "", nil, apierr.ErrBadRequest.WithMessage("条目名称重复：" + label)
		}
		groups[meta.idx].files = append(groups[meta.idx].files, f)
	}
	if len(groups) == 0 {
		return "", nil, apierr.ErrBadRequest.WithMessage("请选择要上传的文件")
	}
	return name, groups, nil
}

// stripExtension 去掉最后一个扩展名（保留开头的点），与前端 frontend/src/views/catalog/season-upload.ts 保持一致，不做 TrimSpace。
func stripExtension(name string) string {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		return name[:dot]
	}
	return name
}
