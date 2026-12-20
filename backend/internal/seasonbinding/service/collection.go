package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	bindingsvc "github.com/kzw200015/danfuse/backend/internal/binding/service"
	"github.com/kzw200015/danfuse/backend/internal/danmaku"
	"github.com/kzw200015/danfuse/backend/internal/infra/database"
	"github.com/kzw200015/danfuse/backend/internal/infra/httpx/apierr"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

var (
	errKindRequired      = apierr.ErrBadRequest.WithMessage("链接对应多个合集，请选择一个")
	errKindNotFound      = apierr.ErrBadRequest.WithMessage("链接里没有这种合集，请重新预览")
	errSaveWhileBackfill = apierr.ErrConflict.WithMessage("正在补建或保存，稍后再试")
)

// CollectionForm 合集的表单：贴的链接、选的候选、集号对应、集号规则、条目覆盖。
type CollectionForm struct {
	Link            string // 原样保存，编辑时预填
	CollectionKind  string // 选哪个候选；链接只有一个候选时可以为空；预览列出全部候选，不看它
	Mapping         seasonbinding.Mapping
	Rule            seasonbinding.EpisodeRule // 集号规则；合集不按规则编号时也照样保存，不起作用
	Overrides       []Override                // 条目覆盖（手动指定本地集号或忽略）
	Follow          *bool                     // 新建时可选指定是否开启追更；nil 时默认开启（true）
	Refresh         bool                      // 编辑预览时强制请求远端平台列出最新合集；默认 false 优先复用本地已保存条目
	DefaultOffsetMs int32                     // 新建时可选默认偏移（毫秒）
}

// CreateCollection 创建合集的季绑定：在事务之外识别链接、按 collectionKind 选候选、列出合集，
// 事务里写季绑定和这次列出的结果，随即在后台补建，返回详情。季不存在为 404，保存前被删除为 404"这一季已被删除"；
// 其余错误见 resolve。新建的季绑定开着追更。同一季可以多次绑定同一个合集，各用自己的集号规则和集号对应（ADR 0011）。
func (s *Service) CreateCollection(ctx context.Context, seasonID int64, f CollectionForm) (Detail, error) {
	if !danmaku.ValidOffsetMs(f.DefaultOffsetMs) {
		return Detail{}, apierr.ErrBadRequest.WithMessage("默认偏移超出正负一天范围")
	}
	if err := ValidateOverrides(f.Overrides, false); err != nil {
		return Detail{}, err
	}
	if err := ensureSeasonExists(ctx, s.q, seasonID, errSeasonNotFound); err != nil {
		return Detail{}, err
	}
	r, err := s.resolve(ctx, f.Link, f.CollectionKind, "", nil)
	if err != nil {
		return Detail{}, err
	}
	var cleaned []Override
	if len(f.Overrides) > 0 {
		items := seasonbinding.UniqueRefs(r.col.Items)
		validKeys := make(map[string]bool, len(items))
		for _, it := range items {
			validKeys[string(it.Ref)] = true
		}
		cleaned = filterOverridesByKeys(f.Overrides, validKeys)
	}

	var id int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := database.LockStructureShared(ctx, tx); err != nil {
			return err
		}
		q := s.q.WithTx(tx)
		// 确认这一季仍存在：已持结构共享锁，期间删不掉它
		if err := ensureSeasonExists(ctx, q, seasonID, errSeasonDeleted); err != nil {
			return err
		}
		follow := true
		if f.Follow != nil {
			follow = *f.Follow
		}
		var err error
		id, err = q.InsertSeasonBinding(ctx, dao.InsertSeasonBindingParams{
			SeasonID:        seasonID,
			Title:           r.col.Title,
			MappingFrom:     int32(f.Mapping.From),
			MappingTo:       int32(f.Mapping.To),
			EpisodePatterns: f.Rule.Patterns(),
			DefaultOffsetMs: f.DefaultOffsetMs,
		})
		if err != nil {
			return fmt.Errorf("insert season binding of season %d: %w", seasonID, err)
		}
		if err := q.InsertSeasonBindingCollection(ctx, dao.InsertSeasonBindingCollectionParams{
			SeasonBindingID: id,
			Adapter:         r.adapter.ID(),
			Ref:             r.ref,
			Link:            nullIfEmpty(f.Link),
			NumberedByRule:  r.col.NumberedByRule,
			Finished:        r.col.Finished,
			Follow:          follow,
		}); err != nil {
			return fmt.Errorf("insert season binding collection of season binding %d: %w", id, err)
		}
		if err := saveItems(ctx, q, id, r.col); err != nil {
			return err
		}
		return insertOverrides(ctx, q, id, cleaned)
	})
	if err != nil {
		return Detail{}, err
	}
	s.deletePreviewCache(f.Link)
	s.startBackfill(ctx, id, r.snapshot())
	return s.Get(ctx, id)
}

