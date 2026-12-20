package service

import (
	"context"
	"fmt"
	"strconv"

	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
	"github.com/kzw200015/danfuse/backend/internal/seasonbinding/dao"
	"github.com/kzw200015/danfuse/backend/internal/source"
)

// 派生（Derive）的输入从哪里来：
//   - 条目：合集为 collectionEntries（预览、保存、补建用这次列出的合集，详情用上次列出的结果 storedCollection）；
//     文件夹为 folderEntries。
//   - 集与槽位：episodeSlots。预览和详情在读取时查（q 为池上的），保存和补建在写入事务里查（q 为事务里的）。
//   - 集号对应与集号规则：表单里的（formRule、formMapping），预览时取请求里的。

// formRule 季绑定保存的集号规则。存进去之前校验过，解析失败是服务器内部错误。
func formRule(sb dao.SeasonBinding) (seasonbinding.EpisodeRule, error) {
	rule, err := seasonbinding.ParseEpisodeRule(sb.EpisodePatterns)
	if err != nil {
		return seasonbinding.EpisodeRule{}, fmt.Errorf("parse episode patterns of season binding %d: %w", sb.ID, err)
	}
	return rule, nil
}

// formMapping 季绑定保存的集号对应。
func formMapping(sb dao.SeasonBinding) seasonbinding.Mapping {
	return seasonbinding.Mapping{From: int(sb.MappingFrom), To: int(sb.MappingTo)}
}

// collectionEntries 合集的条目按 rule 编号并转为派生的输入：
// seasonbinding.ParseItems 经 UniqueRefs 已规范化 Ref，可直接作为 Entry.Key 与 Entry.Source（也能原样交给适配器 Fetch）；
// 不提前判重，由 Derive 在第 3 层仅对未被前两层消费的条目判自动集号重复。
func collectionEntries(col source.Collection, rule seasonbinding.EpisodeRule) []Entry {
	items := seasonbinding.ParseItems(col, rule)
	entries := make([]Entry, len(items))
	for i, it := range items {
		ref := string(it.Ref)
		entries[i] = Entry{
			Key:              ref,
			Source:           ref,
			Label:            it.Label,
			Number:           it.Number,
			Unmatched:        it.Unmatched,
			BangumiEpisodeID: it.BangumiEpisodeID,
		}
	}
	return entries
}

// noPlatformNumber 不按规则编号的合集（番剧），上次列出时平台没有给出整数集号的条目对不上的原因。
const noPlatformNumber = "平台没有给出整数集号"

// storedCollection 合集上次列出的结果（season_binding_collection_items，按位置排列）拼回 source.Collection，再交给 seasonbinding.NumberItems 编号：
// 按规则编号的合集由集号规则从标签认出，其余用保存的平台集号（为空时对不上）。
func storedCollection(numberedByRule *bool, rows []dao.SeasonBindingCollectionItem) source.Collection {
	col := source.Collection{NumberedByRule: numberedByRule != nil && *numberedByRule, Items: make([]source.CollectionItem, len(rows))}
	for i, r := range rows {
		it := source.CollectionItem{Ref: r.Ref, Label: r.Label}
		if r.BangumiEpisodeID != nil {
			it.BangumiEpisodeID = *r.BangumiEpisodeID
		}
		switch {
		case col.NumberedByRule:
		case r.Number == nil:
			it.Unmatched = noPlatformNumber
		default:
			it.Number = int(*r.Number)
		}
		col.Items[i] = it
	}
	return col
}

// folderEntries 文件夹的条目转为派生的输入：按"季绑定标题 / 条目名称"（source.LabelSeparator，和多 P 投稿的"稿件标题 / 分 P 标题"一致）
// 用集号规则认集号（seasonbinding.ParseLabels），派生的条目名称也是拼好的；Entry.Key 为不含文件夹前缀的条目名称，
// 弹幕源的身份见 formEntry.source。title 为季绑定的标题：新建、换文件夹时为这次的文件夹名。
func folderEntries(title string, entries []formEntry, rule seasonbinding.EpisodeRule) []Entry {
	labels := make([]string, len(entries))
	for i, e := range entries {
		labels[i] = title + source.LabelSeparator + e.label
	}
	numbered := seasonbinding.ParseLabels(labels, rule)
	out := make([]Entry, len(entries))
	for i, it := range numbered {
		out[i] = Entry{Key: entries[i].label, Source: entries[i].source(), Label: it.Label, Number: it.Number, Unmatched: it.Unmatched}
	}
	return out
}

