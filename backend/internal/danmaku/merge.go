package danmaku

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
)

// 跨源按文本去重的时间窗口：归一化比较键有效字符数不超过 shortTextMaxRunes 时收紧为 2.5 秒，其余为 5 秒。
const (
	shortTextMaxRunes      = 3
	shortTextDedupWindowMs = 2500
	textDedupWindowMs      = 5000
)

func dedupWindowMs(key string) int32 {
	if utf8.RuneCountInString(key) <= shortTextMaxRunes {
		return shortTextDedupWindowMs
	}
	return textDedupWindowMs
}

// Track 一个绑定的弹幕连同它的校正参数，是 Merge 的输入。
type Track struct {
	BindingID int64     // 越小越早创建；去重时保留 id 小的
	OffsetMs  int32     // 毫秒，正数表示弹幕延后
	Items     []Danmaku // 每条自带 Platform 与 SourceID；时间相对弹幕源视频，未校正
}

// Merge 读取一集弹幕时的全部处理，与弹幕是否落库无关：
//  0. 屏蔽：去掉正文命中 blocklist 的（沿用原有归一化与正则）。被屏蔽的弹幕就像不存在，不参与之后的去重。
//  1. 校正（Correct）：t + OffsetMs。为负或溢出的丢弃，超出本集时长的保留。
//  2. 按 ID 去重：不同绑定之间平台与原始 ID 都相同的，保留 BindingID 小的那条。
//     兜底同一集的两个绑定实际指向同一个弹幕源，例如番剧的 ep 与同一稿件的 av。
//  3. 按文本与位置 1 对 1 去重：按来源优先级（原生平台 > 聚合平台 > 无平台弹幕文件，同级按 BindingID 升序）依次合入绑定；
//     在 (归一化繁转简比较键, 位置组) 内做窗口 1 对 1 配对消重（有效字符 <= 3 为 2.5 秒，其余为 5 秒），
//     保留胜出弹幕的原字形，被丢弃的不再参与后续配对；同一绑定内部互不去重。
//
// 结果按 (TimeMs, bindingID, Platform, SourceID) 升序。
func Merge(tracks []Track, blocklist Blocklist) []Danmaku {
	type idKey struct {
		platform Platform
		sourceID string
	}
	type trackBatch struct {
		bindingID int64
		rank      dedupSourceRank
		items     []entry
	}
	total := 0
	for _, tr := range tracks {
		total += len(tr.Items)
	}
	batches := make([]trackBatch, 0, len(tracks))
	owners := make(map[idKey]int64, total) // (平台, 原始 ID) → 先拿到它的绑定
	for _, tr := range slices.SortedFunc(slices.Values(tracks), func(a, b Track) int { return cmp.Compare(a.BindingID, b.BindingID) }) {
		var items []entry
		rank := sourceRankFile
		for _, d := range tr.Items {
			text := normalize(d.Text)
			if blocklist.blocks(d.Text, text) {
				continue
			}
			d, ok := Correct(d, tr.OffsetMs)
			if !ok {
				continue
			}
			key := idKey{d.Platform, d.SourceID}
			if owner, ok := owners[key]; ok && owner != tr.BindingID {
				continue
			}
			owners[key] = tr.BindingID
			if r := sourceRank(d.Platform); r < rank {
				rank = r
			}
			items = append(items, entry{d, tr.BindingID, chconvert.Convert(chconvert.ModeSimplified, text)})
		}
		if len(items) > 0 {
			batches = append(batches, trackBatch{bindingID: tr.BindingID, rank: rank, items: items})
		}
	}

	slices.SortFunc(batches, func(a, b trackBatch) int {
		return cmp.Or(
			cmp.Compare(a.rank, b.rank),
			cmp.Compare(a.bindingID, b.bindingID),
		)
	})

	type dedupKey struct {
		text  string
		group dedupModeGroup
	}
	kept := make(map[dedupKey][]entry) // (归一化繁转简正文, 位置组) → 已保留弹幕，按时间升序
	keptEntries := make([]entry, 0, total)
	for _, b := range batches {
		byKey := make(map[dedupKey][]entry)
		for _, e := range b.items {
			k := dedupKey{e.dedupText, modeGroup(e.Mode)}
			byKey[k] = append(byKey[k], e)
		}
		for k, cur := range byKey {
			slices.SortFunc(cur, compareEntryOrder)
			existing := kept[k]
			if len(existing) == 0 {
				kept[k] = cur
				keptEntries = append(keptEntries, cur...)
				continue
			}
			added := unmatchedByWindow(existing, cur, dedupWindowMs(k.text))
			if len(added) > 0 {
				kept[k] = mergeSortedByTime(existing, added)
				keptEntries = append(keptEntries, added...)
			}
		}
	}

	slices.SortFunc(keptEntries, compareEntryOrder)
	result := make([]Danmaku, len(keptEntries))
	for i, e := range keptEntries {
		result[i] = e.Danmaku
	}
	return result
}