// SaveCollection 保存合集的季绑定的表单，每次都走一遍，不比较表单改没改（没改也能保存，用来清掉补建留下的空槽位）：
//  1. 拿这个季绑定的补建租约，拿不到（正在补建或保存）为 409，持有到写入提交；
//  2. 重新识别链接、按 collectionKind 选候选、列出合集（见 resolve）。删除以这次列出的结果为准，不和预览核对；
//  3. 一个事务里拿结构排他锁与季绑定锁，写表单（换成另一个合集时清掉上次检查时间），保存这次列出的结果，
//     派生，删掉没有条目的槽位（DeleteSlotsInTx）。替换和新建不在这里做；
//  4. 释放租约，随即在后台补建，返回详情。
//
// 不存在为 404（保存前季或季绑定被删除也是），文件夹的季绑定为 400。
func (s *Service) SaveCollection(ctx context.Context, id int64, f CollectionForm) (Detail, error) {
	// 编辑保存可能带入库中已有的过期覆盖：入口先校验格式与重复 entryKey，待拉取合集并过滤掉过期项后再判同层 pin 冲突。
	if err := ValidateOverrides(f.Overrides, true); err != nil {
		return Detail{}, err
	}
	sb, err := s.getCollection(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	lease, err := s.tryBackfillLease(ctx, id)
	if err != nil {
		if errors.Is(err, errBackfillRunning) {
			return Detail{}, errSaveWhileBackfill
		}
		return Detail{}, err
	}
	defer lease.Release()       // 出错返回时；写完之后在补建之前就释放
	leaseCtx := lease.Context() // 租约丢失时随即停下

	r, err := s.resolve(leaseCtx, f.Link, f.CollectionKind, emptyIfNull(sb.Adapter), sb.Ref)
	if err != nil {
		return Detail{}, err
	}
	entries := collectionEntries(r.col, f.Rule)
	cleaned := filterOverrides(f.Overrides, entries)
	if err := validatePinConflicts(cleaned); err != nil {
		return Detail{}, err
	}
	var removed int
	err = lease.InTx(leaseCtx, func(tx pgx.Tx) error {
		var err error
		removed, err = s.saveCollectionTx(leaseCtx, tx, id, f, r, entries, cleaned)
		return err
	})
	if err != nil {
		return Detail{}, err
	}
	lease.Release() // 随后的补建才拿得到租约
	s.logger.InfoContext(ctx, "season binding saved",
		"season_binding_id", id, "adapter", r.adapter.ID(), "ref", string(r.ref), "removed_bindings", removed)
	s.deletePreviewCache(f.Link)
	s.deletePreviewCache(emptyIfNull(sb.Link))
	s.startBackfill(ctx, id, r.snapshot())
	return s.Get(ctx, id)
}

// saveCollectionTx SaveCollection 的写入事务，返回删掉的槽位数。
func (s *Service) saveCollectionTx(ctx context.Context, tx pgx.Tx, id int64, f CollectionForm, r resolved, entries []Entry, cleaned []Override) (int, error) {
	q := s.q.WithTx(tx)
	locked, err := lockSeasonBindingExclusive(ctx, tx, q, id)
	if err != nil {
		return 0, err
	}
	if err := q.SaveCollectionForm(ctx, dao.SaveCollectionFormParams{
		ID:              id,
		Title:           r.col.Title,
		MappingFrom:     int32(f.Mapping.From),
		MappingTo:       int32(f.Mapping.To),
		EpisodePatterns: f.Rule.Patterns(),
		Adapter:         r.adapter.ID(),
		Ref:             r.ref,
		Link:            nullIfEmpty(f.Link),
		NumberedByRule:  r.col.NumberedByRule,
		Finished:        r.col.Finished,
	}); err != nil {
		return 0, fmt.Errorf("save form of season binding %d: %w", id, err)
	}
	if err := saveItems(ctx, q, id, r.col); err != nil {
		return 0, err
	}
	if err := replaceOverrides(ctx, q, id, cleaned); err != nil {
		return 0, err
	}
	episodes, err := episodeSlots(ctx, q, locked.SeasonID, &id, r.adapter.ID())
	if err != nil {
		return 0, err
	}
	episodeIDs := Derive(entries, f.Mapping, episodes, overridesToMap(cleaned)).emptyEpisodeIDs()
	if len(episodeIDs) == 0 {
		return 0, nil
	}
	return len(episodeIDs), s.bindings.DeleteSlotsInTx(ctx, tx, id, episodeIDs)
}

type collectionPreviewTarget struct {
	seasonID        int64
	seasonBindingID *int64
	savedAdapter    string
	savedRef        source.CollectionRef
}

// PreviewNewCollection 新建的预览：识别链接、列出每个候选合集，按 f 里的集号规则和集号对应派生（这一季还没有这个季绑定的槽位），
// 每个候选一组。未要求刷新（!f.Refresh）时复用近期同链接的短时预览缓存，调规则与集号对应不反复请求远端。
// 不看 f.CollectionKind，不写库。季不存在为 404，其余错误见 listCandidates。
func (s *Service) PreviewNewCollection(ctx context.Context, seasonID int64, f CollectionForm) (Preview, error) {
	if err := ValidateOverrides(f.Overrides, true); err != nil {
		return Preview{}, err
	}
	if err := ensureSeasonExists(ctx, s.q, seasonID, errSeasonNotFound); err != nil {
		return Preview{}, err
	}
	target := collectionPreviewTarget{seasonID: seasonID}
	if !f.Refresh {
		if adapter, listed, cached := s.getPreviewCache(f.Link); cached {
			return s.renderCollectionPreview(ctx, target, f, adapter, listed)
		}
	}
	return s.fetchAndRenderCollectionPreview(ctx, target, f)
}

// PreviewCollectionEdit 编辑的预览：
//   - 未要求刷新（!f.Refresh）时：先查近期同链接的短时预览缓存（如刚点过「刷新合集」后继续微调规则），
//     否则链接与已保存一致且库内有条目时直接基于库内条目本地派生（零远端请求）；
//   - 要求刷新（f.Refresh）或缓存/本地未命中时，请求远端平台列出全部候选并写入短时预览缓存。
//
// 不写库。季绑定不存在为 404，文件夹的季绑定为 400，其余错误见 listCandidates。
func (s *Service) PreviewCollectionEdit(ctx context.Context, id int64, f CollectionForm) (Preview, error) {
	if err := ValidateOverrides(f.Overrides, true); err != nil {
		return Preview{}, err
	}
	sb, err := s.getCollection(ctx, id)
	if err != nil {
		return Preview{}, err
	}
	target := collectionPreviewTarget{
		seasonID:        sb.SeasonBinding.SeasonID,
		seasonBindingID: &sb.SeasonBinding.ID,
		savedAdapter:    emptyIfNull(sb.Adapter),
		savedRef:        sb.Ref,
	}
	if !f.Refresh {
		if adapter, listed, cached := s.getPreviewCache(f.Link); cached {
			return s.renderCollectionPreview(ctx, target, f, adapter, listed)
		}
		if sb.Adapter != nil && strings.TrimSpace(f.Link) == strings.TrimSpace(emptyIfNull(sb.Link)) {
			if preview, ok, err := s.previewCollectionLocal(ctx, sb, f); err != nil {
				return Preview{}, err
			} else if ok {
				return preview, nil
			}
		}
	}
	return s.fetchAndRenderCollectionPreview(ctx, target, f)
}

func (s *Service) previewCollectionLocal(ctx context.Context, sb dao.GetSeasonBindingRow, f CollectionForm) (Preview, bool, error) {
	itemRows, err := s.q.ListSeasonBindingItems(ctx, sb.SeasonBinding.ID)
	if err != nil {
		return Preview{}, false, fmt.Errorf("list items of season binding %d: %w", sb.SeasonBinding.ID, err)
	}
	if len(itemRows) == 0 {
		return Preview{}, false, nil
	}
	adapter, err := s.sources.GetCollection(*sb.Adapter)
	if err != nil {
		return Preview{}, false, fmt.Errorf("season binding %d: %w", sb.SeasonBinding.ID, err)
	}
	d, err := adapter.DescribeCollection(sb.Ref)
	if err != nil {
		return Preview{}, false, fmt.Errorf("describe season binding %d: %w", sb.SeasonBinding.ID, err)
	}
	episodes, err := episodeSlots(ctx, s.q, sb.SeasonBinding.SeasonID, &sb.SeasonBinding.ID, *sb.Adapter)
	if err != nil {
		return Preview{}, false, err
	}
	col := storedCollection(sb.NumberedByRule, itemRows)
	col.Title = sb.SeasonBinding.Title
	if sb.Finished != nil {
		col.Finished = *sb.Finished
	}
	entries := collectionEntries(col, f.Rule)
	c := newCandidate(Derive(entries, f.Mapping, episodes, overridesToMap(f.Overrides)), filterOverrides(f.Overrides, entries))
	fillCandidateMeta(&c, col, d, true)
	return Preview{Candidates: []Candidate{c}, FromSavedItems: true}, true, nil
}

func (s *Service) fetchAndRenderCollectionPreview(ctx context.Context, target collectionPreviewTarget, f CollectionForm) (Preview, error) {
	adapter, listed, err := s.listCandidates(ctx, f.Link)
	if err != nil {
		return Preview{}, err
	}
	s.putPreviewCache(f.Link, adapter, listed)
	return s.renderCollectionPreview(ctx, target, f, adapter, listed)
}

func (s *Service) renderCollectionPreview(
	ctx context.Context,
	target collectionPreviewTarget,
	f CollectionForm,
	adapter source.CollectionAdapter,
	listed []listedCandidate,
) (Preview, error) {
	episodes, err := episodeSlots(ctx, s.q, target.seasonID, target.seasonBindingID, adapter.ID())
	if err != nil {
		return Preview{}, err
	}
	var current source.CollectionRef
	if target.savedAdapter == adapter.ID() {
		current = target.savedRef
	}
	return collectionPreview(adapter, listed, f, episodes, current)
}

// listedCandidate 链接识别出的一个候选合集，连同这次列出的内容。
type listedCandidate struct {
	source.CollectionCandidate
	col source.Collection
}

// fetchCandidateCollection 获取候选合集内容：若识别链接时已顺带拿到合集则直接复用，否则请求适配器列出。
func fetchCandidateCollection(ctx context.Context, adapter source.CollectionAdapter, c source.CollectionCandidate) (source.Collection, error) {
	if c.Collection != nil {
		return *c.Collection, nil
	}
	col, err := adapter.ListCollection(ctx, c.Ref)
	if err != nil {
		return source.Collection{}, bindingsvc.SourceAPIError(err)
	}
	return col, nil
}

// listCandidates 识别链接、列出每个候选合集，识别与列出共用 source.FetchTimeout。
// 链接无法识别、不能作为合集绑定为 400；合集不存在为 422；上游故障、限流、超时为 502。
func (s *Service) listCandidates(ctx context.Context, link string) (source.CollectionAdapter, []listedCandidate, error) {
	netCtx, cancel := context.WithTimeout(ctx, source.FetchTimeout)
	defer cancel()
	adapter, candidates, err := s.sources.ParseCollectionLink(netCtx, link)
	if err != nil {
		return nil, nil, bindingsvc.SourceAPIError(err)
	}
	listed := make([]listedCandidate, len(candidates))
	for i, c := range candidates {
		col, err := fetchCandidateCollection(netCtx, adapter, c)
		if err != nil {
			return nil, nil, err
		}
		listed[i] = listedCandidate{CollectionCandidate: c, col: col}
	}
	return adapter, listed, nil
}

func fillCandidateMeta(c *Candidate, col source.Collection, d source.Display, current bool) {
	c.Title = col.Title
	c.SourceURL = nullIfEmpty(d.URL)
	c.SourceLabel = new(d.Label)
	c.Finished = col.Finished
	c.NumberedByRule = col.NumberedByRule
	c.Current = current
}

// collectionPreview 每个候选按 f 的集号规则编号、按 f 的集号对应和 episodes 派生，填上候选的信息；
// current 不为 nil 时标出 ref 与它相同的候选（编辑时保存的合集）。
func collectionPreview(adapter source.CollectionAdapter, listed []listedCandidate, f CollectionForm, episodes map[int]Episode, current source.CollectionRef) (Preview, error) {
	var currentCanonical string
	if current != nil {
		currentCanonical = source.CanonicalRef(source.Ref(current))
	}
	overrideMap := overridesToMap(f.Overrides)
	p := Preview{Candidates: make([]Candidate, len(listed))}
	for i, l := range listed {
		d, err := adapter.DescribeCollection(l.Ref)
		if err != nil {
			return Preview{}, fmt.Errorf("describe collection %s: %w", l.Ref, err)
		}
		entries := collectionEntries(l.col, f.Rule)
		c := newCandidate(Derive(entries, f.Mapping, episodes, overrideMap), filterOverrides(f.Overrides, entries))
		c.CollectionKind = new(l.Kind)
		isCurrent := current != nil && source.CanonicalRef(source.Ref(l.Ref)) == currentCanonical
		fillCandidateMeta(&c, l.col, d, isCurrent)
		p.Candidates[i] = c
	}
	return p, nil
}

// resolved 按链接和种类选定、列出的合集。
type resolved struct {
	adapter source.CollectionAdapter
	ref     source.CollectionRef
	col     source.Collection
}

func (r resolved) snapshot() *listedSnapshot {
	return &listedSnapshot{
		adapter: r.adapter.ID(),
		ref:     source.CanonicalRef(source.Ref(r.ref)),
		col:     r.col,
	}
}

// resolve 创建、保存时重新识别链接、按 kind 选候选，再列出合集；识别与列出共用 source.FetchTimeout。
// 链接无法识别、不能作为合集绑定、选不出候选为 400；合集不存在为 422；上游故障、限流、超时为 502。
func (s *Service) resolve(ctx context.Context, link, kind, savedAdapter string, savedRef source.CollectionRef) (resolved, error) {
	netCtx, cancel := context.WithTimeout(ctx, source.FetchTimeout)
	defer cancel()
	adapter, candidates, err := s.sources.ParseCollectionLink(netCtx, link)
	if err != nil {
		return resolved{}, bindingsvc.SourceAPIError(err)
	}
	var current source.CollectionRef
	if savedAdapter == adapter.ID() {
		current = savedRef
	}
	chosen, err := chooseCandidate(candidates, kind, current)
	if err != nil {
		return resolved{}, err
	}
	col, err := fetchCandidateCollection(netCtx, adapter, chosen)
	if err != nil {
		return resolved{}, err
	}
	return resolved{adapter: adapter, ref: chosen.Ref, col: col}, nil
}

// chooseCandidate 按 kind 选候选：只有一个候选时 kind 可以为空；有多个候选且 kind 为空时，
// 若编辑保存且其中恰好有一个候选与当前已保存 ref 相同，则默认沿用该候选；否则返回 400。
func chooseCandidate(candidates []source.CollectionCandidate, kind string, current source.CollectionRef) (source.CollectionCandidate, error) {
	if kind == "" {
		if len(candidates) == 1 {
			return candidates[0], nil
		}
		if current != nil {
			want := source.CanonicalRef(source.Ref(current))
			for _, c := range candidates {
				if source.CanonicalRef(source.Ref(c.Ref)) == want {
					return c, nil
				}
			}
		}
		return source.CollectionCandidate{}, errKindRequired
	}
	i := slices.IndexFunc(candidates, func(c source.CollectionCandidate) bool { return c.Kind == kind })
	if i < 0 {
		return source.CollectionCandidate{}, errKindNotFound
	}
	return candidates[i], nil
}

// saveItems 在写入事务里保存一次列出的结果（season_binding_collection_items）：按规范化的 ref 去重（seasonbinding.UniqueRefs），
// 按弹幕源 upsert（位置从 1 开始），删掉合集里已经没有的。number 只存平台给的集号：按规则编号的合集、
// 对不上的条目存为 null，读取时再按季绑定的集号规则编号（见 storedCollection）。
func saveItems(ctx context.Context, q *dao.Queries, id int64, col source.Collection) error {
	p := dao.UpsertSeasonBindingItemsParams{
		SeasonBindingID:   id,
		Refs:              []string{},
		Positions:         []int32{},
		Numbers:           []int32{},
		Labels:            []string{},
		BangumiEpisodeIds: []int64{},
	}
	for _, it := range seasonbinding.UniqueRefs(col.Items) {
		number := int32(-1) // 存为 null
		if !col.NumberedByRule && it.Unmatched == "" {
			number = int32(it.Number)
		}
		bangumiID := int64(-1) // 存为 null
		if it.BangumiEpisodeID > 0 {
			bangumiID = it.BangumiEpisodeID
		}
		p.Refs = append(p.Refs, string(it.Ref))
		p.Positions = append(p.Positions, int32(len(p.Refs)))
		p.Numbers = append(p.Numbers, number)
		p.Labels = append(p.Labels, it.Label)
		p.BangumiEpisodeIds = append(p.BangumiEpisodeIds, bangumiID)
	}
	if err := q.DeleteStaleSeasonBindingItems(ctx, dao.DeleteStaleSeasonBindingItemsParams{SeasonBindingID: id, Refs: p.Refs}); err != nil {
		return fmt.Errorf("delete stale items of season binding %d: %w", id, err)
	}
	if err := q.UpsertSeasonBindingItems(ctx, p); err != nil {
		return fmt.Errorf("upsert items of season binding %d: %w", id, err)
	}
	return nil
}