// fileSetSource 文件集 ID 转为弹幕源身份（Entry.Source、文件绑定的 Slot.Source）。
func fileSetSource(fileSetID int64) string {
	return strconv.FormatInt(fileSetID, 10)
}

// slotFromBinding 由查询行的绑定列构造槽位。
func slotFromBinding(bindingID int64, fileSetID *int64, ref []byte, title, status *string) Slot {
	slot := Slot{BindingID: bindingID, Title: emptyIfNull(title), Dead: emptyIfNull(status) == "dead"}
	if fileSetID != nil {
		slot.Source = fileSetSource(*fileSetID)
	} else {
		slot.Source = source.CanonicalRef(ref)
	}
	return slot
}

// episodeSlots 派生的输入 episodes（键为集号）：一季的全部集，连同季绑定 seasonBindingID 在各集的槽位
// （为 nil 时，例如新建的预览，没有槽位）；adapter 不为空（合集）时同一次查询汇总各集上别的绑定占用的同适配器弹幕源。
// 远端绑定的弹幕源为规范化的 ref，文件绑定的为 file_set_id。
func episodeSlots(ctx context.Context, q *dao.Queries, seasonID int64, seasonBindingID *int64, adapter string) (map[int]Episode, error) {
	rows, err := q.ListSeasonEpisodeBindings(ctx, seasonID)
	if err != nil {
		return nil, fmt.Errorf("list episode bindings of season %d: %w", seasonID, err)
	}
	return assembleEpisodeSlots(rows, seasonBindingID, adapter), nil
}

// episodeSlotsBatch 批量装配多个季绑定的派生输入 episodes（按 season_binding_id 分组），
// 供 ListBySeries 统计待补建数使用，与 episodeSlots 共用同一装配口径。
func episodeSlotsBatch(ctx context.Context, q *dao.Queries, rows []dao.GetSeasonBindingSummaryRow) (map[int64]map[int]Episode, error) {
	seen := make(map[int64]bool, len(rows))
	seasonIDs := make([]int64, 0, len(rows))
	for _, r := range rows {
		if sid := r.SeasonBinding.SeasonID; !seen[sid] {
			seen[sid] = true
			seasonIDs = append(seasonIDs, sid)
		}
	}
	allRows, err := q.ListSeasonEpisodeBindingsBySeasons(ctx, seasonIDs)
	if err != nil {
		return nil, fmt.Errorf("list episode bindings of seasons: %w", err)
	}
	bySeason := make(map[int64][]dao.ListSeasonEpisodeBindingsRow, len(seasonIDs))
	for _, r := range allRows {
		bySeason[r.SeasonID] = append(bySeason[r.SeasonID], dao.ListSeasonEpisodeBindingsRow{
			ID:               r.ID,
			Number:           r.Number,
			BangumiEpisodeID: r.BangumiEpisodeID,
			BindingID:        r.BindingID,
			SeasonBindingID:  r.SeasonBindingID,
			BindingAdapter:   r.BindingAdapter,
			BindingRef:       r.BindingRef,
			BindingFileSetID: r.BindingFileSetID,
			BindingTitle:     r.BindingTitle,
			BindingStatus:    r.BindingStatus,
		})
	}
	out := make(map[int64]map[int]Episode, len(rows))
	for _, row := range rows {
		sb := row.SeasonBinding
		out[sb.ID] = assembleEpisodeSlots(bySeason[sb.SeasonID], &sb.ID, emptyIfNull(row.Adapter))
	}
	return out, nil
}

func assembleEpisodeSlots(rows []dao.ListSeasonEpisodeBindingsRow, seasonBindingID *int64, adapter string) map[int]Episode {
	episodes := make(map[int]Episode)
	for _, r := range rows {
		num := int(r.Number)
		ep, ok := episodes[num]
		if !ok {
			var bangumiID int64
			if r.BangumiEpisodeID != nil {
				bangumiID = *r.BangumiEpisodeID
			}
			ep = Episode{ID: r.ID, BangumiEpisodeID: bangumiID}
		}
		if r.BindingID != nil {
			if seasonBindingID != nil && r.SeasonBindingID != nil && *r.SeasonBindingID == *seasonBindingID {
				slot := slotFromBinding(*r.BindingID, r.BindingFileSetID, r.BindingRef, r.BindingTitle, r.BindingStatus)
				ep.Slot = &slot
			} else if adapter != "" && r.BindingAdapter != nil && *r.BindingAdapter == adapter {
				if ep.Occupied == nil {
					ep.Occupied = make(map[string]bool)
				}
				ep.Occupied[source.CanonicalRef(r.BindingRef)] = true
			}
		}
		episodes[num] = ep
	}
	return episodes
}
