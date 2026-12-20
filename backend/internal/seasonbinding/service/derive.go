package service

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/kzw200015/danfuse/backend/internal/seasonbinding"
)

// Entry 已解析基础集号、尚未做第 3 层自动集号判重的条目，取自 seasonbinding.ParseItems / ParseLabels 的输出。
type Entry struct {
	Key              string // 稳定条目身份（用于条目覆盖匹配）：合集为规范化 ref；文件夹为不含文件夹前缀的条目名称
	Source           string // 弹幕源的身份：合集为 source.CanonicalRef(ref)；文件夹为 file_set_id（新增未落库条目为 "new:<名称>"）
	Label            string
	Number           int    // Unmatched 为空时才有意义
	Unmatched        string // 非空表示无有效整数集号，内容是原因
	BangumiEpisodeID int64  // 可选的 Bangumi 剧集 ID（0 表示无）
}

// Episode 本季的一集，连同这个季绑定在这一集上的槽位。
type Episode struct {
	ID               int64
	BangumiEpisodeID int64           // 可选的 Bangumi 剧集 ID（0 表示无）
	Slot             *Slot           // 这个季绑定在这一集建出的绑定；没有时为 nil
	Occupied         map[string]bool // 合集：这一集上别的绑定占用的弹幕源，只算这个季绑定的适配器；文件夹为 nil
}

// Slot 这个季绑定在一集上建出的绑定。
type Slot struct {
	BindingID int64
	Source    string // 同 Entry.Source：远端绑定为规范化的 ref，文件绑定为 file_set_id
	Title     string
	Dead      bool
}

// Status 条目派生出的状态，取值与管理 API 里条目的 status 相同。
type Status string

const (
	StatusKeep    Status = "keep"    // 槽位里是同一个弹幕源，保留
	StatusCreate  Status = "create"  // 槽位为空，新建
	StatusReplace Status = "replace" // 槽位里是别的弹幕源，替换（删旧建新）
	// StatusAlreadyBound 那一集上别的绑定（手动绑的、别的季绑定建的）占着这个弹幕源，跳过；槽位不动，不算空
	StatusAlreadyBound Status = "alreadyBound"

	StatusUnmatched   Status = "unmatched"   // 对不上，原因见 Item.Reason
	StatusBeforeStart Status = "beforeStart" // 序号在集号对应的起点之前
	StatusNoEpisode   Status = "noEpisode"   // 目录里没有对到的这一集
	StatusIgnored     Status = "ignored"     // 被条目覆盖显式忽略，不占用任何集
)

// MatchSource 条目命中本地集号（或被忽略/手动冲突）的匹配来源。
type MatchSource string

const (
	MatchSourceNone      MatchSource = ""
	MatchSourceOverride  MatchSource = "override"
	MatchSourceBangumiID MatchSource = "bangumiId"
	MatchSourceAuto      MatchSource = "auto"
)

const (
	reasonPinConflict          = "手动指定的集号重复"
	reasonCatalogBangumiDup    = "目录中有多集使用相同的 Bangumi ID"
	reasonCollectionBangumiDup = "Bangumi ID 重复"
)

// Item 一个条目派生的结果。
type Item struct {
	Entry       Entry
	Status      Status
	MatchSource MatchSource
	Reason      string // StatusUnmatched 时对不上的原因
	Episode     int    // 对到的本地集号；对不上、在起点之前、已忽略时为 0
	EpisodeID   int64  // 对到的集；对不上、在起点之前、已忽略、目录里没有这一集时为 0
	Replaces    *Slot  // 替换时为原来的槽位，其余为 nil
}

// EmptySlot 没有条目对到的槽位，例如稿件下架、条目改对到了别的集之后留下的。
type EmptySlot struct {
	Episode   int // 槽位所在的集号
	EpisodeID int64
	Slot      Slot
}