func compareEntryOrder(a, b entry) int {
	return cmp.Or(
		cmp.Compare(a.TimeMs, b.TimeMs),
		cmp.Compare(a.bindingID, b.bindingID),
		cmp.Compare(a.Platform, b.Platform),
		cmp.Compare(a.SourceID, b.SourceID),
	)
}

type dedupSourceRank uint8

const (
	sourceRankNative     dedupSourceRank = 0 // 原生直连平台
	sourceRankAggregator dedupSourceRank = 1 // 聚合平台（弹弹play）
	sourceRankFile       dedupSourceRank = 2 // 无平台弹幕文件
)

// sourceRank 跨源按文本去重时的来源保留优先级，越小优先级越高。
func sourceRank(p Platform) dedupSourceRank {
	switch p {
	case PlatformNone:
		return sourceRankFile
	case PlatformDandanplay:
		return sourceRankAggregator
	default:
		return sourceRankNative
	}
}

// unmatchedByWindow 对按 TimeMs 升序排列的 existing（已保留）与 cur（当前绑定）做对称时间窗 1 对 1 贪心最大匹配，
// 返回 cur 中未被任何 existing 抵消的弹幕（保持 TimeMs 升序）。
func unmatchedByWindow(existing, cur []entry, win int32) []entry {
	w := int64(win)
	var added []entry
	i, j := 0, 0
	for i < len(existing) && j < len(cur) {
		te, tc := int64(existing[i].TimeMs), int64(cur[j].TimeMs)
		switch {
		case te < tc-w:
			i++
		case tc < te-w:
			added = append(added, cur[j])
			j++
		default:
			// |te - tc| <= w：1 对 1 消费 existing[i] 并丢弃 cur[j]
			i++
			j++
		}
	}
	if j < len(cur) {
		added = append(added, cur[j:]...)
	}
	return added
}

// mergeSortedByTime 归并两个按 TimeMs 升序排列的切片，保持升序。
func mergeSortedByTime(a, b []entry) []entry {
	out := make([]entry, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i].TimeMs <= b[j].TimeMs {
			out = append(out, a[i])
			i++
		} else {
			out = append(out, b[j])
			j++
		}
	}
	out = append(out, a[i:]...)
	out = append(out, b[j:]...)
	return out
}

// Correct 把一条弹幕的时间按绑定的偏移校正到本地视频的时间轴：t + offsetMs（毫秒，正数表示弹幕延后）。
// 校正后为负或溢出 int32 的丢弃（ok 为 false），超出本集时长的保留。Merge 与导出共用这一条规则。
func Correct(d Danmaku, offsetMs int32) (Danmaku, bool) {
	t := int64(d.TimeMs) + int64(offsetMs)
	if t < 0 || t > math.MaxInt32 {
		return Danmaku{}, false
	}
	d.TimeMs = int32(t)
	return d, true
}

// entry 合并过程中的一条弹幕，记着它来自哪个绑定以及跨源去重用的繁转简比较键。
type entry struct {
	Danmaku
	bindingID int64
	dedupText string // 经基础归一化后再做字形 t2s 得到的跨源去重比较键（不改写 Danmaku.Text）
}

type dedupModeGroup uint8

const (
	modeGroupScroll dedupModeGroup = 0 // 滚动与逆向滚动
	modeGroupTop    dedupModeGroup = 1 // 顶部固定
	modeGroupBottom dedupModeGroup = 2 // 底部固定
)

// modeGroup 跨源文本去重的位置分组：顶部与底部固定弹幕各自独立，滚动与逆向滚动归入同一流动组。
func modeGroup(m Mode) dedupModeGroup {
	switch m {
	case ModeTop:
		return modeGroupTop
	case ModeBottom:
		return modeGroupBottom
	default:
		return modeGroupScroll
	}
}

// normalize 基础文本归一化：NFKC，去掉所有空白，英文字母转小写。
// 屏蔽词关键词直接使用此形式（不做简繁统一）；跨源文本去重在此基础上再叠加字形 t2s，均不压缩重复字符。
func normalize(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return -1
		case 'A' <= r && r <= 'Z':
			return r + 'a' - 'A'
		}
		return r
	}, norm.NFKC.String(text))
}