// Result 派生的结果。
type Result struct {
	Items          []Item      // 与 entries 一一对应
	Empty          []EmptySlot // 现有的槽位里没有条目对到的，按集号排列；保存时删除，补建时留着。没有时为 nil
	HasPinConflict bool        // 存在第 1 层同层手动指定集号冲突（预览标红并禁止保存）
}

// emptyEpisodeIDs 没有条目对到的槽位所在的集，保存时交给 DeleteSlotsInTx 删除。
func (r Result) emptyEpisodeIDs() []int64 {
	ids := make([]int64, len(r.Empty))
	for i, e := range r.Empty {
		ids[i] = e.EpisodeID
	}
	return ids
}

type lockedTarget struct {
	ok      bool
	episode int
	source  MatchSource
}

// Derive 按三层优先级把条目对到本季各集，并与这个季绑定的槽位比较，算出每个条目的状态和没有条目对到的槽位：
//  1. 第 1 层（条目覆盖）：ignore 直接输出 ignored；pin 锁定目标本地集号，同层 pin 撞车标 unmatched 并置 HasPinConflict。
//  2. 第 2 层（外部 ID 精确匹配）：对未覆盖且带 BangumiEpisodeID 的条目，本季唯一命中时锁定；本季未命中流转第 3 层；
//     目录或合集内同层重复标 unmatched；命中集已被第 1 层占用时标 unmatched 并明示让位原因。
//  3. 第 3 层（自动集号对应）：仅对前两层未决定的条目做重复集号检测与 Mapping 线性顺延；
//     算出集号已被第 1 或第 2 层占用时标 unmatched 并明示让位原因。
//  4. 槽位比对：所有锁定目标集号的条目统一按 episodes 算出 noEpisode / alreadyBound / create / keep / replace。
//
// 纯函数。episodes 的键为集号，overrides 的键为 Entry.Key。
func Derive(entries []Entry, m seasonbinding.Mapping, episodes map[int]Episode, overrides map[string]Override) Result {
	n := len(entries)
	items := make([]Item, n)
	decided := make([]bool, n)
	locked := make([]lockedTarget, n)

	// --- 第 1 层：条目覆盖 ---
	pinCounts := make(map[int]int)
	for _, e := range entries {
		if e.Key == "" {
			continue
		}
		if ov, ok := overrides[e.Key]; ok && ov.Action == OverridePin && ov.Episode != nil {
			pinCounts[*ov.Episode]++
		}
	}

	var hasPinConflict bool
	tier1Claimed := make(map[int]bool)
	for i, e := range entries {
		if e.Key == "" {
			continue
		}
		ov, ok := overrides[e.Key]
		if !ok {
			continue
		}
		switch ov.Action {
		case OverrideIgnore:
			decided[i] = true
			items[i] = Item{Entry: e, Status: StatusIgnored, MatchSource: MatchSourceOverride}
		case OverridePin:
			if ov.Episode == nil {
				continue
			}
			decided[i] = true
			target := *ov.Episode
			if pinCounts[target] > 1 {
				hasPinConflict = true
				items[i] = Item{
					Entry:       e,
					Status:      StatusUnmatched,
					MatchSource: MatchSourceOverride,
					Reason:      reasonPinConflict,
				}
			} else {
				tier1Claimed[target] = true
				locked[i] = lockedTarget{ok: true, episode: target, source: MatchSourceOverride}
			}
		}
	}

	// --- 第 2 层：外部 ID 精确匹配（BangumiEpisodeID）---
	epByBangumi := make(map[int64][]int)
	for epNum, ep := range episodes {
		if ep.BangumiEpisodeID > 0 {
			epByBangumi[ep.BangumiEpisodeID] = append(epByBangumi[ep.BangumiEpisodeID], epNum)
		}
	}
	entryBangumiCounts := make(map[int64]int)
	for i, e := range entries {
		if !decided[i] && e.BangumiEpisodeID > 0 {
			entryBangumiCounts[e.BangumiEpisodeID]++
		}
	}

	tier2Claimed := make(map[int]bool)
	for i, e := range entries {
		if decided[i] || e.BangumiEpisodeID <= 0 {
			continue
		}
		epNums := epByBangumi[e.BangumiEpisodeID]
		if len(epNums) == 0 {
			// 本季没有任何集带有该 BangumiEpisodeID，流转至第 3 层自动匹配
			continue
		}
		decided[i] = true
		if len(epNums) > 1 {
			items[i] = Item{Entry: e, Status: StatusUnmatched, Reason: reasonCatalogBangumiDup}
			continue
		}
		if entryBangumiCounts[e.BangumiEpisodeID] > 1 {
			items[i] = Item{Entry: e, Status: StatusUnmatched, Reason: reasonCollectionBangumiDup}
			continue
		}
		target := epNums[0]
		if tier1Claimed[target] {
			items[i] = Item{Entry: e, Status: StatusUnmatched, Reason: fmt.Sprintf("第 %d 集已被手动指定", target)}
			continue
		}
		tier2Claimed[target] = true
		locked[i] = lockedTarget{ok: true, episode: target, source: MatchSourceBangumiID}
	}

	// --- 第 3 层：自动集号匹配 ---
	// 仅对前两层未决定的条目判自动集号重复
	autoNumCounts := make(map[int]int)
	for i, e := range entries {
		if !decided[i] && e.Unmatched == "" {
			autoNumCounts[e.Number]++
		}
	}

	for i, e := range entries {
		if decided[i] {
			continue
		}
		if e.Unmatched != "" {
			items[i] = Item{Entry: e, Status: StatusUnmatched, Reason: e.Unmatched}
			continue
		}
		if autoNumCounts[e.Number] > 1 {
			items[i] = Item{Entry: e, Status: StatusUnmatched, Reason: seasonbinding.DuplicateNumber}
			continue
		}
		target, ok := m.Episode(e.Number)
		if !ok {
			items[i] = Item{Entry: e, Status: StatusBeforeStart}
			continue
		}
		if tier1Claimed[target] {
			items[i] = Item{Entry: e, Status: StatusUnmatched, Reason: fmt.Sprintf("第 %d 集已被手动指定", target)}
			continue
		}
		if tier2Claimed[target] {
			items[i] = Item{Entry: e, Status: StatusUnmatched, Reason: fmt.Sprintf("第 %d 集已被精确匹配", target)}
			continue
		}
		locked[i] = lockedTarget{ok: true, episode: target, source: MatchSourceAuto}
	}

	// --- 第 4 步：统一槽位比对 ---
	claimed := make(map[int]bool, n)
	for i, e := range entries {
		if !locked[i].ok {
			continue
		}
		target := locked[i].episode
		src := locked[i].source
		ep, ok := episodes[target]
		if !ok {
			items[i] = Item{Entry: e, Status: StatusNoEpisode, MatchSource: src, Episode: target}
			continue
		}
		claimed[target] = true
		item := Item{Entry: e, MatchSource: src, Episode: target, EpisodeID: ep.ID}
		switch {
		case ep.Occupied[e.Source]:
			item.Status = StatusAlreadyBound
		case ep.Slot == nil:
			item.Status = StatusCreate
		case ep.Slot.Source == e.Source:
			item.Status = StatusKeep
		default:
			replaced := *ep.Slot
			item.Status, item.Replaces = StatusReplace, &replaced
		}
		items[i] = item
	}

	var empty []EmptySlot
	for epNum, ep := range episodes {
		if ep.Slot != nil && !claimed[epNum] {
			empty = append(empty, EmptySlot{Episode: epNum, EpisodeID: ep.ID, Slot: *ep.Slot})
		}
	}
	slices.SortFunc(empty, func(a, b EmptySlot) int { return cmp.Compare(a.Episode, b.Episode) })
	return Result{Items: items, Empty: empty, HasPinConflict: hasPinConflict}
}
